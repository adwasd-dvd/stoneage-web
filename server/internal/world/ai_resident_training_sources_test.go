package world

import (
	"encoding/json"
	"testing"
	"time"
)

func TestResidentLedgerExperienceDecisionSources(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		r := e.aiActor.resident
		run := func(source, mode string, alternative bool) {
			t.Helper()
			r.decision.tried = nil
			p := &residentDecisionPending{options: testOptions(100, 95, map[string]int{}), diag: testDiagnosis()}
			p.options[1].ID = "train_spot:other"
			p.options[1].Kind = residentOptionTrainSpot
			p.options[0].experienceArea, p.options[1].experienceArea = 42, 43
			chosen := w.residentFallbackChoice(p.options, p.diag)
			if alternative {
				chosen = 1 - chosen
			}
			if mode == "rejected" {
				p.options[chosen].run = func(*World, *entity, *residentWaitCap, time.Time) bool { return false }
			}
			if mode == "prep" {
				p.options[chosen].experienceArea = 0
				p.options[chosen].Kind = residentOptionBag
			}
			r.training.known = nil
			ok := w.executeResidentDecision(e, &r.waitCap, *now, p, chosen, source, "")
			if ok != (mode != "rejected") {
				t.Fatalf("%s unexpectedly applied=%v", mode, ok)
			}
			if !ok {
				return
			}
			a := r.decision.active.experience
			area := max(1, a.area)
			if mode == "failed" {
				a.observeDefeat(area, *now, now.Add(time.Minute))
			} else {
				if mode == "wrong" {
					area++
				}
				r.training.known = map[int]residentTrainingSample{area: {MeasuredAt: now.Add(3 * time.Minute), Minutes: 3, ExpRate: w.Rules.ExpRate, Spot: &residentPracticeSpot{XPPerMinute: 100}, Base: &residentPracticeBase{Pace: a.key.context.pace, XPPerMinute: 10}}}
			}
			*now = now.Add(residentDecisionOutcomeAfter)
			w.settleResidentDecision(e, *now, false)
			w.settleResidentDecision(e, *now, false)
		}
		run("model", "rejected", true)
		run("model", "wrong", true)
		run("model", "target", false)
		run("model", "target", true)
		run("model", "prep", false)
		run("model", "failed", true)
		run("experience", "rejected", true)
		run("experience", "target", true)
		run("fallback", "target", false)
		run("obvious", "target", false)
		run("rule", "target", false)
		stats := w.residentDecisionStats().clone()
		want := residentTrainingSources{
			Model:      residentTrainingResults{Started: 5, Rejected: 1, Observed: 1, Failed: 1, Progressed: 3, TargetProgress: 2, NonDefaultTargetProgress: 1},
			Experience: residentTrainingResults{Started: 1, Rejected: 1, Progressed: 1, TargetProgress: 1, NonDefaultTargetProgress: 1},
			Fallback:   residentTrainingResults{Started: 1, Progressed: 1, TargetProgress: 1},
			Rule:       residentTrainingResults{Started: 2, Progressed: 2, TargetProgress: 2},
		}
		if stats.TrainingBySource != want || stats.Experience.Reused != 1 || stats.Experience.Started != 9 || stats.Experience.StartFailed != 2 {
			t.Fatalf("source counters: %+v, totals: %+v", stats.TrainingBySource, stats.Experience)
		}
		buf, err := json.Marshal(stats)
		var status struct {
			BySource residentTrainingSources `json:"training_by_source"`
		}
		if err != nil || json.Unmarshal(buf, &status) != nil || status.BySource != want {
			t.Fatal("status counters lost")
		}
	})
}
