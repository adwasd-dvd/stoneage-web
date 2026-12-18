package world

import (
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"time"
)

// A short visit to the village item counter. Keep the original purpose,
// never a permission to spend after the inventory or ledger has changed.
type residentStockTrip struct {
	ticket    *ticketStorage
	ruriPool  string // exact storage snapshot for the fixed campaign departure
	fare      *residentEarnGoal
	program   *activities.Script // nil for a gate hunting trip
	until     time.Time
	leaving   bool
	cancelled bool
	purchases []residentScriptRemedy
}

type residentStockPlan struct {
	ticketCost int
	clerk      *entity
	deposit    []int
	withdraw   []int // indices after each previous withdrawal
	fee        int
	purchases  []residentScriptRemedy
}

var stockEntrance = aiWaypoint{x: 73, y: 103, exitFloor: 2009}
var stockExit = aiWaypoint{x: 10, y: 26, exitFloor: fishingVillage}

func (w *World) stockEligible(e *entity) bool {
	r := e.aiActor.resident
	return w.aiActors.adaptiveTraining && w.residentLedgerMode() == residentLedgerOn && r.circuit != nil && r.circuit.villageFloor == fishingVillage && (e.floor == fishingVillage || e.floor == 2009) && !r.returning && r.script == nil && r.scriptCheckpoint == nil && r.captureStorage == nil && r.prepTrip == nil && r.pendingSupply == nil && r.afterSupply == nil && r.sharedAssist == nil && r.trainingRoute == nil && r.nativeRouteID == "" && e.party == nil && e.assistTask == nil && !e.busy() && !residentHasFreight(e) && !w.now().Before(r.stockRetry)
}

func (w *World) stockCounter(e *entity) (*entity, *entity) {
	in := *e
	if e.floor == fishingVillage {
		inside, ok := w.gateArrival(e, stockEntrance, 2009)
		if !ok || (!stockEntrance.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, stockEntrance, 85)) == 0) {
			return nil, nil
		}
		in = *inside
	}
	outside, ok := w.gateArrival(&in, stockExit, fishingVillage)
	if !ok {
		return nil, nil
	}
	for _, n := range w.floors[2009] {
		if n.npc == nil || n.hidden() || n.npc.Function != "PoolItemShop" {
			continue
		}
		counter := residentCounter(n)
		x, y := in.x, in.y
		if !counter.reached(x, y) {
			path := w.searchAIResidentPath(&in, x, y, counter, 50)
			if len(path) == 0 {
				continue
			}
			for _, d := range path {
				x += MOVE[d][0]
				y += MOVE[d][1]
			}
		}
		if len(w.searchAIResidentPath(&in, x, y, stockExit, 50)) > 0 {
			return n, outside
		}
	}
	return nil, nil
}

// Only ordinary duplicate gathering materials. Keep the working reserve
// and every item named by this departure or another open ledger gap.
func (w *World) stockSpare(e *entity, keep []activities.ContractItem, departure *activities.Script) int {
	seen := map[int]int{}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || it.QuestReward {
			continue
		}
		switch it.ID {
		case 11899, 1568, 1572, waterBreathHerb:
		default:
			continue
		}
		d := w.itemDef(it)
		if !plainPoolItem(it, d) {
			continue
		}
		seen[it.ID] += it.count()
		if seen[it.ID]-it.count() < max(2, residentSupplyReserve(d)) {
			continue
		}
		protected := false
		for _, item := range keep {
			if contractItemMatches(d, item) {
				protected = true
				break
			}
		}
		if !protected && e.assistOffer == nil && !w.materialInPersonalPlans(e, d, departure) {
			return i
		}
	}
	return -1
}

// Simulate the complete departure before paying for a single row.
func (w *World) planResidentStock(e *entity, p *activities.Script) (residentStockPlan, bool) {
	return w.planStockDeparture(e, p, "")
}

