package world

import (
	"testing"
	"time"
)

func TestResidentLedgerExperienceRequiresBothSwitches(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		decisionResident(t, w, "")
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
		if stats.Progressed != 0 || stats.Failed != 0 || stats.Observed != 1 || stats.GoldCost != 15 || stats.PointsSpent != 3 ||
			len(r.decision.experience.model[key].recent) != 0 {
			t.Fatalf("wrong first settlement: %+v", stats)
		}
		// A new attempt can earn credit with a true post-launch sample.
		r.decision.tried = nil
		p.executed = false
		w.executeResidentDecision(e, c, end, p, 0, "model", "")
		r.training.known[42] = residentTrainingSample{
			MeasuredAt: end.Add(5 * time.Minute), Minutes: 3, ExpRate: w.Rules.ExpRate,
			Spot: &residentPracticeSpot{XPPerMinute: 10}, Base: &residentPracticeBase{XPPerMinute: 10, Pace: key.context.pace},
		}
		w.settleResidentDecision(e, end.Add(residentDecisionOutcomeAfter), false)
		outcomes := r.decision.experience.model[key].recent
		if len(outcomes) != 1 || !outcomes[0].progressed || outcomes[0].xpPerHour != 90 {
			t.Fatalf("real battle progress was not settled: %+v", outcomes)
		}
		// A failed launch has its own outcome, including any synchronous cost.
		r.decision.tried = nil
		failed := *p
		failed.executed = false
		failed.options[0].run = func(*World, *entity, *residentWaitCap, time.Time) bool { return false }
		if w.executeResidentDecision(e, c, end.Add(residentDecisionOutcomeAfter), &failed, 0, "model", "") ||
			stats.StartFailed != 1 || len(r.decision.experience.model[key].recent) != 1 {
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
		if w.reuseResidentExperience(e, p, context) >= 0 {
			t.Fatal("model successes alone are insufficient")
		}
		for n := uint64(1); n <= residentExperienceWindow; n++ {
			recordResidentExperience(bank.control, controlKey, n, residentExperienceResult{progressed: true, xpPerHour: 90, gold: 2})
		}
		if got := w.reuseResidentExperience(e, p, context); got != model {
			t.Fatalf("qualified model option = %d, want %d", got, model)
		}
		bank.next = residentExperienceWindow
		if !w.decideResidentTraining(e, &r.waitCap, w.now(), p.diag, p.options, -1) ||
			runs[p.options[model].ID] != 1 || w.residentDecisionStats().Experience.Reused != 1 ||
			w.residentDecisionStats().ModelCalls != 0 {
			t.Fatal("a qualified choice should run through the normal decision path without a model call")
		}
		changed := *p
		changed.options = []residentDecisionOption{p.options[control]}
		if w.reuseResidentExperience(e, &changed, w.residentExperienceContext(e, &changed)) >= 0 {
			t.Fatal("a missing candidate cannot be recycled")
		}
		changed = *p
		changed.diag.Gaps = nil
		if w.reuseResidentExperience(e, &changed, w.residentExperienceContext(e, &changed)) >= 0 {
			t.Fatal("a different diagnosis requires its own evidence")
		}
		for n := uint64(6); n <= 7; n++ {
			recordResidentExperience(bank.model, modelKey, n, residentExperienceResult{gold: 2})
		}
		if w.reuseResidentExperience(e, p, context) >= 0 {
			t.Fatal("repeated failure must return the choice to observation")
		}
		attempt := w.beginResidentExperience(e, p, p.options[model], "model", w.now())
		e.char.ID++
		w.finishResidentExperience(e, attempt, w.now(), false, true)
		if w.residentDecisionStats().Experience.StartFailed != 0 || w.reuseResidentExperience(e, p, context) >= 0 ||
			r.decision.experience == bank {
			t.Fatal("a previous life cannot settle or supply evidence")
		}
	})
}

func TestResidentLedgerExperienceDiscardsPreviousLifeReply(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, clock, _ := decisionResident(t, w, "")
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		r := e.aiActor.resident
		runs := map[string]int{}
		p := &residentDecisionPending{started: *clock, replied: true, repliedAt: *clock,
			reply: actorDecision{Goal: residentOptionLowerSpot}, options: testOptions(100, 95, runs),
			diag: testDiagnosis(), experienceLife: residentExperienceLifeOf(e)}
		p.experienceContext = w.residentExperienceContext(e, p)
		r.decision.pending = p
		e.char.ID++
		if w.continueResidentDecision(e, &r.waitCap, *clock) || r.decision.pending != nil || len(runs) != 0 {
			t.Fatal("a prior-life reply must be discarded before running an option")
		}
	})
}

