package world

import (
	"slices"

	"sa/server/internal/activities"
)

func (w *World) activityShopOffer(route activities.Route) residentSupplyPurchase {
	for _, npc := range w.floors[route.Floor] {
		if npc.npc == nil || npc.hidden() || npc.npc.Function != "ItemShop" ||
			npc.x != route.At[0] || npc.y != route.At[1] || !slices.Contains(npc.npc.Args, "file:"+route.NPC) {
			continue
		}
		for _, good := range w.npcShopGoods(npc) {
			if good.def.ID == route.Item {
				return residentSupplyPurchase{shop: npc, good: good}
			}
		}
	}
	return residentSupplyPurchase{}
}

func (w *World) buyActivityShopItem(e *entity, offer residentSupplyPurchase) bool {
	w.face(e, offer.shop)
	if !w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
		return false
	}
	w.itemsChanged(e)
	return true
}

func (w *World) heroWaterStoneGoldQuote(e *entity, plan activities.Plan) int {
	charm := w.heroPracticeCharmQuote(e)
	if e.eventDone(55) || e.eventNow(56) || e.eventNow(67) || w.hasItem(e, 2474) ||
		w.hasItem(e, 2477) || w.countItem(e, 2471) >= 5 {
		return charm
	}
	for _, stage := range plan.Stage {
		if stage.Target.Action == "buy" {
			if offer := w.activityShopOffer(stage.Target); offer.shop != nil {
				return charm + offer.good.price
			}
		}
	}
	return charm
}
