package world

import (
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const mmKelStock = playerQuestPrefix + "mm-kel-stock"
const kelToJaja = "s2-8618552da9d5"
const kelStockAdvice = "一代 30/35 缺票时，从卡鲁它那步行到加加村（94,94），补两根加加单人羽毛，再买萨村集体羽毛单人飞。到萨村（94,101）补下一轮的单人羽毛，空手共 13500 石币。"

const forestStockAdvice = "过桥前在加加村（94,94）花 2000 石币备一根加加单人羽毛（13063），留到 50 级去森林洞窟。"

type kelOrder struct {
	forest bool
	pet    *Pet
	flight *Item
	jaja   int
	landed bool
}

func (q kelOrder) slots() int {
	if q.flight != nil {
		return q.jaja
	}
	return q.jaja + 1
}

func (q kelOrder) cost() int {
	if q.forest {
		return 2000
	}
	cost := (q.jaja + 1) * 2000
	if !q.landed && q.flight == nil {
		cost += 7500
	}
	return cost
}

func (q kelOrder) needsJaja() bool {
	return !q.landed && (q.jaja > 0 || q.flight == nil)
}

type kelSupply struct {
	order  kelOrder
	cursor int
}

func (w *World) kelGood(id int) residentSupplyPurchase {
	floor, x, y, price, arg := 3000, 94, 94, 2000, "0 3000 94 97"
	switch id {
	case 13041:
		price, arg = 7500, "1 1000 92 99"
	case 13061:
		floor, x, y, arg = 1000, 94, 101, "0 1000 92 99"
	case 13063:
	default:
		return residentSupplyPurchase{}
	}
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.npc.Source != "genout/shop_nuke1.create" || n.hidden() || n.x != x || n.y != y || !ordinaryAIShop(n) {
			continue
		}
		for _, g := range w.npcShopGoods(n) {
			d := g.def
			if d != nil && d.ID == id && d.Argument == arg && d.UseFunc == "ITEM_useWarp" && d.Field != 1 && !d.DropAtLogout && g.price == price && g.fame <= 0 {
				return residentSupplyPurchase{shop: n, good: g}
			}
		}
	}
	return residentSupplyPurchase{}
}

func (w *World) forestShortage(e *entity) string {
	switch {
	case w.poolItemCount(e, activities.ContractItem{ID: 13063}) > 0:
		return "加加羽毛（13063）已寄放，去森林洞窟前请先取出。"
	case w.freeBagSlots(e) == 0:
		return "预购森林洞窟返程票需腾出一个空格。"
	case e.char.Gold < 2000:
		return "加加单人羽毛（13063）需 2000 石币，当前余额不足。"
	}
	return ""
}

func (w *World) kelOrder(e *entity) (kelOrder, bool) {
	q, ok := w.kelOrderForTrip(e)
	if ok && isResident(e) && w.residentRecoverySlotFor(e, true, false, 1) < 0 {
		return kelOrder{}, false
	}
	return q, ok
}

