package world

import (
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

type assistCraftExcursion struct {
	material, floor, feather int
	counter                  activities.Point
	legs                     []activities.Route
}

var katamCraftLegs = []activities.Route{{Floor: 1400, To: 1402, At: activities.Point{90, 90}, Action: "walk"}}

// Fixed original entrances and walkable checkpoints for Eden -> Fire City.
var fireCraftLegs = []activities.Route{
	{Floor: 7000, To: 700, At: activities.Point{9, 119}, Checkpoints: []activities.Point{{80, 68}, {52, 79}, {27, 107}}},
	{Floor: 700, To: 60005, At: activities.Point{373, 218}, Checkpoints: []activities.Point{{68, 250}, {82, 278}, {110, 292}, {138, 292}, {166, 292}, {194, 292}, {222, 292}, {250, 292}, {278, 291}, {306, 263}, {334, 242}, {362, 217}}},
	{Floor: 60005, To: 60006, At: activities.Point{46, 23}, Checkpoints: []activities.Point{{23, 10}}},
	{Floor: 60006, To: 705, At: activities.Point{45, 23}, Checkpoints: []activities.Point{{25, 6}}},
	{Floor: 705, To: 706, At: activities.Point{23, 9}, Checkpoints: []activities.Point{{15, 189}, {17, 161}, {18, 133}, {12, 105}, {8, 77}, {18, 49}, {20, 21}}},
	{Floor: 706, To: 7300, At: activities.Point{194, 147}, Checkpoints: []activities.Point{{45, 370}, {69, 349}, {97, 332}, {125, 311}, {143, 289}, {167, 261}, {193, 233}, {171, 205}, {164, 177}, {192, 149}}},
	{Floor: 7300, To: 7309, At: activities.Point{48, 122}, Checkpoints: []activities.Point{{31, 96}}},
}

func (leg *assistCraftExcursion) includes(floor int) bool {
	if leg.floor == floor {
		return true
	}
	for _, step := range leg.legs {
		if step.Floor == floor {
			return true
		}
	}
	return false
}

func (w *World) validCraftExcursion(plan *assistCraftExcursion) bool {
	for _, leg := range plan.legs {
		warp, ok := w.game.WarpAt(leg.Floor, leg.At[0], leg.At[1])
		if !ok || warp.Free != "" || warp.ToFloor != leg.To {
			return false
		}
		floor := w.game.Floors[leg.Floor]
		for _, p := range leg.Checkpoints {
			if floor == nil || !w.game.Tiles.Walkable(floor, p[0], p[1]) {
				return false
			}
		}
	}
	return plan.legs[len(plan.legs)-1].To == plan.floor
}

func craftHasRemoteMaterial(e *entity, remote *assistCraftExcursion) bool {
	for _, item := range e.inv[data.EquipSlots:] {
		if item != nil && item.ID == remote.material && !item.QuestReward {
			return true
		}
	}
	return false
}

func (w *World) craftNeedsExcursion(e *entity, d residentTrainingDestination) bool {
	remote := d.craft.remote
	return remote != nil && (remote.includes(e.floor) || !craftHasRemoteMaterial(e, remote))
}

func craftExcursionDepartureFloor(floor int) int {
	if floor == 1009 {
		return samugirCircuit.villageFloor
	}
	return floor
}

func (w *World) craftGoldFlightTicket(e *entity) (int, *Item) {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		if item == nil || item.ID != 20148 && item.ID != 20593 {
			continue
		}
		def := w.itemDef(item)
		if def != nil && validAssistTicket(def, 7000) && (e.party == nil || strings.Fields(def.Argument)[0] == "1") {
			return slot, item
		}
	}
	return -1, nil
}

func (w *World) craftExcursionQuote(e *entity, plan *assistCraftExcursion) (price, freed int, reason string) {
	if w.automaticWarpBlocked(e) {
		return 0, 0, automaticWarpAdvice
	}
	departure := craftExcursionDepartureFloor(e.floor)
	if _, feather := w.playerHeldFeather(e, samugirCircuit.villageFloor); feather != nil {
		if feather.count() == 1 {
			freed++
		}
	} else {
		offer := w.playerFeatherOfferAt(e, departure, samugirCircuit.villageFloor)
		if offer.shop == nil {
			return price, freed, "请准备回萨姆吉尔村的精灵羽毛"
		}
		price += offer.good.price
	}
	if plan.includes(e.floor) {
		return price, freed, ""
	}
	if plan.feather > 0 {
		if _, feather := w.playerHeldFeather(e, plan.feather); feather != nil {
			if feather.count() == 1 {
				freed++
			}
		} else if offer := w.playerFeatherOfferAt(e, departure, plan.feather); offer.shop != nil {
			price += offer.good.price
		} else {
			return price, freed, "请准备前往卡坦村的精灵羽毛"
		}
	} else if _, ticket := w.craftGoldFlightTicket(e); ticket == nil {
		return price, freed, "请自备适合当前队伍的金飞航空机票"
	} else if ticket.count() == 1 {
		freed++
	}
	return price, freed, ""
}

