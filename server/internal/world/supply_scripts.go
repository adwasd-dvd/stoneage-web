package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// The village resupply script (#530 phase 3, item 2): walk to the village's
// own shops and buy what the character is short of at the native shop
// prices. Players start it from the assist panel; residents start it
// through the shared executor's internal entry, either from their own need
// rules (gear, energy medicine, pet food) or from the script contract's
// gap-fill path (an item a program requires, a route feather). Both run the
// steps below. The purchase itself is the native shop (shopBuyUnits,
// NPC_ItemShop in GMSV); the script only walks to the counter and buys.

type supplyCategory int

const (
	supplyGear    supplyCategory = iota + 1 // weapon, armour, spirits: the village weapon shop
	supplyEnergy                            // energy medicine: the clinic's shop
	supplyPetFood                           // pet food: the village pet shop
	supplyFeather                           // the village's own return feather
	supplyItem                              // one named item asked for by the gap-fill path
	supplySell                              // sell bag junk at the shop until enough bag slots are free (#636, #635)
	supplyCamp                              // resident-only field medicine for a supervised mount trip
)

func (c supplyCategory) label() string {
	switch c {
	case supplyCamp:
		return "练宠回复药"
	case supplyGear:
		return "装备"
	case supplyEnergy:
		return "气力药"
	case supplyPetFood:
		return "宠物食品"
	case supplyFeather:
		return "回村羽毛"
	case supplySell:
		return "腾背包"
	}
	return "指定道具"
}

var villageSupplyScript = activities.Script{
	ID: "native-village-supply", Title: "到村内商店补给", Category: "补给",
	Purpose:    "从村里、村里的商店或村外门口附近走到本村商店，按原生报价补齐缺少的装备、气力药、宠物食品和本村回村羽毛。开始时按现状列出清单和总价，只在已确认的石币额度内购买，不多买。",
	RunMinutes: 5, Code: [][]string{{"village_supply"}},
	Contract: &activities.ScriptContract{
		Status:   activities.ContractPending,
		Evidence: "每次运行的清单在开始时按原生商店报价确定：前提为清单总价的石币和清单件数的背包空位，消耗为清单总价，产出为清单上的道具（supplyOrderContract）。到店后按当时的需要和报价重新核对，已不需要的一项跳过",
		Requires: activities.ContractRequires{Gold: 1, FreeBag: 1},
		Consumes: activities.ContractConsumes{Minutes: 5},
		Produces: activities.ContractProduces{Supplies: []string{"装备", "气力药", "宠物食品", "回村羽毛"}},
	},
}

// supplyApproachRange is how far from the village's outskirts door the
// script starts: the distance a resident already turned back from for gear.
const supplyApproachRange = 85

// supplyLine is one purchase on the order. Category lines are quoted again
// at the counter; an item line buys the named item until the count is held.
type supplyLine struct {
	campPet        *Pet
	stockProgram   *activities.Script
	ledgerOrder    *residentLedgerSupplyQuote
	heroEntryFare  bool
	genouRetryFare bool
	freightResume  *residentWorkResume
	freightReceipt *residentWorkResume // observation only, never authorizes a purchase
	category       supplyCategory
	shop           *entity
	good           shopGood
	count          int
	item           activities.ContractItem // supplyItem: what is asked for
	need           int                     // supplyItem: how many must be held; supplySell: free bag slots wanted
	bought         int                     // units bought on this line so far
	// supplySell: the piles planned for sale (nothing else is sold) and the
	// items the goal keeps.
	sellAll bool // earning requires every planned pile, regardless of earlier purchases
	sell    []*Item
	keep    []activities.ContractItem
}

// playerAssistSupply is the supply part of a care task: the order and what
// was bought.
type playerAssistSupply struct {
	lines  []supplyLine
	next   int
	bought []string
	sold   []string // supplySell: what was sold to free bag space
	failed []string // lines not bought because they would need a new confirmation
	spent  int
	// Resident callbacks: a line bought, the run not completed.
	onBought func(w *World, e *entity, line supplyLine, spent int)
	onFail   func(w *World, e *entity, detail string)
}

