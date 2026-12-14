package world

import (
	"sa/server/internal/activities"
)

// The old navigation programs often end at the hunting spot. Space for
// what a human does next is advice, not an extra resident travel condition.
func playerScriptRequirements(e *entity, p *activities.Script) activities.ContractRequires {
	req := p.Requirements()
	if e.aiActor != nil || p.Contract == nil {
		return req
	}
	req.InferSpace(p.Code)
	if t, ok := arrivalFor(p); ok {
		if t.pet != "" {
			req.FreePetSlots = max(1, req.FreePetSlots)
		}
		if t.item > 0 {
			req.FreeBag = max(1, req.FreeBag)
		}
	}
	return req
}

// Only travel may proceed with a full bag or pet roster. A purchase,
// collection, goal, or other native action retains its capacity checks.
func playerSpaceAdvice(e *entity, d residentTrainingDestination) bool {
	if e.aiActor != nil || d.program == nil || d.program.Goal != nil || d.script == nil || d.campaign || d.craft != nil {
		return false
	}
	for _, step := range d.script.Steps {
		switch step.Action {
		case activities.RouteWalk, activities.RouteWarp, activities.RoutePause, activities.RouteGate:
		default:
			return false
		}
	}
	return true
}

func (d residentTrainingDestination) withoutSpaceAdvice() residentTrainingDestination {
	r := *d.script
	r.MinFreeBag = 0
	d.script = &r
	return d
}
