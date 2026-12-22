package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	tearSeaFloor     = 817
	chikakaFloor     = 3400
	chikakaMeatFloor = 3404
	chikakaShopFloor = 3409

	namidaReturnAssistSource = "namida-public-return"
)

// Reverse the public gates through the north end of the Tear Sea. Each leg
// is considered only if the current section can actually reach its entrance.
var residentTearSeaExits = [...]aiWaypoint{
	{x: 146, y: 19, exitFloor: 200},
	{x: 143, y: 34, exitFloor: tearSeaFloor},
	{x: 145, y: 52, exitFloor: tearSeaFloor},
	{x: 148, y: 70, exitFloor: tearSeaFloor},
}

func (w *World) stepResidentTearSeaRetreat(e *entity) bool {
	const retreat = "沿泪之海原生出口退回加鲁卡"
	r := e.aiActor.resident
	switch e.floor {
	case tearSeaFloor:
		if r.pathFloor == e.floor && len(r.path) > 0 {
			for _, exit := range residentTearSeaExits {
				if r.destination == exit && w.walkResidentTearSeaExit(e, exit, retreat) {
					return true
				}
			}
		}
		for _, exit := range residentTearSeaExits {
			if w.walkResidentTearSeaExit(e, exit, retreat) {
				return true
			}
		}
	case 200, chikakaFloor, chikakaMeatFloor, chikakaShopFloor:
		if e.floor == 200 && r.namidaRetreatStep > 0 {
			return w.walkResidentNamidaRetreat(e)
		}
		if e.floor == 200 && max(abs(e.x-102), abs(e.y-1022)) > 65 {
			// The shop catchment does not bound the return road.
			return w.residentCanWalkNamidaReturn(e) && w.walkResidentNamidaRetreat(e)
		}
		best := w.residentMeatOffer(e, chikakaMeatFloor, false)
		gear := w.residentGearOffer(e, chikakaShopFloor, false)
		sellGear := gear.total > best.total
		if sellGear {
			best = gear
		}
		shortCash := w.residentCashShortfall(e) > 0
		if e.floor == chikakaMeatFloor || e.floor == chikakaShopFloor {
			if best.shop == nil || best.shop.floor != e.floor || !shortCash {
				exit := aiWaypoint{x: 10, y: 25, exitFloor: chikakaFloor}
				if e.floor == chikakaMeatFloor {
					exit = aiWaypoint{x: 15, y: 21, exitFloor: chikakaFloor}
				}
				walking := w.walkPublicResidentExit(e, exit, "离开奇喀喀商店")
				if e.floor == chikakaFloor && (best.shop == nil || !shortCash) {
					r.returning = false
				}
				return walking
			}
		} else if best.shop == nil || !shortCash {
			if w.residentCanWalkNamidaReturn(e) {
				if e.floor == chikakaFloor {
					return w.walkPublicResidentExit(e, aiWaypoint{x: 60, y: 40, exitFloor: 200}, "离开奇喀喀，沿原生道路去柯奥")
				}
				return w.walkResidentNamidaRetreat(e)
			}
			return false
		}
		const market = "去奇喀喀的原生商店卖闲置货物"
		switch e.floor {
		case 200:
			if w.walkPublicResidentExit(e, aiWaypoint{x: 139, y: 1008, exitFloor: chikakaFloor}, market) {
				r.returning = true
				return true
			}
			return false
		case chikakaFloor:
			door := aiWaypoint{x: 51, y: 73, exitFloor: chikakaShopFloor}
			if !sellGear {
				door = aiWaypoint{x: 47, y: 57, exitFloor: chikakaMeatFloor}
			}
			return w.walkPublicResidentExit(e, door, market)
		case chikakaMeatFloor, chikakaShopFloor:
			e.aiActor.goal = market
			goal := residentCounter(best.shop)
			if !goal.reached(e.x, e.y) {
				w.walkAIResident(e, goal)
				return true
			}
			if sellGear {
				return w.sellResidentGear(e)
			}
			return w.sellResidentMeat(e)
		}
	case 10203:
		return w.walkPublicResidentExit(e, aiWaypoint{x: 8, y: 6, exitFloor: 10202}, "穿过海底洞窟返程")
	case 10202:
		// The return gate moves residents within this floor. Once the
		// village-side exit is reachable, talking again undoes progress.
		if w.walkResidentKoaoRetreat(e) {
			r.returning = true
			return true
		}
		gate := w.residentNamidaReturnGate(e)
		if gate != nil {
			goal := aiWaypoint{x: gate.x, y: gate.y, radius: 1}
			if goal.reached(e.x, e.y) {
				return w.useResidentNativeRouteGate(e, gate, 10202, "海底洞窟返程")
			}
			if (r.destination == goal && len(r.path) > 0) || len(w.aiResidentPath(e, goal)) > 0 {
				e.aiActor.goal = "向返程关卡出示通行证"
				w.walkAIResident(e, goal)
				return true
			}
		}
	case 10201, 1100, 1105:
		return w.walkResidentKoaoRetreat(e)
	}
	return false
}