func TestResidentLedgerExperienceUsesTrainingBase(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, clock, _ := decisionResident(t, w, "")
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		p := &residentDecisionPending{options: testOptions(100, 95, map[string]int{}), diag: testDiagnosis()}
		control := w.residentFallbackChoice(p.options, p.diag)
		model := 1 - control
		ctx := w.residentExperienceContext(e, p)
		speed := w.residentIdleSpeed(*clock)
		bank := e.aiActor.resident.decision.experienceFor(e)
		key := residentExperienceKey{ctx, residentExperienceOption(p.options[model])}
		settle := func(which int, source string, base *residentPracticeBase, paid float64) {
			a := w.beginResidentExperience(e, p, p.options[which], source, *clock)
			spot := &residentPracticeSpot{XPPerMinute: paid}
			e.aiActor.resident.training.known = map[int]residentTrainingSample{
				max(1, a.area): {MeasuredAt: clock.Add(5 * time.Minute), Minutes: 3, ExpRate: w.Rules.ExpRate, Spot: spot, Base: base},
			}
			*clock = clock.Add(residentDecisionOutcomeAfter)
			w.finishResidentExperience(e, a, *clock, true, true)
			if spot.XPPerMinute != paid {
				t.Fatal("changed actual payout")
			}
		}
		normal := &residentPracticeBase{Pace: speed, XPPerMinute: 10}
		weaker := &residentPracticeBase{Pace: speed, XPPerMinute: 9}
		for range residentExperienceWindow {
			settle(control, "rule", normal, 10)
			settle(model, "model", weaker, 90)
		}
		if w.reuseResidentExperience(e, p, ctx) >= 0 {
			t.Error("tenfold payout promoted a weaker route")
		}
		for range residentExperienceWindow {
			settle(model, "model", normal, 100)
		}
		if bank.model[key].totals().xp != bank.control[residentExperienceKey{ctx, ctx.control}].totals().xp || w.reuseResidentExperience(e, p, ctx) != model {
			t.Error("same underlying XP must be comparable at 1x and 10x")
		}
		stats := &w.residentDecisionStats().Experience
		before := *stats
		previous := bank.model[key].last
		for _, base := range []*residentPracticeBase{nil, {XPPerMinute: 10}, {Pace: speed + 1, XPPerMinute: 10}, {Pace: speed}} {
			settle(model, "model", base, 100)
		}
		// Same endpoint speed does not make a mixed interval comparable.
		oldPace := w.residentPace
		w.residentPace = &residentPacing{hostLimit: speed, forumChanged: clock.Add(time.Minute)}
		settle(model, "model", normal, 100)
		w.residentPace = &residentPacing{hostLimit: speed + 1}
		changed := w.residentExperienceContext(e, p)
		if changed.pace == ctx.pace || w.reuseResidentExperience(e, p, changed) >= 0 {
			t.Error("reused history at another pace")
		}
		w.residentPace = oldPace
		if stats.Observed != before.Observed+5 || stats.Failed != before.Failed || bank.model[key].last != previous {
			t.Error("incomparable samples should only be observed")
		}
	})
}

func TestResidentLedgerExperiencePracticeReceipts(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, clock, _ := decisionResident(t, w, "")
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		p := &residentDecisionPending{options: testOptions(100, 95, map[string]int{}), diag: testDiagnosis()}
		p.options[0].experienceArea = 42
		r := e.aiActor.resident
		r.training.known = nil
		stats := &w.residentDecisionStats().Experience
		for _, mode := range []string{"no contact", "wrong place", "early", "late", "defeat", "replaced", "mixed", "wrong pace"} {
			at := *clock
			end := at.Add(residentDecisionOutcomeAfter)
			a := w.beginResidentExperience(e, p, p.options[0], "model", at)
			before := *stats
			switch mode {
			case "wrong place":
				a.observeDefeat(43, at, end)
			case "early":
				a.observeDefeat(42, at.Add(-time.Second), end)
			case "late":
				a.observeDefeat(42, at, end.Add(time.Second))
			case "defeat":
				a.observeDefeat(42, at, end)
			case "mixed", "replaced", "wrong pace":
				sample := residentTrainingSample{MeasuredAt: at.Add(3 * time.Minute), Minutes: 3, ExpRate: w.Rules.ExpRate, Spot: &residentPracticeSpot{XPPerMinute: 100}, Base: &residentPracticeBase{Pace: a.key.context.pace, XPPerMinute: 10}}
				if mode == "wrong pace" {
					sample.Base.Pace++
				}
				a.observeSample(42, sample)
				a.observeSample(42, sample)
				if mode == "mixed" {
					a.observeDefeat(42, at, end)
				}
			}
			*clock = end
			w.finishResidentExperience(e, a, end, true, true)
			w.finishResidentExperience(e, a, end, true, true)
			switch mode {
			case "defeat":
				before.Failed++
			case "replaced":
				before.Progressed++
			default:
				before.Observed++
			}
			if *stats != before {
				t.Fatalf("%s got %+v want %+v", mode, *stats, before)
			}
			series := a.bank.model[a.key].recent
			if mode == "wrong pace" && (len(series) != 2 || series[0].progressed || series[1].xpPerHour != 90) {
				t.Fatalf("bad comparison data %+v", series)
			}
		}
	})
}