// A native departure has no script object. Reuse the same clerk, spare
// material selection, capacity checks and per-operation repricing as scripts.
func (w *World) planStockDeparture(e *entity, p *activities.Script, quest string) (residentStockPlan, bool) {
	var no residentStockPlan
	if !w.stockEligible(e) {
		return no, false
	}
	req := activities.ContractRequires{}
	switch quest {
	case "ruri-cave":
		r := e.aiActor.resident
		if !w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) || !e.eventDone(40) || e.eventDone(39) || e.eventNow(39) ||
			e.inv == nil || e.pets == nil || e.aiActor.owner != nil || e.assistOffer != nil || r.spendRoom != nil || !r.gateForageUntil.IsZero() ||
			w.residentTripCommitment(e) != "" || w.now().Before(r.nextPetQuest) || w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[quest]) ||
			w.residentQuestFeatherCount(e, "feather:3400") != 0 || w.freeBagSlots(e) < 3 {
			return no, false
		}
		req.Items = []activities.ContractItem{{Name: "feather:3400"}}
	case "shinku-cave":
		r := e.aiActor.resident
		if !e.eventNow(40) || w.hasItem(e, 2706) || e.inv == nil || e.pets == nil || e.aiActor.owner != nil ||
			w.residentQuestFeatherCount(e, "feather:3300") == 0 ||
			e.assistOffer != nil || r.spendRoom != nil || !r.gateForageUntil.IsZero() || w.residentTripCommitment(e) != "" ||
			w.now().Before(r.nextPetQuest) || w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts["shinku-cave"]) {
			return no, false
		}
		req.Items = []activities.ContractItem{{Name: "feather:30502"}}
	case "":
		if p != nil {
			req = departureRequirements(e, p)
			if !p.Starts(fishingVillage) || w.aiActors.scripts[p.ID] != p || w.residentItemContinuation(e, p) != nil {
				return no, false
			}
		} else if !w.residentLedgerActiveBlock(e, residentBlockGold) || w.freeBagSlots(e) >= 2 || w.Rules.EncounterRate <= 0 || w.Rules.DropRate <= 0 && w.Rules.BattleGold <= 0 {
			return no, false
		}
	default:
		return no, false
	}
	pool := parsePool(e.char.Pool)
	if poolString(pool) != e.char.Pool || len(pool) > itemPoolLimit(e) {
		return no, false
	}
	bag := *e.inv
	probe := *e
	probe.inv = &bag
	var plan residentStockPlan
	var take []*Item
	buySlots := 0
	for _, want := range req.Items {
		missing := max(1, want.Count) - w.contractItemCount(e, want)
		for i := 0; missing > 0 && i < len(pool); {
			it := pool[i]
			if it == nil || !contractItemMatches(w.itemDef(it), want) || (want.ID == 0 && !scriptItemMatches(w.itemDef(it), w.itemName(it), want.Name)) {
				i++
				continue
			}
			take = append(take, it)
			plan.withdraw = append(plan.withdraw, i)
			missing -= it.count()
			pool = append(pool[:i], pool[i+1:]...)
		}
		if missing > data.ItemSlots {
			return no, false
		}
		buySlots += max(0, missing)
	}
	// Retrieval only. Never turn an unavailable ticket into a deposit or purchase.
	if quest == "ruri-cave" && len(take) != 1 {
		return no, false
	}
	need := max(2, req.FreeBag) + len(take) + buySlots
	if len(take) == 0 && w.freeBagSlots(e) >= need {
		return no, false
	}
	for w.freeBagSlots(&probe) < need {
		// pool already excludes the items we will collect. A full
		// counter can release one of them before accepting a deposit.
		if len(pool)+len(plan.deposit) >= itemPoolLimit(e) {
			return no, false
		}
		slot := w.stockSpare(&probe, req.Items, p)
		if slot < 0 {
			return no, false
		}
		plan.deposit = append(plan.deposit, slot)
		bag[slot] = nil
	}
	clerk, out := w.stockCounter(e)
	if clerk == nil {
		return no, false
	}
	plan.clerk = clerk
	plan.fee = poolCost(clerk.npc.Arg) * len(plan.deposit)
	if plan.fee > w.residentDiscretionaryGold(e) {
		return no, false
	}
	for _, it := range take {
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if bag[i] == nil {
				bag[i] = it
				break
			}
		}
	}
	out.inv = &bag
	out.char.Gold -= plan.fee
	if quest != "" {
		activity, found := playerAssistPlan("quest:" + quest)
		if !found {
			return no, false
		}
		q, ready := w.residentQuestTravelQuote(out, activity)
		if !ready || quest == "ruri-cave" && q.cost != 0 {
			return no, false
		}
		plan.ticketCost = q.cost
	} else if p != nil {
		out.char.Pool = poolString(pool)
		var ok bool
		plan.purchases, ok = w.stockCheckout(out, p)
		if !ok {
			return no, false
		}
	} else {
		r := e.aiActor.resident
		gate := r.circuit.leaveVillage[r.doorOffset]
		if len(w.searchAIResidentPath(out, out.x, out.y, gate, 85)) == 0 {
			return no, false
		}
		field, ok := w.gateArrival(out, gate, fishingOutskirts)
		if !ok {
			return no, false
		}
		state := w.residentDecisionState(field)
		if !w.residentCampaignGoalAllowed(field, state, "forage", "", false) || !w.residentLedgerForageAvailable(field, state) {
			return no, false
		}
		spot, ok := w.residentForageSpot(field)
		if !ok || (!spot.reached(field.x, field.y) && len(w.searchAIResidentPath(field, field.x, field.y, spot, 80)) == 0) {
			return no, false
		}
	}
	return plan, true
}

