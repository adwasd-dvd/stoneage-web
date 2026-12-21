package world

import "time"

// This detour stays on the earth gem side of the bridge. A negative
// step is a cooldown, not an active journey.
type residentGemRestock struct {
	Step     int
	ExitOnly bool
	Until    time.Time
}

type gemSupplyStop struct {
	floor int
	goal  aiWaypoint
}

var gemSupplyRoad = []gemSupplyStop{
	{100, aiWaypoint{x: 575, y: 347}},
	{100, aiWaypoint{x: 629, y: 287}},
	{100, aiWaypoint{x: 670, y: 246}},
	{100, aiWaypoint{x: 622, y: 191, exitFloor: 1300}},
	{1300, aiWaypoint{x: 54, y: 50, exitFloor: 1305}},
	{1305, aiWaypoint{x: 18, y: 13, radius: 2}},
	{1305, aiWaypoint{x: 17, y: 18, radius: 1}},
	{1305, aiWaypoint{x: 10, y: 16, exitFloor: 1300}},
	{1300, aiWaypoint{x: 23, y: 60, exitFloor: 100}},
	{100, aiWaypoint{x: 670, y: 246}},
	{100, aiWaypoint{x: 629, y: 287}},
	{100, aiWaypoint{x: 575, y: 347}},
	{100, aiWaypoint{x: 629, y: 373}},
}

func (w *World) gemMedicine(e *entity) (residentSupplyPurchase, int) {
	for _, n := range w.floors[1305] {
		if n.npc == nil || n.hidden() || n.x != 17 || n.y != 18 || n.npc.Function != "ItemShop" {
			continue
		}
		for _, o := range w.npcShopGoods(n) {
			if o.def.ID != 1501 || !isBattleRecovery(o.def) || o.def.Field == 1 || o.def.DropAtLogout || o.price <= 0 || o.fame > 0 || e.char.Trans == 0 && e.char.Level < o.def.Level {
				continue
			}
			// Use the same discretionary fraction as energy medicine. Keep space
			// for the last stone and allow for the return journey.
			count := min(w.freeBagSlots(e)-1, w.residentDiscretionaryGold(e)/8/o.price)
			if count >= 2 {
				return residentSupplyPurchase{shop: n, good: o}, count
			}
		}
	}
	return residentSupplyPurchase{}, 0
}

// Price and evaluate the remaining quest from the return point. The
// scholar can move while the resident is walking to the hospital.
func (w *World) canResumeEarthGem(e *entity) bool {
	probe := *e
	probe.floor, probe.x, probe.y = 100, 629, 373
	entry, trip := w.gemEntry(&probe)
	return trip != nil && entry.Reason == ""
}

