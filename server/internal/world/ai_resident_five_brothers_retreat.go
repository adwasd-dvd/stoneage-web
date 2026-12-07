package world

import (
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const dannaMarketFloor = 5101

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
	return (e.floor == 300 || e.floor == 5100 || e.floor == 5105) &&
		w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout })
}

// Riddle papers and wisdom crystals prevent returning to the record point.
// Leave through the reverse quest checkpoints and use the nearest native clinic.
func (w *World) walkResidentFiveBrothersRetreat(e *entity) bool {
	if !w.residentFiveBrothersRetreat(e) {
		return false
	}
	r := e.aiActor.resident
	if e.floor == 5105 {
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
			r.returning, r.clinicVisited, r.resupplied = false, false, false
			r.defeats, r.criticalSince = 0, time.Time{}
			w.saveAIActor(e)
			return true
		}
		return false
	}

	switch e.floor {
	case 300, 5100:
		exit := aiWaypoint{x: 498, y: 167, exitFloor: 5100}
		if e.floor == 5100 {
			exit = aiWaypoint{x: 43, y: 31, exitFloor: 5105}
		}
		return w.walkFiveBrothersExit(e, exit)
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

func (w *World) walkFiveBrothersExit(e *entity, goal aiWaypoint) bool {
	reason := "离开达那补给点，再选下一步"
	if e.aiActor.resident.returning {
		reason = "走五兄弟任务的原生出口，去达那补给"
	}
	return w.walkPublicResidentExit(e, goal, reason)
}

func (w *World) walkPublicResidentExit(e *entity, goal aiWaypoint, reason string) bool {
	warp, ok := w.game.WarpAt(e.floor, goal.x, goal.y)
	if !ok || warp.ToFloor != goal.exitFloor || warp.Free != "" {
		return false
	}
	r := e.aiActor.resident
	if !goal.reached(e.x, e.y) && (r.destination != goal || r.pathFloor != e.floor || r.pathX != e.x || r.pathY != e.y || len(r.path) == 0) {
		path := w.aiResidentPath(e, goal)
		if len(path) == 0 {
			return false
		}
		r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
	}
	e.aiActor.goal = reason
	w.walkAIResident(e, goal)
	return true
}
