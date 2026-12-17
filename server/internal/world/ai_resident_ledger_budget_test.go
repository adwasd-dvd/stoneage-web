package world

import (
	"testing"
	"time"
)

func TestResidentLedgerBudgetRetry(t *testing.T) {
	for _, mode := range []string{"stall", "personal", "shared", "lost", "closed", "new-gap", "ordinary", "far", "expired", "concurrent", "expired-window", "release", "reblocked", "unrelated", "occupied"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 2), reply: `{"goal":"keep"}`}
			sent := mode == "stall" || mode == "personal" || mode == "shared" || mode == "concurrent"
			w.Do(func() {
				e, clock, _ := ledgerResident(t, w, "on")
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
				w.observeResidentWorkLedger(e)
				l := e.aiActor.resident.workLedger
				p := &l.planner
				stats := &w.aiActors.workLedgerStats.Model
				b := w.aiActors.brain
				if mode != "ordinary" {
					l.Blocked = []residentWorkBlock{{Key: "goal:train", Reason: residentBlockGold, NeedGold: e.char.Gold + 1, Since: clock.Add(-2 * time.Minute), RetryAfter: clock.Add(5 * time.Minute)}}
					w.observeResidentLedgerPlanner(e, l, *clock)
				}
				due := clock.Add(12 * time.Second)
				if mode == "far" {
					due = clock.Add(31 * time.Second)
				}
				if mode == "expired-window" {
					p.until = due
				}
				fill := func(ring []time.Time, at time.Time) {
					for i := range ring {
						ring[i] = at.Add(-aiModelWindow)
					}
				}
				fill(b.planningCalls[:], clock.Add(time.Minute))
				fill(b.stallCalls[:], due)
				if mode == "shared" || mode == "ordinary" {
					fill(b.planningCalls[:], due)
					fill(b.stallCalls[:], clock.Add(time.Minute))
				}
				if mode == "personal" {
					due = clock.Add(30 * time.Second)
					fill(e.aiActor.modelCalls[:], due)
				}
				if mode == "occupied" {
					b.decisions <- struct{}{}
					if !w.residentHelpBudgetAt(e.aiActor, *clock).IsZero() {
						t.Fatal("read another line's budget")
					}
					w.stepResidentLedgerPlanner(e)
					<-b.decisions
					if stats.Calls != 0 || stats.Budget != 0 || p.events == 0 {
						t.Fatal("charged for occupied planner")
					}
					return
				}
				before, personal, exchange := b.stallCalls, e.aiActor.modelCalls, b.exchangeCalls
				w.stepResidentLedgerPlanner(e)
				if stats.Budget != 1 || stats.Calls != 0 || before != b.stallCalls || personal != e.aiActor.modelCalls || exchange != b.exchangeCalls {
					t.Fatalf("charged on wait: %+v", stats)
				}
				if mode == "ordinary" || mode == "far" || mode == "expired-window" {
					if p.events != 0 || stats.BudgetWaits != 0 {
						t.Fatal("unexpected wait")
					}
					return
				}
				if !p.next.Equal(due) || p.events != ledgerPlanBudgetRetry || stats.BudgetWaits != 1 {
					t.Fatalf("missing wait: %v %v", p.next, p.events)
				}
				*clock = due.Add(-time.Nanosecond)
				w.stepResidentLedgerPlanner(e)
				if stats.Calls != 0 || stats.Budget != 1 {
					t.Fatal("early retry")
				}
				*clock = due
				switch mode {
				case "lost":
					fill(b.stallCalls[:], due.Add(time.Second))
				case "closed":
					e.char.Gold++
				case "reblocked":
					l.Blocked[0].At = due
				case "unrelated":
					l.Blocked[0].Key = "goal:explore"
				case "release":
					l.Blocked[0].Released = due
				case "new-gap":
					l.Blocked[0].Since = due
				case "expired":
					*clock = clock.Add(time.Minute)
				case "concurrent":
					l.Blocked = nil
					p.queue(ledgerPlanCompleted, *clock)
					b.planningCalls[0] = due.Add(-aiModelWindow)
				}
				w.stepResidentLedgerPlanner(e)
				if p.events != 0 || p.budgetRetry != nil || stats.BudgetWaits != 1 || exchange != b.exchangeCalls || (stats.Calls == 1) != sent || (stats.BudgetSent == 1) != (sent && mode != "concurrent") {
					t.Fatalf("bad retry: %+v", stats)
				}
				if mode == "concurrent" && (stats.Completed != 1 || stats.Blocked != 0) {
					t.Fatal("concurrent event lost or misclassified")
				}
				if mode == "lost" && stats.Budget != 2 {
					t.Fatal("missed race")
				}
			})
			if sent && !t.Failed() {
				select {
				case input := <-model.input:
					if (len(input.LedgerPlanGaps) > 0) != (mode != "concurrent") {
						t.Fatal("wrong fresh gaps")
					}
				case <-time.After(2 * time.Second):
					t.Fatal("no model request")
				}
			}
		})
	}
}