// Bound the visit to one decision and its original fee and withdrawal.
// The next tick after leaving resumes that decision, not a hunting trip.
type ticketStorage struct {
	ranking       *[13]residentBid
	deposits, fee int
	withdraw      bool
}

func (w *World) shinkuStock(e *entity) (residentStockPlan, bool) {
	if e.floor != fishingVillage || !e.eventNow(40) || e.aiActor.resident.stockTrip != nil || e.inv == nil || w.residentQuestFeatherCount(e, "feather:30502") != 0 {
		return residentStockPlan{}, false
	}
	plan, ok := w.planStockDeparture(e, nil, "shinku-cave")
	if !ok {
		return residentStockPlan{}, false
	}
	if len(plan.withdraw) == 0 {
		if offer, _, sale := w.shinkuMarket(e); sale && offer.shop != nil {
			return residentStockPlan{}, false
		}
	}
	return plan, true
}

func (w *World) startResidentStock(e *entity, p *activities.Script) bool {
	r := e.aiActor.resident
	if e.floor != fishingVillage || r.stockTrip != nil {
		return false
	}
	plan, ok := w.planResidentStock(e, p)
	if !ok {
		return false
	}
	r.stockTrip = &residentStockTrip{program: p, purchases: plan.purchases, until: w.now().Add(3 * time.Minute)}
	if p == nil {
		r.stockTrip.fare = w.gateFareSnapshot(e)
	}
	return w.stepResidentStock(e)
}

func (w *World) stepResidentStock(e *entity) bool {
	r := e.aiActor.resident
	t := r.stockTrip
	if t == nil {
		return false
	}
	if t.cancelled {
		if e.floor == 2009 && !e.busy() && e.party == nil && r.script == nil && r.sharedAssist == nil && e.assistTask == nil && w.now().Before(t.until) {
			e.aiActor.goal = "寄放条件变化，返回渔村重新安排"
			w.walkAIResident(e, stockExit)
			return true
		}
		r.stockTrip = nil
		return true
	}
	if !w.stockEligible(e) || !w.now().Before(t.until) || t.fare != nil && !w.gateFareMatches(e, t.fare) {
		return w.cancelResidentStock(e)
	}
	if x := t.ticket; x != nil {
		b := residentSelectedBid(r.intent)
		if r.intent.Ranking != x.ranking || !w.now().Before(r.intent.Until) || b.Goal != "quest" || b.Quest != "shinku-cave" || w.residentWorkBlocked(e, b) {
			return w.cancelResidentStock(e)
		}
	}
	if t.leaving {
		if e.floor == 2009 {
			e.aiActor.goal = "整理完背包，返回渔村"
			w.walkAIResident(e, stockExit)
			return true
		}
		r.stockTrip = nil
		if t.ticket != nil || t.ruriPool != "" {
			return true
		}
		if t.program == nil {
			r.gateSaleStopped = false
			r.gateFare = t.fare
			r.gateForageUntil = t.until
			w.allowQuestHunt(e)
			return w.resumeGateForage(e)
		}
		if len(t.purchases) > 0 {
			lines, ok := w.stockCheckout(e, t.program)
			if !ok || !coveredStockOrder(t.purchases, lines) || !w.residentScriptReady(e, t.program) {
				r.stockRetry = w.now().Add(5 * time.Minute)
				return true
			}
			if len(lines) > 0 {
				if w.prepareResidentSupply(e, t.program, lines, true) {
					w.bookVillageScriptReturn(e, t.program, lines)
				} else {
					r.stockRetry = w.now().Add(5 * time.Minute)
				}
				return true
			}
		}
		r.afterSupply = &residentActivityReturn{entity: e, program: t.program, origin: fishingVillage, until: t.until}
		w.resumeSuppliedActivity(e)
		return true
	}
	quest := ""
	if t.ticket != nil {
		quest = "shinku-cave"
	} else if t.ruriPool != "" {
		if e.char.Pool != t.ruriPool {
			return w.cancelResidentStock(e)
		}
		quest = "ruri-cave"
	}
	plan, ok := w.planStockDeparture(e, t.program, quest)
	if x := t.ticket; x != nil && (len(plan.deposit) > x.deposits || plan.fee > x.fee || (len(plan.withdraw) > 0) != x.withdraw) {
		return w.cancelResidentStock(e)
	}
	if !ok || !coveredStockOrder(t.purchases, plan.purchases) {
		return w.cancelResidentStock(e)
	}
	e.aiActor.goal = fmt.Sprintf("整理背包 · 寄放%d格，取回%d格，费用%d石币", len(plan.deposit), len(plan.withdraw), plan.fee)
	if e.floor == fishingVillage {
		w.walkAIResident(e, stockEntrance)
		if e.floor == 2009 {
			r.training.gateLayover = false
		}
		return true
	}
	counter := residentCounter(plan.clerk)
	if !counter.reached(e.x, e.y) {
		w.walkAIResident(e, counter)
		return true
	}
	w.face(e, plan.clerk)
	pool := parsePool(e.char.Pool)
	// Replan after every operation. At capacity take a required item
	// first, using the bag space guaranteed by the final departure budget.
	if len(plan.deposit) > 0 && len(pool) < itemPoolLimit(e) {
		if w.poolItem(e, plan.clerk, plan.deposit[0], pool) != "" {
			return w.cancelResidentStock(e)
		}
		if x := t.ticket; x != nil {
			x.deposits--
			x.fee -= poolCost(plan.clerk.npc.Arg)
		}
	} else if len(plan.withdraw) == 0 || !w.drawItem(e, plan.withdraw[0], pool) {
		return w.cancelResidentStock(e)
	} else if t.ticket != nil {
		t.ticket.withdraw = false
	}
	w.recordAIProfile(e.aiActor, "道具寄放店", e.aiActor.goal)
	w.saveAIActor(e)
	t.leaving = len(plan.deposit)+len(plan.withdraw) == 1
	return true
}