func isResident(e *entity) bool { return e.aiActor != nil && e.aiActor.resident != nil }

// supplyCircuit is the village the script serves: a resident's local stop, or the
// village whose house, square or shops a player stands in, or whose
// outskirts door is within supplyApproachRange.
func (w *World) supplyCircuit(e *entity) (*aiResidentCircuit, int) {
	if isResident(e) {
		r := e.aiActor.resident
		if t := r.prepTrip; t != nil && onCircuit(t.village, e.floor) {
			return t.village, 0 // buying in another village (#683)
		}
		// The two villages share a wilderness map. Outside the other
		// village, quote and walk to its shops without changing home.
		if e.floor == fishingOutskirts && r.circuit != nil {
			for _, c := range w.prepVillages() {
				door := c.returnVillage[r.doorOffset]
				if c.villageFloor != r.circuit.villageFloor && max(abs(e.x-door.x), abs(e.y-door.y)) <= supplyApproachRange {
					return c, r.doorOffset
				}
			}
		}
		return r.circuit, r.doorOffset
	}
	for _, c := range []*aiResidentCircuit{w.fishingResidentCircuit(), &samugirCircuit} {
		switch e.floor {
		case c.homeFloor, c.villageFloor, c.clinicFloor, c.gearShopFloor, c.petShopFloor:
			return c, 0
		}
	}
	for _, c := range []*aiResidentCircuit{w.fishingResidentCircuit(), &samugirCircuit} {
		if e.floor == fishingOutskirts {
			if _, reason := supplyLeg(e, c, 0, c.villageFloor); reason == "" {
				return c, 0
			}
		}
	}
	return nil, 0
}

// supplyLeg is the next native exit toward the shop floor: leave the house
// or a shop, come in from the outskirts door, or enter the shop from the
// square.
func supplyLeg(e *entity, c *aiResidentCircuit, side, target int) (aiWaypoint, string) {
	switch e.floor {
	case c.homeFloor:
		return c.leaveHome[side], ""
	case fishingOutskirts:
		door := c.returnVillage[side]
		// A resident's planner already decided the trip is worth it from
		// where it stands; a player starts near the door.
		if door.exitFloor == c.villageFloor && (isResident(e) || max(abs(e.x-door.x), abs(e.y-door.y)) <= supplyApproachRange) {
			return door, ""
		}
	case c.villageFloor:
		switch target {
		case c.gearShopFloor:
			return c.enterGearShop, ""
		case c.clinicFloor:
			return c.enterClinic[side], ""
		case c.petShopFloor:
			return c.enterPetShop[side], ""
		case c.accessoryShopFloor:
			return c.enterAccessoryShop, ""
		case c.marketFloor:
			return c.enterMarket[side], ""
		}
	case c.gearShopFloor:
		return c.leaveGearShop, ""
	case c.clinicFloor:
		return c.leaveClinic[side], ""
	case c.petShopFloor:
		return c.leavePetShop[side], ""
	case c.accessoryShopFloor:
		return c.leaveAccessoryShop, ""
	case c.marketFloor:
		return c.leaveMarket[side], ""
	}
	return aiWaypoint{}, "请先回到村里、村里的商店或村外门口附近，再运行这个脚本"
}

