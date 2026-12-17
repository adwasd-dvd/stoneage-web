package world

import (
	"time"

	"sa/server/internal/activities"
)

// Native activity reviews use the actor planner. They are not interpreter
// help requests. A later verified transition is an association, not causality.
type ActivityReviewStats struct {
	Requested uint64 `json:"requested"`
	Diagnosed uint64 `json:"diagnosed"`
	Accepted  uint64 `json:"accepted"`
	Advanced  uint64 `json:"advanced"`
}

// Private to the world loop. Never persisted or included in the model input.
type activityReviewTicket struct {
	label                        string
	planID, task, phase, blocked string
	life                         int64
	run                          *residentScriptRun
	frame                        residentScriptFrame
	deadline                     time.Time
	sent, accepted               bool
}

const activityReviewWindow = 6 * time.Minute

func (a *activityReviewTicket) sameStep(step activities.Step) bool {
	return a.planID != "" && a.task != "" && a.planID == step.PlanID && a.task == step.Task && a.phase == step.Phase
}

func (a *activityReviewTicket) live(e *entity, now time.Time) bool {
	r := e.aiActor.resident
	return r != nil && r.activityReview == a && a.life == e.char.ID && now.Before(a.deadline) &&
		r.script == a.run && (a.run == nil || a.frame == a.run.residentScriptFrame && now.Before(a.run.expires))
}

func (w *World) reviewStillCurrent(e *entity, a *activityReviewTicket) bool {
	if !a.live(e, w.now()) {
		return false
	}
	id := a.planID
	if a.run != nil && a.run.activityID != "" {
		id = a.run.activityID
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + id)
	if !ok || w.nativeActivityComplete(e, plan) {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	return ok && a.sameStep(step) && a.blocked == step.Blocked
}

// Only observe an actual native action on the blocked stage. Changes while
// waiting for the model, travel alone and a missing next route do not qualify.
func (w *World) watchActivityReview(e *entity, plan activities.Plan, step activities.Step) func() {
	r := e.aiActor.resident
	a := r.activityReview
	if a == nil || !a.sent {
		return nil
	}
	if !a.live(e, w.now()) || !a.sameStep(step) || plan.ID != a.planID {
		r.activityReview = nil
		return nil
	}
	// Movement, feather consumption and starting a fight alone are not
	// evidence of a successful transaction. Only observe synchronous handoffs.
	if !a.accepted || (step.Target.Action != "exchange" && step.Target.Action != "buy") || w.nativeActivityComplete(e, plan) {
		return nil
	}
	before := observeAssistExchange(e)
	return func() {
		if !a.live(e, w.now()) || !before.progressed(e) {
			return
		}
		if !w.nativeActivityComplete(e, plan) {
			next, ok := w.residentActivityStep(e, plan)
			if !ok || next.Task == "" || a.sameStep(next) {
				return
			}
		}
		w.aiActors.activityReviews.Advanced++
		r.activityReview = nil
	}
}
