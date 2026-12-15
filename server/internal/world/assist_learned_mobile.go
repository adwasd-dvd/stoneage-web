package world

import (
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func declaredMobileNPCPosition(npc *entity, at assistRoutePoint) bool {
	original := npc.npc
	if at == (assistRoutePoint{original.Floor, original.X, original.Y}) {
		return true
	}
	for _, section := range strings.Split(original.Arg, "EventEnd") {
		spec, found := data.ArgField(section, "NpcWarp")
		if !found {
			continue
		}
		for _, point := range strings.Split(spec, ",") {
			parts := strings.Split(point, ".")
			if len(parts) == 3 && at == (assistRoutePoint{data.Atoi(parts[0]), data.Atoi(parts[1]), data.Atoi(parts[2])}) {
				return true
			}
		}
	}
	return false
}

func (w *World) learnedExchangeNPC(route activities.Route) *entity {
	if !route.Mobile {
		return w.residentActivityNPC(route)
	}
	var found *entity
	for _, npc := range w.floors[route.Floor] {
		if npc.npc == nil || npc.hidden() || npc.npc.Function != "ExChangeMan" ||
			!slices.Contains(npc.npc.Args, "file:"+route.NPC) {
			continue
		}
		if found != nil {
			return nil
		}
		found = npc
	}
	if found == nil || !declaredMobileNPCPosition(found, assistRoutePoint{found.floor, found.x, found.y}) {
		return nil
	}
	return found
}

// Returns false when the original walk still reaches the live NPC. Otherwise
// walk to the newly validated position, or stop for an unavailable NPC.
func (w *World) stepPlayerLearnedMobile(e *entity, task *playerAssistTask, plan activities.Plan, step activities.Step,
	contact assistRoutePoint, onTrace, workflow bool) bool {
	npc := w.learnedExchangeNPC(step.Target)
	if !w.learnableActivityNPC(plan, npc) || e.floor != contact.Floor {
		w.pausePlayerAssistTask(e, "当前找不到这个任务的原生 NPC")
		return true
	}
	if chebyshev(e, npc) == 1 {
		if w.answerPlayerLearnedActivity(e, task, plan, step) && (!workflow || w.nativeActivityComplete(e, plan)) {
			w.finishPlayerAssistTask(e, "done", "原生任务步骤已完成")
		}
		return true
	}
	if onTrace && contact == (assistRoutePoint{npc.floor, npc.x, npc.y}) {
		return false
	}
	task.sendStatus(e, "running", "前往"+npc.name+"当前所在位置", false)
	route := step.Target
	route.At = activities.Point{npc.x, npc.y}
	if !route.FallbackCheckpoints {
		route.Checkpoints = nil
	}
	w.walkPlayerAssistRoute(e, task, route, aiWaypoint{x: npc.x, y: npc.y, radius: 1})
	return true
}
