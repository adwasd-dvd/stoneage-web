package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func playerTrainingFeather(e *entity, d residentTrainingDestination) int {
	if d.script != nil && d.script.Steps[0].Action == activities.RouteUseFeather && d.script.Steps[0].Floor == e.floor {
		return d.script.Steps[0].To
	}
	return 0
}

func playerFeatherFits(e *entity, def *data.ItemDef, destination int) bool {
	if def == nil || !validAssistTicket(def, destination) || !residentTravelFeather(def) {
		return false
	}
	return e.party == nil || strings.Fields(def.Argument)[0] == "1"
}

func (w *World) playerHeldFeather(e *entity, destination int) (int, *Item) {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		if playerFeatherFits(e, w.itemDef(item), destination) {
			return slot, item
		}
	}
	return -1, nil
}

func (w *World) playerFeatherOffer(e *entity, destination int) residentSupplyPurchase {
	return w.playerFeatherOfferAt(e, e.floor, destination)
}

func (w *World) playerFeatherOfferAt(e *entity, floor, destination int) residentSupplyPurchase {
	wanted := fmt.Sprintf("feather:%d", destination)
	return w.featherOffer(e, floor, wanted, maxGold(e.char.Trans), func(good shopGood) bool {
		return good.fame <= 0 && playerFeatherFits(e, good.def, destination)
	})
}

func (w *World) usePlayerTrainingFeather(e *entity, task *playerAssistTask, step activities.NativeRouteStep) {
	if w.automaticWarpBlocked(e) {
		w.pausePlayerAssistTask(e, automaticWarpAdvice)
		return
	}
	t := task.training
	if !t.confirmTicket {
		w.pausePlayerAssistForFeather(e, step.To, "请确认使用羽毛，或手动飞到目的村庄后继续")
		return
	}
	target := ""
	if t.hub != nil {
		target = t.hub.target
	}
	if slot, item := w.routeFeather(e, target, step.To); item != nil {
		t.confirmTicket = false
		w.useWarp(e, slot, w.itemDef(item))
		if e.floor != step.To {
			w.pausePlayerAssistTask(e, "羽毛未能送达，请确认是否可以在这里飞行")
			return
		}
		t.step++
		return
	}
	if target == mmSocketWalk {
		w.pausePlayerAssistTask(e, "请重新核对渔村单人羽毛")
		return
	}
	if t.boughtFeather {
		w.pausePlayerAssistTask(e, "已购买的羽毛不在背包，请检查道具后继续")
		return
	}
	offer := w.playerFeatherOffer(e, step.To)
	if offer.shop == nil {
		w.pausePlayerAssistForItem(e, activities.ContractItem{Name: fmt.Sprintf("feather:%d", step.To)}, "找不到出售这条路线羽毛的原生商店")
		return
	}
	if offer.good.price > t.budget {
		w.pausePlayerAssistTask(e, fmt.Sprintf("羽毛报价为 %d 石币，超出已确认的上限", offer.good.price))
		return
	}
	goal := residentCounter(offer.shop)
	if !goal.reached(e.x, e.y) {
		route := activities.Route{Floor: e.floor, At: activities.Point{offer.shop.x, offer.shop.y}, Action: "buy"}
		w.walkPlayerAssistRoute(e, task, route, goal)
		return
	}
	w.face(e, offer.shop)
	if !w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
		w.pausePlayerAssistTask(e, "无法买到羽毛，请检查石币和背包空位")
		return
	}
	t.budget -= offer.good.price
	t.boughtFeather = true
	w.itemsChanged(e)
	task.sendStatus(e, "running", fmt.Sprintf("已购买一件精灵的羽毛 · %d 石币", offer.good.price), false)
}

// For solo quests with one return flight, prefer the single ticket even
// when the party ticket is earlier in the bag. Callers check the landing.
func preferredQuestFeather(e *entity, singleID, groupID int) int {
	group := -1
	for i, it := range e.inv[data.EquipSlots:] {
		if it != nil && it.ID == singleID {
			return i + data.EquipSlots
		}
		if it != nil && it.ID == groupID && group < 0 {
			group = i + data.EquipSlots
		}
	}
	return group
}

// Check the exact single-use village feather and its landing, not just its name.
func (w *World) singleQuestFlightSlot(e *entity, id, dest int, landing, village, alternative string) (int, string) {
	route := activities.Route{Floor: e.floor, Action: "feather", To: dest}
	if why := w.protectPlayerQuestFeather(e, activities.Step{Target: route}).Blocked; why != "" {
		return -1, why
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if it := e.inv[slot]; it != nil && it.ID == id {
			d := w.itemDef(it)
			if playerFeatherFits(e, d, dest) && strings.Join(strings.Fields(d.Argument), " ") == landing {
				return slot, ""
			}
			return -1, "请核对" + village + "单人羽毛落点"
		}
	}
	return -1, "请备一张" + village + "单人羽毛" + alternative
}
