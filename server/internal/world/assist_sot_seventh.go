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
func sotPurchaseID(next, floor int) string {
	switch next {
	case 9:
		switch floor {
		case 1400:
			return sotCKatanBuy
		case 1300, 1302:
			return sotCHotelBuy
		case 1000:
			return sotCSaBuy
		}
	case 1:
		return sotStartPurchase
	case 4:
		return sotBridgePurchase
	case 6:
		return sotReturnPurchase
	case 7:
		return sotFuturePurchase
	case 12:
		if floor == 1000 {
			return sotSaFinalBuy
		}
		if floor == 2000 {
			return sotMarinaFinalBuy
		}
	case 13:
		if floor == 2000 {
			return sotPrizeBuy
		}
	case 10:
		return sotMarinaPurchase
	}
	return ""
}

func isSOTPurchase(id string) bool {
	return id == sotCReserveBuy || id == sotCKatanBuy || id == sotCHotelBuy || id == sotCSaBuy || id == sotStartPurchase || id == sotBridgePurchase || id == sotReturnPurchase || id == sotFuturePurchase || id == sotMarinaPurchase || id == sotSaFinalBuy || id == sotMarinaFinalBuy || id == sotPrizeBuy
}

type sotFeatherShop struct {
	floor, x, y, item       int
	name, village, argument string
	goal                    aiWaypoint
}

func sotShop(next, floor int) sotFeatherShop {
	if next == 9 {
		switch floor {
		case 1400:
			return sotFeatherShop{1400, 75, 102, 13070, "少女", "卡坦", "0 1400 74 104", aiWaypoint{x: 74, y: 102}}
		case 1300, 1302:
			return sotFeatherShop{1302, 14, 15, 13072, "巫女", "霍特尔", "0 1300 27 23", aiWaypoint{x: 14, y: 16}}
		}
	}
	if next == 10 || next >= 12 && floor == 2000 {
		return sotFeatherShop{2000, 67, 62, 13062, "巫女", "玛丽娜丝", "0 2000 65 58", aiWaypoint{x: 67, y: 63}}
	}
	return sotFeatherShop{1000, 94, 101, 13061, "少女", "萨姆吉尔", "0 1000 92 99", aiWaypoint{x: 93, y: 101}}
}

// Reuse the flight check (including exact landing tile). Residents keep
// party tickets for group trips, even if a solo player could use one.
func (w *World) sotReturnGroup(e *entity, spec sotFeatherShop) bool {
	if isResident(e) || w.hasItem(e, spec.item) {
		return false
	}
	for _, f := range sotFlights {
		if f.single == spec.item {
			return w.sotFeather(e, f) >= 0
		}
	}
	return false
}

func (w *World) sotGroupNotice(e *entity, next int) string {
	spec := sotShop(next, e.floor)
	if !w.sotReturnGroup(e, spec) {
		return ""
	}
	return "已有" + spec.village + "集体羽毛，可直接用于返程，无需另买单人羽毛。"
}

func sotBranchBuy(b, n, floor int) string {
	if b == 0 && n == 1 && floor == 1000 {
		return sotCReserveBuy
	}
	if (n == 9) != (b == 0) {
		return ""
	}
	return sotPurchaseID(n, floor)
}

