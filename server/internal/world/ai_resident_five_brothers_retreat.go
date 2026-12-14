package world

import (
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	dannaVillageFloor         = 5100
	dannaMarketFloor          = 5101
	dannaClinicFloor          = 5105
	dannaApproachAssistSource = "danna-public-approach"
)

const (
	wuliVillageFloor = 3300
	wuliClinicFloor  = 3305
)

// Old resident saves may be in the isolated area behind the clinic counter.
// Recover at the real arrival tile on the same floor, without performing a
// recall or a treatment. Temporary occupants do not affect connectivity.
func (w *World) resumeDannaClinicResident(p *aiActorProfile) bool {
	c := p.char
	if c.Floor != dannaClinicFloor {
		return false
	}
	const entranceX, entranceY = 43, 31
	landing, ok := w.game.WarpAt(dannaVillageFloor, entranceX, entranceY)
	if !ok || landing.Free != "" || landing.ToFloor != dannaClinicFloor {
		return false
	}
	back, ok := w.game.WarpAt(landing.ToFloor, landing.ToX, landing.ToY)
	floor := w.game.Floors[dannaClinicFloor]
	if !ok || back.Free != "" || back.ToFloor != dannaVillageFloor ||
		back.ToX != entranceX || back.ToY != entranceY || floor == nil ||
		!w.game.Tiles.Walkable(floor, landing.ToX, landing.ToY) {
		return false
	}
	probe := &entity{floor: c.Floor, x: c.X, y: c.Y, aiActor: p}
	connected := false
	for point, exit := range w.game.Warps[c.Floor] {
		if exit.Free != "" || exit.ToFloor != dannaVillageFloor ||
			!w.game.Tiles.Walkable(floor, point[0], point[1]) {
			continue
		}
		door := aiWaypoint{x: point[0], y: point[1], exitFloor: dannaVillageFloor}
		if door.reached(c.X, c.Y) || len(w.findAIResidentPath(probe, c.X, c.Y, door, 0, false)) != 0 {
			connected = true
			break
		}
	}
	if connected && w.aiWalkable(c.Floor, c.X, c.Y) {
		return false
	}
	e := w.placeAIActor(p, c.Floor, landing.ToX, landing.ToY)
	if e == nil {
		return false
	}
	if !p.resident.returning {
		p.resident.clinicVisited = true
	}
	if !connected {
		w.recordAIProfile(p, "存档位置恢复", "保存位置和公共出口不连通，重新载入在达那医院的原生入口")
	}
	w.saveAIActor(e)
	return true
}

func (w *World) walkResidentDannaClinicExit(e *entity) bool {
	if e.floor != dannaClinicFloor {
		return false
	}
	for _, y := range [...]int{22, 23} {
		exit := aiWaypoint{x: 0, y: y, exitFloor: dannaVillageFloor}
		if !w.walkPublicResidentExit(e, exit, "结束补给，沿原生出口离开达那医院") {
			continue
		}
		if e.floor == dannaVillageFloor {
			e.aiActor.resident.clinicVisited = false
			w.saveAIActor(e)
		}
		return true
	}
	return false
}

func (w *World) residentClinicCanTreatOnFloor(e *entity, floor int) bool {
	for _, nurse := range w.floors[floor] {
		if nurse.npc == nil || nurse.npc.Function != "WindowHealer" || nurse.hidden() {
			continue
		}
		health, energy := w.residentClinicTreatment(e, nurse)
		if health || energy || w.aiActors.adaptiveTraining && w.petsHurt(e) {
			return true
		}
	}
	return false
}

var fordeClinicEntrance = aiWaypoint{x: 48, y: 47, exitFloor: 5005}

// Finish recovery already underway. In the village, a badly injured resident
// or battle pet can use the local clinic before attempting a longer return.
func (w *World) residentPrioritizesFordeClinic(e *entity) bool {
	if e.floor == fordeClinicEntrance.exitFloor {
		return true
	}
	if e.floor != 5000 {
		return false
	}
	r := e.aiActor.resident
	hp, _ := w.maxHPMP(e)
	active := w.petAt(e, e.pets.Battle)
	return (r.destination == fordeClinicEntrance && len(r.path) != 0) || decisionHP(e.char.HP, hp) < 80 ||
		active != nil && active.HP*5 < 2*w.petMaxHP(active)
}

