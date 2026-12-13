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

func (w *World) hasOutboundMemoryFeather(e *entity, destination int) bool {
	for _, item := range e.inv[data.EquipSlots:] {
		def := w.itemDef(item)
		if !residentTravelFeather(def) || def.UseFunc != "ITEM_useWarpForNum" {
			continue
		}
		args, uses := memoryWarpState(item, def)
		if uses > 1 && len(args) >= 4 && data.Atoi(args[1]) == destination {
			return true
		}
	}
	return false
}

func heldFeatherFits(e *entity, item *Item, def *data.ItemDef, destination int) bool {
	if def == nil || def.UseFunc != "ITEM_useWarpForNum" {
		return playerFeatherFits(e, def, destination)
	}
	if !residentTravelFeather(def) || def.Field == 1 || noWarpFloors[e.floor] || e.isFollower() {
		return false
	}
	args, uses := memoryWarpState(item, def)
	return len(args) >= 4 && data.Atoi(args[1]) == destination && (e.party == nil || args[0] == "1") && (uses <= 1 || warpRecordFloors[e.floor] != "")
}

func (w *World) playerHeldFeather(e *entity, destination int) (int, *Item) {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		if heldFeatherFits(e, item, w.itemDef(item), destination) {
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
	t := task.training
	if !t.confirmTicket {
		w.pausePlayerAssistForFeather(e, step.To, "请确认使用羽毛，或手动飞到目的村庄后继续")
		return
	}
	if slot, item := w.playerHeldFeather(e, step.To); item != nil {
		t.confirmTicket = false
		w.useWarp(e, slot, w.itemDef(item))
		if e.floor != step.To {
			w.pausePlayerAssistTask(e, "羽毛未能送达，请确认是否可以在这里飞行")
			return
		}
		t.step++
		return
	}
	if t.boughtFeather {
		w.pausePlayerAssistTask(e, "已购买的羽毛不在背包，请检查道具后继续")
		return
	}
	offer := w.playerFeatherOffer(e, step.To)
	if offer.shop == nil {
		w.pausePlayerAssistTask(e, "找不到出售这条路线羽毛的原生商店")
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