func (w *World) stepGemRestock(e *entity) bool {
	p := e.aiActor
	r := p.resident
	trip := r.gemRestock
	now := w.now()
	if trip != nil && trip.Step < 0 {
		if now.Before(trip.Until) {
			return false
		}
		r.gemRestock = nil
		trip = nil
	}
	if trip == nil && (e.floor != 100 || max(abs(e.x-629), abs(e.y-373)) > 3 || !e.eventNow(45)) {
		return false
	}
	stop := func(msg string) bool {
		if trip != nil {
			r.gemRestock = &residentGemRestock{Step: -1, Until: now.Add(20 * time.Minute)}
			r.path = nil
			w.recordAIProfile(p, "四宝玉补给", msg)
			w.saveAIActor(e)
		}
		return false
	}
	if !w.aiActors.adaptiveTraining || p.owner != nil || p.commission.State == "accepted" || e.bus != nil || e.party != nil ||
		residentHasFreight(e) || r.scriptCheckpoint != nil || r.doctorFirst != nil || r.doctorOut != nil || r.doctorTraining != nil ||
		r.script != nil || r.sharedAssist != nil || r.prepTrip != nil || r.afterSupply != nil || r.returning ||
		e.assistTask != nil || r.jiajiaCrystalRetreat != nil || !e.eventNow(45) || w.gemInventoryGap(e) != "" ||
		w.hasItem(e, 2760) {
		return stop("委托或行程变化")
	}
	for _, id := range []int{2761, 2762, 2763, 2764} {
		if !w.hasItem(e, id) {
			return stop("任务物不齐")
		}
	}
	if trip != nil && !now.Before(trip.Until) {
		return stop("补给超时")
	}
	if e.busy() || e.window != nil {
		return trip != nil
	}
	if trip == nil {
		if !w.residentHuntEquipped(e) || w.gemDoses(e) >= 2 || w.residentDownBlocked(e, 56) || w.residentSharedTrainingDanger(e, 56) {
			return false
		}
		if _, qty := w.gemMedicine(e); qty == 0 || !w.canResumeEarthGem(e) {
			return false
		}
		trip = &residentGemRestock{Until: now.Add(45 * time.Minute)}
		r.gemRestock = trip
		w.saveAIActor(e)
	}
	if trip.Step >= len(gemSupplyRoad) {
		return stop("补给超时")
	}
	// On a failed treatment or purchase, walk out of the clinic before
	// handing control back. Never take the field leg without provisions.
	if trip.ExitOnly && trip.Step != 7 {
		return stop("未补齐，已结束补给行程")
	}
	fail := func(why string) bool {
		if e.floor == 1305 && (trip.Step == 5 || trip.Step == 6) {
			trip.Step, trip.ExitOnly = 7, true
			r.path = nil
			w.recordAIProfile(p, "四宝玉补给", why+"，先离开医院")
			w.saveAIActor(e)
			return true
		}
		return stop(why)
	}
	point := gemSupplyRoad[trip.Step]
	if e.floor != point.floor {
		return stop("所在地图已变动")
	}
	goal := point.goal
	// ItemShop accepts an adjacent customer or one facing the counter
	// exactly two tiles away. The counter itself is not walkable.
	if trip.Step == 6 {
		valid := func(x, y int) bool {
			dx, dy := abs(x-17), abs(y-18)
			return max(dx, dy) == 1 || max(dx, dy) == 2 && (dx == 0 || dy == 0 || dx == dy)
		}
		if valid(e.x, e.y) {
			goal = aiWaypoint{x: e.x, y: e.y}
		} else if r.pathFloor == e.floor && len(r.path) > 0 && valid(r.destination.x, r.destination.y) {
			goal = r.destination
		} else {
			path := w.findAIPath(e, e.x, e.y, goal, 40, true, valid)
			if len(path) == 0 {
				return fail("药师柜台受阻")
			}
			goal = aiWaypoint{x: e.x, y: e.y}
			for _, d := range path {
				goal.x += MOVE[d][0]
				goal.y += MOVE[d][1]
			}
		}
	}
	if goal.exitFloor != 0 {
		wp, ok := w.game.WarpAt(e.floor, goal.x, goal.y)
		if !ok || wp.ToFloor != goal.exitFloor || wp.Free != "" || w.warpClosedReason(wp) != "" {
			return stop("出口不可用")
		}
	}
	if !goal.reached(e.x, e.y) || goal.exitFloor != 0 {
		if !goal.reached(e.x, e.y) && (r.destination != goal || r.pathFloor != e.floor || r.pathX != e.x || r.pathY != e.y || len(r.path) == 0) {
			path := w.findAIResidentPath(e, e.x, e.y, goal, 180, true)
			if len(path) == 0 {
				return fail("补给路线受阻")
			}
			r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
		}
		p.goal = "四宝玉 · 前往霍特尔医院补给"
		if trip.ExitOnly {
			p.goal = "四宝玉 · 补给未完成，离开医院"
		} else if trip.Step > 6 {
			p.goal = "四宝玉 · 返回地宝玉点"
		}
		w.walkAIResidentWithWarp(e, goal, func() { trip.Step++ })
		return true
	}
	switch trip.Step {
	case 5:
		// The native pet treatment is free. Do not spend the travel
		// reserve on the separate character HP/MP services.
		for _, n := range w.floors[e.floor] {
			if n.x == 18 && n.y == 13 && n.npc != nil && n.npc.Function == "WindowHealer" {
				w.residentClinicAt(e, n, false, false)
				break
			}
		}
		if w.petsHurt(e) {
			return fail("战宠尚未恢复")
		}
	case 6:
		if !w.canResumeEarthGem(e) {
			return fail("请先核对学者位置和交付羽毛")
		}
		o, qty := w.gemMedicine(e)
		if w.gemDoses(e) < 2 {
			if qty == 0 {
				return fail("药品、石币或背包不足")
			}
			w.face(e, o.shop)
			if chebyshev(e, o.shop) > 1 && !faceToFace(o.shop, e, 2) {
				return fail("请面对药师柜台")
			}
			if !w.shopBuyUnits(e, o.shop, o.good, qty, o.good.price, true) {
				return fail("购药失败")
			}
			w.itemsChanged(e)
			w.recordAIProfile(p, "四宝玉补给", "在霍特尔医院购买耐久力回复药")
		}
	case len(gemSupplyRoad) - 1:
		if !w.canResumeEarthGem(e) || !w.residentHuntReady(e, 1) || w.belowEncounterHP(e, 65) {
			return stop("整备后仍不适合继续")
		}
		r.gemRestock = nil
		p.goal = ""
		if r.lastScript == gemsID {
			r.lastScriptUntil = now
		}
		r.intent.Until, r.nextIntent = now, now
		w.saveAIActor(e)
		if w.chooseResidentIntent(e) {
			return true
		}
		bid := residentSelectedBid(r.intent)
		return bid.Quest == gemsID && w.runResidentScoredAction(e, bid)
	}
	trip.Step++
	if trip.Step == 7 {
		w.saveAIActor(e)
	}
	return true
}
