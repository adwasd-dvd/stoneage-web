package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The Hekisei approach spans both the bandit cave and the water cave before
// the next guard fight.
const learnedWorkflowApproachLimit = 24

// Some native routes make long detours around terrain before the next entrance.
const learnedWorkflowTravelLimit = 960

type learnedWorkflowEntrance struct {
	Floor, To int
	At        activities.Point
	Action    string
	Keyword   string `json:",omitempty"`
}

type learnedWorkflowTravel struct {
	Entrance         learnedWorkflowEntrance
	Contact, Landing assistRoutePoint
	Trace            []assistRouteMove
	Feather          int  `json:",omitempty"`
	GateApproach     bool `json:",omitempty"`
	EncounterItem    int  `json:",omitempty"`
}

func workflowEntrance(route activities.Route) learnedWorkflowEntrance {
	return learnedWorkflowEntrance{Floor: route.Floor, To: route.To, At: route.At, Action: route.Action, Keyword: route.Keyword}
}

func (r learnedWorkflowEntrance) source(plan activities.Plan) string {
	return fmt.Sprintf("quest-approach:%s:%v", plan.ID, r)
}

func (r learnedWorkflowEntrance) reviewed(plan activities.Plan, phase string) bool {
	if r.Action == caveDepartureFeather {
		return phase == "accept" && (plan.ID == "genou-cave" || plan.ID == "shinku-cave" || plan.ID == "five-brothers") &&
			r.Floor != r.To && r.To == plan.StartFeather && r.Keyword == ""
	}
	if r.Action == "encounter" || r.Action == "record" || r.Action == "walk" && r.Floor == r.To {
		return slices.ContainsFunc(plan.Stage, func(stage activities.Stage) bool {
			return learnedStagePhase(plan, stage, phase) == phase && !stage.CleanEvent && stage.Target.Keyword == "" && workflowEntrance(stage.Target) == r &&
				(r.Action != "encounter" || stage.Require.MissingItem > 0 && stage.Target.PracticePet == 0 && stage.Target.Encounter > 0)
		})
	}
	if r.Floor == r.To || r.To <= 0 || r.Action != "walk" && r.Action != "gate" && r.Action != "feather" {
		return false
	}
	matches := func(route activities.Route) bool {
		return (route.Keyword == "" || route.Action == "gate") && workflowEntrance(route) == r
	}
	if slices.ContainsFunc(plan.Travel, matches) {
		return true
	}
	return slices.ContainsFunc(plan.Stage, func(stage activities.Stage) bool {
		return learnedStagePhase(plan, stage, phase) == phase && !stage.CleanEvent &&
			(matches(stage.Target) || slices.ContainsFunc(stage.Travel, matches))
	})
}

func (r learnedWorkflowTravel) start() assistRoutePoint {
	if len(r.Trace) == 0 {
		return r.Contact
	}
	return r.Trace[0].From
}

func (r learnedWorkflowTravel) startsAt(point assistRoutePoint) bool {
	return r.start() == point || r.Feather != 0 && r.Entrance.Floor == point.Floor
}

func (w *World) workflowGate(entrance learnedWorkflowEntrance) (*entity, assistRoutePoint) {
	n := w.residentActivityNPC(activities.Route{Floor: entrance.Floor, To: entrance.To, At: entrance.At, Action: "gate"})
	if n == nil || strings.Contains(n.npc.Arg, "NEWWARPMAN") {
		return nil, assistRoutePoint{}
	}
	word, hasWord := data.ArgField(n.npc.Arg, "warp_msg")
	if word != entrance.Keyword || hasWord != (entrance.Keyword != "") {
		return nil, assistRoutePoint{}
	}
	for _, effect := range []string{"NPCPOINT", "DelGold", "AddGold", "DelItem", "AddItem",
		"DelPet", "AddPet", "PROFESSION", "EvEnd", "EvNow", "Event_End", "Event_Now", "EvClr"} {
		if _, found := data.ArgField(n.npc.Arg, effect); found {
			return nil, assistRoutePoint{}
		}
	}
	arg, _ := data.ArgField(n.npc.Arg, "WARP")
	parts := strings.Split(arg, ",")
	if len(parts) != 3 {
		return nil, assistRoutePoint{}
	}
	var values [3]int
	for i, part := range parts {
		value, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, assistRoutePoint{}
		}
		values[i] = value
	}
	floor := w.game.Floors[values[0]]
	if values[0] != entrance.To || floor == nil || !w.game.Tiles.Walkable(floor, values[1], values[2]) {
		return nil, assistRoutePoint{}
	}
	return n, assistRoutePoint{values[0], values[1], values[2]}
}

