package world

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Preparation weighs time against gold (#683). Every way the shared planner
// knows to come by a missing item is an option with its gold and an
// estimated time: the storage counter, a shop on this map, a shop elsewhere
// in the village, a shop in another village (fly there, buy, fly back,
// counting both fares), and for a travel feather the fishing village's
// training transport when its drop point continues the quest. A character
// with gold to spare values a minute more and takes the quicker way after
// filtering for any source policy (e.g. take usable resident stock first); one
// short of gold takes the cheaper way; one that cannot afford any way sets
// "earn the gold" as the quest's prerequisite goal instead of waiting.

const (
	prepMinutesWithdraw = 1.0  // walk to the storage counter on this map
	prepMinutesHere     = 0.5  // plus the walk to the counter on this map
	prepMinutesVillage  = 4.0  // walk through the village doors to another shop floor
	prepMinutesTrip     = 14.0 // fly out, walk to the shop, fly back
	prepMinutesToNPC    = 3.0  // walk to the fishing village's training transport
	prepTilesPerMinute  = 40.0 // field walking with encounters
	prepEarnHold        = 2 * time.Hour
)

// prepGoldPerMinute is what a minute is worth to a character with this much
// spendable gold: a hundredth of it, at least 20 and at most 2000 gold. At
// 10000 spare gold ten minutes of walking weigh 1000 gold; at 100000, 10000.
func prepGoldPerMinute(budget int) float64 {
	return min(2000, max(20, float64(budget)/100))
}

func (r residentScriptRemedy) prepScore(budget int) float64 {
	return float64(r.gold) + r.minutes*prepGoldPerMinute(budget)
}

// choosePrep picks the option with the best time and gold trade-off among
// those within the budget. cheapest is the option with the least gold, so
// a caller that can afford none knows how much gold to earn.
func choosePrep(options []residentScriptRemedy, budget int) (best, cheapest residentScriptRemedy, ok bool) {
	return choosePrepWithin(options, budget, budget)
}

// The spending limit protects later lines without changing how much the
// character values a minute of travel.
func choosePrepWithin(options []residentScriptRemedy, budget, limit int) (best, cheapest residentScriptRemedy, ok bool) {
	for _, o := range options {
		if cheapest.kind == "" || o.gold < cheapest.gold || o.gold == cheapest.gold && o.minutes < cheapest.minutes {
			cheapest = o
		}
		if o.gold > limit {
			continue
		}
		if !ok || o.prepScore(budget) < best.prepScore(budget) {
			best, ok = o, true
		}
	}
	return best, cheapest, ok
}

// A village order reserves the minimum cost of the remaining lines.
// A fully stocked withdrawal needs space but no cash. Leave travel and
// partial withdrawals to the step-by-step planner.
type prepOrder struct {
	lines       []residentScriptRemedy
	gold, slots int
}

func (w *World) villagePrepOrder(e *entity, src remedySource, missing []scriptShortfall) prepOrder {
	if len(missing) < 2 {
		return prepOrder{}
	}
	options := make([][]residentScriptRemedy, 0, len(missing))
	for _, gap := range missing {
		if gap.Kind != shortfallItem {
			return prepOrder{}
		}
		options = append(options, w.itemOptions(e, gap, src))
	}
	order := pricePrepOrder(options, src.budget)
	if !w.accountPrepWithdrawals(e, &order) {
		return prepOrder{}
	}
	return order
}

// drawItem transfers a whole stack into one slot in storage order.
func (w *World) accountPrepWithdrawals(e *entity, order *prepOrder) bool {
	var pool []*Item
	for _, line := range order.lines {
		if line.kind != remedyWithdraw {
			continue
		}
		if pool == nil {
			pool = parsePool(e.char.Pool)
		}
		order.slots -= line.count
		left := line.count
		for i, item := range pool {
			if item == nil || !contractItemMatches(w.itemDef(item), line.shortfall.Item) {
				continue
			}
			order.slots++
			// The counter selects by definition, but a named requirement
			// checks the displayed name once the stack is in the bag.
			want := line.shortfall.Item
			if want.ID > 0 || scriptItemMatches(w.itemDef(item), w.itemName(item), want.Name) {
				left -= item.count()
			}
			pool[i] = nil
			if left <= 0 {
				break
			}
		}
		if left > 0 {
			return false
		}
	}
	return true
}

func pricePrepOrder(options [][]residentScriptRemedy, budget int) prepOrder {
	var order prepOrder
	for _, choices := range options {
		_, cheap, _ := choosePrep(choices, budget)
		if cheap.kind != remedyBuy && cheap.kind != remedyWithdraw {
			return prepOrder{}
		}
		order.gold += cheap.gold
		order.slots += cheap.count
		order.lines = append(order.lines, cheap)
	}
	if budget < order.gold {
		return order
	}
	remaining := order.gold
	for i, choices := range options {
		cheap := order.lines[i]
		remaining -= cheap.gold
		best, _, ok := choosePrepWithin(choices, budget, budget-remaining)
		if !ok || (best.kind != remedyBuy && best.kind != remedyWithdraw) {
			return prepOrder{}
		}
		order.slots += best.count - cheap.count
		order.lines[i] = best
		order.gold += best.gold - cheap.gold
		budget -= best.gold
	}
	return order
}

// prepTrip is a purchase in another village: the feathers to buy at home
// before leaving (none when carried), the village, and what is bought there.
type prepTrip struct {
	village  *aiResidentCircuit
	home     *aiResidentCircuit
	place    string
	feathers []supplyLine
	shop     *entity
	good     shopGood
}

// residentPrepTrip is a resident's trip in progress: it flew to buy the item
// and flies home once it holds it.
type residentPrepTrip struct {
	freightReceipt *residentWorkResume
	freightResume  *residentWorkResume
	after          *residentActivityReturn
	limit          int
	ordered        bool
	village        *aiResidentCircuit
	item           activities.ContractItem
	need           int
	until          time.Time
}

// residentEarnGoal is "earn the gold" as a quest's prerequisite goal: the
// gold to hold, what for, and the estimate the resident recorded.
type residentEarnGoal struct {
	For     string
	Target  int
	Minutes int
	Until   time.Time
}

// prepVillages are the villages whose shop floors the resupply script knows.
func (w *World) prepVillages() []*aiResidentCircuit {
	return []*aiResidentCircuit{w.fishingResidentCircuit(), &samugirCircuit}
}

func circuitShopFloors(c *aiResidentCircuit) []int {
	return []int{c.villageFloor, c.gearShopFloor, c.accessoryShopFloor, c.clinicFloor, c.petShopFloor, c.marketFloor}
}

func onCircuit(c *aiResidentCircuit, floor int) bool {
	return c != nil && (floor == c.homeFloor || slices.Contains(circuitShopFloors(c), floor))
}

// featherLanding is where a travel feather to the floor sets a character down.
func (w *World) featherLanding(floor int) (assistRoutePoint, bool) {
	if w.featherLandings == nil {
		w.featherLandings = map[int]assistRoutePoint{}
		for _, id := range slices.Sorted(maps.Keys(w.game.Items)) {
			def := w.game.Items[id]
			if !residentTravelFeather(def) || def.UseFunc != "ITEM_useWarp" {
				continue
			}
			if args := strings.Fields(def.Argument); len(args) >= 4 {
				to := data.Atoi(args[1])
				if _, ok := w.featherLandings[to]; !ok {
					w.featherLandings[to] = assistRoutePoint{to, data.Atoi(args[2]), data.Atoi(args[3])}
				}
			}
		}
	}
	at, ok := w.featherLandings[floor]
	return at, ok
}

// shopOffers lists every ordinary shop good on the floors that matches the
// item, one option per shop, with need units bought.
func (w *World) shopOffers(e *entity, s scriptShortfall, need int, floors []int, minutes float64) []residentScriptRemedy {
	var out []residentScriptRemedy
	for _, floor := range floors {
		for _, n := range w.floors[floor] {
			if n.npc == nil || n.hidden() || !ordinaryAIShop(n) {
				continue
			}
			var best *shopGood
			for _, good := range w.npcShopGoods(n) {
				if good.price < 0 || good.fame > e.char.Fame || !contractItemMatches(good.def, s.Item) {
					continue
				}
				if best == nil || good.price < best.price {
					best = &good
				}
			}
			if best != nil {
				out = append(out, residentScriptRemedy{kind: remedyBuy, shortfall: s, npc: n, good: *best, count: need,
					gold: best.price * need, minutes: minutes})
			}
		}
	}
	return out
}

// residentPoolDrawQuote checks the prefix a native withdrawal can actually
// draw. One pool row uses one free slot; a same-definition row with a wrong
// display name would be drawn without closing a name-based gap. Don't prefer
// that path over a usable shop. A useful partial draw still precedes buying.
func (w *World) residentPoolDrawQuote(e *entity, s scriptShortfall, free int) bool {
	if free <= 0 || s.Have >= s.Need || e.char.Pool == "" {
		return false
	}
	pool := parsePool(e.char.Pool)
	if poolString(pool) != e.char.Pool || len(pool) > itemPoolLimit(e) {
		return false
	}
	have := s.Have
	for _, it := range pool {
		if it == nil {
			continue
		}
		def := w.itemDef(it)
		if !contractItemMatches(def, s.Item) {
			continue
		}
		if s.Item.ID == 0 && !scriptItemMatches(def, w.itemName(it), s.Item.Name) {
			return false
		}
		have += it.count()
		free--
		if have >= s.Need || free == 0 {
			return true
		}
	}
	return have > s.Have
}

// itemOptions lists the ways to come by a missing item from here.
func (w *World) itemOptions(e *entity, s scriptShortfall, src remedySource) []residentScriptRemedy {
	need := s.Need - s.Have
	free := w.freeBagSlots(e)
	var out []residentScriptRemedy
	var canDraw bool
	if src.preferStored {
		canDraw = w.residentPoolDrawQuote(e, s, free)
	} else {
		canDraw = free > 0 && w.poolItemCount(e, s.Item) > 0
	}
	if canDraw {
		for _, n := range w.floors[e.floor] {
			if n.npc != nil && !n.hidden() && n.npc.Function == "PoolItemShop" &&
				w.residentScriptStartDistance(e, residentCounter(n)) >= 0 {
				out = append(out, residentScriptRemedy{kind: remedyWithdraw, shortfall: s, npc: n, count: need, minutes: prepMinutesWithdraw})
				if src.preferStored {
					// Replan from the resulting inventory, not a purchase for the
					// original deficit. Human quotes still compare both options.
					return out
				}
				break
			}
		}
	}
	if free < need {
		return out
	}
	for _, o := range w.shopOffers(e, s, need, []int{e.floor}, prepMinutesHere) {
		if d := w.residentScriptStartDistance(e, residentCounter(o.npc)); d >= 0 {
			o.minutes += float64(d) / prepTilesPerMinute
			out = append(out, o)
		}
	}
	if c := src.circuit; c != nil {
		var floors []int
		for _, floor := range circuitShopFloors(c) {
			if _, reason := supplyLeg(e, c, src.side, floor); floor != e.floor && reason == "" {
				floors = append(floors, floor)
			}
		}
		out = append(out, w.shopOffers(e, s, need, floors, prepMinutesVillage)...)
		out = append(out, w.tripOptions(e, s, need, src)...)
	}
	if src.transport != nil {
		if floor, ok := strings.CutPrefix(s.Item.Name, "feather:"); ok {
			if to, err := strconv.Atoi(floor); err == nil {
				if o, ok := src.transport(to); ok {
					o.shortfall = s
					out = append(out, o)
				}
			}
		}
	}
	return out
}

// tripOptions are purchases in another known village: the character must be
// in its own village (where the outbound and home feathers are sold) and
// free to fly. The fares are the feathers not already carried.
func (w *World) tripOptions(e *entity, s scriptShortfall, need int, src remedySource) []residentScriptRemedy {
	home := src.circuit
	if src.noTrip || !onCircuit(home, e.floor) || noWarpFloors[e.floor] || e.party != nil || residentHasFreight(e) ||
		strings.HasPrefix(s.Item.Name, "feather:") {
		return nil
	}
	var out []residentScriptRemedy
	for _, c := range w.prepVillages() {
		if c == nil || c.villageFloor == home.villageFloor {
			continue
		}
		there := w.shopOffers(e, s, need, circuitShopFloors(c), 0)
		best, _, ok := choosePrep(there, max(0, src.budget))
		if !ok {
			best, _, ok = choosePrep(there, 1<<30)
		}
		if !ok {
			continue
		}
		trip := &prepTrip{village: c, home: home, place: w.assistFloorName(c.villageFloor), shop: best.npc, good: best.good}
		fares, slots, feasible := 0, need, true
		for _, to := range []int{c.villageFloor, home.villageFloor} {
			wanted := activities.ContractItem{Name: fmt.Sprintf("feather:%d", to)}
			if w.contractItemCount(e, wanted) > 0 {
				continue
			}
			fs := itemShortfall(wanted, 0)
			var floors []int
			for _, floor := range circuitShopFloors(home) {
				if _, reason := supplyLeg(e, home, src.side, floor); floor == e.floor || reason == "" {
					floors = append(floors, floor)
				}
			}
			feather, _, found := choosePrep(w.shopOffers(e, fs, 1, floors, 0), 1<<30)
			if !found {
				feasible = false
				break
			}
			trip.feathers = append(trip.feathers, feather.supplyLine())
			fares += feather.gold
			slots++
		}
		if !feasible || w.freeBagSlots(e) < slots {
			continue
		}
		out = append(out, residentScriptRemedy{kind: remedyTrip, shortfall: s, npc: best.npc, good: best.good, count: need,
			trip: trip, gold: best.gold + fares, minutes: prepMinutesTrip})
	}
	return out
}

// residentTransportOption is the fishing village's training transport as a
// way to the feather's landing (#683): free, it drops the resident at a
// training stop on the landing's map; the option counts the walk from there
// and is offered only when the quest continues from the drop point.
func (w *World) residentTransportOption(e *entity, plan activities.Plan, to int) (residentScriptRemedy, bool) {
	npc := w.fishingTrainingTransport()
	landing, ok := w.featherLanding(to)
	if npc == nil || !ok || e.floor != npc.floor || e.party != nil || residentHasFreight(e) {
		return residentScriptRemedy{}, false
	}
	best, bestTiles := residentScriptRemedy{}, -1
	for _, stop := range trainingTransportStops {
		if stop.floor != landing.Floor {
			continue
		}
		stop, available := w.trainingTransportLanding(stop)
		if !available || w.trainingTransportBlock(e, stop) != "" {
			continue
		}
		tiles := max(abs(stop.x-landing.X), abs(stop.y-landing.Y))
		if bestTiles >= 0 && tiles >= bestTiles {
			continue
		}
		probe := *e
		probe.floor, probe.x, probe.y = stop.floor, stop.x, stop.y
		if next, ok := w.nativeActivityStep(&probe, plan); !ok || next.Blocked != "" {
			continue
		}
		best, bestTiles = residentScriptRemedy{kind: remedyTransport, npc: npc, stop: stop,
			minutes: prepMinutesToNPC + float64(tiles)/prepTilesPerMinute}, tiles
	}
	return best, bestTiles >= 0
}

// prepEarnMinutes is a rough estimate of the minutes a resident needs to
// earn the gold by selling, freight and field battles: about 40 gold a
// minute plus two per level.
func prepEarnMinutes(e *entity, gold int) int {
	return (gold + 39 + 2*e.char.Level) / (40 + 2*e.char.Level)
}

// residentEarnRemedy is what a resident short of gold (for what, if named)
// does first (#683): it sells the bag's junk where a reachable shop buys it;
// with nothing to sell it quotes the gold to earn as the goal and leaves the quest to the
// decision layer, which then favours earning (sale, freight, battle) until
// the goal is reached.
func (w *World) residentEarnRemedy(e *entity, short int, purpose, what string, keep []activities.ContractItem) (residentScriptRemedy, *scriptShortfall) {
	if sale, value := w.junkSaleRemedy(e, keep); value > 0 {
		// The sale line sells until this many bag slots are free: every
		// planned pile.
		free := w.freeBagSlots(e)
		sale.shortfall = scriptShortfall{Kind: shortfallBag, Reason: assistReasonBudget, Have: free, Need: free + len(sale.sell),
			Detail: fmt.Sprintf("%s还差 %d 石币", purpose, short)}
		sale.earn = value
		return sale, nil
	}
	target := e.char.Gold + short
	minutes := prepEarnMinutes(e, short)

	blocked := scriptShortfall{Kind: shortfallGold, Reason: assistReasonBudget, Have: e.char.Gold, Need: target,
		Detail: fmt.Sprintf("%s%s还差 %d 石币，先攒钱（卖杂物、货运、打怪），预计约 %d 分钟", purpose, what, short, minutes)}
	return residentScriptRemedy{}, &blocked
}

// junkSaleRemedy sells every junk pile a reachable shop buys: on this map
// first, else in the resident's village. value is the gold it brings.
func (w *World) junkSaleRemedy(e *entity, keep []activities.ContractItem) (residentScriptRemedy, int) {
	src := w.residentRemedySource(e)
	var floors []int
	if c := src.circuit; c != nil {
		for _, floor := range circuitShopFloors(c) {
			if _, reason := supplyLeg(e, c, src.side, floor); floor != e.floor && reason == "" {
				floors = append(floors, floor)
			}
		}
	}
	best, bestValue := residentScriptRemedy{}, 0
	for i, floor := range append([]int{e.floor}, floors...) {
		for _, n := range w.floors[floor] {
			if n.npc == nil || n.hidden() || !ordinaryAIShop(n) {
				continue
			}
			if i == 0 && w.residentScriptStartDistance(e, residentCounter(n)) < 0 {
				continue
			}
			slots := w.bagJunkAt(e, n, keep)
			value := 0
			for _, slot := range slots {
				if price, ok := w.npcSellPrice(n, w.itemDef(e.inv[slot])); ok {
					value += price * e.inv[slot].count()
				}
			}
			if value <= bestValue {
				continue
			}
			sale := residentScriptRemedy{kind: remedySell, npc: n, count: len(slots), keep: keep}
			for _, slot := range slots {
				sale.sell = append(sale.sell, e.inv[slot])
			}
			best, bestValue = sale, value
		}
		if bestValue > 0 {
			break // a shop on this map is preferred to a walk
		}
	}
	return best, bestValue
}

// An earning prerequisite can compete once. While saving, leave the
// decision to other actions until this goal expires or is funded.
func (w *World) canBidToEarn(e *entity) bool {
	g := e.aiActor.resident.earnGoal
	return g == nil || e.char.Gold >= g.Target || !w.now().Before(g.Until)
}

func (w *World) commitResidentGoldGap(e *entity, purpose string, gap *scriptShortfall) {
	if gap != nil && gap.Kind == shortfallGold && gap.Need > e.char.Gold {
		w.noteResidentEarnGoal(e, purpose, gap.Need, prepEarnMinutes(e, gap.Need-e.char.Gold))
	}
}

// noteResidentEarnGoal records gold to earn as a quest's prerequisite goal,
// in the resident's history once per purpose every half hour.
func (w *World) noteResidentEarnGoal(e *entity, purpose string, target, minutes int) {
	r, now := e.aiActor.resident, w.now()
	old := r.earnGoal
	if old != nil && old.For != purpose && now.Before(old.Until) && e.char.Gold < old.Target && old.Target <= target {
		return // the nearer goal stays
	}
	r.earnGoal = &residentEarnGoal{For: purpose, Target: target, Minutes: minutes, Until: now.Add(prepEarnHold)}
	if old != nil && old.For == purpose && now.Before(old.Until.Add(-prepEarnHold+30*time.Minute)) {
		r.earnGoal.Until = old.Until
		return
	}
	w.recordAIProfile(e.aiActor, "攒钱目标", fmt.Sprintf("%s · 目标 %d 石币（现有 %d），预计约 %d 分钟", purpose, target, e.char.Gold, minutes))
	w.saveAIActor(e)
}

// residentEarnFactor is the decision layer's push toward earning while an
// earn goal is open: sale, freight, foraging and battle gain weight.
func (w *World) residentEarnFactor(e *entity, goal string) (residentScoreFactor, bool) {
	r := e.aiActor.resident
	g := r.earnGoal
	if g == nil {
		return residentScoreFactor{}, false
	}
	if e.char.Gold >= g.Target || !w.now().Before(g.Until) {
		if e.char.Gold >= g.Target {
			w.recordAIProfile(e.aiActor, "攒钱达成", fmt.Sprintf("%s · 已有 %d 石币", g.For, e.char.Gold))
		}
		r.earnGoal = nil
		return residentScoreFactor{}, false
	}
	switch goal {
	case "market", "freight", "forage", "train":
		return residentScoreFactor{fmt.Sprintf("为「%s」攒钱，还差 %d 石币", g.For, g.Target-e.char.Gold), 1.2}, true
	}
	return residentScoreFactor{}, false
}

// stepResidentPrepTrip carries a trip in another village through: buy the
// item there with the shared resupply script, then fly home with the
// feather bought for it. It returns true while the resident acts on it.
func (w *World) stepResidentPrepTrip(e *entity) bool {
	r := e.aiActor.resident
	t := r.prepTrip
	if t == nil {
		return false
	}
	if e.party != nil || residentHasFreight(e) || r.returning {
		r.prepTrip = nil
		return false
	}
	if !w.now().Before(t.until) || !onCircuit(t.village, e.floor) || r.script != nil || e.busy() {
		if !onCircuit(t.village, e.floor) || !w.now().Before(t.until) {
			r.prepTrip = nil
		}
		return false
	}
	have := w.contractItemCount(e, t.item)
	if have < t.need {
		s := itemShortfall(t.item, have)
		s.Need = t.need
		src := remedySource{budget: min(t.limit, w.residentDiscretionaryGold(e)), circuit: t.village, noTrip: true}
		remedy, ok := w.itemRemedy(e, s, src)
		if ok && remedy.kind == remedyBuy && !t.ordered && remedy.gold <= t.limit && remedy.count == t.need-have {
			t.ordered = true
			line := remedy.supplyLine()
			line.freightResume = t.freightResume
			line.freightReceipt = t.freightReceipt
			if w.holdResidentSupply(e, []supplyLine{line}, "跨村采购 · "+remedy.describe(), nil, nil) {
				return true
			}
		}
		w.recordAIProfile(e.aiActor, "跨村采购", "未能在"+w.assistFloorName(t.village.villageFloor)+"买到「"+w.contractItemName(t.item)+"」，回村")
	}
	home := fmt.Sprintf("feather:%d", r.circuit.villageFloor)
	r.prepTrip = nil
	if w.residentScriptUseItem(e, []string{home}) {
		if have >= t.need && t.after != nil && t.after.entity == e && e.floor == r.circuit.villageFloor {
			delete(r.tripRetry, t.after.program.ID)
			t.after.until = w.now().Add(2 * time.Minute)
			r.afterSupply = t.after
		}
		msg := "跨村采购结束，飞回"
		if have >= t.need {
			msg = "跨村采购完成，飞回"
		}
		w.recordResidentTravel(e, msg+w.assistFloorName(r.circuit.villageFloor))
		return true
	}
	return false
}

// tripHint is a player's guidance for a purchase in another village.
func (w *World) tripHint(r residentScriptRemedy) string {
	t := r.trip
	text := fmt.Sprintf("本村没有，%s的「%s」有售，单价 %d 石币", w.assistFloorName(r.npc.floor), r.npc.name, r.good.price)
	if len(t.feathers) > 0 {
		var names []string
		for _, line := range t.feathers {
			names = append(names, fmt.Sprintf("%s（%d 石币）", w.contractItemName(line.item), line.good.price))
		}
		text += "；先在本村买" + strings.Join(names, "、")
	}
	return text + fmt.Sprintf("，来回连路费共约 %d 石币、%d 分钟", r.gold, int(r.minutes+.5))
}

// earnHint is the guidance for gold the character is short of (#683): the
// ways to earn it and the rough time.
func (w *World) earnHint(e *entity, short int) string {
	return fmt.Sprintf("还差 %d 石币：可卖掉杂物、做货运或打怪攒钱，约需 %d 分钟", short, prepEarnMinutes(e, short))
}

// Keep the original order through both preparations. Only a successful
// fare purchase can authorize a fresh check of the outbound flight.
func (w *World) startQuestTrip(e *entity, p *activities.Script, id string, remedy residentScriptRemedy) bool {
	r := e.aiActor.resident
	origin := e.floor
	if w.now().Before(r.tripRetry[p.ID]) || r.prepTrip != nil || r.sharedAssist != nil || !w.prepareResidentScript(e, p, remedy) {
		return false
	}
	// The same intent must not repurchase fares after a failed trip.
	// Release the hold only after returning with the requested item.
	if r.tripRetry == nil {
		r.tripRetry = make(map[string]time.Time)
	}
	now := w.now()
	maps.DeleteFunc(r.tripRetry, func(_ string, until time.Time) bool { return !now.Before(until) })
	r.tripRetry[p.ID] = now.Add(45 * time.Minute)
	next := &residentActivityReturn{entity: e, program: p, id: id, origin: origin}
	if trip := r.prepTrip; trip != nil {
		next.freightReceipt = trip.freightReceipt
		trip.after = next
	} else if run := r.sharedAssist; run != nil && run.care == careSupply {
		next.fare = &remedy
		next.freightResume = run.task.care.supply.lines[0].freightResume
		next.freightReceipt = run.task.care.supply.lines[0].freightReceipt
		run.afterSupply = next
	}
	return true
}

// Buying the two feathers is not yet a successful shopping trip. Never
// reorder them or spend more on the item when the quote has changed.
func (w *World) flyForSuppliedTrip(e *entity, next *residentActivityReturn) {
	// The fare and foreign order must belong to the same funded request,
	// even when the normal trial cooldown lapses between the two shops.
	orig := next.fare
	if res := next.freightResume; res != nil {
		l := e.aiActor.resident.workLedger
		if l == nil || l.Resume != res || w.aiActors.scripts[res.Bid.Script] != next.program || !w.validSupplyResume(e, res) {
			return
		}
	}
	r := e.aiActor.resident
	if e.party != nil || r.prepTrip != nil || r.circuit != orig.trip.home || !onCircuit(r.circuit, e.floor) {
		return
	}
	if next.id == "" {
		if w.residentItemContinuation(e, next.program) != nil {
			return
		}
	} else if !residentCanRunActivityWithParty(e, next.id) || w.residentActivityCoolingAfterDeath(e, next.program) {
		return
	}
	gap := orig.shortfall
	gap.Have = w.contractItemCount(e, gap.Item)
	if gap.Have >= gap.Need {
		return
	}
	remedy, ok := w.itemRemedy(e, gap, w.residentRemedySource(e))
	if !ok || remedy.kind != remedyTrip || len(remedy.trip.feathers) != 0 || remedy.trip.village.villageFloor != orig.trip.village.villageFloor || remedy.good.price > orig.good.price || remedy.count > orig.count {
		return
	}
	if w.prepareResidentScript(e, next.program, remedy) && r.prepTrip != nil {
		if next.freightResume != nil {
			r.prepTrip.freightResume = next.freightResume
		}
		next.fare = nil
		r.prepTrip.after = next
	}
}