func TestResidentLedgerExperienceSurvivesReplacedArea(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, game := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 1, true)
		w.EnableAIResidentExpeditions()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		e := residents[0]
		e.char.Level = 13
		r := e.aiActor.resident
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		p := &residentDecisionPending{options: testOptions(100, 95, map[string]int{}), diag: testDiagnosis()}
		p.options[0].experienceArea = area.Index
		if !w.executeResidentDecision(e, &r.waitCap, *now, p, 0, "model", "") {
			t.Fatal("not started")
		}
		attempt := r.decision.active.experience
		trial := &r.training
		trial.area, trial.floor = area.Index, e.floor
		trial.begin(*now)
		trial.spot = &residentPracticeSpot{X: e.x, Y: e.y, PartySize: 1, Monsters: []string{"乌力"}}
		trial.spotXP, trial.exp = 6000, 6000
		trial.forumYield.xp = 600
		trial.forumYield.bounds.observe(e.char.Level, w.residentIdleSpeed(*now))
		trial.outcome = residentTrainingScore{Experience: 30, Wins: 6}
		*now = now.Add(3 * time.Minute)
		w.settleResidentTraining(e, trial)
		trial.known[area.Index] = residentTrainingSample{Shared: true}
		*now = r.decision.active.measureAt
		w.settleResidentDecision(e, *now, false)
		results := attempt.bank.model[attempt.key].recent
		if len(results) != 1 || !results[0].progressed || results[0].xpPerHour != 1800 {
			t.Fatalf("lost base practice receipt: %+v", results)
		}
	})
}

func TestResidentLedgerExperienceRejectedReplacement(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, clock, _ := decisionResident(t, w, "")
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		r := e.aiActor.resident
		e.char.Gold = 1000
		p := &residentDecisionPending{options: testOptions(100, 95, map[string]int{}), diag: testDiagnosis()}
		p.options[0].experienceArea = 42
		at := *clock
		if !w.executeResidentDecision(e, &r.waitCap, at, p, 0, "model", "") {
			t.Fatal("first decision failed")
		}
		a := r.decision.active.experience
		e.char.Gold -= 11
		r.ledger.Spent += 2
		next := &residentDecisionPending{options: testOptions(100, 95, map[string]int{}), diag: testDiagnosis()}
		next.options[1].run = func(*World, *entity, *residentWaitCap, time.Time) bool {
			e.char.Gold -= 7
			r.ledger.Spent += 3
			return false
		}
		*clock = at.Add(residentDecisionHold)
		if w.executeResidentDecision(e, &r.waitCap, *clock, next, 1, "rule", "") {
			t.Fatal("replacement unexpectedly applied")
		}
		stats := w.residentDecisionStats()
		if r.decision.active == nil || r.decision.active.experience != a || a.number == 0 || stats.Experience.Observed != 0 {
			t.Fatal("rejected replacement discarded the original training evidence")
		}
		a.observeSample(42, residentTrainingSample{MeasuredAt: clock.Add(3 * time.Minute), Minutes: 3, ExpRate: w.Rules.ExpRate, Spot: &residentPracticeSpot{XPPerMinute: 100}, Base: &residentPracticeBase{Pace: a.key.context.pace, XPPerMinute: 10}})
		*clock = at.Add(residentDecisionOutcomeAfter)
		w.settleResidentDecision(e, *clock, false)
		hist := a.bank.model[a.key].recent
		if len(hist) != 1 || !hist[0].progressed || hist[0].gold != 11 || hist[0].points != 2 || stats.Experience.GoldCost != 18 || stats.Experience.PointsSpent != 5 || stats.TrainingBySource.Model.TargetProgress != 1 || stats.TrainingBySource.Rule.Rejected != 1 {
			t.Fatalf("incorrect attribution after rejection: %+v %+v", hist, stats.Experience)
		}
	})
}