func (w *World) validWorkflowTravel(plan activities.Plan, phase string, leg learnedWorkflowTravel) bool {
	r := leg.Entrance
	if len(leg.Trace) > 0 && !w.validAssistTrace(leg.Trace, 1, learnedWorkflowTravelLimit) {
		return false
	}
	if r.Action == "encounter" {
		item, area := w.workflowEncounter(plan, phase, r)
		if item == 0 || area == 0 || item != leg.EncounterItem || leg.Feather != 0 || leg.GateApproach ||
			leg.Contact != (assistRoutePoint{r.Floor, r.At[0], r.At[1]}) || leg.Landing != leg.Contact {
			return false
		}
		return w.validWorkflowWalkToContact(leg.Trace, leg.Contact)
	}
	if leg.EncounterItem != 0 {
		return false
	}
	if r.Action == "record" {
		floor := w.game.Floors[r.Floor]
		return r.reviewed(plan, phase) && !leg.GateApproach && leg.Feather == 0 && len(leg.Trace) == 0 &&
			leg.Contact.Floor == r.Floor && leg.Landing.Floor != r.Floor && floor != nil && floor.In(leg.Contact.X, leg.Contact.Y) &&
			w.validLearnedRecordPoint(leg.Landing)
	}
	if leg.GateApproach {
		reviewed := slices.ContainsFunc(plan.Stage, func(stage activities.Stage) bool {
			step := activities.Step{Phase: stage.Phase, Target: stage.Target, CleanEvent: stage.CleanEvent}
			_, ok := learnedGateForStep(plan, step)
			return ok && stage.Require.NotReachable != nil && stage.Phase == phase && workflowEntrance(stage.Target) == r
		})
		if !reviewed || leg.Feather != 0 || len(leg.Trace) == 0 || leg.Trace[len(leg.Trace)-1].To != leg.Landing {
			return false
		}
		for _, move := range leg.Trace {
			if _, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); portal ||
				move.From.Floor != r.Floor || move.Through != move.To {
				return false
			}
		}
		return true
	}
	if !r.reviewed(plan, phase) || leg.Landing.Floor != r.To {
		return false
	}
	if r.Action == "feather" || r.Action == caveDepartureFeather {
		landing, ok := w.workflowFeatherLanding(w.game.Items[leg.Feather], r.To)
		floor := w.game.Floors[leg.Contact.Floor]
		return ok && landing == leg.Landing && len(leg.Trace) == 0 && leg.Contact.Floor == r.Floor &&
			!noWarpFloors[r.Floor] && floor != nil && floor.In(leg.Contact.X, leg.Contact.Y)
	}
	if leg.Feather != 0 {
		return false
	}
	for i, move := range leg.Trace {
		if move.From.Floor != r.Floor {
			return false
		}
		if r.Action == "walk" && i == len(leg.Trace)-1 {
			continue
		}
		if _, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); portal || move.Through != move.To {
			return false
		}
	}
	if r.Action == "walk" {
		if len(leg.Trace) == 0 {
			return false
		}
		last := leg.Trace[len(leg.Trace)-1]
		return last.Through == (assistRoutePoint{r.Floor, r.At[0], r.At[1]}) && last.To == leg.Landing
	}
	n, landing := w.workflowGate(r)
	if n == nil || landing != leg.Landing || leg.Contact.Floor != r.Floor ||
		max(abs(leg.Contact.X-n.x), abs(leg.Contact.Y-n.y)) != 1 {
		return false
	}
	return len(leg.Trace) == 0 || leg.Trace[len(leg.Trace)-1].To == leg.Contact
}

