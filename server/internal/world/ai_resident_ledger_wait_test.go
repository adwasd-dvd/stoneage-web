package world

import (
	"testing"
	"time"
)

// Compare the same resident and held answer on both sides of the
// optional rule-action gate. No wall-clock sleep or live model is needed.
func TestResidentLedgerRecoveryStep(t *testing.T) {
	for _, mode := range []string{"immediate_rules", "wait", "recall"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			var e *entity
			var before [3]int
			release := make(chan struct{})
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), release: release, reply: `{"goal":"keep"}`}
			defer close(release)
			w.Do(func() {
				w.UseAIDialogue(t.Context())
				if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Error(err)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.aiActors.nextTick = now.Add(24 * time.Hour)
				e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 633, 492)
				w.EnableResidentLedgerModel()
				w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
				e.char.Level, e.char.Gold, e.char.Points = 8, 10000, 0
				w.setResidentIntent(e, "explore", "rule")
				w.observeResidentWorkLedger(e)
				l := e.aiActor.resident.workLedger
				l.planner.queue(ledgerPlanBlocked, now)
				before = [3]int{e.floor, e.x, e.y}
				w.stepResidentLedgerPlanner(e)
			})
			select {
			case <-model.input:
			case <-time.After(time.Second):
				t.Fatal("model not called")
			}
			w.Do(func() {
				r := e.aiActor.resident
				p := &r.workLedger.planner
				q := p.pending
				if q == nil || q.waitUntil.IsZero() {
					t.Error("missing request")
					return
				}
				if mode == "immediate_rules" {
					q.waitUntil = time.Time{}
				}
				if mode == "recall" {
					r.returning = true
				}
				for range 3 {
					w.stepAIResident(e)
				}
				moved := before != [3]int{e.floor, e.x, e.y}
				t.Logf("steps=3 moved=%v pending=%v returning=%v cashDelta=%d calls=%d", moved, p.pending == q, r.returning, e.char.Gold-10000, w.aiActors.workLedgerStats.Model.Calls)
				if mode == "wait" && (moved || p.pending != q || e.char.Gold != 10000 || r.intent.Goal != "explore") {
					t.Error("unrelated rule acted while waiting")
				}
				if mode != "wait" && !moved {
					t.Error("expected ordinary movement or committed return")
				}
			})
		})
	}
}