// supplyQuote is what the character buys in one category now, within the
// budget. A resident keeps its own need rules (residentSupplyAt,
// residentPetFoodOffer): buy only below the need, at most a trip's worth. A
// player gets the same kinds of goods by the plain rules below.
func (w *World) supplyQuote(e *entity, c *aiResidentCircuit, category supplyCategory, budget int) residentSupplyPurchase {
	var offer residentSupplyPurchase
	resident := isResident(e)
	switch category {
	case supplyGear:
		if resident {
			offer = w.residentSupplyAt(e, c.gearShopFloor, false)
		} else {
			offer = w.playerGearOffer(e, c.gearShopFloor, budget)
		}
	case supplyEnergy:
		if resident {
			offer = w.residentSupplyAt(e, c.clinicFloor, true)
		} else {
			_, maxMP := w.maxHPMP(e)
			offer = w.energySupplyOffer(e, c.clinicFloor, budget, w.energyShortfall(e, maxMP-e.char.MP), 0)
		}
	case supplyPetFood:
		if resident {
			offer = w.residentPetFoodOffer(e)
		} else if pet := w.petAt(e, e.pets.Battle); pet != nil && w.petLoyalty(e, pet) < 70 && w.freeBagSlots(e) > 0 {
			offer = w.petFoodOfferAt(e, c.petShopFloor, budget)
		}
	case supplyFeather:
		if _, held := w.playerHeldFeather(e, c.villageFloor); held == nil {
			offer = w.playerFeatherOfferAt(e, c.villageFloor, c.villageFloor)
		}
	}
	if offer.shop != nil && offer.good.price > 0 {
		offer.count = min(offer.count, budget/offer.good.price)
	}
	if offer.count <= 0 {
		return residentSupplyPurchase{}
	}
	return offer
}

// playerGearOffer is the weapon-shop piece that raises an equipped slot's
// combat value the most for its price, within the budget.
func (w *World) playerGearOffer(e *entity, floor, budget int) residentSupplyPurchase {
	var best residentSupplyPurchase
	if w.freeBagSlots(e) == 0 {
		return best
	}
	bestScore := 0.0
	for _, shop := range w.floors[floor] {
		if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			def := good.def
			to := residentGearSlot(e, def, w.residentItemValue)
			if to < 0 || good.price <= 0 || good.price > budget || good.fame > 0 || def.DropAtLogout ||
				def.CanPile || w.canEquip(e, &Item{ID: def.ID}, to) != nil {
				continue
			}
			gain := w.residentEquipmentOfferValue(def) - w.residentItemValue(e.inv[to])
			if gain < 5 {
				continue
			}
			score := float64(gain) / (1 + float64(good.price)/500)
			if score > bestScore || score == bestScore && best.shop != nil && shop.id < best.shop.id {
				best, bestScore = residentSupplyPurchase{shop: shop, good: good, count: 1}, score
			}
		}
	}
	return best
}

// energyShortfall is the energy still missing after the medicine already
// carried, capped at one trip's worth (80).
func (w *World) energyShortfall(e *entity, missing int) int {
	need := min(80, missing)
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if item := e.inv[slot]; item != nil {
			if def := w.itemDef(item); isEnergyRecovery(def) {
				need -= argNum(def.Argument, "气", 0) * item.count()
			}
		}
	}
	return need
}

// energySupplyOffer is the best energy-only medicine per stone coin on the
// floor: enough for need, at most two, keeping keepFree bag slots.
func (w *World) energySupplyOffer(e *entity, floor, budget, need, keepFree int) residentSupplyPurchase {
	var best residentSupplyPurchase
	if need <= 0 || budget <= 0 {
		return best
	}
	free := w.freeBagSlots(e)
	_, maxMP := w.maxHPMP(e)
	bestScore := 0
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) {
			continue
		}
		for _, good := range w.npcShopGoods(n) {
			def := good.def
			if good.price <= 0 || good.price > budget || good.fame > 0 || def.DropAtLogout ||
				!isEnergyRecovery(def) || argNum(def.Argument, "体", 0) > 0 {
				continue
			}
			amount := min(maxMP, argNum(def.Argument, "气", 0))
			if amount <= 0 {
				continue
			}
			count := min((need+amount-1)/amount, budget/good.price, free-keepFree, 2)
			score := amount*1000/good.price + min(8, amount/10)
			if count > 0 && (score > bestScore || score == bestScore && best.shop != nil && n.id < best.shop.id) {
				best, bestScore = residentSupplyPurchase{n, good, count}, score
			}
		}
	}
	return best
}

