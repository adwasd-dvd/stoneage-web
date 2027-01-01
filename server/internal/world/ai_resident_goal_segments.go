package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// residentGoalMinutes bounds one goal segment a resident starts. The plan
// layer chooses again after it ends or is handed back.
const residentGoalMinutes = 45

// residentGoalRetry keeps a resident on its own loop for a while after the
// shared executor refused or handed back the same work.
const residentGoalRetry = 20 * time.Minute

// EnableResidentGoalSegments sends residents' training on native routes and
// their Lv.1 captures through the shared assist executor as goal segments
// (#532, #530 stage 4). Without it the resident-only loops run as before.
// Call after loading the roster, before starting World.Run.
func (w *World) EnableResidentGoalSegments() {
	if w.aiActors != nil {
		w.aiActors.goalSegments = true
	}
}

// residentGoalCondition is what a resident trains for at a route: a battle
// pet that lags the character by more than five levels catches up first,
// otherwise the character gains a level.
func (w *World) residentGoalCondition(e *entity) activities.GoalCondition {
	if pet := w.petAt(e, e.pets.Battle); pet != nil && pet.Level < e.char.Level-5 {
		return activities.GoalCondition{PetBelowChar: 5, Minutes: residentGoalMinutes}
	}
	return activities.GoalCondition{Gain: 1, Minutes: residentGoalMinutes}
}

func (w *World) residentGoalSegmentsReady(e *entity, id string) bool {
	r, now := e.aiActor.resident, w.now()
	return w.aiActors.goalSegments && r.sharedAssist == nil && e.assistTask == nil && e.party == nil &&
		r.script == nil && r.supportRoute == "" && !now.Before(r.sharedGoalRetry) &&
		!(r.sharedAssistHandback.id == id && now.Sub(r.sharedAssistHandback.at) < residentGoalRetry)
}

// The shared executor rechecks MinFreeBag after every step. Leaving
// the fishing island with exactly that many slots can strand a resident
// after buying the pass or collecting the herb. Count only missing supplies
// on the initial approach; a landing must not pay for an earlier leg again.
func (w *World) residentTrainingDepartureSlots(e *entity, d residentTrainingDestination) int {
	route := d.script
	need := route.MinFreeBag
	if route.Approach != "namida-entry" || e.floor != fishingOutskirts || e.aiActor.resident.downGuard.probe != nil || !w.residentGoalSegmentsReady(e, route.ID) {
		return need
	}
	for _, step := range route.Steps {
		switch step.Action {
		case activities.RouteBuy:
			if !w.hasItem(e, step.Item) {
				need++
			}
		case activities.RouteCollect:
			if w.needsRouteHerb(e, step) {
				need++
			}
		}
	}
	return need
}

// startResidentGoalTraining hands a training route the resident chose to the
// shared executor, as the human panel runs it. It reports false when the
// resident's own route loop should go on.
func (w *World) startResidentGoalTraining(e *entity, d residentTrainingDestination) bool {
	if e.aiActor.resident.downGuard.probe != nil || d.script == nil || d.campaign || playerAssistTransport(d) || !w.residentGoalSegmentsReady(e, d.script.ID) {
		return false
	}
	if _, ok := w.playerTrainingDestination(d.script.ID); !ok {
		return false
	}
	goal := w.residentGoalCondition(e)
	command := proto.AssistTaskControl{ID: d.script.ID, ConfirmTicket: true}
	if !w.startResidentSharedGoal(e, command, d.name, &goal) {
		e.aiActor.resident.sharedGoalRetry = w.now().Add(residentGoalRetry)
		return false
	}
	if tr := e.assistTask.training; tr != nil && d.script.ID == fordeSouthTrainingRoute && e.floor == d.floor {
		tr.dailySTWEligible = true
	}
	w.noteLedgerTrainingRoute(e, d.script.ID)
	w.pauseResidentTraining(e)
	w.recordAIProfile(e.aiActor, "目标段开始", d.name+" · "+goal.Describe())
	return true
}

// startResidentGoalCapture runs a Lv.1 capture the resident chose at a
// public capture spot through the shared executor's capture task.
func (w *World) startResidentGoalCapture(e *entity, anchor aiWaypoint, name string) bool {
	for _, spot := range babyHuntSpots {
		if spot.floor != e.floor || spot.x != anchor.x || spot.y != anchor.y {
			continue
		}
		id := spot.assistID()
		if !w.residentGoalSegmentsReady(e, id) {
			return false
		}
		command := proto.AssistTaskControl{ID: id, ConfirmItems: captureNeeds[spot.temp]}
		if !w.startResidentSharedGoal(e, command, "抓 Lv.1 "+name, nil) {
			e.aiActor.resident.sharedGoalRetry = w.now().Add(residentGoalRetry)
			return false
		}
		w.pauseResidentTraining(e)
		w.recordAIProfile(e.aiActor, "抓宠计划", "寻找 Lv.1 "+name+" · 共用辅助")
		return true
	}
	return false
}
