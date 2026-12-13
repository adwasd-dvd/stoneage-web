package world

import (
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const approachGuardTask = "击败通往任务目标的守卫"

func learnedGuardForStep(plan activities.Plan, step activities.Step) (learnedAssistActivity, bool) {
	route := step.Target
	if plan.Reward.SpendPet != 0 || route.Action != "battle" || route.NPC == "" || route.Mobile ||
		step.CleanEvent || route.At == (activities.Point{}) {
		return learnedAssistActivity{}, false
	}
	task := step.Task
	if slices.ContainsFunc(plan.Stage, func(stage activities.Stage) bool {
		return reviewedApproachGuard(stage, step.Phase, route.Floor, route.NPC)
	}) {
		task = approachGuardTask
	}
	return learnedAssistActivity{plan.ID, task, step.Phase, route.NPC, route.Floor, route.At}, true
}

func reviewedApproachGuard(stage activities.Stage, phase string, floor int, npc string) bool {
	return stage.Phase == phase && !stage.CleanEvent && stage.Target.Floor == floor && npc != "" && stage.Target.ApproachGuard == npc
}

func (w *World) retainResidentApproachToGuard(e *entity, plan activities.Plan, guard learnedAssistActivity) {
	travel := &e.aiActor.resident.assistTravel
	contact := assistRoutePoint{e.floor, e.x, e.y}
	if guard.Task != approachGuardTask || len(travel.trace) == 0 || travel.trace[len(travel.trace)-1].To != contact {
		return
	}
	for _, stage := range plan.Stage {
		if reviewedApproachGuard(stage, guard.Phase, guard.Floor, guard.NPC) {
			step := activities.Step{Task: stage.Title, Phase: stage.Phase, Target: stage.Target, CleanEvent: stage.CleanEvent}
			if preceding, allowed := learnedActivityForStep(plan, step); allowed && preceding.source() == travel.source {
				travel.source = learnedActionSource(guard, true)
				return
			}
		}
	}
}

func (w *World) stepPlayerLearnedApproachGuard(e *entity, task *playerAssistTask, step activities.Step, legs []learnedActivityLeg) bool {
	if e.party != nil || step.Blocked != "" || step.Target.Action != "exchange" ||
		step.Target.Floor != e.floor || step.Target.ApproachGuard == "" {
		return false
	}
	for _, leg := range legs {
		action := leg.Action
		if action.Task != approachGuardTask || action.Phase != step.Phase || action.Floor != e.floor ||
			action.NPC != step.Target.ApproachGuard || leg.GuardArrival == nil {
			continue
		}
		if at := assistTracePosition(e, leg.Trace); at >= 0 && at < len(leg.Trace) {
			w.stepPlayerLearnedTrace(e, task, leg.Trace[at:], step.Task)
			return true
		}
	}
	return false
}

func learnedActionSource(ref learnedAssistActivity, guard bool) string {
	if guard {
		return "quest-guard:" + ref.Plan + ":" + ref.Phase + ":" + ref.Task
	}
	return ref.source()
}

func learnableGuardNPC(n *entity) bool {
	if n == nil {
		return false
	}
	for _, key := range []string{"steal", "DelGold", "DelPet", "DelItem", "AddPet", "PROFESSION"} {
		if _, found := data.ArgField(n.npc.Arg, key); found {
			return false
		}
	}
	return true
}

// Run the learned step's check after the native solo battle and its win handler.
func afterLearnedSoloWin(room *battleRoom, owner *entity, guard *entity, after func()) bool {
	if room.npc != guard || len(room.members) != 1 || room.members[0] != owner {
		return false
	}
	original := room.onEnd
	room.onEnd = func(result string, members []*entity) {
		if original != nil {
			original(result, members)
		}
		if result == "win" && len(members) == 1 && members[0] == owner {
			after()
		}
	}
	return true
}

func (w *World) learnedGuardAdvanced(e *entity, plan activities.Plan, step activities.Step, from assistRoutePoint) bool {
	if step.Target.To != 0 && (e.floor != step.Target.To || from == (assistRoutePoint{e.floor, e.x, e.y})) {
		return false
	}
	if w.nativeActivityComplete(e, plan) {
		return true
	}
	next, ok := w.nativeActivityStep(e, plan)
	return ok && (next.Task != step.Task || !samePlayerAssistRoute(next.Target, step.Target))
}

func (w *World) validLearnedGuardArrival(plan activities.Plan, leg learnedActivityLeg) bool {
	arrival := *leg.GuardArrival
	floor := w.game.Floors[arrival.Floor]
	if floor == nil || !w.game.Tiles.Walkable(floor, arrival.X, arrival.Y) {
		return false
	}
	stage, approved := leg.Action.reviewedStage(plan, true)
	return approved && (stage.Target.To == 0 || arrival.Floor == stage.Target.To)
}

func (w *World) observeResidentGuardWin(e *entity, npc *entity, plan activities.Plan, step activities.Step, action learnedAssistActivity, trace []assistRouteMove) {
	if e.fight == nil || !w.validAssistTrace(trace, 1, assistTraceLimit) {
		return
	}
	from := trace[len(trace)-1].To
	afterLearnedSoloWin(e.fight.room, e, npc, func() {
		if w.learnedGuardAdvanced(e, plan, step, from) && w.validLearnedAssistActivity(trace, action, true, nil) {
			if w.publishAssistJourneyWithAction(e, learnedActionSource(action, true), trace, &action, true, nil) {
				w.publishResidentAssistFragments(e, learnedActionSource(action, true), trace)
			}
			arrival := assistRoutePoint{e.floor, e.x, e.y}
			next, _ := w.nativeActivityStep(e, plan)
			w.observeResidentLearnedWorkflow(e, plan, learnedActivityLeg{Action: action, Trace: trace, GuardArrival: &arrival}, next)
		}
	})
}

func (w *World) startPlayerLearnedGuard(e *entity, task *playerAssistTask, plan activities.Plan, step activities.Step, arrival *assistRoutePoint) {
	from := assistRoutePoint{e.floor, e.x, e.y}
	npc := w.residentActivityGuardAtContact(step.Target, false, &from)
	if !learnableGuardNPC(npc) {
		w.pausePlayerAssistTask(e, "请回到这个步骤的原生守卫身边")
		return
	}
	task.plan = plan
	task.sendStatus(e, "running", step.Task, false)
	w.answerPlayerAssistNPC(e, task, step, npc)
	if e.fight != nil && afterLearnedSoloWin(e.fight.room, e, npc, func() {
		if e.assistTask != task {
			return
		}
		if !w.learnedGuardAdvanced(e, plan, step, from) {
			w.pausePlayerAssistTask(e, "守关战已胜利，原生任务仍未推进")
			return
		}
		if arrival == nil {
			w.finishPlayerAssistTask(e, "done", "原生守关战已胜利并推进任务")
			return
		}
		if *arrival != (assistRoutePoint{e.floor, e.x, e.y}) {
			w.pausePlayerAssistTask(e, "守关已胜利，但落点与居民路线不同，请回到下一段路线")
			return
		}
		if task.state == "running" {
			task.sendStatus(e, "running", "守关已胜利，继续原生任务", false)
		}
	}) {
		return
	}
	w.pausePlayerAssistTask(e, "未能开始这个原生守关战")
}
