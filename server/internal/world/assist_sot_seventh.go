package world

import (
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	sotDSeventh       = "sot-d6-via-sa"
	sotSeventhQuest   = sotPrefix + "D-7-walk"
	sotStartPurchase  = sotPrefix + "D-1-buy"
	sotBridgePurchase = sotPrefix + "D-4-buy"
	sotReturnPurchase = sotPrefix + "D-6-buy"
	sotFuturePurchase = sotPrefix + "D-7-buy"
	sotReturnPrice    = 2000
)

func (w *World) sotSeventhReady() bool {
	p := w.importedAssistRoutes[sotDSeventh].program
	exit, ok := w.game.WarpAt(1000, 49, 116)
	return p != nil && p.Unavailable == "" && ok && exit.Free == "" && exit.ToFloor == 100 && exit.ToX == 637 && exit.ToY == 491
}

func (w *World) residentSOTSeventhWalk(e *entity) proto.AssistScript {
	if e.floor != 1000 || w.aiActors.activeScriptTrials >= 6 || !w.sotSeventhReady() {
		return proto.AssistScript{}
	}
	goal := aiWaypoint{x: 90, y: 99}
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) == 0 {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: sotSeventhQuest, Title: "萨岛环岛 D · 萨村到第七站"}
}

// ⑥ 1–24 and 飞萨 1947–1959. Keep each purchase authorization
// bound to one stone. A purchase never authorizes flight or exchange.
func sotPurchaseID(next int) string {
	switch next {
	case 1:
		return sotStartPurchase
	case 4:
		return sotBridgePurchase
	case 6:
		return sotReturnPurchase
	case 7:
		return sotFuturePurchase
	}
	return ""
}

func isSOTPurchase(id string) bool {
	return id == sotStartPurchase || id == sotBridgePurchase || id == sotReturnPurchase || id == sotFuturePurchase
}

func (w *World) sotReturnOffer(e *entity) residentSupplyPurchase {
	b, n := sotProgress(e)
	if b != 1 || sotPurchaseID(n) == "" || e.floor != 1000 || e.party != nil || e.bus != nil || residentHasFreight(e) || w.residentTrainingFeatherHazard(e) || w.hasItem(e, 13061) {
		return residentSupplyPurchase{}
	}
	if w.freeBagSlots(e) < 1 || e.char.Gold < sotReturnPrice || isResident(e) && w.residentDiscretionaryGold(e) < sotReturnPrice {
		return residentSupplyPurchase{}
	}
	if n != 7 && !w.sotMineReady(e) || !w.sotSeventhReady() || n == 4 && !w.sotBridgeAvailable() {
		return residentSupplyPurchase{}
	}
	var shop *entity
	for _, npc := range w.floors[1000] {
		if npc.npc == nil || npc.x != 94 || npc.y != 101 {
			continue
		}
		if shop != nil || npc.hidden() || npc.npc.Function != "ItemShop" || npc.npc.Source != "genout/shop_nuke1.create" || npc.name != "少女" {
			return residentSupplyPurchase{}
		}
		shop = npc
	}
	if shop != nil {
		goods := w.buyerShopGoods(e, shop)
		if len(goods) > 0 {
			g := goods[0]
			if g.def != nil && g.def.ID == 13061 && g.price == sotReturnPrice && g.fame <= 0 && playerFeatherFits(e, g.def, 1000) && strings.Join(strings.Fields(g.def.Argument), " ") == "0 1000 92 99" {
				return residentSupplyPurchase{shop: shop, good: g}
			}
		}
	}
	return residentSupplyPurchase{}
}

func (w *World) sotReturnEntry(e *entity) proto.AssistScript {
	if w.sotReturnOffer(e).shop == nil {
		return proto.AssistScript{}
	}
	_, n := sotProgress(e)
	return proto.AssistScript{ID: sotPurchaseID(n), Title: "萨岛环岛 SOT-D · 补购返程羽毛", Category: "任务", Folder: "版本任务 › 1.82", Native: true, GoldBudget: sotReturnPrice, Produces: []string{"萨姆吉尔单人羽毛 × 1"}, Purpose: "在萨村向少女买一张后续回村用的单人羽毛，保留检查石。买完刷新再选本站带路。"}
}

func (w *World) stepSOTReturnPurchase(e *entity, t *playerAssistTask) {
	offer := w.sotReturnOffer(e)
	_, next := sotProgress(e)
	if sotPurchaseID(next) != t.start.ID || offer.shop == nil || t.goldRemaining != sotReturnPrice || e.window != nil {
		w.finishPlayerAssistTask(e, "stopped", "请核对检查石、商店、羽毛和可用余额")
		return
	}
	goal := aiWaypoint{x: 93, y: 101}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: 1000, At: activities.Point{93, 101}, Action: "walk"}, goal)
		return
	}
	t.goldRemaining = 0
	if !w.buyActivityShopItem(e, offer) {
		w.finishPlayerAssistTask(e, "stopped", "未买到返程羽毛")
		return
	}
	w.finishPlayerAssistTask(e, "done", "已买一张萨姆吉尔单人羽毛，刷新后选本站带路。")
}