func (w *World) validLearnedRecordPoint(point assistRoutePoint) bool {
	floor := w.game.Floors[point.Floor]
	if floor == nil || !floor.In(point.X, point.Y) {
		return false
	}
	for _, record := range w.game.Elders {
		if point == (assistRoutePoint{record.Floor, record.X, record.Y}) {
			return true
		}
	}
	return slices.Contains(data.Hometowns, data.Hometown{Floor: point.Floor, X: point.X, Y: point.Y})
}

func (w *World) validWorkflowWalkToContact(trace []assistRouteMove, contact assistRoutePoint) bool {
	for _, move := range trace {
		if _, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); portal ||
			move.From.Floor != contact.Floor || move.Through != move.To {
			return false
		}
	}
	return len(trace) == 0 || trace[len(trace)-1].To == contact
}

func (w *World) workflowFeatherLanding(def *data.ItemDef, destination int) (assistRoutePoint, bool) {
	if !residentTravelFeather(def) || !validAssistTicket(def, destination) {
		return assistRoutePoint{}, false
	}
	fields := strings.Fields(def.Argument)
	x, errX := strconv.Atoi(fields[2])
	y, errY := strconv.Atoi(fields[3])
	floor := w.game.Floors[destination]
	return assistRoutePoint{destination, x, y}, errX == nil && errY == nil && floor != nil && floor.In(x, y)
}

func (w *World) heldWorkflowFeather(e *entity, leg learnedWorkflowTravel) (int, *Item) {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if item := e.inv[slot]; item != nil {
			if landing, ok := w.workflowFeatherLanding(w.itemDef(item), leg.Entrance.To); ok && landing == leg.Landing {
				return slot, item
			}
		}
	}
	return -1, nil
}

const learnedWorkflowOtherApproaches = 3

func (w *World) restoreWorkflowApproaches(route *learnedAssistRoute) {
	first := route.Workflow[0]
	plan, _ := first.Action.reviewedAction(first.GuardArrival != nil)
	primary, other := route.Approach, route.OtherApproaches
	route.Approach, route.OtherApproaches = nil, nil
	for _, approach := range append([][]learnedWorkflowTravel{primary}, other...) {
		if len(approach) != 0 && w.validWorkflowApproach(plan, first.Action, approach, first.start()) {
			route.keepWorkflowApproach(approach)
		}
	}
	start := first.start()
	if len(route.Approach) != 0 {
		start = route.Approach[0].start()
	}
	route.Title = w.learnedWorkflowTitle(workflowPlanTitle(plan, first, route.Approach), start)
}

func (route *learnedAssistRoute) keepWorkflowApproach(approach []learnedWorkflowTravel) bool {
	if len(approach) == 0 {
		return false
	}
	if len(route.Approach) == 0 {
		route.Approach = approach
		return true
	}
	if sameWorkflowApproach(route.Approach, approach) {
		if workflowApproachSteps(approach) < workflowApproachSteps(route.Approach) {
			route.Approach = approach
		}
		return false
	}
	for i, saved := range route.OtherApproaches {
		if sameWorkflowApproach(saved, approach) {
			if workflowApproachSteps(approach) < workflowApproachSteps(saved) {
				route.OtherApproaches = slices.Clone(route.OtherApproaches)
				route.OtherApproaches[i] = approach
			}
			return false
		}
	}
	if len(route.OtherApproaches) >= learnedWorkflowOtherApproaches {
		return false
	}
	route.OtherApproaches = append(slices.Clone(route.OtherApproaches), approach)
	return true
}

