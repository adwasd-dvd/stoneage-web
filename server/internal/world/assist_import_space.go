package world

import (
	"slices"
	"strings"

	"sa/server/internal/activities"
)

// The old navigation programs often end at the hunting spot. Space for
// what a human does next is advice, not an extra resident travel condition.
func playerScriptRequirements(e *entity, p *activities.Script) activities.ContractRequires {
	req := departureRequirements(e, p)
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

// The legacy Gold flight script exits immediately with a carried target.
// Otherwise it spends a ticket before enabling capture beyond a branch,
// outside the straight-line prefix checked by InferSpace.
func routeRequirements(p *activities.Script) activities.ContractRequires {
	req := p.Requirements()
	// The original contract includes every affirmative NPC branch.
	// Exclude the reply without a warp and the detour to map 60045.
	var other string
	switch p.ID {
	case "s2-36b04297da5e", "s2-36b04297da5e-2":
		other = ",LV>0&ITEM=2414"
	case "s2-e1fb0e978102", "s2-e1fb0e978102-2":
		other = ",ENDEV=83&NOWEV=174"
	}
	if other != "" {
		req.Gates = slices.Clone(req.Gates)
		for i, gate := range req.Gates {
			req.Gates[i] = strings.TrimSuffix(gate, other)
		}
	}
	return req
}

func departureRequirements(e *entity, p *activities.Script) activities.ContractRequires {
	req := routeRequirements(p)
	if p.ID == goldCaptureScriptID && (e.pets == nil || !slices.ContainsFunc(e.pets.Pets[:], func(pet *Pet) bool {
		return pet != nil && pet.Name == "斑尼迪克"
	})) {
		req.FreePetSlots = max(1, req.FreePetSlots)
	}
	return req
}
