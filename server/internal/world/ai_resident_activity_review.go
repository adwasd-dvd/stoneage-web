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
	trans                        int
	run                          *residentScriptRun
	frame                        residentScriptFrame
	deadline                     time.Time
	sent, accepted               bool
	conditions                   reviewConditions
}

// Execution failures (e.g. an unaffordable shop offer) can leave
// Step.Blocked empty. Invalidate on changed inputs, never replay the action.
type reviewConditions struct {
	protectedHandIn        bool
	action, npc            string
	at                     activities.Point
	floor, to, item        int
	available, free, price int
	shop                   bool
}

func (w *World) activityReviewConditions(e *entity, step activities.Step) reviewConditions {
	t := step.Target
	c := reviewConditions{protectedHandIn: step.ProtectedHandIn, action: t.Action, npc: t.NPC, at: t.At, floor: t.Floor, to: t.To, item: t.Item}
	if step.Blocked != "" {
		return c
	}
	c.available = w.residentDiscretionaryGold(e)
	c.free = w.freeBagSlots(e)
	if t.Action == "buy" {
		offer := w.activityShopOffer(t)
		c.shop = offer.shop != nil
		c.price = offer.good.price
	} else if t.Action == "charm-pet" {
		c.price = w.heroPracticeCharmQuote(e)
	}
	return c
}

const activityReviewWindow = 6 * time.Minute

func (a *activityReviewTicket) sameStep(step activities.Step) bool {
	return a.planID != "" && a.task != "" && a.planID == step.PlanID && a.task == step.Task && a.phase == step.Phase
}

func (a *activityReviewTicket) live(e *entity, now time.Time) bool {
	if e.aiActor == nil || e.aiActor.entity != e {
		return false
	}
	r := e.aiActor.resident
	return r != nil && r.activityReview == a && a.life == e.char.ID && a.trans == e.char.Trans && now.Before(a.deadline) &&
		r.script == a.run && (a.run == nil || a.frame == a.run.residentScriptFrame && now.Before(a.run.expires))
}

// A parent plan can delegate to a prerequisite. Re-evaluate through
// that same parent so its routing and eligibility rules still apply.
func (a *activityReviewTicket) guideID() string {
	if a.run != nil && a.run.activityID != "" {
		return a.run.activityID
	}
	return a.planID
}

func (w *World) reviewStillCurrent(e *entity, a *activityReviewTicket) bool {
	if !a.live(e, w.now()) {
		return false
	}
	id := a.guideID()
	plan, ok := playerAssistPlan(playerQuestPrefix + id)
	if !ok || w.nativeActivityComplete(e, plan) {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	return ok && a.sameStep(step) && a.blocked == step.Blocked && a.conditions == w.activityReviewConditions(e, step)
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
	// A different step can be a regression (e.g. a lost prerequisite).
	// Require positive evidence from this exact objective, never a bag diff.
	event := step.DialogueEvent
	// Match activityReply: a phased dialogue without an override
	// uses the plan event (e.g. adult rite acceptance).
	if event == 0 && step.Phase != "" {
		event = plan.Event
	}
	started, done := event > 0 && e.eventNow(event), event > 0 && e.eventDone(event)
	item, count := step.Target.Item, 0
	if step.Target.Action == "buy" && item > 0 {
		count = w.countItem(e, item)
	}
	return func() {
		if !a.live(e, w.now()) {
			return
		}
		completed := w.nativeActivityComplete(e, plan) && plan.CompletionFloor == 0
		eventGain := event > 0 && !step.CleanEvent && !done && (e.eventDone(event) || (!started && e.eventNow(event)))
		purchased := step.Target.Action == "buy" && item > 0 && w.countItem(e, item) > count
		if completed || eventGain || purchased {
			w.aiActors.activityReviews.Advanced++
			r.activityReview = nil
		}
	}
}

// Battle rewards settle asynchronously. Reuse the same native win and
// destination checks as guard-route learning, even without a published route.
func (w *World) watchReviewedGuard(e, guard *entity, plan activities.Plan, step activities.Step, from assistRoutePoint) {
	a := e.aiActor.resident.activityReview
	if a == nil || !a.accepted || e.fight == nil || !a.live(e, w.now()) || !a.sameStep(step) || step.Target.Action != "battle" || w.nativeActivityComplete(e, plan) {
		return
	}
	// Some guard wins cross a barrier on the same floor. Require the
	// NPC's actual victory landing, not just a changed route.
	landing := assistRoutePoint{npcArgNum(guard.npc.Arg, "warpfl"), npcArgNum(guard.npc.Arg, "warpx"), npcArgNum(guard.npc.Arg, "warpy")}
	afterLearnedSoloWin(e.fight.room, e, guard, func() {
		if !a.live(e, w.now()) {
			return
		}
		if step.Target.To == 0 && !w.nativeActivityComplete(e, plan) &&
			(landing.Floor <= 0 || landing == from || landing != (assistRoutePoint{e.floor, e.x, e.y})) {
			return
		}
		if !w.learnedGuardAdvanced(e, plan, step, from) {
			return
		}
		w.aiActors.activityReviews.Advanced++
		e.aiActor.resident.activityReview = nil
	})
}