func (w *World) buyAssistCraftSupply(e *entity, task *playerAssistTask, offer residentSupplyPurchase, name string) {
	if offer.shop == nil || offer.good.price > task.training.budget {
		w.pausePlayerAssistTask(e, "请核对已确认的预算和「"+name+"」的商店报价")
		return
	}
	task.sendStatus(e, "running", "准备「"+name+"」", false)
	goal := residentCounter(offer.shop)
	if !goal.reached(e.x, e.y) {
		route := activities.Route{Floor: e.floor, At: activities.Point{offer.shop.x, offer.shop.y}, Action: "buy"}
		w.walkPlayerAssistRoute(e, task, route, goal)
		return
	}
	w.face(e, offer.shop)
	if !w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
		w.pausePlayerAssistTask(e, "无法购买「"+name+"」")
		return
	}
	task.training.budget -= offer.good.price
	w.itemsChanged(e)
}

func (w *World) walkCraftExcursion(e *entity, task *playerAssistTask, leg activities.Route) {
	warp, ok := w.game.WarpAt(leg.Floor, leg.At[0], leg.At[1])
	if !ok || warp.Free != "" || warp.ToFloor != leg.To {
		w.pausePlayerAssistTask(e, "采购路线的原生入口已经变更")
		return
	}
	if floor := w.game.Floors[leg.To]; floor != nil {
		task.sendStatus(e, "running", "步行前往「"+floor.Name+"」", false)
	}
	leg.Action, leg.ExactCheckpoints = "walk", true
	w.walkPlayerAssistRoute(e, task, leg, aiWaypoint{x: leg.At[0], y: leg.At[1], exitFloor: leg.To})
}

func (w *World) useCraftTravelItem(e *entity, task *playerAssistTask, slot, destination int) {
	if def := w.itemDef(e.inv[slot]); def != nil {
		task.sendStatus(e, "running", "使用「"+def.Name+"」", false)
		w.useWarp(e, slot, def)
	}
	if e.floor != destination {
		w.pausePlayerAssistTask(e, "原生飞行未到达预定地图，请核对队伍和出行道具")
		return
	}
	task.training.step = -1
}

func (w *World) stepPlayerCraftExcursion(e *entity, task *playerAssistTask, d residentTrainingDestination) {
	if w.automaticWarpBlocked(e) {
		w.pausePlayerAssistTask(e, automaticWarpAdvice)
		return
	}
	plan := d.craft.remote
	if !task.training.confirmTicket {
		w.pausePlayerAssistTask(e, "请先确认跨村采购所需的出行道具")
		return
	}
	if e.floor == d.floor {
		w.walkCraftExcursion(e, task, activities.Route{Floor: d.floor, At: activities.Point{10, 25}, To: samugirCircuit.villageFloor})
		return
	}
	returnTo := samugirCircuit.villageFloor
	returnSlot, returnFeather := w.playerHeldFeather(e, returnTo)
	if returnFeather == nil {
		w.buyAssistCraftSupply(e, task, w.playerFeatherOffer(e, returnTo), "回萨姆吉尔村的羽毛")
		return
	}
	if plan.includes(e.floor) {
		if craftHasRemoteMaterial(e, plan) {
			w.useCraftTravelItem(e, task, returnSlot, returnTo)
			return
		}
		if e.floor == plan.floor {
			material := w.game.Items[plan.material]
			w.buyAssistCraftSupply(e, task, w.playerCraftOffer(d, material), material.Name)
			return
		}
		for _, leg := range plan.legs {
			if leg.Floor == e.floor {
				w.walkCraftExcursion(e, task, leg)
				return
			}
		}
	}
	if plan.feather > 0 {
		if slot, item := w.playerHeldFeather(e, plan.feather); item != nil {
			w.useCraftTravelItem(e, task, slot, plan.feather)
		} else {
			w.buyAssistCraftSupply(e, task, w.playerFeatherOffer(e, plan.feather), "前往卡坦村的羽毛")
		}
	} else if slot, ticket := w.craftGoldFlightTicket(e); ticket != nil {
		w.useCraftTravelItem(e, task, slot, 7000)
	} else {
		w.pausePlayerAssistTask(e, "请准备金飞航空机票")
	}
}

func (w *World) stepResidentCraftRoute(e *entity, run *residentScriptRun) {
	if e.busy() {
		return
	}
	if run.craftTask == nil {
		d, ok := w.importedAssistRoutes[run.entryID]
		if !ok || d.craft == nil {
			w.finishResidentScript(e, "找不到已核对的采购与加工路线", false)
			return
		}
		quote, reason := w.playerCraftQuote(e, d)
		if reason == "" && quote > w.residentDiscretionaryGold(e) {
			reason = "先保留补给钱，再准备加工预算"
		}
		if reason != "" {
			w.finishResidentScript(e, reason, false)
			return
		}
		run.craftTask = &playerAssistTask{state: "running", training: &playerAssistTraining{destination: d, budget: quote, step: -1, confirmTicket: true}}
		run.escapeEncounters = true
	}
	task := run.craftTask
	previous := e.assistTask
	e.assistTask = task
	defer func() { e.assistTask = previous }()
	w.stepPlayerAssistTraining(e, task)
	run.stagnant = 0
	e.aiActor.goal = task.detail
	if task.state != "running" {
		w.finishResidentScript(e, task.detail, task.state == "done")
	}
}
