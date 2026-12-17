package world

import (
	"testing"
	"time"
)

func TestResidentLedgerFloorRecheck(t *testing.T) {
	for _, mode := range []string{"pending", "answered", "closed", "replaced", "expired", "level", "budget", "new event", "already solved", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			release := make(chan struct{}, 2)
			defer close(release)
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 3), release: release, reply: `{"goal":"keep"}`}
			var e *entity
			var now *time.Time
			var l *residentWorkLedger
			w.Do(func() {
				e, now, _ = ledgerResident(t, w, "on")
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
				e.char.Gold = 1000
				w.observeResidentWorkLedger(e)
				l = e.aiActor.resident.workLedger
				l.Blocked = []residentWorkBlock{{Key: "goal:train", Reason: residentBlockGold, NeedGold: 2000, Since: now.Add(-2 * time.Minute), At: *now, RetryAfter: now.Add(time.Hour)}}
				w.observeResidentLedgerPlanner(e, l, *now)
				w.stepResidentLedgerPlanner(e)
			})
			read := func() actorObservation {
				select {
				case x := <-model.input:
					return x
				case <-time.After(2 * time.Second):
					t.Fatal("missing planner input")
					return actorObservation{}
				}
			}
			first := read()
			finish := func() { release <- struct{}{}; waitActorCondition(t, w, func() bool { return !e.aiActor.planning }) }
			if mode != "pending" {
				finish()
			}
			w.Do(func() {
				w.placeOnFloor(e, fishingOutskirts, 633, 492, 0)
				if mode == "already solved" {
					e.char.Gold = 2000
				}
				if mode == "deadline" {
					*now = now.Add(residentLedgerPlanDeadline)
				}
				if w.stepResidentLedgerPlanner(e) {
					t.Error("old plan acted after crossing")
				}
			})
			if mode == "pending" {
				finish()
			}
			sent := mode == "pending" || mode == "answered" || mode == "new event"
			w.Do(func() {
				p := &l.planner
				stats := &w.aiActors.workLedgerStats.Model
				if p.pending != nil || stats.Kept != 0 || stats.Dispatched != 0 {
					t.Fatal("old reply survived")
				}
				if mode == "deadline" || mode == "already solved" {
					if p.events != 0 || stats.FloorRechecksQueued != 0 {
						t.Error("ineligible retry")
					}
					return
				}
				if stats.FloorRechecksQueued != 1 || p.events != ledgerPlanGapRetry || stats.Stale != 1 {
					t.Fatal("missing recheck")
				}
				if mode == "pending" && stats.StaleBeforeCallback.Floor != 1 || mode == "answered" && stats.StaleAfterCallback.Floor != 1 {
					t.Error("wrong callback phase")
				}
				due := p.next
				if due != now.Add(residentLedgerPlanGap) {
					t.Fatal("normal spacing lost")
				}
				*now = due.Add(-time.Nanosecond)
				w.stepResidentLedgerPlanner(e)
				if stats.Calls != 1 {
					t.Fatal("early retry")
				}
				*now = due
				e.char.Gold = 1500
				switch mode {
				case "closed":
					e.char.Gold = 2000
				case "replaced":
					l.Blocked[0].At = due
				case "expired":
					*now = p.until
				case "level":
					e.char.Level++
				case "budget":
					for i := range e.aiActor.modelCalls {
						e.aiActor.modelCalls[i] = due
					}
				case "new event":
					l.Blocked = nil
					p.queue(ledgerPlanCompleted, due)
				}
				w.stepResidentLedgerPlanner(e)
				if p.events != 0 || p.gapRetry != nil || (stats.Calls == 2) != sent || (stats.FloorRechecksSent == 1) != (sent && mode != "new event") || stats.BudgetSent != 0 {
					t.Errorf("bad recheck: %+v", stats)
				}
				if mode == "budget" && stats.Budget != 1 {
					t.Error("bypassed actor budget")
				}
				if mode == "new event" && stats.Completed != 1 {
					t.Error("lost independent event")
				}
			})
			if !sent || t.Failed() {
				return
			}
			fresh := read()
			if fresh.Map == first.Map || fresh.Gold != 1500 {
				t.Fatal("did not refresh location and balance")
			}
			if mode != "new event" && (len(fresh.LedgerPlanFacts.GoldGaps) != 1 || fresh.LedgerPlanFacts.GoldGaps[0].Shortfall != 500) {
				t.Error("stale shortfall")
			}
			finish()
			w.Do(func() {
				w.placeOnFloor(e, fishingVillage, 91, 90, 0)
				w.stepResidentLedgerPlanner(e)
				if l.planner.events != 0 || w.aiActors.workLedgerStats.Model.Calls != 2 {
					t.Fatal("second move created a retry loop")
				}
			})
		})
	}
}
