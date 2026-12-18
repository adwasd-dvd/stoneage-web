package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const mmBlueStock = playerQuestPrefix + "mm-blue-stock"
const blueApproach = "s2-6cfd70ea6cd1"
const blueStockAdvice = "一代 40/45 可从乌鲁力步行到奇喀喀（63,46），花 2000 石币买一根奇喀喀单人羽毛（13066），留到 45 级再用。用已有福村单人羽毛（13065）到福村补给。"

type blueSupply struct {
	pet    *Pet
	ford   *Item
	cursor int
}

func (w *World) blueGood() residentSupplyPurchase {
	o := w.activityShopOffer(activities.Route{Floor: 3400, At: activities.Point{63, 46}, NPC: "genout/ss_3400_63_46", Item: 13066})
	if o.shop == nil || o.good.price != 2000 || o.good.fame > 0 {
		return residentSupplyPurchase{}
	}
	d := o.good.def
	if d.Field == 1 || d.DropAtLogout || d.UseFunc != "ITEM_useWarp" || d.Argument != "0 3400 63 48" {
		return residentSupplyPurchase{}
	}
	return o
}

func (w *World) blueOrder(e *entity) blueSupply {
	var none blueSupply
	if e.floor != 3300 && e.floor != 200 && e.floor != 3400 && !(isResident(e) && e.floor == 3404) || e.inv == nil || e.pets == nil || !e.eventDone(70) || !w.hasItem(e, 19624) || w.kelFlightBlocked(e) || w.groundMarefia(e) || w.hasItem(e, 13066) || w.poolItemCount(e, activities.ContractItem{ID: 13066}) > 0 {
		return none
	}
	slot, m, block := journeyPet(e)
	if block != "" || !fordStage(e, m) || m.LimitLevel != 45 || m.EnemyID != 1479 || !fordTripFor(45).allowed(e) || w.kaluHealthBlock(e) != "" {
		return none
	}
	i := w.exactMarefiaFeather(e, 13065, "0 5000 45 53")
	if i < 0 || w.freeBagSlots(e) < 1 || w.blueGood().shop == nil {
		return none
	}
	cash := e.char.Gold
	if isResident(e) {
		if e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle) {
			return none
		}
		cash = w.residentDiscretionaryGold(e)
	}
	if cash < 2000 {
		return none
	}
	return blueSupply{m, e.inv[i], -1}
}

func (w *World) blueEntry(e *entity) (proto.AssistScript, blueSupply) {
	q := w.blueOrder(e)
	if q.pet == nil {
		return proto.AssistScript{}, q
	}
	if e.floor != 3400 && e.floor != 3404 {
		d := w.importedAssistRoutes[blueApproach]
		if d.program == nil || d.program.Floor != 3300 || d.program.Unavailable != "" || d.script == nil || len(d.script.Steps) == 0 || d.floor != 3400 || d.script.TravelBudget != 0 {
			return proto.AssistScript{}, q
		}
		for _, s := range d.script.Steps {
			if s.Action != activities.RouteWalk && s.Action != activities.RouteWarp {
				return proto.AssistScript{}, q
			}
		}
		s, _, ok := w.nativeTrainingRouteStep(e, d, -1)
		if !ok || s.Floor != e.floor || !w.residentPathReaches(e, nativeRouteWaypoint(s), 64) {
			return proto.AssistScript{}, q
		}
	}
	return proto.AssistScript{ID: mmBlueStock, Native: true, Title: "MM · 蓝洞返程备票", Category: "宠物培养", Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: blueStockAdvice, GoldBudget: 2000, Steps: []string{"前往奇喀喀", "购买 45 级返程票，不自动使用羽毛"}}, q
}

func (w *World) stepBlueStock(e *entity, t *playerAssistTask) {
	stop := func() { w.finishPlayerAssistTask(e, "stopped", "请核对 MM、奇喀喀路线、羽毛和旅费。") }
	q := w.blueOrder(e)
	r := t.blueStock
	if q.pet == nil || r.pet != q.pet || r.ford != q.ford || t.goldRemaining != 2000 {
		stop()
		return
	}
	if isResident(e) && (e.floor == 3400 || e.floor == 3404) {
		sale := w.blueSale(e, r.pet)
		if sale.shop != nil {
			if e.floor == 3400 {
				if !w.supplyDoor(e, t, 47, 57, 3404) {
					stop()
				}
				return
			}
			if goal := residentCounter(sale.shop); !goal.reached(e.x, e.y) {
				w.walkPlayerAssistRoute(e, t, activities.Route{Floor: 3404, At: activities.Point{15, 13}, Action: "sell"}, goal)
				return
			}
			if !w.sellResidentSupplyOffer(e, sale) {
				stop()
			}
			return
		}
		if e.floor == 3404 {
			if !w.supplyDoor(e, t, 15, 21, 3400) {
				stop()
			}
			return
		}
	}
	if e.floor != 3400 {
		if !w.stepSupplyWalk(e, t, blueApproach, &r.cursor) {
			stop()
		}
		return
	}
	o := w.blueGood()
	if o.shop == nil {
		stop()
		return
	}
	if goal := residentCounter(o.shop); !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{o.shop.x, o.shop.y}, Action: "buy"}, goal)
		return
	}
	w.face(e, o.shop)
	if !w.shopBuyUnits(e, o.shop, o.good, 1, 2000, true) {
		stop()
		return
	}
	w.itemsChanged(e)
	t.goldRemaining = 0
	w.finishPlayerAssistTask(e, "done", "已购买奇喀喀羽毛。请用福村单人羽毛（13065）去补给。")
}

// Only autonomous residents may sell surplus status meat. Retain the
// usual supply reserve and stop as soon as the next purchases fit.
func (w *World) blueSale(e *entity, pet *Pet) residentShopOffer {
	if !isResident(e) || !w.aiActors.adaptiveTraining || w.freeBagSlots(e) >= 5+max(0, blueDoseTarget(pet)-w.kelDoses(e)) {
		return residentShopOffer{}
	}
	slot := w.residentOverflowMatching(e, false, func(id int) bool { return id == 1247 || id == 1248 })
	if slot < 0 {
		return residentShopOffer{}
	}
	for _, n := range w.floors[chikakaMeatFloor] {
		if n.npc == nil || n.hidden() || n.npc.Function != "ItemShop" || n.npc.Source != "genout/shop_m2.create" || n.x != 15 || n.y != 13 {
			continue
		}
		if price, ok := w.npcSellPrice(n, w.itemDef(e.inv[slot])); ok && price > 0 && e.char.Gold+price < maxGold(e.char.Trans) {
			return residentShopOffer{shop: n, slot: slot, count: 1, total: price}
		}
	}
	return residentShopOffer{}
}

func (w *World) supplyDoor(e *entity, t *playerAssistTask, x, y, to int) bool {
	g := w.game.Warps[e.floor][[2]int{x, y}]
	if g.ToFloor != to || g.Period != "" || g.Free != "" {
		return false
	}
	w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to, Action: "walk"}, aiWaypoint{x: x, y: y, exitFloor: to})
	return true
}

// The 30104 replay exhausted twelve doses at level 43. Budget four
// single-target heals per remaining level, with room for the last fight.
func blueDoseTarget(m *Pet) int { return 4 * (45 - m.Level) }