func (w *World) kelOrderForTrip(e *entity) (kelOrder, bool) {
	var q kelOrder
	if e.floor != 4000 && e.floor != 200 && e.floor != 3000 && e.floor != 1000 || e.inv == nil || e.pets == nil || !e.eventDone(70) || !w.hasItem(e, 19624) {
		return q, false
	}
	slot, m, block := journeyPet(e)
	if e.floor == 3000 && block == "" && m != nil && m.Level == 40 && m.LimitLevel == 40 && m.TempNo == transPetRebel && m.EnemyID == 1479 && !m.Away && m.Owner == e.char.ID && w.airportFeatherSlot(e) >= 0 && !w.hasItem(e, 13063) && !w.kelFlightBlocked(e) && !w.groundMarefia(e) && w.freeBagSlots(e) > 0 && fordTripFor(45).allowed(e) {
		cash := e.char.Gold
		if isResident(e) {
			cash = w.residentDiscretionaryGold(e)
			// Keep the full blue ticket, Ford spare and pharmacy budget available.
			blueBudget := (mmFordOrder{feather: 1, energy: 1, doses: 5 * fordDosesPerLevel}).total()
			if cash < 2000+2000+blueBudget || e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle) {
				return q, false
			}
		}
		return kelOrder{pet: m, forest: true, jaja: 1}, cash >= 2000
	}
	if block != "" || !kelReturnStage(e, m) || m.LimitLevel != 35 || m.EnemyID != 1479 || w.kelFlightBlocked(e) || w.groundMarefia(e) || w.kaluHealthBlock(e) != "" || w.importedAssistRoutes[mmKelReturn].script == nil {
		return q, false
	}
	if isResident(e) && (e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle)) {
		return q, false
	}
	// A solo outbound ticket is not a return ticket. The dedicated
	// resident must still visit Jaja to cover both scenery crossings.
	if w.hasItem(e, 13061) {
		i := w.samugirPracticeTicket(e)
		if i < 0 || e.floor == 1000 || !isResident(e) || !w.mmKelCampaign(e, m) ||
			w.countItem(e, 13061) != 1 || w.hasItem(e, 13041) || residentReservesQuestItem(e, 13061) {
			return q, false
		}
		if _, listed := e.aiActor.resident.listedSince[e.inv[i]]; listed {
			return q, false
		}
		q.flight = e.inv[i]
	}
	q.pet, q.landed, q.jaja = m, e.floor == 1000, 2
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && it.ID == 13063 && !it.Merged && !it.QuestReward {
			if d := w.itemDef(it); d == nil || d.Argument != "0 3000 94 97" || d.UseFunc != "ITEM_useWarp" || d.Field == 1 {
				return q, false
			}
			q.jaja = max(0, q.jaja-it.count())
		}
	}
	if q.landed {
		if q.jaja != 0 {
			return q, false
		}
	} else {
		if i := w.exactMarefiaFeather(e, 13041, "1 1000 92 99"); i >= 0 {
			q.flight = e.inv[i]
		} else if w.hasItem(e, 13041) {
			return q, false
		}
	}
	if w.freeBagSlots(e) < q.slots() || !q.landed && !w.aiWalkable(1000, 92, 99) {
		return q, false
	}
	cash := e.char.Gold
	if isResident(e) {
		cash = w.residentDiscretionaryGold(e)
	}
	if cash < q.cost() {
		return q, false
	}
	return q, true
}

// Validate the vendors, route type and first waypoint before leaving. Recheck
// the actual shop and the remaining inventory before each transaction.
func (w *World) kelEntry(e *entity) (proto.AssistScript, kelOrder) {
	q, ok := w.kelOrder(e)
	none := proto.AssistScript{}
	if !ok {
		return none, q
	}
	if q.forest {
		o := w.kelGood(13063)
		if o.shop == nil || w.poolItemCount(e, activities.ContractItem{ID: 13063}) > 0 || !w.residentPathReaches(e, residentCounter(o.shop), 32) {
			return none, q
		}
		msg := forestStockAdvice
		return proto.AssistScript{ID: mmKelStock, Native: true, Title: "MM · 森林洞窟返程备票", Category: "宠物培养", Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: msg, GoldBudget: q.cost(), Steps: []string{msg}}, q
	}
	route := w.importedAssistRoutes[mmKelReturn]
	if route.program == nil || route.program.Unavailable != "" || route.floor != 10103 || len(route.script.Steps) == 0 || route.script.Steps[0].Floor != 1000 {
		return none, q
	}
	landing := *e
	if !q.landed {
		landing.floor, landing.x, landing.y = 1000, 92, 99
	}
	if !w.residentPathReaches(&landing, nativeRouteWaypoint(route.script.Steps[0]), 32) {
		return none, q
	}
	for _, id := range []int{13063, 13041, 13061} {
		if id == 13063 && q.jaja == 0 || id == 13041 && (q.flight != nil || q.landed) {
			continue
		}
		if w.kelGood(id).shop == nil || w.poolItemCount(e, activities.ContractItem{ID: id}) > 0 {
			return none, q
		}
	}
	if q.needsJaja() && (e.floor == 4000 || e.floor == 200) {
		d := w.importedAssistRoutes[kelToJaja]
		if d.script == nil || d.program == nil || d.program.Unavailable != "" || d.program.Floor != 4000 || d.floor != 3000 || d.script.TravelBudget != 0 || len(d.script.Steps) == 0 {
			return none, q
		}
		for _, s := range d.script.Steps {
			if s.Action != activities.RouteWalk && s.Action != activities.RouteWarp {
				return none, q
			}
		}
		step, _, found := w.nativeTrainingRouteStep(e, d, -1)
		if !found || step.Floor != e.floor || !w.residentPathReaches(e, nativeRouteWaypoint(step), 60) {
			return none, q
		}
	}
	msg, ticket := "在萨村补一根下一轮的萨村单人羽毛（13061）。", ""
	if !q.landed {
		ticket = "萨村集体羽毛（13041）"
		if q.flight != nil && q.flight.ID == 13061 {
			ticket = "萨村单人羽毛（13061）"
		}
		how := "买一根"
		if q.flight != nil {
			how = "使用已有的"
		}
		msg = how + ticket + "单人飞，再" + msg
		if q.jaja > 0 {
			msg = fmt.Sprintf("到加加村补 %d 根加加单人羽毛（13063），", q.jaja) + msg
		} else if q.flight == nil {
			msg = "到加加村" + msg
		}
	}
	msg += fmt.Sprintf("共 %d 石币。", q.cost())
	return proto.AssistScript{ID: mmKelStock, Native: true, Title: "MM · 柯尔克两轮往返备票", Category: "宠物培养", Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: msg, GoldBudget: q.cost(), Ticket: ticket, Steps: []string{msg, "回萨村后继续去坑道"}}, q
}