// petFoodOfferAt is the pet food with the most loyalty per stone coin on
// the floor, one piece.
func (w *World) petFoodOfferAt(e *entity, floor, budget int) residentSupplyPurchase {
	var offer residentSupplyPurchase
	best := 0
	for _, shop := range w.floors[floor] {
		if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			boost := residentPetFoodLoyalty(good.def)
			if boost <= 0 || good.price <= 0 || good.price > budget || good.fame > e.char.Fame {
				continue
			}
			score := 100 * boost / good.price
			if offer.shop == nil || score > best {
				offer = residentSupplyPurchase{shop, good, 1}
				best = score
			}
		}
	}
	return offer
}

// supplyOrder quotes the categories in visit order, each within what the
// earlier lines leave of the budget.
func (w *World) supplyOrder(e *entity, c *aiResidentCircuit, categories []supplyCategory, budget int) []supplyLine {
	var lines []supplyLine
	for _, category := range categories {
		offer := w.supplyQuote(e, c, category, budget)
		if offer.shop == nil {
			continue
		}
		lines = append(lines, supplyLine{category: category, shop: offer.shop, good: offer.good, count: offer.count})
		budget -= offer.good.price * offer.count
	}
	return lines
}

// supplyOrderContract is the contract of one run: the gold and bag space
// the order needs, the gold it spends and the items it yields.
func supplyOrderContract(lines []supplyLine) *activities.ScriptContract {
	c := &activities.ScriptContract{Status: activities.ContractPending, Evidence: "本次补给清单的原生报价",
		Consumes: activities.ContractConsumes{Minutes: villageSupplyScript.RunMinutes}}
	for _, line := range lines {
		if line.category == supplySell {
			continue // a sale spends nothing and needs no bag space
		}
		total := line.good.price * line.count
		c.Requires.Gold += total
		c.Requires.FreeBag += line.count
		c.Consumes.Gold += total
		c.Produces.Items = append(c.Produces.Items, activities.ContractItem{ID: line.good.def.ID, Name: line.good.def.Name, Count: line.count})
		if label := line.category.label(); !strings.Contains(strings.Join(c.Produces.Supplies, "|"), label) {
			c.Produces.Supplies = append(c.Produces.Supplies, label)
		}
	}
	return c
}

func supplyOrderTotal(lines []supplyLine) int {
	total := 0
	for _, line := range lines {
		total += line.good.price * line.count
	}
	return total
}

var playerSupplyCategories = []supplyCategory{supplyGear, supplyEnergy, supplyPetFood, supplyFeather}

// supplyStartBlock is why the order cannot start here now, or "".
func (w *World) supplyStartBlock(e *entity, c *aiResidentCircuit, side int, lines []supplyLine) string {
	if c == nil {
		// Away from a village, an order whose every shop is on this map
		// (a gap's remedy found here) needs no village walk.
		if len(lines) > 0 && !slices.ContainsFunc(lines, func(line supplyLine) bool { return line.shop.floor != e.floor }) {
			return ""
		}
		return "请先回到渔村或萨姆吉尔村，再运行这个脚本"
	}
	if len(lines) == 0 {
		return "现在不缺补给，或石币额度买不起需要的物品"
	}
	if floor := lines[0].shop.floor; e.floor != floor {
		if _, reason := supplyLeg(e, c, side, floor); reason != "" {
			return reason
		}
	}
	return ""
}

func (w *World) playerSupplyEntry(e *entity) proto.AssistScript {
	script := &villageSupplyScript
	entry := proto.AssistScript{ID: script.ID, Title: script.Title, Category: script.Category, Purpose: script.Purpose,
		Native: true, Contract: "契约" + script.Contract.Status}
	entry.Steps = []string{"从房子、村里、村里的商店或村外门口附近走到本村商店", "按原生报价购买清单上的物品；到店时已不需要的一项跳过", "清单买完或已确认的额度用完时结束"}
	c, side := w.supplyCircuit(e)
	var lines []supplyLine
	if c != nil {
		lines = w.supplyOrder(e, c, playerSupplyCategories, e.char.Gold)
	}
	entry.GoldBudget = supplyOrderTotal(lines)
	entry.MaterialIDs = supplyConfirmItems(lines)
	for _, line := range lines {
		entry.Produces = append(entry.Produces, fmt.Sprintf("%s ×%d（%s，%d 石币）", line.good.def.Name, line.count, line.category.label(), line.good.price*line.count))
	}
	entry.Reason = w.supplyStartBlock(e, c, side, lines)
	if entry.Reason == "" {
		for _, s := range w.contractShortfalls(e, supplyOrderContract(lines).Requires) {
			entry.Missing = append(entry.Missing, s.Detail)
		}
	} else {
		entry.Missing = []string{entry.Reason}
	}
	return entry
}

