package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const mmKaluTransfer = playerQuestPrefix + "mm-kalu-transfer"
const kaluFare = 7500
const kaluShopAdvice = "缺单人票时，渔村（67,62）卖卡鲁它那集体羽毛 13044，每根 7500 石币，可单人用。记录点在渔村可从波拉岛返村购买。"

type kaluOrder struct {
	pet    *Pet
	ticket *Item
	price  int
}

func (w *World) kaluOffer() residentSupplyPurchase {
	o := w.activityShopOffer(activities.Route{Floor: fishingVillage, At: activities.Point{67, 62}, NPC: "genout/ss_2000_67_62", Item: 13044})
	if o.shop == nil || o.good.price != kaluFare || o.good.fame > 0 {
		return residentSupplyPurchase{}
	}
	return o
}

// Never substitute a purchase for an available solo journey or stored ticket.
// A group feather is usable alone. This route must never move party members.
func (w *World) kaluOrder(e *entity) (kaluOrder, bool) {
	var q kaluOrder
	if (e.floor != 5540 && e.floor != fishingElderHouse && e.floor != fishingVillage) || e.pets == nil || e.inv == nil || !e.eventDone(70) || !w.hasItem(e, 19624) || w.kelFlightBlocked(e) {
		return q, false
	}
	i, m, block := journeyPet(e)
	if block != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || !w.sceneryPetAvailable(e, i, 30) || !w.aiWalkable(4000, 66, 55) || w.importedAssistRoutes[mmKaluWalk].script == nil {
		return q, false
	}
	if leg, _ := w.kaluFeather(e); leg != "" || w.kaluHealthBlock(e) != "" || w.groundMarefia(e) {
		return q, false
	}
	d := w.game.Items[13044]
	if d == nil || d.UseFunc != "ITEM_useWarp" || d.Argument != "1 4000 66 55" || d.Field == 1 || d.DropAtLogout {
		return q, false
	}
	floor, next := w.marefiaScenery(m.TempNo, m.Level, e.floor)
	if floor != 4000 || next != 35 {
		return q, false
	}
	q.pet = m
	if j := w.exactMarefiaFeather(e, 13044, d.Argument); j >= 0 {
		q.ticket = e.inv[j]
		return q, true
	}
	if w.hasItem(e, 13044) || w.freeBagSlots(e) < 1 {
		return q, false
	}
	cash := e.char.Gold
	if isResident(e) {
		cash = w.residentDiscretionaryGold(e)
	}
	if cash < kaluFare || w.kaluOffer().shop == nil {
		return q, false
	}
	if w.storedKaluTicket(e) {
		return q, false
	}
	from := e.floor
	if from == 5540 {
		home, why := w.checkReturnHome(e)
		if why != returnHomeAllowed || home.Floor != fishingElderHouse && home.Floor != fishingVillage {
			return q, false
		}
		from = home.Floor
	}
	if from == fishingElderHouse {
		door := fishingCircuit.leaveHome[0]
		g := w.game.Warps[from][[2]int{door.x, door.y}]
		if g.ToFloor != fishingVillage || g.Period != "" || g.Free != "" {
			return q, false
		}
	}
	q.price = kaluFare
	return q, true
}

func (w *World) kaluEntry(e *entity) (proto.AssistScript, kaluOrder) {
	q, ok := w.kaluOrder(e)
	if !ok {
		return proto.AssistScript{}, kaluOrder{}
	}
	msg := "单人使用已有的卡鲁它那集体羽毛（13044），到村后继续看风景。"
	if q.price > 0 {
		msg = "到渔村（67,62）花 7500 石币购买一根卡鲁它那集体羽毛（13044）并单人使用。"
		if e.floor == 5540 {
			msg = "先回渔村记录点，" + msg
		}
	}
	return proto.AssistScript{ID: mmKaluTransfer, Native: true, Title: "MM · 前往卡鲁它那", Category: "宠物培养", Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: msg, Ticket: "卡鲁它那集体羽毛（13044）", GoldBudget: q.price, Steps: []string{msg, "到村核对上限"}}, q
}

func (w *World) stepKaluTransfer(e *entity, t *playerAssistTask) {
	stop := func() { w.finishPlayerAssistTask(e, "stopped", "请重新核对 MM、传送条件和羽毛报价。") }
	q, ok := w.kaluOrder(e)
	if !ok || q != *t.kalu || q.price != t.goldRemaining {
		stop()
		return
	}
	if q.ticket != nil {
		i := w.exactMarefiaFeather(e, 13044, "1 4000 66 55")
		w.itemUse(e, i, 0)
		if e.floor != 4000 {
			stop()
			return
		}
		w.finishPlayerAssistTask(e, "done", "已到卡鲁它那，请继续看风景，确认上限升到 35。")
		return
	}
	switch e.floor {
	case 5540:
		if !w.returnHome(e) {
			stop()
		}
	case fishingElderHouse:
		door := fishingCircuit.leaveHome[0]
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{door.x, door.y}, Action: "walk", To: fishingVillage}, door)
	case fishingVillage:
		o := w.kaluOffer()
		goal := residentCounter(o.shop)
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{67, 62}, Action: "buy"}, goal)
			return
		}
		if !w.buyActivityShopItem(e, o) {
			stop()
			return
		}
		t.goldRemaining = 0
		next, ok := w.kaluOrder(e)
		if !ok || next.ticket == nil {
			stop()
			return
		}
		*t.kalu = next
		t.sendStatus(e, "running", "已付 7500 石币，准备单人使用卡鲁它那集体羽毛。", true)
	}
}

func (w *World) storedKaluTicket(e *entity) bool {
	for _, id := range []int{13044, 13064, 13063} {
		if w.poolItemCount(e, activities.ContractItem{ID: id}) > 0 {
			return true
		}
	}
	return false
}