func (w *World) canReachFordeQuestClinic(e *entity) bool {
	door := fordeClinicEntrance
	warp, ok := w.game.WarpAt(e.floor, door.x, door.y)
	return ok && warp.Free == "" && warp.ToFloor == door.exitFloor &&
		w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout }) &&
		w.residentClinicCanTreatOnFloor(e, door.exitFloor) &&
		(door.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, door, residentTrainingGateReturnSteps)) > 0)
}

func (w *World) stepResidentSeaQuestClinic(e *entity) bool {
	if e.party != nil || residentHasFreight(e) ||
		!w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout }) {
		return false
	}
	r := e.aiActor.resident
	const reason = "保留任务道具，沿原生道路去附近医院"
	var entrance, exit aiWaypoint
	switch e.floor {
	case 31301:
		return w.residentClinicCanTreatOnFloor(e, 5005) &&
			w.walkPublicResidentExitWithin(e, aiWaypoint{x: 10, y: 10, exitFloor: 5000}, reason, residentTrainingGateReturnSteps)
	case 300, 5000, 5005:
		entrance = fordeClinicEntrance
		exit = aiWaypoint{x: 10, y: 16, exitFloor: 5000}
	case 40, 6000, 6005:
		entrance = aiWaypoint{x: 44, y: 67, exitFloor: 6005}
		exit = aiWaypoint{x: 15, y: 21, exitFloor: 6000}
	default:
		return false
	}
	switch e.floor {
	case 300, 40:
		if !w.residentClinicCanTreatOnFloor(e, entrance.exitFloor) {
			return false
		}
		doors := []aiWaypoint{{x: 6, y: 3, exitFloor: 6000}}
		if e.floor == 300 {
			doors = []aiWaypoint{
				{x: 263, y: 417, exitFloor: 5000},
				{x: 263, y: 416, exitFloor: 5000},
				{x: 263, y: 418, exitFloor: 5000},
			}
		}
		for _, door := range doors {
			// Residents may arrive from the ridge at the far side of the same
			// public map. The verified clinic road remains valid across the map;
			// do not strand them on an arbitrary 100-step radius cutoff.
			if w.walkPublicResidentExit(e, door, reason) {
				if e.floor == door.exitFloor {
					r.clinicVisited = false
				}
				return true
			}
		}
	case exit.exitFloor:
		if w.residentClinicCanTreatOnFloor(e, entrance.exitFloor) {
			return w.walkPublicResidentExit(e, entrance, reason)
		}
		// A save from before the market check may still be flagged as
		// returning. Resume ordinary play after safe local recovery.
		hp, _ := w.maxHPMP(e)
		if (e.char.HP < 0 || e.char.HP >= hp) && !w.petsHurt(e) &&
			(w.residentDeferProtectedSeaMarketReturn(e, w.residentCashShortfall(e)) || e.floor == 6000 && w.carryingDreamLight(e)) {
			r.returning, r.clinicVisited, r.resupplied = false, false, false
			if r.intent.Goal == "market" {
				r.intent = residentIntent{}
			}
			e.aiActor.goal = "离开医院后重新选择行动"
			w.saveAIActor(e)
			return true
		}
		return false
	case entrance.exitFloor:
		if !r.clinicVisited && w.residentClinicCanTreatOnFloor(e, e.floor) {
			for _, nurse := range w.floors[e.floor] {
				if nurse.npc == nil || nurse.npc.Function != "WindowHealer" || nurse.hidden() {
					continue
				}
				goal := residentCounter(nurse)
				if !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) > 0 {
					e.aiActor.goal = reason
					w.walkAIResident(e, goal)
					return true
				}
				if goal.reached(e.x, e.y) {
					w.residentClinic(e)
					r.clinicVisited = true
					return true
				}
			}
		}
		if w.walkPublicResidentExit(e, exit, "补给后离开医院并重新评估") {
			if e.floor == exit.exitFloor {
				r.returning, r.clinicVisited, r.resupplied = false, false, false
				r.defeats, r.criticalSince = 0, time.Time{}
				w.saveAIActor(e)
			}
			return true
		}
	}
	return false
}