// supplyConfirmItems is the order as the panel confirms it: one item ID per
// unit, in order. With the gold limit (the order's total) it locks every
// line's item, count and price.
func supplyConfirmItems(lines []supplyLine) []int {
	var ids []int
	for _, line := range lines {
		if line.category == supplySell {
			continue
		}
		for range line.count {
			ids = append(ids, line.good.def.ID)
		}
	}
	return ids
}

// startSupplyTask builds the order. A resident's order was decided by its
// planner (pendingSupply); a player's is quoted again now and must be the
// order the panel showed and the player confirmed (items, counts and total),
// or the start asks for a new confirmation. Either way the order's own
// contract is checked before it starts, and each line is then locked.
func (w *World) startSupplyTask(e *entity, task *playerAssistTask, command proto.AssistTaskControl) assistTaskResult {
	c, side := w.supplyCircuit(e)
	supply := &playerAssistSupply{}
	if isResident(e) {
		if pending := e.aiActor.resident.pendingSupply; pending != nil {
			supply = pending
		}
	} else {
		if !command.ConfirmGold {
			return task.rejectStart(e, assistReasonBudget, "请先确认补给清单的石币费用")
		}
		if c != nil {
			supply.lines = w.supplyOrder(e, c, playerSupplyCategories, e.char.Gold)
		}
		if len(supply.lines) > 0 && (!slices.Equal(command.ConfirmItems, supplyConfirmItems(supply.lines)) ||
			command.GoldLimit != supplyOrderTotal(supply.lines)) {
			return task.rejectStart(e, assistReasonConfirmation, "补给清单或报价已变化，请重新查看并确认")
		}
	}
	if reason := w.supplyStartBlock(e, c, side, supply.lines); reason != "" {
		return task.rejectStart(e, assistReasonUnavailable, reason)
	}
	if missing := w.contractShortfalls(e, supplyOrderContract(supply.lines).Requires); len(missing) > 0 {
		return task.rejectStart(e, missing[0].Reason, describeShortfalls(missing))
	}
	task.care = &playerAssistCare{kind: careSupply, circuit: c, side: side, started: w.now(), supply: supply}
	task.goldRemaining = max(0, min(command.GoldLimit, e.char.Gold))
	return assistTaskResult{}
}

// supplyLineCount is how many of the line's own item to buy now: what is
// still needed, never more than the line's locked count minus what it has
// already bought. The confirmed item's current price and stock are checked
// first: a price that changed, or an item no longer sold, refuses the line
// (why says so) and needs a new confirmation. A need that now wants another
// item is refused the same way. Zero with no reason means the need is gone.
func (w *World) supplyLineCount(e *entity, c *aiResidentCircuit, line supplyLine) (count int, why string) {
	if line.category == supplySell {
		return max(0, line.need-w.freeBagSlots(e)), ""
	}
	left := line.count - line.bought
	if left <= 0 {
		return 0, ""
	}
	name := line.good.def.Name
	switch price := w.supplyShopPrice(line.shop, line.good.def.ID); {
	case price < 0:
		return 0, fmt.Sprintf("%s已不再出售%s，需要重新确认", line.shop.name, name)
	case price != line.good.price:
		return 0, fmt.Sprintf("%s的报价从 %d 变为 %d 石币，需要重新确认", name, line.good.price, price)
	}
	if line.category == supplyCamp {
		if line.campPet == nil || w.campSupplyPet(e, false) != line.campPet {
			return 0, ""
		}
		o := w.campSupplyOffer(e, line.campPet)
		if o.shop != line.shop || o.good.def.ID != line.good.def.ID {
			return 0, ""
		}
		return min(left, o.count), ""
	}
	if line.category == supplyItem {
		return min(left, line.need-w.contractItemCount(e, line.item)), ""
	}
	// Each line spends only its own confirmed amount, never a later line's;
	// the price was just checked, so the confirmed item is still within it.
	offer := w.supplyQuote(e, c, line.category, line.good.price*left)
	switch {
	case offer.shop == nil:
		return 0, ""
	case offer.good.def.ID != line.good.def.ID:
		return 0, fmt.Sprintf("%s：现在需要的是%s，与确认的%s不同，需要重新确认", line.category.label(), offer.good.def.Name, name)
	}
	return min(left, offer.count), ""
}