func sameWorkflowApproach(a, b []learnedWorkflowTravel) bool {
	return a[0].startsAt(b[0].start()) && slices.EqualFunc(a, b, func(old, next learnedWorkflowTravel) bool {
		return old.Entrance == next.Entrance && old.Landing == next.Landing &&
			old.Feather == next.Feather && old.GateApproach == next.GateApproach && old.EncounterItem == next.EncounterItem
	})
}

func workflowApproachSteps(approach []learnedWorkflowTravel) int {
	steps := 0
	for _, leg := range approach {
		steps += len(leg.Trace)
	}
	return steps
}

func (w *World) validWorkflowApproach(plan activities.Plan, action learnedAssistActivity, legs []learnedWorkflowTravel, first assistRoutePoint) bool {
	if len(legs) > learnedWorkflowApproachLimit {
		return false
	}
	for i, leg := range legs {
		if !w.validWorkflowTravel(plan, action.Phase, leg) {
			return false
		}
		if i > 0 && !leg.startsAt(legs[i-1].Landing) {
			return false
		}
	}
	return len(legs) == 0 || legs[len(legs)-1].Landing == first
}

func (w *World) recordResidentWorkflowTravel(e *entity, plan activities.Plan, step activities.Step, leg learnedWorkflowTravel) {
	witness := &e.aiActor.resident.assistWorkflow
	if !w.validWorkflowTravel(plan, step.Phase, leg) {
		return
	}
	legs := witness.approach
	if witness.approachPlan != plan.ID || witness.approachPhase != step.Phase || len(legs) == learnedWorkflowApproachLimit ||
		len(legs) > 0 && !leg.startsAt(legs[len(legs)-1].Landing) {
		legs = nil
	}
	witness.approachPlan, witness.approachPhase, witness.approach = plan.ID, step.Phase, append(legs, leg)
}

func residentCanLearnWorkflowTravel(e *entity, plan activities.Plan, step activities.Step, entrance learnedWorkflowEntrance) bool {
	if e.party != nil || !entrance.reviewed(plan, step.Phase) {
		return false
	}
	if step.Phase == "accept" && !e.eventNow(plan.Event) {
		return true
	}
	return residentCanLearnWorkflowApproach(e, plan, step)
}

func residentCanLearnWorkflowApproach(e *entity, plan activities.Plan, step activities.Step) bool {
	witness := &e.aiActor.resident.assistWorkflow
	return len(witness.legs) != 0 && witness.legs[len(witness.legs)-1].Action.Plan == plan.ID &&
		(witness.nextTravel || witness.nextTask == step.Task) && witness.nextPhase == step.Phase
}

func (w *World) walkResidentWorkflowEntrance(e *entity, plan activities.Plan, step activities.Step, goal aiWaypoint) {
	entrance := workflowEntrance(step.Target)
	if !residentCanLearnWorkflowTravel(e, plan, step, entrance) {
		w.walkAIResident(e, goal)
		return
	}
	w.walkResidentAssistTravel(e, goal, entrance.source(plan), learnedWorkflowTravelLimit)
	trace := e.aiActor.resident.assistTravel.trace
	portal := assistRoutePoint{entrance.Floor, entrance.At[0], entrance.At[1]}
	if e.floor == entrance.To && len(trace) > 0 && trace[len(trace)-1].Through == portal {
		e.aiActor.resident.assistTravel = residentAssistTravel{}
		w.recordResidentWorkflowTravel(e, plan, step, learnedWorkflowTravel{Entrance: entrance,
			Trace: optimizeAssistTrace(trace), Landing: assistRoutePoint{e.floor, e.x, e.y}})
	}
}