func (w *World) cancelResidentStock(e *entity) bool {
	r := e.aiActor.resident
	r.stockRetry = w.now().Add(5 * time.Minute)
	r.stockTrip.cancelled = true
	r.stockTrip.until = w.now().Add(45 * time.Second)
	return w.stepResidentStock(e)
}

// Recompute the actual deficit after retrieval. Authorize only ordinary
// village purchases that leave room and cash for the original departure.
func (w *World) stockCheckout(e *entity, p *activities.Script) ([]residentScriptRemedy, bool) {
	if w.aiActors.scripts[p.ID] != p || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
		return nil, false
	}
	gaps := w.scriptShortfalls(e, p)
	if len(gaps) == 0 {
		return nil, true
	}
	if !e.aiActor.resident.canStartSupply(w.now()) {
		return nil, false
	}
	src := w.residentRemedySource(e)
	var choices [][]residentScriptRemedy
	for _, g := range gaps {
		if g.Kind != shortfallItem || w.poolItemCount(e, g.Item) > 0 {
			return nil, false
		}
		var local []residentScriptRemedy
		for _, line := range w.itemOptions(e, g, src) {
			if line.kind == remedyBuy && line.count == g.Need-g.Have && line.gold > 0 {
				local = append(local, line)
			}
		}
		if len(local) == 0 {
			return nil, false
		}
		choices = append(choices, local)
	}
	order := pricePrepOrder(choices, src.budget)
	req := departureRequirements(e, p)
	if len(order.lines) != len(gaps) || order.gold > src.budget || e.char.Gold-order.gold < req.Gold || w.freeBagSlots(e)-order.slots < max(2, req.FreeBag) {
		return nil, false
	}
	for i := range order.lines {
		order.lines[i].stockProgram = p
	}
	return order.lines, true
}

// Receiving another item en route can shrink an order, never expand it.
func coveredStockOrder(quoted, actual []residentScriptRemedy) bool {
	used := make([]bool, len(quoted))
	for _, a := range actual {
		found := false
		for j, q := range quoted {
			if !used[j] && a.npc == q.npc && a.good.def == q.good.def && a.shortfall.Item == q.shortfall.Item && a.count <= q.count && a.good.price <= q.good.price {
				used[j], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// The walk to the shop may outlive the budget or the original work.
// Reprice remaining quantities at the confirmed ceilings before each sale.
func (w *World) validStockPurchase(e *entity, p *activities.Script, lines []supplyLine) bool {
	if !isResident(e) || w.residentLedgerMode() != residentLedgerOn || w.aiActors.scripts[p.ID] != p || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
		return false
	}
	req := departureRequirements(e, p)
	slots, cost := 0, 0
	for _, line := range lines {
		if line.stockProgram != p || line.category != supplyItem {
			return false
		}
		n := max(0, line.need-w.contractItemCount(e, line.item))
		if n > line.count-line.bought || n > 0 && w.poolItemCount(e, line.item) > 0 {
			return false
		}
		slots += n
		cost += n * line.good.price
	}
	return cost <= w.residentDiscretionaryGold(e) && e.char.Gold-cost >= req.Gold && w.freeBagSlots(e)-slots >= max(2, req.FreeBag)
}