func (w *World) stepCareSupply(e *entity, task *playerAssistTask) {
	care := task.care
	s, c := care.supply, care.circuit
	if s.next >= len(s.lines) {
		if len(s.lines) == 1 && s.lines[0].category == supplyCamp && c != nil && e.floor == c.clinicFloor {
			goal := c.leaveClinic[care.side]
			w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, Action: "buy"}, goal)
			return
		}
		if w.stepAssistHelpReturn(e, task) {
			return
		}
		w.finishSupply(e, task)
		return
	}
	line := &s.lines[s.next]
	if lesson := task.experienceScript; lesson != nil {
		current, ok := w.experienceScriptOrder(lesson.spec)
		if !w.experienceScriptUsable(lesson) || !ok || current.shop != line.shop ||
			isResident(e) && lesson.spec.Price > w.residentDiscretionaryGold(e) {
			w.finishPlayerAssistTask(e, "stopped", "经验、商店报价或可用预算已变化，请重新核对")
			return
		}
	}
	advance := func() {
		s.next++
		task.path, task.hasRoute = nil, false
	}
	if floor := line.shop.floor; e.floor != floor {
		if c == nil {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "请回到"+w.assistFloorName(floor)+"继续补给")
			return
		}
		goal, reason := supplyLeg(e, c, care.side, floor)
		if reason != "" {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, reason)
			return
		}
		task.sendStatus(e, "running", "前往"+line.shop.name, false)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, Action: "buy"}, goal)
		return
	}
	// Check the line again at the shop. Only the confirmed item, at the
	// confirmed price and at most the confirmed count, is bought; the need
	// of now may lower the count or drop the line.
	if line.sellAll {
		line.need = w.freeBagSlots(e) + len(line.sell)
	}
	count, why := w.supplyLineCount(e, c, *line)
	if why != "" {
		s.failed = append(s.failed, why)
		advance()
		return
	}
	if count <= 0 {
		advance()
		return
	}
	counter := residentCounter(line.shop)
	if !counter.reached(e.x, e.y) {
		task.sendStatus(e, "running", "走到"+line.shop.name+"的柜台", false)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{line.shop.x, line.shop.y}, Action: "buy"}, counter)
		return
	}
	// The script-help decision may precede a walk to the counter.
	if task.after != nil {
		if why := task.after.checkoutBlock(w, e); why != "" {
			w.finishPlayerAssistTask(e, "stopped", why)
			return
		}
	}
	helpFill := task.after != nil && task.after.help != nil
	if helpFill && task.after.help.plan.ForumFeatherUse != "" {
		plan := task.after.help.plan
		var live assistHelpFacts
		if !w.nativeTravelKnowledge(&live, e, *line, plan.Need, plan.Have) || plan.TravelQuote == nil || *live.TravelQuote != *plan.TravelQuote || live.featherHistory != plan.featherHistory {
			w.finishPlayerAssistTask(e, "stopped", "羽毛报价或论坛复验已变化，请重新核对")
			return
		}
	}
	var genouFare genouFareBasis
	if line.genouRetryFare && line.good.price > 0 {
		why, fare := w.genouPaidRetryQuote(e)
		if why != "" {
			w.finishPlayerAssistTask(e, "stopped", why)
			return
		}
		genouFare = fare
	}
	if line.heroEntryFare && line.good.price > 0 && needsHeroStorage(e) {
		w.finishPlayerAssistTask(e, "stopped", heroStorageBlocked)
		return
	}
	// A seat can fill during the walk from the house to the shop.
	if line.heroEntryFare && isResident(e) && w.heroEntrySlotBlocked(e) {
		w.finishPlayerAssistTask(e, "stopped", "上次入岛后任务名额已满，等有空位再买羽毛")
		return
	}
	if line.stockProgram != nil && !w.validStockPurchase(e, line.stockProgram, s.lines[s.next:]) {
		w.finishPlayerAssistTask(e, "stopped", "原任务、空位或可用资金已变化，停止补购")
		return
	}
	if line.ledgerOrder != nil && !w.validLedgerCheckout(e, *line) {
		w.finishPlayerAssistTask(e, "stopped", "原步骤或补给条件已变化，停止购买")
		return
	}
	if res := line.freightResume; res != nil {
		if !isResident(e) || e.aiActor.resident.workLedger == nil || e.aiActor.resident.workLedger.Resume != res ||
			line.category != supplySell && line.good.price*count > w.residentDiscretionaryGold(e) ||
			!w.validSupplyResume(e, res) {
			w.finishPlayerAssistTask(e, "stopped", "接回的任务已变更或过期，停止补给")
			return
		}
	}
	w.face(e, line.shop)
	if line.category == supplySell {
		sold, earned := w.sellBagJunk(e, *line)
		s.sold = append(s.sold, sold...)
		if free := w.freeBagSlots(e); free < line.need {
			// The line is done only when the slots are free: a sale refused
			// part way (gold cap, a pile no longer there) stops the script,
			// and what waits on it does not go on.
			w.itemsChanged(e)
			task.reason = assistReasonBagFull
			w.finishPlayerAssistTask(e, "stopped", w.supplySummary(s, fmt.Sprintf("在%s卖出计划内的杂物后背包空位仍不足：需要 %d 格，现有 %d 格",
				line.shop.name, line.need, free)))
			return
		}
		if isResident(e) {
			if x := w.ledgerTrainingReceipt(e, ledgerSellJunk); x != nil && x.task == task && x.quote.shop == line.shop && len(sold) == x.quote.fact.Recoverable && earned == x.quote.revenue {
				x.sold = true
				x.task = nil
			}
			w.recordAIProfile(e.aiActor, "补给", fmt.Sprintf("向%s卖出%s，腾出背包，得 %d 石币", line.shop.name, strings.Join(sold, "、"), earned))
		}
		task.sendStatus(e, "running", fmt.Sprintf("向%s卖出%s，得 %d 石币", line.shop.name, strings.Join(sold, "、"), earned), false)
		advance()
		task.retryAt = w.now().Add(700 * time.Millisecond)
		return
	}
	gold := e.char.Gold
	if task.experienceScript != nil && w.freeBagSlots(e) < count {
		task.reason = assistReasonBagFull
		w.finishPlayerAssistTask(e, "stopped", "购买羽毛前请先腾出一个背包空位")
		return
	}
	purchased := false
	if line.good.price*count <= min(task.goldRemaining, gold) {
		purchased = w.shopBuyUnits(e, line.shop, line.good, count, line.good.price, true)
		if lesson := task.experienceScript; lesson != nil {
			w.noteExperienceCheckout(lesson, e, purchased && gold-e.char.Gold == lesson.spec.Price)
		}
	}
	if !purchased {
		task.reason = assistReasonBudget
		w.finishPlayerAssistTask(e, "stopped", w.supplySummary(s, fmt.Sprintf("无法向%s买到%s ×%d，请检查石币和背包空位",
			line.shop.name, line.good.def.Name, count)))
		return
	}
	spent := gold - e.char.Gold
	if line.genouRetryFare && spent > 0 && spent == line.good.price*count {
		w.noteGenouPaidFare(e, genouFare)
	}
	// The first post-purchase snapshot must include the fare deadline.
	if line.heroEntryFare && spent > 0 && isResident(e) {
		r := e.aiActor.resident
		r.paidHeroFare(w.now().Add(20 * time.Minute))
		// A script can check out through shared supply instead of the street counter.
		bid := residentSelectedBid(r.intent)
		if count == 1 && bid.Goal == "quest" && bid.Quest == "hero-island-entry" && bid.Script == residentHeroIslandEntryScript.ID &&
			w.residentQuestFeatherCount(e, "feather:1000") == 1 {
			if _, item := w.residentScriptNamedItem(e, "feather:1000"); item != nil && item.ID == line.good.def.ID && !item.QuestReward {
				r.intent.heroFeather = item
			}
		}
	}
	line.bought += count
	task.goldRemaining -= spent
	s.spent += spent
	s.bought = append(s.bought, fmt.Sprintf("%s ×%d", line.good.def.Name, count))
	w.itemsChanged(e)
	task.sendStatus(e, "running", fmt.Sprintf("向%s买了%s ×%d，%d 石币", line.shop.name, line.good.def.Name, count, spent), false)
	bought := *line
	bought.count = count
	// A resident's own next purchase in the trip (the second basic piece)
	// is a new line of its own order, locked like the others.
	// It is quoted after the resident has equipped the first piece.
	again := isResident(e) && w.supplyBuysAgain(e, bought)
	if s.onBought != nil {
		s.onBought(w, e, bought, spent)
	}
	var next *supplyLine
	if again {
		if offer := w.supplyQuote(e, c, line.category, min(task.goldRemaining, e.char.Gold)); offer.shop != nil {
			next = &supplyLine{category: line.category, shop: offer.shop, good: offer.good, count: offer.count}
		}
	}
	// A script-help checkout settles this line even if the need shrank.
	// Recheck any new shortage on return, without spending the difference.
	if helpFill || line.category != supplyItem || line.bought >= line.count {
		advance()
	}
	if next != nil {
		s.lines = slices.Insert(s.lines, s.next, *next)
	}
	task.retryAt = w.now().Add(700 * time.Millisecond)
}

