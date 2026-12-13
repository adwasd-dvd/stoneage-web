package world

import (
	"testing"
	"time"
)

func TestResidentLedgerExperienceRequiresBothSwitches(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		for _, tc := range []struct {
			ledger, model string
			want          bool
		}{
			{"off", "on", false}, {"shadow", "on", false}, {"on", "", false},
			{"on", "1", false}, {"on", "off", false}, {"on", "on", true},
		} {
			t.Setenv("STONEAGE_AI_LEDGER_MODEL", tc.model)
			if err := w.EnableResidentWorkLedger(tc.ledger); err != nil {
				t.Fatal(err)
			}
			if got := w.residentLedgerExperienceEnabled(); got != tc.want {
				t.Fatalf("ledger=%q model=%q: enabled=%t", tc.ledger, tc.model, got)
			}
		}
	})
}

func TestResidentLedgerExperienceMeasuresExecutionOnce(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, clock, _ := decisionResident(t, w, "")
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		r := e.aiActor.resident
		runs := map[string]int{}
		p := &residentDecisionPending{options: testOptions(100, 95, runs), diag: testDiagnosis()}
		p.options[0].experienceArea = 42
		key := residentExperienceKey{w.residentExperienceContext(e, p), residentExperienceOption(p.options[0])}
		p.options[0].run = func(*World, *entity, *residentWaitCap, time.Time) bool {
			runs[residentOptionLowerSpot]++
			e.char.Gold -= 15
			r.ledger.Spent += 3
			return true
		}
		at := *clock
		c := &r.waitCap
		if !w.executeResidentDecision(e, c, at, p, 0, "model", "") ||
			w.executeResidentDecision(e, c, at, p, 0, "model", "") {
			t.Fatal("a decision must launch only once")
		}
		stats := &w.residentDecisionStats().Experience
		if stats.Started != 1 || stats.Progressed != 0 || runs[residentOptionLowerSpot] != 1 {
			t.Fatalf("starting the action cannot prove progress: %+v", stats)
		}
		// Neither a different encounter nor a pre-existing measurement of
		// the right encounter proves advancement of the selected route.
		r.training.known = map[int]residentTrainingSample{
			43: {MeasuredAt: at.Add(5 * time.Minute), Minutes: 3, ExpRate: w.Rules.ExpRate, Spot: &residentPracticeSpot{XPPerMinute: 10}},
			42: {MeasuredAt: at, Minutes: 3, ExpRate: w.Rules.ExpRate, Spot: &residentPracticeSpot{XPPerMinute: 10}},
		}
		end := at.Add(residentDecisionOutcomeAfter)
		w.settleResidentDecision(e, end, false)
		w.settleResidentDecision(e, end, false)
		if stats.Progressed != 0 || stats.Failed != 1 || stats.GoldCost != 15 || stats.PointsSpent != 3 ||
			len(r.decision.experience.model[key].recent) != 1 {
			t.Fatalf("wrong first settlement: %+v", stats)
		}
		// A new attempt can earn credit with a true post-launch sample.
		r.decision.tried = nil
		p.executed = false
		w.executeResidentDecision(e, c, end, p, 0, "model", "")
		r.training.known[42] = residentTrainingSample{
			MeasuredAt: end.Add(5 * time.Minute), Minutes: 3, ExpRate: w.Rules.ExpRate,
			Spot: &residentPracticeSpot{XPPerMinute: 10},
		}
		w.settleResidentDecision(e, end.Add(residentDecisionOutcomeAfter), false)
		outcomes := r.decision.experience.model[key].recent
		if len(outcomes) != 2 || !outcomes[1].progressed || outcomes[1].xpPerHour != 90 {
			t.Fatalf("real battle progress was not settled: %+v", outcomes)
		}
		// A failed launch has its own outcome, including any synchronous cost.
		r.decision.tried = nil
		failed := *p
		failed.executed = false
		failed.options[0].run = func(*World, *entity, *residentWaitCap, time.Time) bool { return false }
		if w.executeResidentDecision(e, c, end.Add(residentDecisionOutcomeAfter), &failed, 0, "model", "") ||
			stats.StartFailed != 1 {
			t.Fatalf("a rejected launch was not recorded: %+v", stats)
		}
	})
}

func TestResidentLedgerExperienceNeedsComparableEvidence(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		runs := map[string]int{}
		p := &residentDecisionPending{options: testOptions(100, 95, runs), diag: testDiagnosis()}
		// Use the non-control option, whichever the current rules choose.
		control := w.residentFallbackChoice(p.options, p.diag)
		model := 1 - control
		context := w.residentExperienceContext(e, p)
		modelKey := residentExperienceKey{context, residentExperienceOption(p.options[model])}
		controlKey := residentExperienceKey{context, context.control}
		bank := r.decision.experienceFor(e)
		for n := uint64(1); n <= residentExperienceWindow; n++ {
			recordResidentExperience(bank.model, modelKey, n, residentExperienceResult{progressed: true, xpPerHour: 100, gold: 2})
		}
		if w.reuseResidentExperience(e, p) >= 0 {
			t.Fatal("model successes alone are insufficient")
		}
		for n := uint64(1); n <= residentExperienceWindow; n++ {
			recordResidentExperience(bank.control, controlKey, n, residentExperienceResult{progressed: true, xpPerHour: 90, gold: 2})
		}
		if got := w.reuseResidentExperience(e, p); got != model {
			t.Fatalf("qualified model option = %d, want %d", got, model)
		}
		changed := *p
		changed.options = []residentDecisionOption{p.options[control]}
		if w.reuseResidentExperience(e, &changed) >= 0 {
			t.Fatal("a missing candidate cannot be recycled")
		}
		changed = *p
		changed.diag.Gaps = nil
		if w.reuseResidentExperience(e, &changed) >= 0 {
			t.Fatal("a different diagnosis requires its own evidence")
		}
		for n := uint64(6); n <= 7; n++ {
			recordResidentExperience(bank.model, modelKey, n, residentExperienceResult{gold: 2})
		}
		if w.reuseResidentExperience(e, p) >= 0 {
			t.Fatal("repeated failure must return the choice to observation")
		}
		attempt := w.beginResidentExperience(e, p, p.options[model], "model", w.now())
		e.char.ID++
		w.finishResidentExperience(e, attempt, w.now(), false, true)
		if w.residentDecisionStats().Experience.StartFailed != 0 || w.reuseResidentExperience(e, p) >= 0 ||
			r.decision.experience == bank {
			t.Fatal("a previous life cannot settle or supply evidence")
		}
	})
}