func (w *World) sotReturnOffer(e *entity) residentSupplyPurchase {
	b, n := sotProgress(e)
	spec := sotShop(n, e.floor)
	if sotBranchBuy(b, n, e.floor) == "" {
		return residentSupplyPurchase{}
	}
	if e.floor != spec.floor && !(n == 9 && e.floor == 1300) {
		return residentSupplyPurchase{}
	}
	if e.party != nil || e.bus != nil || residentHasFreight(e) || w.residentTrainingFeatherHazard(e) || w.hasItem(e, spec.item) {
		return residentSupplyPurchase{}
	}
	if w.freeBagSlots(e) < 1 || e.char.Gold < sotReturnPrice || isResident(e) && w.residentDiscretionaryGold(e) < sotReturnPrice {
		return residentSupplyPurchase{}
	}
	if b == 0 && n == 1 {
		return w.sotReplacement(e, spec)
	}
	if n == 9 {
		if spec.floor == 1302 {
			if !w.sotCHotelDoors() {
				return residentSupplyPurchase{}
			}
		} else if w.sotCDetour(e).ID == "" {
			return residentSupplyPurchase{}
		}
	} else if n >= 12 {
		if n == 13 && e.pets.freeCount() < 1 || w.sotFinalWalk(e, n).ID == "" {
			return residentSupplyPurchase{}
		}
	} else if n == 10 {
		if !w.sotAbuReady(sotDMarina) {
			return residentSupplyPurchase{}
		}
	} else if n != 7 && !w.sotMineReady(e) || !w.sotSeventhReady() || n == 4 && !w.sotBridgeAvailable() {
		return residentSupplyPurchase{}
	}
	return w.sotReplacement(e, spec)
}

func (w *World) sotReplacement(e *entity, spec sotFeatherShop) residentSupplyPurchase {
	var shop *entity
	for _, npc := range w.floors[spec.floor] {
		if npc.npc == nil || npc.x != spec.x || npc.y != spec.y {
			continue
		}
		if shop != nil || npc.hidden() || npc.npc.Function != "ItemShop" || npc.npc.Source != "genout/shop_nuke1.create" || npc.name != spec.name {
			return residentSupplyPurchase{}
		}
		shop = npc
	}
	if shop != nil {
		dest := spec.floor
		if dest == 1302 {
			dest = 1300
		}
		goods := w.buyerShopGoods(e, shop)
		if len(goods) > 0 {
			g := goods[0]
			if g.def != nil && g.def.ID == spec.item && g.price == sotReturnPrice && g.fame <= 0 && playerFeatherFits(e, g.def, dest) && strings.Join(strings.Fields(g.def.Argument), " ") == spec.argument {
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
	b, n := sotProgress(e)
	spec := sotShop(n, e.floor)
	line := [...]string{"C", "D"}[b]
	return proto.AssistScript{Progress: w.sotGroupNotice(e, n), ID: sotBranchBuy(b, n, e.floor), Title: "萨岛环岛 SOT-" + line + " · 补购返程羽毛", Category: "任务", Folder: "版本任务 › 1.82", Native: true, GoldBudget: sotReturnPrice, Produces: []string{spec.village + "单人羽毛 × 1"}, Purpose: "在" + spec.village + "向" + spec.name + "买一张后续回村用的单人羽毛，保留检查石。买完刷新再选本站带路。"}
}

func (w *World) stepSOTReturnPurchase(e *entity, t *playerAssistTask) {
	offer := w.sotReturnOffer(e)
	branch, next := sotProgress(e)
	if !t.sotHadGroup && w.sotReturnGroup(e, sotShop(next, e.floor)) {
		w.finishPlayerAssistTask(e, "stopped", "已取得同村集体羽毛，未扣款。仍需单人羽毛请重新确认")
		return
	}
	if sotBranchBuy(branch, next, e.floor) != t.start.ID || offer.shop == nil || t.goldRemaining != sotReturnPrice || e.window != nil {
		w.finishPlayerAssistTask(e, "stopped", "请核对检查石、商店、羽毛和可用余额")
		return
	}
	if next == 9 && e.floor == 1300 {
		w.sotHotelShopDoor(e, t, 33, 42, 1302)
		return
	}
	spec := sotShop(next, e.floor)
	goal := spec.goal
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: spec.floor, At: activities.Point{goal.x, goal.y}, Action: "walk"}, goal)
		return
	}
	t.goldRemaining = 0
	if !w.buyActivityShopItem(e, offer) {
		w.finishPlayerAssistTask(e, "stopped", "未买到返程羽毛")
		return
	}
	w.finishPlayerAssistTask(e, "done", "已买一张"+spec.village+"单人羽毛，刷新后选本站带路。")
}

func (w *World) sotHotelShopDoor(e *entity, t *playerAssistTask, x, y, to int) {
	w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to, Action: "walk"}, aiWaypoint{x: x, y: y, exitFloor: to})
}