// supplyShopPrice is the shop's current price for the item, or -1.
func (w *World) supplyShopPrice(shop *entity, id int) int {
	for _, good := range w.npcShopGoods(shop) {
		if good.def != nil && good.def.ID == id {
			return good.price
		}
	}
	return -1
}

// supplyBuysAgain reports a resident's first basic weapon or armour while
// the other is still missing: one trip fills both, as before.
func (w *World) supplyBuysAgain(e *entity, line supplyLine) bool {
	return line.category == supplyGear && residentGearFillsBoth(e, line.good.def)
}

// residentGearFillsBoth is the case where a resident at expedition level has
// just bought a first basic piece with both basic slots still empty.
func residentGearFillsBoth(e *entity, def *data.ItemDef) bool {
	return e.char.Level >= residentGearPreparationLevel && fillsResidentBasicGear(e, def) &&
		e.inv[data.SlotArm] == nil && e.inv[data.SlotBody] == nil
}

func (w *World) finishSupply(e *entity, task *playerAssistTask) {
	s := task.care.supply
	if len(s.failed) > 0 {
		task.reason = assistReasonConfirmation
		w.finishPlayerAssistTask(e, "stopped", w.supplySummary(s, "部分补给未买："+strings.Join(s.failed, "；")))
		return
	}
	if len(s.bought) == 0 && len(s.sold) == 0 {
		w.finishPlayerAssistTask(e, "done", "到店核对后已不需要补给")
		return
	}
	w.finishPlayerAssistTask(e, "done", w.supplySummary(s, "补给完成"))
}

func (w *World) supplySummary(s *playerAssistSupply, why string) string {
	if len(s.sold) > 0 {
		why += " · 卖出" + strings.Join(s.sold, "、")
	}
	if len(s.bought) == 0 {
		return why
	}
	return fmt.Sprintf("%s · 买了%s，实付 %d 石币", why, strings.Join(s.bought, "、"), s.spent)
}