func (w *World) stepKelStock(e *entity, t *playerAssistTask) {
	r := t.kelStock
	stop := func() {
		w.finishPlayerAssistTask(e, "stopped", "请核对 MM、传送条件、背包和往返费用。")
	}
	q, ok := w.kelOrder(e)
	if !ok || q != r.order || q.cost() != t.goldRemaining {
		stop()
		return
	}
	if q.needsJaja() && (e.floor == 4000 || e.floor == 200) {
		if !w.stepSupplyWalk(e, t, kelToJaja, &r.cursor) {
			stop()
		}
		return
	}
	id, count := 13061, 1
	if !q.landed {
		switch {
		case q.jaja > 0:
			id, count = 13063, q.jaja
		case q.flight == nil:
			id = 13041
		default:
			i := w.exactMarefiaFeather(e, 13041, "1 1000 92 99")
			if q.flight.ID == 13061 {
				i = w.samugirPracticeTicket(e)
			}
			if i < 0 || e.inv[i] != q.flight {
				stop()
				return
			}
			w.itemUse(e, i, 0)
			if e.floor != 1000 {
				stop()
				return
			}
			r.order.flight = nil
			r.order.landed = true
			return
		}
	}
	o := w.kelGood(id)
	if o.shop == nil || w.poolItemCount(e, activities.ContractItem{ID: id}) > 0 {
		stop()
		return
	}
	goal := residentCounter(o.shop)
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{o.shop.x, o.shop.y}, Action: "buy"}, goal)
		return
	}
	w.face(e, o.shop)
	if !w.shopBuyUnits(e, o.shop, o.good, count, o.good.price, true) {
		stop()
		return
	}
	t.goldRemaining -= count * o.good.price
	w.itemsChanged(e)
	switch id {
	case 13063:
		if q.forest {
			w.finishPlayerAssistTask(e, "done", "已备加加羽毛，继续过桥。")
			return
		}
		r.order.jaja = 0
	case 13041:
		i := w.exactMarefiaFeather(e, 13041, "1 1000 92 99")
		if i < 0 {
			stop()
			return
		}
		r.order.flight = e.inv[i]
	case 13061:
		w.finishPlayerAssistTask(e, "done", "已备好两轮羽毛，继续从萨村去柯尔克坑道。")
	}
}

