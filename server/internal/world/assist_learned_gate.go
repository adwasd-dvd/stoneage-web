package world

import (
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func learnedGateForStep(plan activities.Plan, step activities.Step) (learnedAssistActivity, bool) {
	route := step.Target
	if route.Action != "gate" || route.Keyword != "" || route.Mobile || route.To != route.Floor || step.CleanEvent {
		return learnedAssistActivity{}, false
	}
	return learnedAssistActivity{plan.ID, step.Task, step.Phase, route.NPC, route.Floor, route.At}, true
}

func (w *World) validLearnedGateLeg(plan activities.Plan, leg learnedActivityLeg) bool {
	stage, ok := leg.Action.reviewedGateStage(plan)
	if !ok || len(leg.Trace) == 0 {
		return false
	}
	entrance := workflowEntrance(stage.Target)
	n, landing := w.workflowGate(entrance)
	if n == nil || landing != *leg.GateArrival {
		return false
	}
	last := leg.Trace[len(leg.Trace)-1].To
	return w.validWorkflowGateContact(leg.Trace, entrance.Floor, last, n)
}

func (w *World) validWorkflowGateContact(trace []assistRouteMove, floor int, contact assistRoutePoint, n *entity) bool {
	if contact.Floor != floor || max(abs(contact.X-n.x), abs(contact.Y-n.y)) != 1 {
		return false
	}
	for _, move := range trace {
		if _, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); portal ||
			move.From.Floor != floor || move.Through != move.To {
			return false
		}
	}
	return true
}

func (ref learnedAssistActivity) reviewedGateStage(plan activities.Plan) (activities.Stage, bool) {
	for _, stage := range plan.Stage {
		step := activities.Step{Task: stage.Title, Phase: stage.Phase, Target: stage.Target, CleanEvent: stage.CleanEvent}
		action, valid := learnedGateForStep(plan, step)
		if valid && action == ref {
			return stage, true
		}
	}
	return activities.Stage{}, false
}

func (w *World) learnedGateForPlayer(e *entity, route activities.Route, expected assistRoutePoint) (*entity, string) {
	n, landing := w.workflowGate(workflowEntrance(route))
	if n == nil || landing != expected {
		return nil, "原生入口已变更"
	}
	free, _ := data.ArgField(n.npc.Arg, "FREE")
	if !w.passCheck(e, free) && !strings.Contains(free, "ALLFREE") {
		return nil, "当前不满足原生免费通行条件"
	}
	return n, ""
}
