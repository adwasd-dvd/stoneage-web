package world

import "sa/server/internal/activities"

func (w *World) workflowEncounter(plan activities.Plan, phase string, entrance learnedWorkflowEntrance) (item, area int) {
	for _, stage := range plan.Stage {
		route := stage.Target
		if stage.Phase != phase || stage.CleanEvent || route.Action != "encounter" || route.PracticePet != 0 ||
			route.Keyword != "" || workflowEntrance(route) != entrance || w.game.Items[stage.Require.MissingItem] == nil {
			continue
		}
		if w.game.Battle != nil {
			area := w.game.Battle.AreaAt(route.Floor, route.At[0], route.At[1])
			if area != nil && area.Index == route.Encounter && area.ProbMax > 0 {
				return stage.Require.MissingItem, route.Encounter
			}
		}
	}
	return 0, 0
}

func (w *World) observeResidentWorkflowEncounter(e *entity, plan activities.Plan, step activities.Step, entrance learnedWorkflowEntrance) {
	if e.fight == nil || !residentCanLearnWorkflowTravel(e, plan, step, entrance) {
		return
	}
	item, area := w.workflowEncounter(plan, step.Phase, entrance)
	room := e.fight.room
	if item == 0 || w.hasItem(e, item) || room.practiceArea == nil || room.practiceArea.Floor != entrance.Floor ||
		room.practiceArea.Index != area {
		return
	}
	contact := assistRoutePoint{e.floor, e.x, e.y}
	travel := e.aiActor.resident.assistTravel
	var trace []assistRouteMove
	if travel.source == entrance.source(plan) && len(travel.trace) > 0 && travel.trace[len(travel.trace)-1].To == contact {
		trace = optimizeAssistTrace(travel.trace)
	}
	afterLearnedSoloWin(room, e, nil, func() {
		if !w.hasItem(e, item) || (assistRoutePoint{e.floor, e.x, e.y}) != contact || e.party != nil {
			return
		}
		next, ok := w.residentActivityStep(e, plan)
		if !ok || samePlayerAssistRoute(step.Target, next.Target) {
			return
		}
		w.recordResidentWorkflowTravel(e, plan, step, learnedWorkflowTravel{Entrance: entrance,
			Trace: trace, Contact: contact, Landing: contact, EncounterItem: item})
		e.aiActor.resident.assistTravel = residentAssistTravel{}
	})
}