// Carry the quest paper to the next village through the published sea
// approach. The normal training policy is still responsible for finding a fight.
func (w *World) stepResidentChinuiTrainingTransfer(e *entity) bool {
	if e.floor != 6000 && e.floor != 40 && e.floor != 31301 {
		return false
	}
	r := e.aiActor.resident
	if e.party != nil || e.bus != nil || r.script != nil || residentHasFreight(e) ||
		(r.intent.Goal != "train" && r.intent.Goal != "explore") ||
		!e.eventNow(28) || !w.hasItem(e, 2507) || w.residentSeaReturnReady(e) ||
		w.now().Before(r.retryTrainingRoute) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	// A resident already beyond the paid checkpoint can take the nearby
	// public exit to Forde's clinic if an encounter interrupted the trip.
	if e.floor == 31301 && decisionHP(e.char.HP, hp) < 80 && w.stepResidentSeaQuestClinic(e) {
		r.returning, r.clinicVisited = true, false
		w.saveAIActor(e)
		return true
	}
	if decisionHP(e.char.HP, hp) < 80 || w.residentQuestTravelPet(e) < 0 ||
		w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(e.floor, e.x, e.y)) {
		return false
	}
	route := residentNativeRouteByID("giiru-forde-south-training")
	if route == nil || w.residentDiscretionaryGold(e) < route.TravelBudget {
		return false
	}
	const reason = "离开奇努伊，去福尔德重新安排任务和练级"
	if e.floor == 6000 {
		return w.walkPublicResidentExitWithin(e, aiWaypoint{x: 32, y: 68, exitFloor: 40}, reason, 100)
	}
	for _, step := range route.Steps {
		if step.Floor != e.floor {
			continue
		}
		switch step.Action {
		case activities.RouteWarp:
			return w.walkPublicResidentExit(e, nativeRouteWaypoint(step), reason)
		case activities.RouteGate:
			gate := w.residentActivityNPC(activities.Route{Floor: step.Floor, At: step.At, To: step.To, Action: "gate"})
			if gate == nil {
				return false
			}
			goal := aiWaypoint{x: gate.x, y: gate.y, radius: 1}
			if goal.reached(e.x, e.y) {
				return w.useResidentNativeRouteGate(e, gate, step.To, reason)
			}
			if len(w.aiResidentPath(e, goal)) != 0 {
				e.aiActor.goal = reason
				w.walkAIResident(e, goal)
				return true
			}
		}
	}
	return false
}

func (w *World) stepResidentCrystalClinic(e *entity) bool {
	if !e.eventNow(31) || !w.hasItem(e, 2517) || e.party != nil || residentHasFreight(e) {
		return false
	}
	r := e.aiActor.resident
	const retreat = "保留智慧的结晶，沿原生道路去乌鲁力医院"
	switch e.floor {
	case 200:
		if r.clinicVisited {
			return false
		}
		hp, _ := w.maxHPMP(e)
		needsHP := e.char.HP >= 0 && e.char.HP < hp
		petsHurt, canTreat := w.petsHurt(e), false
		for _, nurse := range w.floors[wuliClinicFloor] {
			if nurse.npc != nil && nurse.npc.Function == "WindowHealer" && !nurse.hidden() &&
				(petsHurt || needsHP && e.char.Gold >= healerCost(e, nurse, true, false)) {
				canTreat = true
				break
			}
		}
		if !canTreat {
			return false
		}
		exits := []aiWaypoint{
			{x: 518, y: 766, exitFloor: wuliVillageFloor},
			{x: 518, y: 767, exitFloor: wuliVillageFloor},
			{x: 548, y: 745, exitFloor: wuliVillageFloor},
			{x: 548, y: 746, exitFloor: wuliVillageFloor},
		}
		slices.SortStableFunc(exits, func(a, b aiWaypoint) int {
			return max(abs(e.x-a.x), abs(e.y-a.y)) - max(abs(e.x-b.x), abs(e.y-b.y))
		})
		for _, exit := range exits {
			if max(abs(e.x-exit.x), abs(e.y-exit.y)) <= 100 && w.walkPublicResidentExit(e, exit, retreat) {
				r.namidaRetreatStep = 0
				return true
			}
		}
	case wuliVillageFloor:
		if !r.clinicVisited {
			return w.walkPublicResidentExit(e, aiWaypoint{x: 59, y: 45, exitFloor: wuliClinicFloor}, retreat)
		}
		for _, exit := range [...]aiWaypoint{
			{x: 73, y: 45, exitFloor: 200}, {x: 73, y: 46, exitFloor: 200},
			{x: 43, y: 66, exitFloor: 200}, {x: 43, y: 67, exitFloor: 200},
		} {
			if !w.walkPublicResidentExit(e, exit, "补给后离开乌鲁力村并重新评估") {
				continue
			}
			if e.floor == 200 {
				r.returning, r.clinicVisited, r.resupplied = false, false, false
				hp, _ := w.maxHPMP(e)
				if e.char.HP*2 >= hp || e.char.HP < 0 {
					r.defeats, r.criticalSince = 0, time.Time{}
				}
				w.saveAIActor(e)
			}
			return true
		}
	case wuliClinicFloor:
		if !r.clinicVisited {
			for _, nurse := range w.floors[e.floor] {
				if nurse.npc == nil || nurse.npc.Function != "WindowHealer" || nurse.hidden() {
					continue
				}
				goal := residentCounter(nurse)
				e.aiActor.goal = retreat
				if !goal.reached(e.x, e.y) {
					w.walkAIResident(e, goal)
					return true
				}
				w.residentClinic(e)
				r.clinicVisited = true
				return true
			}
			return false
		}
		return w.walkPublicResidentExit(e, aiWaypoint{x: 11, y: 16, exitFloor: wuliVillageFloor}, "离开乌鲁力医院") ||
			w.walkPublicResidentExit(e, aiWaypoint{x: 11, y: 15, exitFloor: wuliVillageFloor}, "离开乌鲁力医院")
	}
	return false
}