func (route learnedAssistRoute) workflowApproachFor(trip *learnedWorkflowTravel) []learnedWorkflowTravel {
	for _, alternate := range route.OtherApproaches {
		for i := range alternate {
			if &alternate[i] == trip {
				return alternate
			}
		}
	}
	return route.Approach
}

func (w *World) playerLearnedApproach(e *entity, plan activities.Plan, route *learnedAssistRoute) (*learnedWorkflowTravel, activities.Step, int, string) {
	if e.party != nil {
		return nil, activities.Step{}, -1, ""
	}
	step, ok := w.playerActivityStep(e, plan)
	if !ok || step.Target.Action != "walk" && step.Target.Action != "gate" && step.Target.Action != "feather" && step.Target.Action != caveDepartureFeather &&
		step.Target.Action != "encounter" && step.Target.Action != "record" {
		return nil, step, -1, ""
	}
	var blocked *learnedWorkflowTravel
	blockedAt, blockedReason := -1, ""
	for _, rejoin := range []bool{false, true} {
		for i, leg := range route.Workflow {
			if leg.Action.Phase != step.Phase || rejoin && i == 0 && step.Phase == "accept" {
				continue
			}
			approaches := [][]learnedWorkflowTravel{leg.Travel}
			if i == 0 {
				approaches = append([][]learnedWorkflowTravel{route.Approach}, route.OtherApproaches...)
			}
			for _, approach := range approaches {
				entrance, at, reason := w.playerLearnedTravel(e, step, approach, rejoin)
				if entrance == nil {
					continue
				}
				if reason == "" {
					return entrance, step, at, ""
				}
				if blocked == nil {
					blocked, blockedAt, blockedReason = entrance, at, reason
				}
			}
		}
	}
	if blocked != nil {
		return blocked, step, blockedAt, blockedReason
	}
	return nil, step, -1, ""
}

func (w *World) playerLearnedTravel(e *entity, step activities.Step, travel []learnedWorkflowTravel, rejoin bool) (*learnedWorkflowTravel, int, string) {
	for i := range travel {
		leg := &travel[i]
		if leg.Entrance != workflowEntrance(step.Target) {
			continue
		}
		at := -1
		if leg.Feather != 0 || leg.Entrance.Action == "record" {
			// Native transports can be used anywhere on their origin floor.
			at = 0
		} else if len(leg.Trace) > 0 {
			at = assistTracePosition(e, leg.Trace)
		} else if leg.Contact == (assistRoutePoint{e.floor, e.x, e.y}) {
			at = 0
		}
		if at < 0 {
			start := leg.start()
			if !rejoin || start.Floor != e.floor || len(w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: start.X, y: start.Y}, 128)) == 0 {
				continue
			}
		}
		if step.Blocked != "" {
			return leg, at, step.Blocked
		}
		if leg.EncounterItem != 0 && !w.activityEncounterEnabled(e, step.Target) {
			return leg, at, "当前线路或驱魔状态禁止任务遇敌"
		}
		if leg.Entrance.Action == "record" {
			record := w.elderPos(e)
			if (assistRoutePoint{record.Floor, record.X, record.Y}) != leg.Landing {
				return leg, at, "当前角色的记录点与这条居民路线不同"
			}
		}
		if leg.Feather != 0 {
			if _, item := w.heldWorkflowFeather(e, *leg); item == nil {
				return leg, at, "缺少通往记录落点的精灵羽毛"
			}
		}
		if leg.Entrance.Action == "gate" && !leg.GateApproach {
			npc, landing := w.workflowGate(leg.Entrance)
			if npc == nil || landing != leg.Landing {
				return leg, at, "原生入口已变更"
			}
			free, _ := data.ArgField(npc.npc.Arg, "FREE")
			if !w.passCheck(e, free) && (leg.Entrance.Keyword != "" || !strings.Contains(free, "ALLFREE")) {
				return leg, at, "当前不满足原生免费通行条件"
			}
		}
		return leg, at, ""
	}
	return nil, -1, ""
}