var residentNamidaRetreatRoad = func() []aiWaypoint {
	route := residentNativeRouteByID("jaruga-namida-training")
	var road []aiWaypoint
	for i := len(route.Steps) - 1; i >= 0; i-- {
		step := route.Steps[i]
		if step.Floor == 200 && step.Action == activities.RouteWalk {
			road = append(road, nativeRouteWaypoint(step))
		}
	}
	return append(road, aiWaypoint{x: 174, y: 402, exitFloor: 10203})
}()

func (w *World) residentCanWalkNamidaReturn(e *entity) bool {
	return e.party == nil && w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.DropAtLogout }) &&
		w.residentNamidaReturnGate(e) != nil
}

func (w *World) residentNamidaReturnGate(e *entity) *entity {
	gate := w.residentActivityNPC(activities.Route{Floor: 10202, At: activities.Point{22, 32}, To: 10202, Action: "gate"})
	if gate != nil {
		if free, ok := data.ArgField(gate.npc.Arg, "FREE"); ok && w.passCheck(e, free) {
			return gate
		}
	}
	return nil
}

func (w *World) walkResidentNamidaRetreat(e *entity) bool {
	r := e.aiActor.resident
	road := residentNamidaRetreatRoad
	if r.namidaRetreatStep == 0 {
		index := nearestResidentWaypoint(road, e.x, e.y)
		goal := road[index]
		if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 85)) == 0 {
			return false
		}
		r.namidaRetreatStep, r.returning = index+1, true
		r.namidaKinzoAttempted = false
		w.recordResidentTravel(e, "奇喀喀没有可卖货物，沿海底洞窟通行路线步行返回柯奥")
	}
	goal := road[r.namidaRetreatStep-1]
	if goal.exitFloor != 0 {
		var walking bool
		w.trackResidentAssistTravel(e, namidaReturnAssistSource, assistTraceLimit, func() {
			walking = w.walkPublicResidentExit(e, goal, "进入海底洞窟返程")
		})
		if e.floor != 200 {
			r.namidaRetreatStep = 0
			if e.floor == goal.exitFloor {
				w.finishResidentAssistTravel(e, namidaReturnAssistSource)
			}
		}
		return walking
	}
	if goal.reached(e.x, e.y) {
		r.namidaRetreatStep++
		goal = road[r.namidaRetreatStep-1]
	}
	// The reverse walk reaches Kinzo from the south. The north-bank
	// waypoint has a two-tile radius, so intercept it before the guard.
	if goal.y < kinzoBattle.point[1] && e.y >= kinzoBattle.point[1] {
		if guard := kinzoBattle.guard(w, e, kinzoBattle.point); guard != nil {
			goal = aiWaypoint{x: 479, y: 508}
			if goal.reached(e.x, e.y) {
				if !kinzoBattle.challengeFrom(w, e, guard, &r.namidaKinzoAttempted, activities.Point{479, 508}) {
					e.aiActor.goal = kinzoBattle.wait
					return false
				}
				return true
			}
		}
	}
	e.aiActor.goal = "沿加鲁卡原生道路返回柯奥"
	w.walkResidentAssistTravel(e, goal, namidaReturnAssistSource, assistTraceLimit)
	if e.floor != 200 {
		r.namidaRetreatStep = 0
	}
	return true
}

func (w *World) walkResidentTearSeaExit(e *entity, exit aiWaypoint, reason string) bool {
	if !w.walkPublicResidentExit(e, exit, reason) {
		return false
	}
	e.aiActor.resident.returning = true
	if e.floor == 200 {
		w.recordResidentTravel(e, "沿泪之海原生出口步行退回加鲁卡，保留任务物品")
	}
	return true
}