func (w *World) stepResidentDannaSupplySale(e *entity) bool {
	r := e.aiActor.resident
	const goal = "去达那的原生商店出售闲置物资"
	switch e.floor {
	case 300, 5100:
		if !w.residentFiveBrothersRetreat(e) || w.residentCashShortfall(e) <= 0 ||
			e.floor == 300 && max(abs(e.x-498), abs(e.y-167)) > 60 ||
			w.residentMeatOffer(e, dannaMarketFloor, false).shop == nil {
			return false
		}
		exit := aiWaypoint{x: 30, y: 26, exitFloor: dannaMarketFloor}
		if e.floor == 300 {
			exit = aiWaypoint{x: 498, y: 167, exitFloor: 5100}
		}
		if !w.walkPublicResidentExit(e, exit, goal) {
			return false
		}
		r.returning = true
		return true
	case dannaMarketFloor:
		offer := w.residentMeatOffer(e, e.floor, false)
		if offer.shop == nil || w.residentCashShortfall(e) <= 0 {
			walking := w.walkPublicResidentExit(e, aiWaypoint{x: 18, y: 47, exitFloor: 5100}, "离开达那商店")
			if e.floor == 5100 {
				r.returning = false
			}
			return walking
		}
		e.aiActor.goal = goal
		counter := residentCounter(offer.shop)
		if !counter.reached(e.x, e.y) {
			w.walkAIResident(e, counter)
			return true
		}
		return w.sellResidentMeat(e)
	}
	return false
}

func (w *World) residentFiveBrothersRetreat(e *entity) bool {
	if !e.eventNow(28) && !e.eventNow(31) {
		return false
	}
	if e.floor >= 31701 && e.floor <= 31706 {
		return true
	}
	return (e.floor == 300 || e.floor == 30101 || e.floor == 5100 || e.floor == 5105) &&
		w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout })
}