func (w *World) kelMissingReturns(e *entity, m *Pet) int {
	need := 1
	if m.LimitLevel == 35 {
		need = 2
	}
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && it.ID == 13063 && !it.Merged && !it.QuestReward {
			if d := w.itemDef(it); d != nil && d.Argument == "0 3000 94 97" && d.UseFunc == "ITEM_useWarp" && d.Field != 1 {
				need = max(0, need-it.count())
			}
		}
	}
	return need
}

func (w *World) kelReturnShortage(e *entity, need int) string {
	if need <= 0 {
		return ""
	}
	if w.poolItemCount(e, activities.ContractItem{ID: 13063}) > 0 {
		return "仓库有加加单人羽毛（13063），请先取出。"
	}
	return fmt.Sprintf("还缺 %d 根加加返程羽毛（13063），可在加加村（94,94）补齐，每根 2000 石币。", need)
}

// Explain missing supplies without authorizing a different route or ticket.
func (w *World) kelShortage(e *entity, m *Pet) string {
	if !kelReturnStage(e, m) || m.EnemyID != 1479 || w.kelFlightBlocked(e) {
		return ""
	}
	need := w.kelMissingReturns(e, m)
	hint := ""
	if w.samugirPracticeTicket(e) < 0 && w.poolItemCount(e, activities.ContractItem{ID: 13061}) > 0 {
		hint = "仓库有萨村单人羽毛（13061），请先取出。"
	}
	if hint == "" && w.samugirPracticeTicket(e) < 0 && (e.floor == 1000 && need > 0 && m.LimitLevel == 35 || e.floor == 20301 && m.LimitLevel == 40) {
		hint = "还缺萨村单人羽毛（13061），可在萨村（94,101）补票。"
	}
	if w.samugirPracticeTicket(e) >= 0 || m.LimitLevel == 40 || e.floor == 1000 && need > 0 || hint != "" || need > 0 && w.poolItemCount(e, activities.ContractItem{ID: 13063}) > 0 {
		return hint + w.kelReturnShortage(e, need)
	}
	if e.floor != 4000 && e.floor != 3000 && e.floor != 200 && e.floor != 1000 {
		return ""
	}
	q, _ := w.kelOrderForTrip(e)
	if q.pet == nil || q.landed && need > 0 {
		return ""
	}
	if !q.landed && q.flight == nil && w.poolItemCount(e, activities.ContractItem{ID: 13041}) > 0 {
		return "仓库有萨村集体羽毛（13041），请先取出。"
	}
	slots := q.slots()
	if slots > w.freeBagSlots(e) {
		return fmt.Sprintf("备票需要 %d 个背包空格，请先整理背包。", slots)
	}
	cash := e.char.Gold
	if isResident(e) {
		cash = w.residentDiscretionaryGold(e)
	}
	if cash < q.cost() {
		return fmt.Sprintf("两轮备票还差 %d 石币。", q.cost()-cash)
	}
	return ""
}

func (w *World) stepSupplyWalk(e *entity, t *playerAssistTask, id string, cursor *int) bool {
	d := w.importedAssistRoutes[id]
	s, i, found := w.nativeTrainingRouteStep(e, d, *cursor)
	if found && s.Action == activities.RouteWalk && nativeRouteWaypoint(s).reached(e.x, e.y) {
		s, i, found = w.nativeTrainingRouteStep(e, d, i)
	}
	if !found || s.Floor != e.floor || (s.Action != activities.RouteWalk && s.Action != activities.RouteWarp) {
		return false
	}
	*cursor = i
	w.walkPlayerAssistRoute(e, t, activities.Route{Floor: s.Floor, At: s.At, To: s.To, Action: "walk"}, nativeRouteWaypoint(s))
	return true
}

func (w *World) mmKelCampaign(e *entity, m *Pet) bool {
	return kelStockLeg(e, m) && w.aiActors != nil && w.aiActors.petFirstCampaign && w.aiActors.adaptiveTraining &&
		residentCampaignProfile(e) && e.char.Level == MaxLevel && e.char.Trans == 0 && e.aiActor.owner == nil &&
		(e.aiActor.mmCareOnly || e.aiActor.mmTarget != nil && e.aiActor.mmBinding.resolve(e) == e.aiActor.mmTarget)
}
