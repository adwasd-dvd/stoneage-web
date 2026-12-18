package world

import (
	"testing"
	"time"
)

func TestResidentDecisionOpenActivity(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.aiActors.workLedger = residentLedgerOn
		e.char.Gold = 0
		r := e.aiActor.resident
		l := w.ensureResidentWorkLedger(e)
		activity := func(want string) residentDecisionOption {
			t.Helper()
			var got residentDecisionOption
			for _, o := range w.residentDecisionCandidates(e, residentTrainingDiagnosis{}, *now) {
				if o.Kind != residentOptionActivity {
					continue
				}
				if got.ID != "" {
					t.Fatalf("multiple ranked activities: %s and %s", got.ID, o.ID)
				}
				got = o
			}
			if got.ID != want {
				t.Fatalf("activity = %q, want %q", got.ID, want)
			}
			return got
		}
		const hunt, quest = "activity:forage", "activity:quest"
		first := activity(hunt)
		r.decision.tried = []string{hunt}
		activity(quest)
		until := now.Add(time.Minute)
		r.decision.unavailable = map[string]time.Time{quest: until}
		activity("")
		r.decision.tried = nil
		r.decision.unavailable = map[string]time.Time{hunt: until}
		activity(quest)
		*now = until
		activity(hunt)

		// The ledger can put the hunt on hold while a model answer is in flight.
		l.Blocked = []residentWorkBlock{{Key: "goal:forage", Reason: residentBlockItem, RetryAfter: now.Add(time.Minute)}}
		if !w.residentWorkBlocked(e, residentBid{Goal: "forage"}) {
			t.Fatal("expected active hold")
		}
		for _, next := range w.residentWaitAlternatives(e) {
			if w.residentWorkBlocked(e, next) {
				t.Fatal("blocked alternative returned", next.Goal)
			}
		}
		activity(quest)
		if first.run(w, e, &r.waitCap, *now) {
			t.Fatal("stale choice bypassed ledger")
		}
		*now = now.Add(time.Minute)
		activity(hunt)
	})
}