// Riddle papers and wisdom crystals prevent returning to the record point.
// Leave through the reverse quest checkpoints and use the nearest native clinic.
func (w *World) walkResidentFiveBrothersRetreat(e *entity) bool {
	if !w.residentFiveBrothersRetreat(e) {
		return false
	}
	r := e.aiActor.resident
	if e.floor == dannaClinicFloor {
		if r.clinicVisited || !w.residentClinicCanTreatOnFloor(e, dannaClinicFloor) {
			r.returning = false
			return w.walkResidentDannaClinicExit(e)
		}
		for _, nurse := range w.floors[e.floor] {
			if nurse.npc == nil || nurse.npc.Function != "WindowHealer" || nurse.hidden() {
				continue
			}
			goal := residentCounter(nurse)
			e.aiActor.goal = "去达那医院补给"
			if !goal.reached(e.x, e.y) {
				w.walkAIResident(e, goal)
				return true
			}
			w.residentClinic(e)
			r.returning, r.clinicVisited, r.resupplied = false, true, false
			r.defeats, r.criticalSince = 0, time.Time{}
			w.saveAIActor(e)
			return true
		}
		return false
	}

	switch e.floor {
	case 300:
		return w.walkFiveBrothersExit(e, aiWaypoint{x: 498, y: 167, exitFloor: dannaVillageFloor})
	case 30101:
		// A recall-blocking quest paper can strand a resident in the ridge
		// above Danna after a route is interrupted. Preserve it and take the
		// verified reverse warp back to the ordinary Danna approach.
		return w.walkFiveBrothersExit(e, aiWaypoint{x: 9, y: 99, exitFloor: 300})
	case dannaVillageFloor:
		if w.residentClinicCanTreatOnFloor(e, dannaClinicFloor) {
			return w.walkFiveBrothersExit(e, aiWaypoint{x: 43, y: 31, exitFloor: dannaClinicFloor})
		}
		if !w.walkResidentDannaDeparture(e, "没有需要的医院补给，从达那村继续出发") {
			return false
		}
		if e.floor == 300 {
			r.returning, r.clinicVisited = false, false
			w.saveAIActor(e)
		}
		return true
	case 31701:
		return w.walkFiveBrothersExit(e, aiWaypoint{x: 29, y: 49, exitFloor: 300}) ||
			w.walkFiveBrothersExit(e, aiWaypoint{x: 28, y: 49, exitFloor: 300})
	}
	index := slices.IndexFunc(residentActivities, func(plan activities.Plan) bool { return plan.ID == "five-brothers" })
	if index < 0 {
		return false
	}
	plan := residentActivities[index]
	if e.floor == 31706 && w.walkFiveBrothersExit(e, aiWaypoint{x: 43, y: 6, exitFloor: 300}) {
		return true
	}
	for _, route := range plan.Travel {
		if route.Floor != e.floor || route.To != e.floor-1 {
			continue
		}
		if route.Action == "gate" {
			return w.executeResidentActivity(e, plan, activities.Step{
				Plan: plan.Title, Task: "向守门人请求退出试炼", Target: route,
			})
		}
		return w.walkFiveBrothersExit(e, aiWaypoint{x: route.At[0], y: route.At[1], exitFloor: route.To})
	}
	return false
}

func (w *World) walkResidentDannaDeparture(e *entity, reason string) bool {
	if !w.walkPublicResidentExit(e, aiWaypoint{x: 50, y: 38, exitFloor: 300}, reason) {
		return false
	}
	if e.floor == 300 {
		e.aiActor.resident.training.dannaPass = &residentDannaTrainingPass{
			rebirth: e.char.Trans, level: e.char.Level, exp: e.char.Exp,
			loadout: w.residentTrainingLoadout(e),
		}
	}
	return true
}

func (w *World) walkFiveBrothersExit(e *entity, goal aiWaypoint) bool {
	reason := "离开达那补给点，再选下一步"
	if e.aiActor.resident.returning {
		reason = "走五兄弟任务的原生出口，去达那补给"
	}
	return w.walkPublicResidentExit(e, goal, reason)
}

func (w *World) walkPublicResidentExit(e *entity, goal aiWaypoint, reason string) bool {
	return w.walkPublicResidentExitWithin(e, goal, reason, 0)
}

func (w *World) walkPublicResidentExitWithin(e *entity, goal aiWaypoint, reason string, maxSteps int) bool {
	warp, ok := w.game.WarpAt(e.floor, goal.x, goal.y)
	if !ok || warp.ToFloor != goal.exitFloor || warp.Free != "" {
		return false
	}
	r := e.aiActor.resident
	if !goal.reached(e.x, e.y) && (r.destination != goal || r.pathFloor != e.floor || r.pathX != e.x ||
		r.pathY != e.y || len(r.path) == 0 || maxSteps > 0 && len(r.path) > maxSteps) {
		path := w.learnedAssistPath(e, goal)
		if len(path) == 0 || maxSteps > 0 && len(path) > maxSteps {
			path = w.searchAIResidentPath(e, e.x, e.y, goal, maxSteps)
		}
		if len(path) == 0 {
			return false
		}
		r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
	}
	e.aiActor.goal = reason
	if e.floor == 300 && goal == (aiWaypoint{x: 498, y: 167, exitFloor: dannaVillageFloor}) {
		w.walkResidentAssistTravel(e, goal, dannaApproachAssistSource, assistTraceLimit)
		if e.floor == dannaVillageFloor {
			w.finishResidentAssistTravel(e, dannaApproachAssistSource)
		}
	} else {
		w.walkAIResident(e, goal)
	}
	return true
}
