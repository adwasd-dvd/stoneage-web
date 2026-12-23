package world

import (
	"fmt"

	"sa/server/internal/activities"
)

// A human can explicitly request the walking part of these quests before
// qualifying. Never pass this preview to the native action dispatcher.
func questApproachOnly(e *entity, plan activities.Plan) bool {
	if e.aiActor != nil || e.char.Level >= plan.Level {
		return false
	}
	switch plan.ID {
	case "adult-rite", "genou-cave", "ruri-cave", "shinku-cave", "hekisei-cave", "dark-cave-entry", "dark-cave-maze", "dark-cave-upper":
		return true
	}
	return false
}

type questApproach struct {
	route  activities.Route
	goal   aiWaypoint
	reason string
	ready  bool
}

func (w *World) questWalkPreview(e *entity, plan activities.Plan) questApproach {
	if reason := w.genouDepartureBlock(e, plan); reason != "" {
		return questApproach{reason: reason}
	}
	level := fmt.Sprintf("%s需要达到 %d 级", plan.Title, plan.Level)
	blocked := questApproach{reason: level + "，当前位置没有可提前步行的路段"}
	if !questApproachOnly(e, plan) || w.nativeActivityComplete(e, plan) {
		return blocked
	}
	if e.party != nil {
		return questApproach{reason: level + "，提前步行仅限单人"}
	}
	// Only remove the plan's entry filter on a private copy. The state
	// supplied to all stage requirements still has the character's real level.
	plan.Level = 0
	step, ok := w.nativeActivityStepWithSubplan(e, plan, false)
	if !ok {
		return blocked
	}
	if step.Blocked != "" {
		return questApproach{reason: level + "，" + step.Blocked}
	}
	r := step.Target
	if r.Floor != e.floor {
		return blocked
	}
	var goal aiWaypoint
	switch r.Action {
	case "walk":
		warp, ok := w.game.WarpAt(r.Floor, r.At[0], r.At[1])
		if !ok || warp.Free != "" || warp.ToFloor != r.To {
			return blocked
		}
		goal = aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To}
	case "exchange", "battle", "gate":
		npc := w.residentActivityNPC(r)
		if npc == nil {
			return blocked
		}
		goal = aiWaypoint{x: npc.x, y: npc.y, radius: 1}
		if r.Counter {
			goal = residentCounter(npc)
		}
		if goal.reached(e.x, e.y) {
			return questApproach{reason: level + "，已到达任务互动点"}
		}
	default:
		return blocked
	}
	if goal.reached(e.x, e.y) {
		return blocked
	}
	if e.assistTask == nil {
		points := questRouteWaypoints(r, goal)
		i := w.questStartWaypoint(e, r, points, goal)
		for i < len(points)-1 && points[i].reached(e.x, e.y) {
			i++
		}
		if len(w.aiResidentPath(e, points[i])) == 0 {
			return questApproach{reason: level + "，当前位置无法步行到下一处任务地点"}
		}
	}
	return questApproach{route: r, goal: goal, reason: level + "，可先步行，任务互动或消费前暂停", ready: true}
}

func (w *World) stepQuestApproach(e *entity, task *playerAssistTask) bool {
	if !task.start.StartAnyway || !questApproachOnly(e, task.plan) {
		return false
	}
	p := w.questWalkPreview(e, task.plan)
	if !p.ready {
		w.pausePlayerAssistTask(e, p.reason+"，满足条件后可继续")
		return true
	}
	task.sendStatus(e, "running", p.reason, false)
	w.walkPlayerAssistRoute(e, task, p.route, p.goal)
	return true
}

func questRouteWaypoints(route activities.Route, end aiWaypoint) []aiWaypoint {
	points := make([]aiWaypoint, 0, len(route.Checkpoints)+1)
	for _, point := range route.Checkpoints {
		radius := 2
		if route.ExactCheckpoints {
			radius = 0
		}
		points = append(points, aiWaypoint{x: point[0], y: point[1], radius: radius})
	}
	points = append(points, end)
	return points
}

// Only explicitly optional waypoints may be skipped. Probe once per
// destination, keeping required corridors and guard approaches intact.
func (w *World) questStartWaypoint(e *entity, route activities.Route, points []aiWaypoint, end aiWaypoint) int {
	if route.FallbackCheckpoints && len(points) > 1 && (end.reached(e.x, e.y) || len(w.aiResidentPath(e, end)) > 0) {
		return len(points) - 1
	}
	return nearestResidentWaypoint(points, e.x, e.y)
}
