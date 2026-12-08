package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
)

type learnedAssistPractice struct {
	Plan             string
	Pet, Area, Level int
	At               assistRoutePoint
}

func (p learnedAssistPractice) source() string {
	return fmt.Sprintf("quest-practice:%s:%d:%d:%d", p.Plan, p.Pet, p.Area, p.Level)
}

func (w *World) nativeLearnedPractice(plan activities.Plan, stage activities.Stage) (learnedAssistPractice, bool) {
	route := stage.Target
	if route.Action != "encounter" || route.PracticePet <= 0 || route.PracticePet != stage.Require.PetEnemy ||
		stage.Require.PetBelow <= 1 || stage.CleanEvent || w.game.Battle == nil {
		return learnedAssistPractice{}, false
	}
	area := w.game.Battle.AreaAt(route.Floor, route.At[0], route.At[1])
	if area == nil || area.Index != route.Encounter || area.ProbMax <= 0 {
		return learnedAssistPractice{}, false
	}
	return learnedAssistPractice{Plan: plan.ID, Pet: route.PracticePet, Area: area.Index, Level: stage.Require.PetBelow,
		At: assistRoutePoint{route.Floor, route.At[0], route.At[1]}}, true
}

func (w *World) reviewedLearnedPractice(plan activities.Plan, step activities.Step) (learnedAssistPractice, bool) {
	if step.Target.Action != "encounter" || step.Target.PracticePet == 0 {
		return learnedAssistPractice{}, false
	}
	for _, stage := range plan.Stage {
		if stage.Title == step.Task && stage.Target.PracticePet == step.Target.PracticePet &&
			stage.Target.Encounter == step.Target.Encounter && samePlayerAssistRoute(stage.Target, step.Target) {
			return w.nativeLearnedPractice(plan, stage)
		}
	}
	return learnedAssistPractice{}, false
}

func (w *World) validLearnedPracticeTrace(ref learnedAssistPractice, trace []assistRouteMove) bool {
	plan, ok := playerAssistPlan(playerQuestPrefix + ref.Plan)
	if !ok || !w.validAssistTrace(trace, 1, learnedWorkflowTravelLimit) || !w.validWorkflowWalkToContact(trace, ref.At) {
		return false
	}
	for _, stage := range plan.Stage {
		if native, reviewed := w.nativeLearnedPractice(plan, stage); reviewed && native == ref {
			return true
		}
	}
	return false
}

func (w *World) observeResidentLearnedPractice(e *entity, ref learnedAssistPractice) {
	fight := e.fight
	if fight == nil || (assistRoutePoint{e.floor, e.x, e.y}) != ref.At {
		return
	}
	room := fight.room
	if area := room.practiceArea; area == nil || area.Floor != ref.At.Floor || area.Index != ref.Area {
		return
	}
	slot, pet := activityPracticePet(e, ref.Pet)
	if pet == nil || slot != fight.pet || slot != e.pets.Battle || pet.Level >= ref.Level {
		return
	}
	travel := e.aiActor.resident.assistTravel
	if travel.source != ref.source() || len(travel.trace) == 0 {
		return
	}
	trace := optimizeAssistTrace(travel.trace)
	if !w.validLearnedPracticeTrace(ref, trace) {
		return
	}
	afterLearnedSoloWin(room, e, nil, func() {
		if e.party != nil || w.petAt(e, slot) != pet || pet.Level < ref.Level || pet.HP <= 0 ||
			(assistRoutePoint{e.floor, e.x, e.y}) != ref.At {
			return
		}
		w.storeAssistJourney(e, learnedAssistRoute{Source: ref.source(), Practice: &ref, Trace: trace,
			Title: fmt.Sprintf("%s · %s到 %d 级", w.assistFloorName(ref.At.Floor), pet.Name, ref.Level)})
	})
}

func (w *World) stepPlayerLearnedPractice(e *entity, task *playerAssistTask, step activities.Step) bool {
	ref, reviewed := w.reviewedLearnedPractice(task.plan, step)
	if !reviewed || e.party != nil {
		return false
	}
	bestID := ""
	var best []assistRouteMove
	for id, route := range w.learnedJourneys {
		if route.Practice == nil || *route.Practice != ref {
			continue
		}
		at := assistTracePosition(e, route.Trace)
		if at < 0 || at >= len(route.Trace) {
			continue
		}
		walk := route.Trace[at:]
		if !w.aiWalkable(e.floor, walk[0].To.X, walk[0].To.Y) {
			continue
		}
		if bestID == "" || len(walk) < len(best) || len(walk) == len(best) && id < bestID {
			bestID, best = id, walk
		}
	}
	if len(best) == 0 {
		return false
	}
	task.nextEncounter = time.Time{}
	w.stepPlayerLearnedMove(e, task, best[0], "沿居民练宠路线 · "+step.Task)
	return true
}
