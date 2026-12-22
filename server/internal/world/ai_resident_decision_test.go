package world

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// residentDecisionModel is a deterministic model: it records each request
// and answers with a fixed reply.
type residentDecisionModel struct {
	reply    string
	requests chan loreRequest
}

func (m residentDecisionModel) Reply(ctx context.Context, instructions, input string) (string, error) {
	ReportDialogueTokenUsage(ctx, 240, 32)
	m.requests <- loreRequest{instructions, input}
	return m.reply, nil
}

// decisionResident is the wait-cap fixture with the decision point enabled
// and, optionally, a model that answers reply.
func decisionResident(t *testing.T, w *World, reply string) (*entity, *time.Time, chan loreRequest) {
	t.Helper()
	e, now, _ := waitCapResident(t, w, false)
	var requests chan loreRequest
	if reply != "" {
		requests = make(chan loreRequest, 4)
		w.UseAIActorBrain(NewAIDialogue(residentDecisionModel{reply, requests}, 300, "", "").NewActorBrain())
	}
	w.EnableResidentDecisionPoint()
	w.EnableResidentDangerRetry() // off in production; its tests keep running
	e.char.Level = 60
	return e, now, requests
}

func decisionEvents(e *entity, kind string) []aiActorMilestone {
	var events []aiActorMilestone
	for _, event := range e.aiActor.history {
		if event.Kind == kind && event.Decision != nil {
			events = append(events, event)
		}
	}
	return events
}

// testOptions are two options whose actions only count their runs.
func testOptions(gainA, gainB float64, runs map[string]int) []residentDecisionOption {
	run := func(id string) func(*World, *entity, *residentWaitCap, time.Time) bool {
		return func(*World, *entity, *residentWaitCap, time.Time) bool { runs[id]++; return true }
	}
	return []residentDecisionOption{
		{ID: residentOptionLowerSpot, Kind: residentOptionLowerSpot, Label: "低一档", GainPerHour: gainA, Risk: "low", Source: "measured", run: run(residentOptionLowerSpot)},
		{ID: residentOptionPetTrain, Kind: residentOptionPetTrain, Fixes: residentGapPet, Label: "练宠", GainPerHour: gainB, Risk: "low", Source: "estimate", run: run(residentOptionPetTrain)},
	}
}

func testDiagnosis() residentTrainingDiagnosis {
	return residentTrainingDiagnosis{Reason: residentVillageWait, Level: 60,
		Gaps: []residentGapCount{{Gap: residentGapPet, Spots: 3}, {Gap: residentGapRoute, Spots: 2}}}
}

func equipBasicGear(t *testing.T, w *World, e *entity) {
	t.Helper()
	// Item 0 is a real starter axe, not a missing slot.
	arm, body := -1, -1
	for id, def := range w.game.Items {
		switch data.EquipSlot(def.Type) {
		case data.SlotArm:
			if (arm < 0 || id < arm) && w.canEquip(e, &Item{ID: id}, data.SlotArm) == nil {
				arm = id
			}
		case data.SlotBody:
			if (body < 0 || id < body) && w.canEquip(e, &Item{ID: id}, data.SlotBody) == nil {
				body = id
			}
		}
	}
	if arm < 0 || body < 0 {
		t.Errorf("missing basic gear in test data: arm=%d body=%d", arm, body)
		return
	}
	e.inv[data.SlotArm], e.inv[data.SlotBody] = w.newItem(w.game.Items[arm]), w.newItem(w.game.Items[body])
}

func hasCheck(d residentTrainingDiagnosis, check, gap string) bool {
	for _, f := range d.Resident {
		if f.Check == check && f.Gap == gap {
			return true
		}
	}
	for _, spot := range d.Spots {
		for _, f := range spot.Failures {
			if f.Check == check && f.Gap == gap {
				return true
			}
		}
	}
	return false
}

func TestResidentDecisionDiagnosisNamesEachGap(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		pet := e.pets.Pets[e.pets.Battle]
		if pet == nil {
			t.Skip("the fixture resident has no battle pet")
		}
		cases := []struct {
			name, check, gap string
			setup            func()
		}{
			{"weak pet", residentCheckPetLevel, residentGapPet, func() {}},
			{"weak character", residentCheckRouteLevel, residentGapChar, func() {}},
			{"gear", residentCheckGear, residentGapGear, func() {}},
			{"supplies", residentCheckSupplies, residentGapSupplies, func() { e.char.HP = 1 }},
			{"bag", residentCheckBag, residentGapBag, func() {
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					e.inv[i] = w.newItem(w.game.Items[2517])
				}
			}},
			{"loyalty", residentCheckLoyalty, residentGapLoyalty, func() { pet.Level, e.char.Charm = 60, 0 }},
			{"danger", residentCheckDanger, residentGapChar, func() {
				pet.Level, pet.HP = 60, w.petMaxHP(pet)
				area := w.trainingTransportArea(trainingTransportStops[9]) // 伊甸大陆南方原野
				if area == nil {
					t.Skip("missing the Eden training area")
				}
				e.aiActor.resident.training.known[area.Index] = residentTrainingSample{
					UnsafeUntil: now.Add(time.Hour), UnsafeLevel: 60, UnsafeParty: 1}
			}},
			{"route", residentCheckReach, residentGapRoute, func() {
				w.placeOnFloor(e, 5000, 45, 53, e.dir) // 福尔德村, no feather, record point elsewhere
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				e.aiActor.resident.training.known = map[int]residentTrainingSample{}
				tc.setup()
				d := w.diagnoseResidentTraining(e, residentVillageWait)
				if !d.hasGap(tc.gap) || !hasCheck(d, tc.check, tc.gap) {
					t.Fatalf("expected check %s → gap %s, got gaps %v resident %+v", tc.check, tc.gap, d.Gaps, d.Resident)
				}
			})
		}
		// Basic gear removes the gear gap.
		w.placeOnFloor(e, fishingVillage, 91, 90, e.dir)
		equipBasicGear(t, w, e)
		if d := w.diagnoseResidentTraining(e, residentVillageWait); d.hasGap(residentGapGear) {
			t.Fatalf("equipped resident still reports a gear gap: %+v", d.Resident)
		}
	})
}

func TestResidentDecisionRuleDominantPicksWithoutTheModel(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, requests := decisionResident(t, w, `{"goal":"pet_train","reason":"x"}`)
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), testOptions(200, 60, runs), -1)
		if runs[residentOptionLowerSpot] != 1 || runs[residentOptionPetTrain] != 0 || r.decision.pending != nil {
			t.Fatalf("the dominant option should run at once: %v", runs)
		}
		stats := w.aiActors.decisions
		if stats.Rule != 1 || stats.ModelCalls != 0 || len(requests) != 0 || stats.ByKind[residentOptionLowerSpot] != 1 {
			t.Fatalf("a dominant option must not call the model: %+v", stats)
		}
		events := decisionEvents(e, "练级决策")
		if len(events) != 1 || events[0].Decision.Source != "rule" || events[0].Decision.Chosen != residentOptionLowerSpot ||
			len(events[0].Decision.Options) != 2 || len(events[0].Decision.Gaps) != 2 {
			t.Fatalf("the decision should be a structured history event: %+v", events)
		}
		// It feeds the ladder: the episode is escalated, the ladder's lower-tier
		// remedy stays on, and the option counts as tried.
		if r.waitCap.stage != residentWaitRemedy || w.aiActors.waitEscalations.Episodes != 1 ||
			!slices.Equal(r.waitCap.remedies, []string{"改用低一档练级区", "决策：低一档"}) || !(*now).Before(r.waitCap.lowerTierUntil) {
			t.Fatalf("the decision should feed the wait cap: %+v", r.waitCap)
		}
	})
	if got, want := residentDecisionChoiceDominance(100, 95), false; got != want {
		t.Fatal("close options must not dominate")
	}
}

func residentDecisionChoiceDominance(a, b float64) bool {
	_, dominant := residentRuleChoice(testOptions(a, b, map[string]int{}))
	return dominant
}

func TestResidentDecisionAsksTheModelWhenOptionsAreClose(t *testing.T) {
	w, _, _ := setup(t)
	var e *entity
	var requests chan loreRequest
	runs := map[string]int{}
	w.Do(func() {
		var now *time.Time
		e, now, requests = decisionResident(t, w, `{"goal":"pet_train","reason":"性格偏好养宠，两者收益接近"}`)
		e.aiActor.resident.disposition.Personality = residentPersonality{MBTI: "ISFJ"}
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), testOptions(100, 95, runs), -1)
		if e.aiActor.resident.decision.pending == nil || len(runs) != 0 || w.aiActors.decisions.ModelCalls != 1 {
			t.Fatalf("close options should wait for the model: %v %+v", runs, w.aiActors.decisions)
		}
	})
	select {
	case request := <-requests:
		for _, want := range []string{`"decision"`, `"gainPerHour"`, `"pet_train"`, `"diagnosis"`, `"ISFJ"`} {
			if !strings.Contains(request.input, want) {
				t.Fatalf("model input misses %s", want)
			}
		}
		if !strings.Contains(request.instructions, "options 的 id") {
			t.Fatal("the model must be told to choose an option id")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the model was not asked")
	}
	waitActorCondition(t, w, func() bool {
		p := e.aiActor.resident.decision.pending
		return p != nil && p.replied
	})
	w.Do(func() {
		r := e.aiActor.resident
		if handled, _ := w.stepResidentTrainingDecision(e, &r.waitCap, w.now()); !handled {
			t.Fatal("the decision point should own the step while a reply is pending")
		}
		stats := w.aiActors.decisions
		if runs[residentOptionPetTrain] != 1 || stats.Model != 1 || stats.ModelMetered != 1 ||
			stats.InputTokens != 240 || stats.OutputTokens != 32 || r.decision.pending != nil {
			t.Fatalf("the model's valid choice should run and be metered: %v %+v", runs, stats)
		}
		events := decisionEvents(e, "练级决策")
		if len(events) != 1 || events[0].Decision.Source != "model" || !strings.Contains(events[0].Text, "性格偏好养宠") {
			t.Fatalf("the model's reason should be recorded: %+v", events)
		}
	})
}

func TestResidentDecisionFallsBackOnInvalidModelOutput(t *testing.T) {
	for _, reply := range []string{`{"goal":"buy_dragon","reason":"编造的动作"}`, `不是 JSON`} {
		w, _, _ := setup(t)
		var e *entity
		var requests chan loreRequest
		runs := map[string]int{}
		w.Do(func() {
			var now *time.Time
			e, now, requests = decisionResident(t, w, reply)
			w.stepResidentWaitCap(e)
			*now = now.Add(residentWaitRemedyAfter)
			w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), testOptions(100, 95, runs), -1)
		})
		<-requests
		waitActorCondition(t, w, func() bool {
			p := e.aiActor.resident.decision.pending
			return p != nil && p.replied
		})
		w.Do(func() {
			w.stepResidentTrainingDecision(e, &e.aiActor.resident.waitCap, w.now())
			stats := w.aiActors.decisions
			if runs[residentOptionLowerSpot] != 1 || stats.ModelInvalid != 1 || stats.Fallback != 1 || stats.Model != 0 ||
				stats.MeteredReplies != (residentMeteredReplies{Invalid: 1}) {
				t.Fatalf("reply %q: an invalid choice should fall back to the rule's best: %v %+v", reply, runs, stats)
			}
			if events := decisionEvents(e, "练级决策"); len(events) != 1 || events[0].Decision.Fallback != "invalid" {
				t.Fatalf("the fallback cause should be recorded: %+v", events)
			}
		})
	}
}

func TestResidentDecisionFallsBackWhenTheBudgetIsSpent(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, requests := decisionResident(t, w, `{"goal":"pet_train","reason":"x"}`)
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		fillModelBudget(w.aiActors.brain, *now)
		runs := map[string]int{}
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), testOptions(100, 95, runs), -1)
		stats := w.aiActors.decisions
		if runs[residentOptionLowerSpot] != 1 || stats.ModelBudget != 1 || stats.ModelCalls != 0 || len(requests) != 0 ||
			stats.ModelMetered != 0 || stats.MeteredReplies != (residentMeteredReplies{}) ||
			e.aiActor.resident.decision.pending != nil {
			t.Fatalf("a spent budget should fall back at once: %v %+v", runs, stats)
		}
	})
	// Without any model the rules decide too.
	w2, _, _ := setup(t)
	w2.Do(func() {
		e, now, _ := decisionResident(t, w2, "")
		w2.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		w2.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), testOptions(100, 95, runs), -1)
		if stats := w2.aiActors.decisions; runs[residentOptionLowerSpot] != 1 || stats.ModelUnavailable != 1 || stats.Fallback != 1 {
			t.Fatalf("without a model the rules should decide: %v %+v", runs, stats)
		}
	})
}

func TestResidentDecisionRecordsTheOutcomeAndLearns(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		e.char.Exp = 0
		w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), testOptions(200, 60, runs), -1)
		if r.decision.active == nil || r.decision.active.kind != residentOptionLowerSpot {
			t.Fatalf("the executed choice should be measured: %+v", r.decision)
		}
		// Twenty minutes and half a level later: 150% per hour.
		e.char.Exp = w.game.Battle.NextLevelExp(e.char.Level) / 2
		r.training.points += 30
		// A separate base receipt yields only 15 score points.
		r.decision.active.observePractice(max(1, r.decision.active.area), *now, now.Add(3*time.Minute), &residentPracticeBase{Pace: w.residentIdleSpeed(*now), Score: 5, XPPerMinute: 10})
		*now = now.Add(residentDecisionOutcomeAfter - time.Minute)
		w.settleResidentDecision(e, *now, false)
		if r.decision.active == nil {
			t.Fatal("the outcome must wait for its window")
		}
		*now = now.Add(time.Minute)
		w.settleResidentDecision(e, *now, false)
		stat := w.aiActors.decisions.Outcomes[residentOptionLowerSpot]
		if r.decision.active != nil || stat.Count != 1 || stat.XPPerHour <= 0 ||
			stat.LevelPercentPerHour < 145 || stat.LevelPercentPerHour > 155 || stat.ScorePerHour != 90 {
			t.Fatalf("the outcome should record XP, level and score per hour: %+v", stat)
		}
		events := decisionEvents(e, "练级决策结果")
		if len(events) != 1 || events[0].Decision.Outcome == nil || events[0].Decision.Outcome.Minutes != 20 {
			t.Fatalf("the outcome should be a structured history event: %+v", events)
		}
		// The next estimate of the same kind blends in what happened.
		opt := residentDecisionOption{Kind: residentOptionLowerSpot, GainPerHour: 10}
		w.applyResidentDecisionLearning(&opt)
		if opt.Source != "learned" || opt.GainPerHour != 27.5 || opt.XPPerHour != 90 {
			t.Fatalf("learning should blend the prior with comparable practice: %+v", opt)
		}
		activity := residentDecisionOption{Kind: residentOptionActivity, GainPerHour: 10}
		w.applyResidentDecisionLearning(&activity)
		if activity.Source == "learned" {
			t.Fatal("non-training activities keep their ranking value")
		}
	})
}

func TestResidentDecisionWaitsForTheLadderUnlessAFixIsObvious(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		if w.fishingTrainingTransport() == nil {
			t.Skip("missing the fishing village training transport")
		}
		r := e.aiActor.resident
		r.circuit = &fishingCircuit
		e.char.Gold = 5000
		equipBasicGear(t, w, e)
		pet := e.pets.Pets[e.pets.Battle]
		pet.Level = 60
		// A Lv.60 pet with Lv.60 stats: the fixture pet's own stats are
		// from a low level, which the pet quality check (#610) flags.
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 1_000_000, 1_000_000, 1_000_000, 1_000_000
		pet.HP = w.petMaxHP(pet)
		r.nextPetQuest = now.Add(time.Hour)
		// Hurt: every spot the transport reaches needs HP first.
		e.char.HP = 1
		d := w.diagnoseResidentTraining(e, residentVillageWait)
		opts := w.residentDecisionOptions(e, d)
		if i := residentObviousFix(d, opts); i < 0 || opts[i].Kind != residentOptionClinic {
			t.Fatalf("a hurt but otherwise ready resident has one obvious fix: gaps %v resident %+v spots %+v", d.Gaps, d.Resident, d.Spots)
		}
		w.stepResidentWaitCap(e)
		*now = now.Add(30 * time.Second)
		w.stepResidentWaitCap(e)
		if w.aiActors.decisions.Decisions != 0 {
			t.Fatal("even an obvious fix waits for one recheck")
		}
		*now = now.Add(residentDecisionObviousAfter)
		w.stepResidentWaitCap(e)
		stats := w.aiActors.decisions
		if stats.Obvious != 1 || stats.ByKind[residentOptionClinic] != 1 || !r.returning {
			t.Fatalf("the obvious fix should fire before the remedy rung: %+v", stats)
		}
		// Healthy again, the resident can ride the transport to a fitting
		// spot (taken early too: TestResidentDecisionTakesAFreedTrainingSpotEarly).
		e.char.HP, r.returning = -1, false
		d = w.diagnoseResidentTraining(e, residentVillageWait)
		opts = w.residentDecisionOptions(e, d)
		found := false
		for _, opt := range opts {
			found = found || opt.Kind == residentOptionTrainSpot && strings.Contains(opt.Label, "练级传送员")
		}
		if !found {
			t.Fatalf("a fitting transport stop should be an option: %+v", opts)
		}
	})
}

func TestResidentDecisionTakesARemoteResidentBackToTheHub(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		r.training.gateLayover = false
		w.placeOnFloor(e, 5000, 45, 53, e.dir)
		stranded := residentStallAttempt{Direction: "就近找练级点", Result: "以 85 步为上限，未找到同时通过可达、经验和安全检查的点"}
		r.nextPetQuest = now.Add(time.Hour)
		// Stranded: the record point is not in the hub and there is no feather.
		home := w.elderPos(e)
		if home.Floor == r.circuit.villageFloor || home.Floor == r.circuit.homeFloor {
			e.char.Elder = -1
			e.char.Hometown = -1
			// The circuit is shared package data: change a copy only.
			circuit := *r.circuit
			circuit.homeFloor = -2
			r.circuit = &circuit
		}
		d := w.diagnoseResidentTraining(e, residentTrainingRouteStall)
		if !d.Remote || !hasCheck(d, residentCheckReach, residentGapRoute) {
			t.Fatalf("a stranded remote resident should report the missing way back: %+v", d.Resident)
		}
		for _, opt := range w.residentDecisionOptions(e, d) {
			if opt.Kind == residentOptionHubTravel {
				t.Fatal("no hub trip without a way back")
			}
		}
		// A feather to the resident's village opens the trip back.
		feather := 0
		for id, def := range w.game.Items {
			if !residentTravelFeather(def) || def.UseFunc != "ITEM_useWarp" {
				continue
			}
			if p := strings.Fields(def.Argument); len(p) >= 4 && data.Atoi(p[1]) == r.circuit.villageFloor && (feather == 0 || id < feather) {
				feather = id
			}
		}
		if feather == 0 {
			t.Skip("no feather to the resident's village")
		}
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[feather])
		d = w.diagnoseResidentTraining(e, residentTrainingRouteStall)
		var hub residentDecisionOption
		for _, opt := range w.residentDecisionOptions(e, d) {
			if opt.Kind == residentOptionHubTravel {
				hub = opt
			}
		}
		if hub.ID == "" || hub.GainPerHour <= 0 || hasCheck(d, residentCheckReach, residentGapRoute) && !d.hasGap(residentGapRoute) {
			t.Fatalf("a remote resident with a feather should be offered the hub trip: %+v", hub)
		}
		// Run through the ladder: the trip is the obvious fix when the route is
		// the only gap, otherwise one option among close ones; either way the
		// decision point acts for a remote resident.
		w.noteResidentStall(e, residentTrainingRouteStall, stranded)
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		r.waitCap.seen = now.Add(-time.Minute)
		w.noteResidentStall(e, residentTrainingRouteStall, stranded)
		w.stepResidentWaitCap(e)
		if w.aiActors.decisions.Decisions != 1 {
			t.Fatalf("the decision point should act for the remote wait: %+v", w.aiActors.decisions)
		}
		// Without a model the fallback prefers the trip that leads back to
		// training, and the feather takes the resident home.
		if events := decisionEvents(e, "练级决策"); len(events) != 1 || events[0].Decision.Kind != residentOptionHubTravel ||
			e.floor != r.circuit.villageFloor {
			t.Fatalf("the hub trip should take the resident home, now on floor %d: %+v", e.floor, events)
		}
	})
}

func TestResidentDecisionRetriesSoonWhenTheChoiceCannotRun(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		opts := testOptions(200, 60, map[string]int{})
		opts[0].run = func(*World, *entity, *residentWaitCap, time.Time) bool { return false }
		w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), opts, -1)
		if r.decision.active != nil || !r.decision.next.Equal(now.Add(residentWaitRemedyGap)) ||
			w.aiActors.decisions.NotApplied != 1 || len(r.decision.tried) != 1 {
			t.Fatalf("a choice that cannot run should not be measured and should be retried soon: %+v", r.decision)
		}
		if events := decisionEvents(e, "练级决策"); len(events) != 1 || !events[0].Decision.NotApplied {
			t.Fatalf("the failed choice should be marked: %+v", events)
		}
	})
}

// heldDecisionModel answers only when released, so a test can move the game
// clock between the request and the reply.
type heldDecisionModel struct {
	reply    string
	requests chan struct{}
	release  chan struct{}
}

func (m heldDecisionModel) Reply(ctx context.Context, _, _ string) (string, error) {
	m.requests <- struct{}{}
	<-m.release
	ReportDialogueTokenUsage(ctx, 100, 10)
	return m.reply, nil
}

func TestResidentDecisionJudgesTheModelDeadlineWhenTheReplyArrives(t *testing.T) {
	for _, tc := range []struct {
		name string
		// replyAfter is the game time between the request and the reply;
		// resumeAfter when the resident next runs the ladder.
		replyAfter, resumeAfter  time.Duration
		late, timeoutBeforeReply bool
	}{
		{"on time, resident busy afterwards", 5 * time.Second, 5 * time.Minute, false, false},
		{"late while the resident was busy", residentDecisionModelTimeout + time.Second, 5 * time.Minute, true, false},
		{"timeout before delivery", residentDecisionModelTimeout, 5 * time.Minute, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			model := heldDecisionModel{`{"goal":"pet_train","reason":"按时回复"}`, make(chan struct{}, 1), make(chan struct{})}
			var e *entity
			var now time.Time
			runs := map[string]int{}
			w.Do(func() {
				var clock *time.Time
				e, clock, _ = decisionResident(t, w, "")
				w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
				w.stepResidentWaitCap(e)
				*clock = clock.Add(residentWaitRemedyAfter)
				now = *clock
				w.now = func() time.Time { return now }
				w.decideResidentTraining(e, &e.aiActor.resident.waitCap, now, testDiagnosis(), testOptions(100, 95, runs), -1)
			})
			<-model.requests
			w.Do(func() {
				now = now.Add(tc.replyAfter)
				if tc.timeoutBeforeReply {
					w.stepResidentTrainingDecision(e, &e.aiActor.resident.waitCap, now)
				}
			})
			close(model.release)
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				r := e.aiActor.resident
				now = now.Add(tc.resumeAfter)
				w.stepResidentTrainingDecision(e, &r.waitCap, now)
				w.stepResidentTrainingDecision(e, &r.waitCap, now.Add(time.Second))
				stats := w.aiActors.decisions
				if tc.late {
					if runs[residentOptionLowerSpot] != 1 || runs[residentOptionPetTrain] != 0 ||
						stats.ModelTimeout != 1 || stats.Fallback != 1 || stats.Model != 0 {
						t.Fatalf("a late reply must run the rule fallback exactly once: %v %+v", runs, stats)
					}
				} else if runs[residentOptionPetTrain] != 1 || runs[residentOptionLowerSpot] != 0 ||
					stats.Model != 1 || stats.ModelTimeout != 0 {
					t.Fatalf("an on-time reply should still run after the resident was busy: %v %+v", runs, stats)
				}
				want := residentMeteredReplies{Applied: 1}
				if tc.timeoutBeforeReply {
					want = residentMeteredReplies{StaleAtCallback: 1}
				} else if tc.late {
					want = residentMeteredReplies{Late: 1}
				}
				if r.decision.pending != nil || stats.Decisions != 1 || stats.ModelMetered != 1 || stats.MeteredReplies != want {
					t.Fatalf("one decision per request: %+v", stats)
				}
			})
		})
	}
}

func TestResidentDecisionKeepsMeasuringWhenAReplacementCannotRun(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		e.char.Exp = 0
		runs := map[string]int{}
		w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), testOptions(200, 60, runs), -1)
		first := r.decision.active
		// At minute 10 the hold ends and a replacement is chosen, but it
		// cannot run: the first sample keeps going.
		*now = now.Add(residentDecisionHold)
		failing := testOptions(200, 60, runs)[1:]
		failing[0].run = func(*World, *entity, *residentWaitCap, time.Time) bool { return false }
		w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), failing, -1)
		if r.decision.active != first || len(decisionEvents(e, "练级决策结果")) != 0 ||
			len(w.aiActors.decisions.Outcomes) != 0 || w.aiActors.decisions.PartialOutcomes != 0 {
			t.Fatalf("a replacement that cannot run must leave the running sample alone: %+v", w.aiActors.decisions)
		}
		e.char.Exp = 100
		*now = now.Add(residentDecisionOutcomeAfter - residentDecisionHold)
		w.settleResidentDecision(e, *now, false)
		if stat := w.aiActors.decisions.Outcomes[residentOptionLowerSpot]; stat.Count != 1 || r.decision.active != nil {
			t.Fatalf("the first sample should settle at its full window: %+v", w.aiActors.decisions.Outcomes)
		}
		if events := decisionEvents(e, "练级决策结果"); len(events) != 1 || events[0].Decision.Outcome.Minutes != 20 ||
			events[0].Decision.Outcome.Partial {
			t.Fatalf("one full 20-minute sample: %+v", events)
		}

		// A replacement that runs ends the current sample early: it is
		// recorded as partial and kept out of the learning mean.
		w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), testOptions(60, 200, runs)[1:], -1)
		*now = now.Add(residentDecisionHold)
		w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), testOptions(200, 60, runs)[:1], -1)
		stats := w.aiActors.decisions
		events := decisionEvents(e, "练级决策结果")
		if stats.PartialOutcomes != 1 || stats.Outcomes[residentOptionPetTrain].Count != 0 ||
			len(events) != 2 || !events[1].Decision.Outcome.Partial || events[1].Decision.Outcome.Minutes != 10 {
			t.Fatalf("an early-ended sample must be marked partial and not learned: %+v %+v", stats, events)
		}
	})
}

// decisionSupportFixture is the village variant of the support assembly
// fixture: a resident whose departure needs two helpers, and two helpers in
// reach whose combined support covers it.
func decisionSupportFixture(t *testing.T, w *World) (*entity, [2]*entity) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.EnableResidentDecisionPoint()
	w.RecordAIHistory = true
	roster := w.aiActors.profiles[aiCompanionProfiles:]
	r := roster[0].resident
	exit := r.circuit.leaveVillage[r.doorOffset]
	e := w.placeAIActor(roster[0], r.circuit.villageFloor, exit.x-2, exit.y)
	var next [2]*entity
	for i := range next {
		for dx := -4; dx <= 1 && next[i] == nil; dx++ {
			x, y := e.x+dx+i, e.y-2-i
			if w.aiWalkable(e.floor, x, y) && len(w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: x, y: y, radius: 1}, 12)) > 0 {
				next[i] = w.placeAIActor(roster[i+1], e.floor, x, y)
			}
		}
		if next[i] == nil {
			t.Fatal("no helper could walk to the village rendezvous")
		}
	}
	now := w.now()
	w.now = func() time.Time { return now }
	for _, p := range []*entity{e, next[0], next[1]} {
		p.char.Level, p.char.HP, p.char.Gold, p.char.Charm = 53, -1, 2000, 100
		p.char.Vital, p.char.Str, p.char.Tgh, p.char.Dex = 100, 150, 120, 100
		p.setEventDone(4)
		p.noenemy = 1
		p.aiActor.resident.intent = residentIntent{}
		pet := w.petAt(p, p.pets.Battle)
		pet.Level, pet.VariableAI = 45, 10000
		pet.HP = w.petMaxHP(pet)
		p.pets.Ride = -1
	}
	previous := w.residentTrainingLoadout(e)
	r.training.known = map[int]residentTrainingSample{
		996:    {UnsafeLoadout: &previous, UnsafeUntil: now.Add(time.Hour)},
		-31401: {UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 5},
	}
	return e, next
}

func hasOption(opts []residentDecisionOption, kind string) bool {
	return slices.ContainsFunc(opts, func(o residentDecisionOption) bool { return o.Kind == kind })
}

func TestResidentDecisionOffersOnlyOptionsThatCanRunNow(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, helpers := decisionSupportFixture(t, w)
		now := w.now()
		d := residentTrainingDiagnosis{Reason: residentVillageWait, Level: e.char.Level,
			Gaps: []residentGapCount{{Gap: residentGapChar, Spots: 3}, {Gap: residentGapRoute, Spots: 3}}}
		if !w.residentSupportAssemblyJoinable(e) || !hasOption(w.residentDecisionCandidates(e, d, now), residentOptionParty) {
			t.Fatal("two matching helpers in reach should open the party option")
		}
		// A helper that cannot be asked leaves no joinable party: the option
		// is not offered, rather than picked and found unable to run.
		helpers[1].fs &^= fsTell
		if hasOption(w.residentDecisionCandidates(e, d, now), residentOptionParty) {
			t.Fatal("a party nobody can join must not be offered")
		}
		helpers[1].fs |= fsTell

		// Pet food: offered only with food in the bag or a shop in reach.
		pet := w.petAt(e, e.pets.Battle)
		pet.VariableAI = -5000
		if p, _ := w.residentPetNeedingFood(e); p == nil {
			t.Fatal("the low-loyalty pet should need food")
		} else {
			for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
				e.inv[slot] = nil
			}
			e.char.Gold = 0
			if hasOption(w.residentDecisionOptions(e, residentTrainingDiagnosis{Level: e.char.Level,
				Gaps: []residentGapCount{{Gap: residentGapLoyalty, Spots: 3}}}), residentOptionPetLoyalty) {
				t.Fatal("pet food the resident cannot get must not be offered")
			}
		}
		pet.VariableAI = 10000

		// An option that still fails to run is not offered to the resident
		// again for a while, even in a new wait episode.
		w.stepResidentWaitCap(e)
		c := &e.aiActor.resident.waitCap
		c.reason, c.since = residentVillageWait, now
		dp := &e.aiActor.resident.decision
		dp.episode = c.since
		opts := w.residentDecisionCandidates(e, d, now)
		i := slices.IndexFunc(opts, func(o residentDecisionOption) bool { return o.Kind == residentOptionParty })
		opts[i].run = func(*World, *entity, *residentWaitCap, time.Time) bool { return false }
		pending := &residentDecisionPending{started: now, options: opts, diag: d}
		if w.executeResidentDecision(e, c, now, pending, i, "rule", "") {
			t.Fatal("the failing option should report it did not run")
		}
		dp.tried, dp.episode = nil, now.Add(time.Minute)
		if hasOption(w.residentDecisionCandidates(e, d, now.Add(5*time.Minute)), residentOptionParty) {
			t.Fatal("an option that could not run should rest before it is offered again")
		}
		if !hasOption(w.residentDecisionCandidates(e, d, now.Add(residentDecisionUnavailableFor)), residentOptionParty) {
			t.Fatal("the option should be offered again once its rest is over")
		}
	})
}

func TestResidentDecisionFallbackKeepsTheResidentFighting(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, requests := decisionResident(t, w, `{"goal":"activity:freight","reason":"x"}`)
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		fillModelBudget(w.aiActors.brain, *now)
		runs := map[string]int{}
		run := func(id string) func(*World, *entity, *residentWaitCap, time.Time) bool {
			return func(*World, *entity, *residentWaitCap, time.Time) bool { runs[id]++; return true }
		}
		opts := func() []residentDecisionOption {
			return []residentDecisionOption{
				{ID: "activity:freight", Kind: residentOptionActivity, Label: "运货", GainPerHour: 300, run: run("activity:freight")},
				{ID: residentOptionPetClinic, Kind: residentOptionPetClinic, Label: "宠物诊所", GainPerHour: 280, run: run(residentOptionPetClinic)},
				{ID: residentOptionLowerSpot, Kind: residentOptionLowerSpot, Label: "低一档", GainPerHour: 60, XPPerHour: 3000, run: run(residentOptionLowerSpot)},
				{ID: residentOptionTrainSpot, Kind: residentOptionTrainSpot, Label: "适级", GainPerHour: 50, XPPerHour: 1000, run: run(residentOptionTrainSpot)},
			}
		}
		// With the budget spent, the fallback ignores the higher non-combat
		// gains and keeps the resident fighting, at the best expected XP.
		d := testDiagnosis()
		if got := opts()[w.residentFallbackChoice(opts(), d)].ID; got != residentOptionLowerSpot {
			t.Fatalf("fallback should prefer the best combat option by XP, got %s", got)
		}
		// Learned outcomes count: the train spot has realized far more XP.
		w.aiActors.decisions.Outcomes = map[string]ResidentDecisionOutcomeStat{residentOptionTrainSpot: {Count: 2, XPPerHour: 90000}}
		if got := opts()[w.residentFallbackChoice(opts(), d)].ID; got != residentOptionLowerSpot {
			t.Fatal("personal payout changed fallback")
		}
		w.aiActors.trainingReturns = map[trainingReturnKey]trainingReturn{
			{residentOptionTrainSpot, w.residentIdleSpeed(*now)}: {count: 2, xpPerHour: 9000},
		}
		e.aiActor.resident.waitCap.stage = residentWaitRetry
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, d, opts(), -1)
		stats := w.aiActors.decisions
		if runs[residentOptionTrainSpot] != 1 || len(runs) != 1 || stats.ModelBudget != 1 || stats.ModelCalls != 0 || len(requests) != 0 {
			t.Fatalf("the budget fallback should run the learned best combat option: %v %+v", runs, stats)
		}
		// When the diagnosis says fighting is unsafe, recovery goes first.
		unsafe := d
		unsafe.Gaps = append(slices.Clone(d.Gaps), residentGapCount{Gap: residentGapSupplies, Spots: 3})
		if got := opts()[w.residentFallbackChoice(opts(), unsafe)].ID; got != residentOptionPetClinic {
			t.Fatalf("unsafe combat should send the resident to recover first, got %s", got)
		}
		// With no combat option the best non-combat one is used.
		if got := opts()[:1][w.residentFallbackChoice(opts()[:1], d)].ID; got != "activity:freight" {
			t.Fatalf("without combat options the fallback should still act, got %s", got)
		}
	})
}

func TestResidentDecisionStaysOutWhileTheResidentHasAPlan(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		r.decision.pending = &residentDecisionPending{started: *now, options: testOptions(100, 95, map[string]int{})}
		for name, plan := range map[string]func(bool){
			"clinic trip": func(on bool) { r.returning = on },
			"native route": func(on bool) {
				r.nativeRouteID = ""
				if on {
					r.nativeRouteID = "test-route"
				}
			},
			"pet practice": func(on bool) {
				r.practicePet = nil
				if on {
					r.practicePet = w.petAt(e, e.pets.Battle)
				}
			},
		} {
			plan(true)
			if handled, _ := w.stepResidentTrainingDecision(e, &r.waitCap, *now); handled || r.decision.pending != nil ||
				w.aiActors.decisions.Decisions != 0 {
				t.Fatalf("the decision point must stay out during a %s: %+v", name, w.aiActors.decisions)
			}
			plan(false)
		}
		if w.residentDecisionHasPlan(e) {
			t.Fatal("an idle waiting resident has no plan")
		}
	})
}

func TestResidentDecisionDropsTheQuestionWhenAnAssistIntervenes(t *testing.T) {
	w, _, _ := setup(t)
	model := heldDecisionModel{`{"goal":"pet_train","reason":"旧回复"}`, make(chan struct{}, 1), make(chan struct{})}
	var e *entity
	var now time.Time
	runs := map[string]int{}
	w.Do(func() {
		var clock *time.Time
		e, clock, _ = decisionResident(t, w, "")
		w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
		w.stepResidentWaitCap(e)
		*clock = clock.Add(residentWaitRemedyAfter)
		now = *clock
		w.now = func() time.Time { return now }
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, now, testDiagnosis(), testOptions(100, 95, runs), -1)
	})
	<-model.requests
	w.Do(func() {
		if p := e.aiActor.resident.decision.pending; p == nil || !p.asked {
			t.Fatal("the question should be in flight")
		}
		// An assist starts; the resident loop still reaches the wait cap,
		// which steps aside for it.
		e.assistTask = &playerAssistTask{}
		if w.stepResidentWaitCap(e) {
			t.Fatal("the wait cap must step aside during an assist")
		}
		now = now.Add(5 * time.Second)
	})
	// The reply arrives on time, while the assist runs.
	close(model.release)
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		r := e.aiActor.resident
		if p := r.decision.pending; p != nil {
			t.Fatalf("the question should have been dropped for the assist: %+v", p)
		}
		// The assist ends within the same wait episode.
		e.assistTask = nil
		now = now.Add(time.Minute)
		w.stepResidentWaitCap(e)
		w.stepResidentWaitCap(e)
		if runs[residentOptionPetTrain] != 0 || w.aiActors.decisions.Model != 0 {
			t.Fatalf("the reply to a dropped question must not run after the assist: %v %+v", runs, w.aiActors.decisions)
		}
	})
}

func TestResidentDecisionKeepsOutliersOutOfLearning(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		measure := func(gain func()) residentDecisionOutcome {
			t.Helper()
			r.decision.tried = nil
			e.char.Exp = 0
			w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), testOptions(200, 60, runs), -1)
			gain()
			*now = now.Add(residentDecisionOutcomeAfter)
			w.settleResidentDecision(e, *now, false)
			events := decisionEvents(e, "练级决策结果")
			return *events[len(events)-1].Decision.Outcome
		}
		// Several levels in one window: the wait ended and ordinary
		// training (here an accelerated idle server) earned them.
		if o := measure(func() { e.char.Level += 5 }); !o.Outlier {
			t.Fatalf("a five-level window must be an outlier: %+v", o)
		}
		// A quest reward inside one level: far above any training rate.
		if o := measure(func() { e.char.Exp = w.game.Battle.NextLevelExp(e.char.Level) * 9 / 10 }); !o.Outlier || o.LevelPercentPerHour < 200 {
			t.Fatalf("a quest-sized jump must be an outlier: %+v", o)
		}
		stats := w.aiActors.decisions
		if stats.OutlierOutcomes != 2 || stats.Outcomes[residentOptionLowerSpot].Count != 0 {
			t.Fatalf("outliers are recorded but not learned: %+v", stats)
		}
		opt := residentDecisionOption{Kind: residentOptionLowerSpot, GainPerHour: 10, XPPerHour: 500}
		w.applyResidentDecisionLearning(&opt)
		if opt.Source == "learned" || w.residentExpectedXP(opt) != 500 {
			t.Fatalf("the ranking must not see the outliers: %+v", opt)
		}
		// An ordinary window is learned.
		if o := measure(func() { e.char.Exp = w.game.Battle.NextLevelExp(e.char.Level) / 5 }); o.Outlier {
			t.Fatalf("a fifth of a level in 20 minutes is ordinary: %+v", o)
		}
		if w.aiActors.decisions.Outcomes[residentOptionLowerSpot].Count != 1 {
			t.Fatalf("the ordinary window should be learned: %+v", w.aiActors.decisions)
		}
	})
}

func TestResidentDecisionOffersPetCatchOnlyWithAReachableCatch(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		r.nextPetQuest = w.now().Add(time.Hour)
		// Above the backup-recruitment band, with the capture script loaded
		// and idle: the old offer only needed the script to be idle.
		e.char.Level = 65
		if w.aiActors.scripts == nil {
			w.aiActors.scripts = map[string]*activities.Script{}
		}
		w.aiActors.scripts[residentCaptureScript.ID] = &residentCaptureScript
		d := residentTrainingDiagnosis{Level: e.char.Level, Gaps: []residentGapCount{{Gap: residentGapPet, Spots: 3}}}
		_, hunt := w.residentBabyHuntOffer(e, 1)
		if !w.residentCaptureScriptReady(e) || hunt != "" || w.residentCanRecruitBackup(e) {
			t.Skipf("fixture: script %v hunt %q backup %v", w.residentCaptureScriptReady(e), hunt, w.residentCanRecruitBackup(e))
		}
		// The capture script being idle is not a catch: without a Lv.1 spot
		// in reach or a backup to recruit, the option is not offered.
		if hasOption(w.residentDecisionOptions(e, d), residentOptionPetCatch) || w.residentPetCatchReady(e) {
			t.Fatal("pet catch must not be offered without a reachable catch")
		}
	})
}

func TestResidentDecisionRetriesAStaleDangerReportOnlyWhenReady(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		probe := w.residentDecisionProbe(e)
		// An area on the outskirts the resident can train in at its level.
		var area *data.EncountArea
		for i := range w.game.Battle.Areas {
			a := &w.game.Battle.Areas[i]
			if a.Floor != probe.floor {
				continue
			}
			if monster := w.residentAreaMonsterLevel(e, a); monster > 0 {
				e.char.Level = monster + 3
				if _, ok := w.residentAreaAnchor(probe, a, residentDecisionLocalRange); ok &&
					(w.residentTrainingAreaFitsStandard(e, a) || w.residentTrainingAreaFitsWithin(e, a, 20, 1)) {
					area = a
					break
				}
			}
		}
		if area == nil {
			t.Skip("no outskirts area fits a resident")
		}
		e.char.HP, e.char.Charm = -1, 100
		pet := w.petAt(e, e.pets.Battle)
		prepareRetryPair(e, pet)
		pet.HP = w.petMaxHP(pet)
		loadout := w.residentTrainingLoadout(e)
		report := func(age time.Duration) {
			r.training.known = map[int]residentTrainingSample{area.Index: {UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-age),
				UnsafeLevel: e.char.Level, UnsafeParty: 1}}
		}
		// A fresh report still closes the area.
		report(time.Hour)
		if _, ok := w.residentStaleDangerRetry(e); ok {
			t.Fatal("a report younger than the retry age must hold")
		}
		// An old one opens a careful retry, but only at full strength.
		report(3 * time.Hour)
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp / 2
		if _, ok := w.residentStaleDangerRetry(e); ok {
			t.Fatal("a wounded resident must not retry")
		}
		e.char.HP = -1
		retry, ok := w.residentStaleDangerRetry(e)
		if !ok || retry.area != area.Index || !retry.local {
			t.Fatalf("an old report on a fitting local area should be retried: %+v", retry)
		}
		d := residentTrainingDiagnosis{Level: e.char.Level, Gaps: []residentGapCount{{Gap: residentGapRoute, Spots: 3}}}
		i := slices.IndexFunc(w.residentDecisionOptions(e, d), func(o residentDecisionOption) bool { return o.Kind == residentOptionRetrySpot })
		if i < 0 {
			t.Fatal("the retry should be an option")
		}
		w.aiActors.dangerRetry = false
		if slices.ContainsFunc(w.residentDecisionOptions(e, d), func(o residentDecisionOption) bool { return o.Kind == residentOptionRetrySpot }) {
			t.Fatal("the retry is not offered while its flag is off (the default)")
		}
		w.aiActors.dangerRetry = true
		opt := w.residentDecisionOptions(e, d)[i]
		if !residentCombatOption(opt) || opt.Risk != "medium" {
			t.Fatalf("the retry is a medium-risk combat option: %+v", opt)
		}
		// The choice can come later than the option (a model reply): what
		// changed meanwhile is checked again before the report is cleared.
		e.char.HP = hp * 8 / 10
		pending := &residentDecisionPending{started: *now, options: []residentDecisionOption{opt}, diag: d}
		if w.executeResidentDecision(e, &r.waitCap, *now, pending, 0, "model", "模型选了重试") ||
			r.training.known[area.Index].UnsafeLoadout == nil || w.aiActors.decisions.NotApplied != 1 {
			t.Fatalf("an HP drop while waiting for the reply must refuse the retry: %+v", w.aiActors.decisions)
		}
		e.char.HP = -1
		fresh := r.training.known[area.Index]
		fresh.UnsafeUntil = now.Add(-time.Minute) // the resident lost there again
		r.training.known[area.Index] = fresh
		if opt.run(w, e, &r.waitCap, *now) || r.training.known[area.Index].UnsafeLoadout == nil {
			t.Fatal("a new loss of its own while waiting must refuse the retry")
		}
		report(3 * time.Hour)
		w.shareResidentAreaLoss(area.Index, residentAreaLoss{at: *now, loadout: loadout, party: 1})
		if opt.run(w, e, &r.waitCap, *now) || r.training.known[area.Index].UnsafeLoadout == nil {
			t.Fatal("a new loss there by someone as strong must refuse the retry")
		}
		w.residentAreaLosses = nil
		// Repeated downs there close the area: the retry is refused even with
		// a qualifying old report, and allowed again after the cooldown.
		if _, ok := w.residentDangerRetryAt(e, area); !ok {
			t.Fatal("the fixture should be retryable before the downs")
		}
		for range residentDownBlockCount {
			w.noteResidentCharacterDown(e, area)
		}
		if _, ok := w.residentDangerRetryAt(e, area); ok || opt.run(w, e, &r.waitCap, *now) ||
			r.training.known[area.Index].UnsafeLoadout == nil {
			t.Fatal("a blocked area must not be retried")
		}
		*now = now.Add(residentDownBlockCooldown)
		report(3 * time.Hour)
		if _, ok := w.residentDangerRetryAt(e, area); ok {
			t.Fatal("the downs are still fresh own downs on the floor after the block (#633)")
		}
		*now = now.Add(residentDangerReportLifetime - residentDownBlockCooldown)
		report(3 * time.Hour)
		retry, _ = w.residentStaleDangerRetry(e)
		opt.run = func(w *World, e *entity, c *residentWaitCap, now time.Time) bool {
			return w.runResidentDangerRetry(e, retry, now)
		}
		if _, ok := w.residentDangerRetryAt(e, area); !ok {
			t.Fatal("the retry should be allowed again after the cooldown")
		}
		// The resident moves while the reply is out: it now stands inside
		// the area elsewhere, so the reachable entry differs from the one
		// the option was built with. The retry goes by the entry now.
		built := retry.anchor
		moved := false
		for x := built.x - 6; x <= built.x+6 && !moved; x++ {
			for y := built.y - 6; y <= built.y+6 && !moved; y++ {
				if at := w.game.Battle.AreaAt(area.Floor, x, y); (x != built.x || y != built.y) && at != nil &&
					at.Index == area.Index && w.aiWalkable(area.Floor, x, y) {
					w.placeOnFloor(e, area.Floor, x, y, e.dir)
					moved = true
				}
			}
		}
		if !moved {
			t.Skip("no second tile in the area")
		}
		now2, ok := w.residentDangerRetryAt(e, area)
		if !ok || !now2.local || now2.anchor == built {
			t.Fatalf("the moved resident should have a different local entry: %+v (built %+v)", now2, built)
		}
		if !opt.run(w, e, &r.waitCap, *now) || r.training.known[area.Index].UnsafeLoadout != nil ||
			r.training.replacementFloor != area.Floor || r.training.replacement != now2.anchor {
			t.Fatalf("running the retry should clear the one report and head for the current entry %+v: %+v", now2.anchor,
				r.training.replacement)
		}
	})
}

// TestResidentDecisionStopsTheJiruDownLoop reproduces #315: a Lv.53 resident
// fresh on Jiru Island goes down there, heals at the Danna clinic and goes
// straight back. Three downs within two hours close the destination; the
// clinic visit does not reopen it, the native route and spot choice refuse
// it, and the decision point's diagnosis names it, until the cooldown ends.
func TestResidentDecisionStopsTheJiruDownLoop(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		route := residentNativeRouteByID("giiru-danna-training")
		if route == nil || len(route.Steps) == 0 {
			t.Skip("no Jiru route from Danna")
		}
		jiru := w.residentEncounterArea(route.Destination.Encounter)
		if jiru == nil {
			t.Skip("no Jiru encounter area")
		}
		e.char.Level = 53
		hp, _ := w.maxHPMP(e)
		heal := func() { // the Danna clinic: full health and a fresh defeat count
			e.char.HP, r.defeats, r.clinicVisited, r.returning = hp, 0, true, false
		}
		down := func(onRoute bool) {
			*now = now.Add(20 * time.Minute)
			if onRoute { // a loss on the way has no practice area
				r.nativeRouteID = route.ID
				w.noteResidentCharacterDown(e, nil)
			} else {
				w.noteResidentCharacterDown(e, jiru)
			}
			heal()
		}
		down(true)
		down(false)
		if w.residentDownBlocked(e, jiru.Index) {
			t.Fatal("two downs must not close the area yet")
		}
		down(false)
		if !w.residentDownBlocked(e, jiru.Index) || w.aiActors.decisions.DownBlocks != 1 {
			t.Fatalf("the third down within two hours should close Jiru: %+v", r.downGuard)
		}
		// Healed and rested, the resident still may not go back.
		heal()
		if w.residentTrainingSpotAllowed(e, jiru) {
			t.Fatal("spot choice must refuse the closed area after the clinic")
		}
		w.placeOnFloor(e, route.Steps[0].Floor, e.x, e.y, e.dir)
		var checks []residentStallAttempt
		w.inspectResidentNativeTraining(e, &checks)
		if !slices.ContainsFunc(checks, func(c residentStallAttempt) bool {
			return c.Direction == route.Title && c.Result == residentDownBlockReason
		}) {
			t.Fatalf("the native route to the closed area must be refused: %+v", checks)
		}
		probe := w.residentDecisionProbe(e)
		spot := w.residentCheckTrainingArea(e, probe, "吉鲁岛", 0, 0, jiru, nil)
		if !slices.ContainsFunc(spot.Failures, func(f residentCheckFailure) bool { return f.Detail == residentDownBlockReason }) {
			t.Fatalf("the diagnosis should name the repeated downs: %+v", spot.Failures)
		}
		if events := slices.ContainsFunc(e.aiActor.history, func(m aiActorMilestone) bool { return m.Kind == "连续倒下" }); !events && w.RecordAIHistory {
			t.Fatal("the block should be recorded")
		}
		// The cooldown ends the block.
		*now = now.Add(residentDownBlockCooldown)
		if w.residentDownBlocked(e, jiru.Index) {
			t.Fatal("the block should end after its cooldown")
		}
		// Downs spread wider than the window do not close it.
		for range 3 {
			*now = now.Add(residentDownBlockWindow)
			w.noteResidentCharacterDown(e, jiru)
		}
		if w.residentDownBlocked(e, jiru.Index) {
			t.Fatal("downs hours apart are not a loop")
		}
	})
}

// Replay the South Eden landing with a synthetic resident and clock.
func TestResidentSouthEdenDownBlockReplay(t *testing.T) {
	for _, segments := range []bool{false, true} {
		name := "legacy"
		if segments {
			name = "goal_segments"
		}
		t.Run(name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := decisionResident(t, w, "")
				if segments {
					w.EnableResidentGoalSegments()
				}
				e.char.Level = 65
				stopIndex := slices.IndexFunc(trainingTransportStops, func(stop trainingTransportStop) bool {
					return stop.floor == 703 && stop.encounter == 835
				})
				if stopIndex < 0 {
					t.Fatal("missing South Eden training stop")
				}
				stop, ok := w.trainingTransportLanding(trainingTransportStops[stopIndex])
				if !ok {
					t.Fatal("South Eden training stop has no landing")
				}
				w.warpTo(e, stop.floor, stop.x, stop.y)
				area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
				if area == nil || area.Index != stop.encounter {
					t.Fatal("training stop did not land in the expected encounter area")
				}
				hp, _ := w.maxHPMP(e)
				lose := func() {
					e.fight.b.F[e.fight.slot].HP = 0
					w.endBattle(e.fight.room, 1)
					e.char.HP = hp
				}
				for range residentDownBlockCount {
					w.startWildBattle(e, area, wildEncounterWalking)
					if e.fight == nil {
						t.Fatal("ordinary battle must open before the down block")
					}
					lose()
					*now = now.Add(time.Minute)
				}
				if !w.residentDownBlocked(e, area.Index) {
					t.Fatal("repeated battle losses did not close the area")
				}
				battles, downs := 0, 0
				for range 20 {
					for _, mode := range []wildEncounterMode{wildEncounterWalking, wildEncounterStationary, wildEncounterGem} {
						w.startWildBattle(e, area, mode)
						if e.fight != nil {
							battles++
							lose()
							downs++
						}
					}
					*now = now.Add(3 * time.Minute)
				}
				if battles != 0 || downs != 0 {
					t.Fatalf("during the hour after the block: battles=%d downs=%d", battles, downs)
				}
				*now = now.Add(residentDownBlockCooldown)
				w.startWildBattle(e, area, wildEncounterWalking)
				if e.fight == nil {
					t.Fatal("the same area must reopen after cooldown")
				}
				w.endBattle(e.fight.room, 1)
			})
		})
	}
}

// In the #570 replay a resident blocked on Jiru Island's east field (312)
// kept walking from the Danna exit through it to the field west of it and
// went down on the way eight more times. A spot behind a closed area is not
// an escape.
func TestResidentDecisionDoesNotWalkThroughABlockedArea(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		const floor = 300
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != floor || west.Floor != floor {
			t.Skip("no Jiru Island fields")
		}
		// The replay's waypoints: east of the Danna exit, and the far spot
		// in the west field that the resident kept walking to.
		goal := aiWaypoint{x: 424, y: 147}
		if a := w.game.Battle.AreaAt(floor, goal.x, goal.y); a == nil || a.Index != west.Index {
			t.Skip("the far spot is not in the west field")
		}
		const steps = 250
		var path []int
		for _, from := range []aiWaypoint{{x: 527, y: 148}, {x: 498, y: 167}, {x: 521, y: 190}} {
			if a := w.game.Battle.AreaAt(floor, from.x, from.y); a == nil || a.Index != east.Index {
				continue
			}
			w.placeOnFloor(e, floor, from.x, from.y, e.dir)
			if path = w.searchAIResidentPath(e, e.x, e.y, goal, steps); len(path) != 0 {
				break
			}
		}
		if len(path) == 0 {
			t.Skip("no walk between the Jiru fields")
		}
		if w.residentPathCrossesDownBlock(e, e.x, e.y, path) || !w.residentPathReaches(e, goal, steps) {
			t.Fatal("an open area must not block the walk")
		}
		for range residentDownBlockCount {
			w.noteResidentCharacterDown(e, east)
		}
		if !w.residentDownBlocked(e, east.Index) || w.residentDownBlocked(e, west.Index) {
			t.Fatal("only the east field should be closed")
		}
		if !w.residentPathCrossesDownBlock(e, e.x, e.y, path) || w.residentPathReaches(e, goal, steps) {
			t.Fatal("the walk through the closed east field must be refused")
		}
		for _, search := range []func() (aiWaypoint, bool){
			func() (aiWaypoint, bool) { return w.residentNearbyTrainingAnchorWithin(e, 140) },
			func() (aiWaypoint, bool) { return w.residentWiderTrainingAnchor(e, 140) },
		} {
			if at, ok := search(); ok {
				if p := w.searchAIResidentPath(e, e.x, e.y, at, 140); len(p) != 0 && w.residentPathCrossesDownBlock(e, e.x, e.y, p) {
					t.Fatalf("a training anchor at (%d,%d) lies behind the closed field", at.x, at.y)
				}
			}
		}
		*now = now.Add(residentDownBlockCooldown)
		if w.residentPathCrossesDownBlock(e, e.x, e.y, path) || !w.residentPathReaches(e, goal, steps) {
			t.Fatal("the walk should open again after the cooldown")
		}
	})
}

// A careful retry is a probe: one character down on the retry trip closes
// the retried area at once (#570 replay: a retry led to 11 downs on Jiru).
// The probe ends with the retry decision and its trip (Codex on 1111b5c4f):
// later downs elsewhere are ordinary ones.
func TestResidentDecisionRetryEndsAtTheFirstDown(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != 300 {
			t.Skip("no Jiru fields")
		}
		w.placeOnFloor(e, 300, 527, 148, e.dir)
		reset := func() {
			r.downGuard = residentDownGuard{}
			r.nativeRouteID, r.decision.active = "", nil
			w.aiActors.decisions.DownBlocks = 0
		}
		// The retry decision runs: a walk to a spot in the east field.
		retry := func() {
			reset()
			r.downGuard.startRetry(r, east.Index, 300, *now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, id: residentOptionRetrySpot, at: *now}
			r.training.replacement, r.training.replacementFloor = aiWaypoint{x: 527, y: 148}, 300
			*now = now.Add(5 * time.Minute)
		}

		// A down on the way there closes the retried area, and only it.
		retry()
		w.noteResidentCharacterDown(e, west)
		if !w.residentDownBlocked(e, east.Index) || w.residentDownBlocked(e, west.Index) ||
			w.aiActors.decisions.DownBlocks != 1 || r.downGuard.probe != nil {
			t.Fatalf("a down on the retry trip should close just the retried area: %+v", r.downGuard)
		}
		if w.RecordAIHistory && !slices.ContainsFunc(e.aiActor.history, func(m aiActorMilestone) bool {
			return m.Kind == "连续倒下" && strings.Contains(m.Text, "谨慎重试时倒下")
		}) {
			t.Fatal("the probe block should be recorded")
		}
		// A down on a native route to the retried area does too.
		if route := residentNativeRouteByID("giiru-danna-training"); route != nil {
			reset()
			r.downGuard.startRetry(r, route.Destination.Encounter, route.Destination.Floor, *now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
			r.training.replacementFloor = 0
			r.nativeRouteID = route.ID
			w.noteResidentCharacterDown(e, nil)
			if !w.residentDownBlocked(e, route.Destination.Encounter) {
				t.Fatal("a down on the route to the retried area should close it")
			}
		}

		// Aborted probes: the decision ended, the resident took up another
		// activity, or it heads somewhere else. Downs are ordinary then.
		for name, abort := range map[string]func(){
			"cancelled":      func() { r.decision.active = nil },
			"another option": func() { r.decision.active = &residentDecisionActive{kind: residentOptionActivity, at: *now} },
			"another target": func() { r.training.replacement = aiWaypoint{x: 424, y: 147} },
			"another route":  func() { r.training.replacementFloor, r.nativeRouteID = 0, "giiru-danna-training" },
			"window over":    func() { *now = now.Add(residentDangerRetryProbe) },
		} {
			retry()
			if name == "another route" {
				if route := residentNativeRouteByID("giiru-danna-training"); route == nil || route.Destination.Encounter == east.Index {
					continue
				}
			}
			abort()
			w.noteResidentCharacterDown(e, west)
			if w.residentDownBlocked(e, east.Index) || w.residentDownBlocked(e, west.Index) || r.downGuard.probe != nil {
				t.Fatalf("%s: a down after the probe ended must not block: %+v", name, r.downGuard)
			}
		}
	})
}

// A quest that paused without finishing is not offered by the decision point
// again for a while (#570 replay: a native quest that could not continue was
// chosen again and again).
func TestResidentDecisionSkipsAQuestThatJustPaused(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		quest := &activities.Script{ID: "paused-quest", Title: "暂停的任务", Category: "任务", Code: [][]string{{"activity", "hero-water-stone"}}}
		w.startResidentScript(e, quest)
		w.finishResidentScript(e, "原生任务无法在当前地点或条件下接续", false)
		unavailable := func(id string) bool { return now.Before(r.decision.unavailable[id]) }
		if !unavailable("activity:quest") || unavailable("activity:script") {
			t.Fatalf("the paused quest should be held back: %+v", r.decision.unavailable)
		}
		// A finished quest holds nothing back.
		r.decision.unavailable = nil
		w.startResidentScript(e, quest)
		w.finishResidentScript(e, "完成", true)
		if unavailable("activity:quest") {
			t.Fatal("a finished quest must not be held back")
		}
	})
}

// #608: twelve calls per window. Routine planning gets the eight shared
// calls; the stall/decision point and the exchange decisions keep two each and
// can then fall back to the shared calls.
func TestResidentModelBudgetReservesStallAndExchangeCalls(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, now, _ := decisionResident(t, w, "")
		b := w.aiActors.brain
		resetModelBudget(b)
		if got := len(b.planningCalls) + len(b.stallCalls) + len(b.exchangeCalls); got != 12 {
			t.Fatalf("budget = %d calls, want 12", got)
		}
		for i := range aiModelSharedCalls {
			if _, full := b.modelBudgetFull(*now, aiModelPoolShared); full {
				t.Fatalf("planning call %d should be allowed", i+1)
			}
			b.spendModelBudget(*now, aiModelPoolShared)
		}
		if _, full := b.modelBudgetFull(*now, aiModelPoolShared); !full {
			t.Fatal("routine planning must stop after eight calls")
		}
		for _, pool := range []aiModelPool{aiModelPoolStall, aiModelPoolExchange} {
			for i := range aiModelReservedCalls {
				if _, full := b.modelBudgetFull(*now, pool); full {
					t.Fatalf("pool %d reserved call %d should be free", pool, i+1)
				}
				b.spendModelBudget(*now, pool)
			}
			if _, full := b.modelBudgetFull(*now, pool); !full {
				t.Fatalf("pool %d should be full once its reserve and the shared calls are used", pool)
			}
		}
		*now = now.Add(aiModelWindow)
		if _, full := b.modelBudgetFull(*now, aiModelPoolShared); full {
			t.Fatal("the window should reopen")
		}
		// A reserved caller falls back to the shared calls.
		resetModelBudget(b)
		for range aiModelReservedCalls + 1 {
			b.spendModelBudget(*now, aiModelPoolStall)
		}
		if b.planningCalls[len(b.planningCalls)-1] != *now || !aiModelWindowOpen(b.planningCalls[:], *now) {
			t.Fatal("the third stall call should take one shared call")
		}
	})
}

func fillModelBudget(b *AIActorBrain, now time.Time) {
	for _, ring := range [][]time.Time{b.planningCalls[:], b.stallCalls[:], b.exchangeCalls[:]} {
		for i := range ring {
			ring[i] = now
		}
	}
}

func resetModelBudget(b *AIActorBrain) {
	b.planningCalls, b.stallCalls, b.exchangeCalls = [aiModelSharedCalls]time.Time{}, [aiModelReservedCalls]time.Time{}, [aiModelReservedCalls]time.Time{}
}

func TestResidentModelUsageRollsOverByUTCDay(t *testing.T) {
	var u aiModelUsage
	day := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	u.call(day, aiModelKindPlanning)
	u.tokens(day, aiModelKindPlanning, &DialogueTokenUsage{Input: 100, Output: 20, Reported: true})
	u.tokens(day, aiModelKindPlanning, &DialogueTokenUsage{Input: 5})
	u.call(day, aiModelKindExchange)
	s := u.snapshot(day)
	if got := s.Today[aiModelKindPlanning]; s.Day != "2026-12-10" ||
		got != (ResidentModelUsage{Calls: 1, Metered: 1, InputTokens: 100, OutputTokens: 20}) ||
		s.Today[aiModelKindExchange].Calls != 1 {
		t.Fatalf("today = %+v", s)
	}
	next := day.Add(2 * time.Minute)
	if s := u.snapshot(next); s.Day != "2026-12-11" || len(s.Today) != 0 || s.Total[aiModelKindPlanning].InputTokens != 100 {
		t.Fatalf("a new UTC day should start empty: %+v", s)
	}
	u.call(next, aiModelKindStall)
	s = u.snapshot(next)
	if len(s.Today) != 1 || s.Today[aiModelKindStall].Calls != 1 || s.Total[aiModelKindPlanning].Calls != 1 {
		t.Fatalf("after rollover = %+v", s)
	}
}

// The decision point's model call is counted and metered (#608).
func TestResidentDecisionModelCallIsMetered(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, `{"goal":"pet_train","reason":"x"}`)
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), testOptions(100, 95, runs), -1)
		if got := w.aiActors.modelUsage.snapshot(*now).Today[aiModelKindDecision].Calls; got != 1 {
			t.Fatalf("decision calls today = %d, want 1 (stats %+v)", got, w.aiActors.decisions)
		}
	})
}

// Codex on b7cb4ca7d: the decision point's own candidates and its careful
// retry must not walk through a closed area either, checked both when the
// option is built and when it runs (a model reply can arrive after the area
// on the way closed). Replay coordinates: from (527,148) in Jiru's east field
// 312 to the west field 470 at (424,147).
func TestResidentDecisionOptionsDoNotWalkThroughABlockedArea(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != 300 || west.Floor != 300 {
			t.Skip("no Jiru Island fields")
		}
		w.placeOnFloor(e, 300, 527, 148, e.dir)
		goal := aiWaypoint{x: 424, y: 147}
		if !w.residentPathReaches(e, goal, residentDecisionLocalRange) {
			t.Skip("no walk between the Jiru fields within the local range")
		}
		block := func() {
			for range residentDownBlockCount {
				w.noteResidentCharacterDown(e, east)
			}
		}
		// Generation: the local anchor of the west field.
		if _, ok := w.residentAreaAnchor(e, west, residentDecisionLocalRange); !ok {
			t.Fatal("the west field should be a local candidate while the east field is open")
		}
		spot := residentLowerSpot{name: "吉鲁岛遇敌区 470", floor: 300, area: west.Index, anchor: goal}
		// The east field closes while the model is asked.
		block()
		if _, ok := w.residentAreaAnchor(e, west, residentDecisionLocalRange); ok {
			t.Fatal("a candidate behind the closed east field must not be built")
		}
		// Execution: the option built before the block is refused.
		if w.runResidentTrainingCandidate(e, &r.waitCap, spot, *now) || r.training.replacement == goal {
			t.Fatal("the training candidate must not walk through the closed field")
		}

		// The careful retry of an old report on the west field.
		monster := w.residentAreaMonsterLevel(e, west)
		if monster <= 0 {
			t.Skip("no monsters in the west field")
		}
		e.char.Level, e.char.HP, e.char.Charm = monster+3, -1, 100
		pet := w.petAt(e, e.pets.Battle)
		prepareRetryPair(e, pet)
		pet.HP = w.petMaxHP(pet)
		loadout := w.residentTrainingLoadout(e)
		report := func() {
			r.training.known = map[int]residentTrainingSample{west.Index: {UnsafeLoadout: &loadout,
				UnsafeUntil: now.Add(-3 * time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
		}
		report()
		if _, ok := w.residentDangerRetryAt(e, west); ok {
			t.Fatal("no retry behind the closed east field")
		}
		// Built before the block, run after it: refused, report kept.
		*now = now.Add(residentDownBlockCooldown)
		report()
		if _, ok := w.residentDangerRetryAt(e, west); ok {
			t.Fatal("floor loss still fresh after the shorter area cooldown")
		}
		*now = now.Add(residentDangerReportLifetime - residentDownBlockCooldown)
		report()
		retry, ok := w.residentDangerRetryAt(e, west)
		if !ok || !retry.local {
			t.Fatal("expected a local retry after both cooldowns")
		}
		block()
		if w.runResidentDangerRetry(e, retry, *now) || r.training.known[west.Index].UnsafeLoadout == nil {
			t.Fatal("the retry must be refused and keep the report when the way is closed")
		}
		// After the cooldown both are allowed again.
		*now = now.Add(residentDownBlockCooldown)
		report()
		if _, ok := w.residentDangerRetryAt(e, west); ok {
			t.Fatal("floor loss still fresh after the shorter area cooldown")
		}
		*now = now.Add(residentDangerReportLifetime - residentDownBlockCooldown)
		report()
		if _, ok := w.residentAreaAnchor(e, west, residentDecisionLocalRange); !ok {
			t.Fatal("the candidate should be built again after the cooldown")
		}
		retry, ok = w.residentDangerRetryAt(e, west)
		if !ok || !w.runResidentDangerRetry(e, retry, *now) || r.training.known[west.Index].UnsafeLoadout != nil {
			t.Fatal("the retry should run again after the cooldown")
		}
		w.placeOnFloor(e, 300, 527, 148, e.dir)
		if !w.runResidentTrainingCandidate(e, &r.waitCap, spot, *now) {
			t.Fatal("the training candidate should run again after the cooldown")
		}
	})
}

// Codex on 8944278aa: a resident that turns back to resupply keeps its old
// training target and its retry decision, but the retry trip is over. Downs
// from then on count only under the normal rule, against the area where
// they happened.
func TestResidentDecisionRetryProbeEndsWhenTheResidentTurnsBack(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != 300 {
			t.Skip("no Jiru fields")
		}
		start := func() {
			r.downGuard = residentDownGuard{}
			r.returning, r.clinicVisited, r.defeats, r.nativeRouteID = false, false, 0, ""
			w.placeOnFloor(e, 300, 527, 148, e.dir) // inside the retried east field
			r.downGuard.startRetry(r, east.Index, 300, *now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, id: residentOptionRetrySpot, at: *now}
			r.training.replacement, r.training.replacementFloor = aiWaypoint{x: 527, y: 148}, 300
			*now = now.Add(5 * time.Minute)
		}
		ordinary := func(name string) {
			t.Helper()
			w.noteResidentCharacterDown(e, east) // in the old area
			w.noteResidentCharacterDown(e, west) // in the adjacent one
			g := r.downGuard
			if w.residentDownBlocked(e, east.Index) || w.residentDownBlocked(e, west.Index) || g.probe != nil ||
				len(g.downs[east.Index]) != 1 || len(g.downs[west.Index]) != 1 {
				t.Fatalf("%s: downs after turning back must count once each under the normal rule: %+v", name, g)
			}
		}

		// The normal resupply switch: two defeats in the field turn it back.
		start()
		r.defeats = 2
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp
		w.prepareAIResident(e)
		if !r.returning {
			t.Fatal("two defeats in the field should send the resident back to resupply")
		}
		w.stepAIResident(e)
		if r.downGuard.probe != nil {
			t.Fatal("turning back should end the probe")
		}
		ordinary("after the resupply switch")

		// Going down right as it turns back, before its next step, inside
		// the old area: still not the probe.
		start()
		r.returning = true
		ordinary("while turning back")

		// A new clinic visit ends it too; an old clinic flag does not.
		start()
		r.clinicVisited = true
		ordinary("after a clinic visit")
		r.downGuard = residentDownGuard{}
		r.clinicVisited = true
		r.downGuard.startRetry(r, east.Index, 300, *now)
		r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
		w.checkResidentRetryProbe(e)
		if r.downGuard.probe == nil {
			t.Fatal("a clinic flag left from before the retry must not end it")
		}

		// Still heading to the retried area: one down there closes it.
		start()
		w.noteResidentCharacterDown(e, east)
		if !w.residentDownBlocked(e, east.Index) {
			t.Fatal("a down on the retry trip should close the retried area")
		}
	})
}

// Codex on e286514c6: a shared assist takes the resident over without ending
// its retry decision. The retry token is cleared the moment anything else
// takes control, so a later down elsewhere counts under the normal rule.
func TestResidentDecisionRetryProbeEndsWhenASharedAssistTakesOver(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e, _ := sharedAssistResidentFixture(t, w)
		r := e.aiActor.resident
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != 300 {
			t.Skip("no Jiru fields")
		}
		now := w.now()
		w.now = func() time.Time { return now }
		// The same walk-only shared program, from the retry's starting tile
		// in Jiru's east field.
		w.placeOnFloor(e, 300, 527, 148, e.dir)
		f := w.game.Floors[e.floor]
		var to activities.Point
		for d := 3; d <= 8 && to == (activities.Point{}); d++ {
			for _, c := range []activities.Point{{e.x + d, e.y}, {e.x - d, e.y}, {e.x, e.y + d}, {e.x, e.y - d}} {
				if _, warp := w.game.WarpAt(e.floor, c[0], c[1]); !warp && w.game.Tiles.Walkable(f, c[0], c[1]) &&
					len(w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: c[0], y: c[1]}, 20)) > 0 {
					to = c
					break
				}
			}
		}
		if to == (activities.Point{}) {
			t.Skip("no walkable target near the retry tile")
		}
		from := activities.Point{e.x, e.y}
		program := &activities.Script{ID: "s2-retry-shared", Title: "重试中的共用辅助", Category: "练级", Floor: e.floor,
			Anchor: from, Entries: []activities.ScriptEntry{{Floor: e.floor, Anchor: from}},
			Code: [][]string{{"waitmap", itoa(e.floor), "3"}, {"walkpos", itoa(from[0]), itoa(from[1])},
				{"set", "自动逃跑", "1"}, {"walkpos", itoa(to[0]), itoa(to[1])}, {"end"}},
			Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{
				At: &activities.ContractPlace{Floor: e.floor, Anchor: from}},
				Produces: activities.ContractProduces{At: &activities.ContractPlace{Floor: e.floor, Anchor: to}}}}
		w.importedAssistRoutes = map[string]residentTrainingDestination{}
		w.assistPrograms = []*activities.Script{program}
		w.loadScript2AssistRoutes(w.assistPrograms)
		if !w.residentSharedAssistProgram(program) {
			t.Fatal("walk-only program did not open to the shared executor")
		}
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}

		retry := func() {
			r.downGuard = residentDownGuard{}
			r.downGuard.startRetry(r, east.Index, 300, now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, id: residentOptionRetrySpot, at: now}
			r.training.replacement, r.training.replacementFloor = aiWaypoint{x: 527, y: 148}, 300
			now = now.Add(time.Minute)
			if !w.checkResidentRetryProbe(e) {
				t.Fatalf("the retry should be valid before the takeover: %s", w.residentRetryProbeBreak(e))
			}
		}
		ordinary := func(name string) {
			t.Helper()
			w.noteResidentCharacterDown(e, west) // an unrelated field on the same map
			w.noteResidentCharacterDown(e, east)
			g := r.downGuard
			if w.residentDownBlocked(e, east.Index) || w.residentDownBlocked(e, west.Index) || g.probe != nil ||
				len(g.downs[east.Index]) != 1 || len(g.downs[west.Index]) != 1 {
				t.Fatalf("%s: downs during a shared assist count only under the normal rule: %+v", name, g)
			}
		}

		// A real shared-assist task takes over, then a step runs.
		retry()
		if !w.startResidentSharedAssist(e, program.ID, program.Title) || r.sharedAssist == nil {
			t.Fatal("the shared assist should start")
		}
		if r.decision.active == nil {
			t.Fatal("the fixture keeps the retry decision active, as the assist start does")
		}
		w.stepAIResident(e)
		if r.downGuard.probe != nil {
			t.Fatal("the step should clear the retry token once the assist holds the resident")
		}
		ordinary("after the assist step")

		// Going down right after the assist starts, before any step.
		if run := r.sharedAssist; run != nil {
			w.cancelResidentSharedAssist(e, run, "test")
		}
		r.sharedAssist, e.assistTask = nil, nil
		w.placeOnFloor(e, 300, 527, 148, e.dir)
		retry()
		if !w.startResidentSharedAssist(e, program.ID, program.Title) {
			t.Fatal("the shared assist should start again")
		}
		ordinary("before the next step")
	})
}

// Every controller that can take a resident over ends the retry token.
func TestResidentDecisionRetryProbeBreaksOnEveryTakeover(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east := w.residentEncounterArea(312)
		if east == nil || east.Floor != 300 {
			t.Skip("no Jiru fields")
		}
		w.placeOnFloor(e, 300, 527, 148, e.dir)
		base := *r
		takeovers := []struct {
			want string
			set  func()
		}{
			{"retry decision ended", func() { r.decision.active = nil }},
			{"shared assist", func() { r.sharedAssist = &residentSharedAssist{entity: e} }},
			{"script", func() { r.script = &residentScriptRun{} }},
			{"returning", func() { r.returning = true }},
			{"clinic", func() { r.clinicVisited = true }},
			{"party", func() { e.party = &party{} }},
			{"summon or recruitment", func() { r.recruitmentLeader = e }},
			{"support assembly", func() { r.supportAssembly = &residentSupportAssembly{} }},
			{"commission", func() { e.aiActor.meeting = &commissionMeeting{} }},
			{"rendezvous", func() { r.brudeHelpTarget = 1 }},
			{"repayment", func() { r.repaymentMeeting = &residentRepaymentMeeting{} }},
			{"freight", func() { r.freightWalkHome = true }},
			{"crystal retreat", func() { r.jiajiaCrystalRetreat = &residentJiajiaCrystalRetreat{} }},
			{"practice", func() { r.abuPracticeTarget = 1 }},
			{"route to another target", func() { r.nativeRouteID = "giiru-danna-training" }},
			{"another target", func() { r.training.replacement = aiWaypoint{x: 424, y: 147} }},
			{"left the target area", func() { r.training.replacementFloor = 0; w.placeOnFloor(e, 300, 424, 147, e.dir) }},
			{"probe window over", func() { *now = now.Add(residentDangerRetryProbe) }},
		}
		for _, c := range takeovers {
			*r = base
			e.party, e.aiActor.meeting = nil, nil
			w.placeOnFloor(e, 300, 527, 148, e.dir)
			r.downGuard = residentDownGuard{}
			r.downGuard.startRetry(r, east.Index, 300, *now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
			r.training.replacement, r.training.replacementFloor = aiWaypoint{x: 527, y: 148}, 300
			if got := w.residentRetryProbeBreak(e); got != "" {
				t.Fatalf("the retry should be valid before %q: %s", c.want, got)
			}
			c.set()
			if c.want == "route to another target" {
				if route := residentNativeRouteByID(r.nativeRouteID); route == nil || route.Destination.Encounter == east.Index {
					continue
				}
			}
			if got := w.residentRetryProbeBreak(e); got != c.want {
				t.Errorf("%s: got %q", c.want, got)
			}
			if w.checkResidentRetryProbe(e) || r.downGuard.probe != nil {
				t.Errorf("%s: the token should be cleared", c.want)
			}
		}
		e.party = nil
		// A retry that never sets off ends after the start allowance.
		*r = base
		w.placeOnFloor(e, 300, 424, 147, e.dir) // outside the target area
		r.training.replacementFloor, r.nativeRouteID = 0, ""
		r.downGuard = residentDownGuard{}
		r.downGuard.startRetry(r, east.Index, 300, *now)
		r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
		if got := w.residentRetryProbeBreak(e); got != "" {
			t.Fatalf("a retry waiting to set off should be valid: %s", got)
		}
		*now = now.Add(residentRetryProbeStart)
		if got := w.residentRetryProbeBreak(e); got != "trip did not start" {
			t.Fatalf("got %q", got)
		}
	})
}

// Codex on db04071b0: the token must survive the normal transitions of a
// retry trip. A cross-map retry chooses its native route on a later step,
// and arriving in the target area zeroes the walk target.
func TestResidentDecisionRetryProbeSurvivesTheTrip(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != 300 {
			t.Skip("no Jiru fields")
		}

		// 1. Cross-map: the retry executes away from the target, the native
		// route starts a few steps later, and a down on the route blocks.
		if route := residentNativeRouteByID("giiru-danna-training"); route != nil && e.floor != route.Destination.Floor {
			r.downGuard = residentDownGuard{}
			r.nativeRouteID, r.training.replacementFloor = "", 0
			r.downGuard.startRetry(r, route.Destination.Encounter, route.Destination.Floor, *now) // as runResidentDangerRetry does
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, id: residentOptionRetrySpot, at: *now}
			for range 3 { // steps before the route is chosen
				*now = now.Add(time.Minute)
				if !w.checkResidentRetryProbe(e) {
					t.Fatalf("the token must wait for the route: %s", w.residentRetryProbeBreak(e))
				}
			}
			w.startResidentNativeRoute(e, route, 0)
			*now = now.Add(time.Minute)
			if !w.checkResidentRetryProbe(e) {
				t.Fatalf("the token should hold on the route: %s", w.residentRetryProbeBreak(e))
			}
			w.noteResidentCharacterDown(e, nil) // a loss on the way has no practice area
			if !w.residentDownBlocked(e, route.Destination.Encounter) {
				t.Fatal("a down on the retry route should block the retried area")
			}
		}

		// 2. Local: the real retry executor walks to the west field from the
		// replay tile, the resident arrives, normal training zeroes the walk
		// target, and a first down there blocks.
		r.downGuard, r.nativeRouteID = residentDownGuard{}, ""
		w.placeOnFloor(e, 300, 527, 148, e.dir)
		monster := w.residentAreaMonsterLevel(e, west)
		if monster <= 0 {
			t.Skip("no monsters in the west field")
		}
		e.char.Level, e.char.HP, e.char.Charm = monster+3, -1, 100
		pet := w.petAt(e, e.pets.Battle)
		prepareRetryPair(e, pet)
		pet.HP = w.petMaxHP(pet)
		loadout := w.residentTrainingLoadout(e)
		r.training.known = map[int]residentTrainingSample{west.Index: {UnsafeLoadout: &loadout,
			UnsafeUntil: now.Add(-3 * time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
		retry, ok := w.residentDangerRetryAt(e, west)
		if !ok || !retry.local {
			t.Skip("the west field is not a local retry here")
		}
		if !w.runResidentDangerRetry(e, retry, *now) {
			t.Fatal("the retry should run")
		}
		r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, id: residentOptionRetrySpot, at: *now}
		*now = now.Add(time.Minute)
		if !w.checkResidentRetryProbe(e) {
			t.Fatalf("the token should hold on the walk: %s", w.residentRetryProbeBreak(e))
		}
		anchor := r.training.replacement
		w.placeOnFloor(e, 300, anchor.x, anchor.y, e.dir) // arrived
		w.grindAIResident(e, anchor)
		if r.training.replacementFloor != 0 {
			t.Skip("the trainer did not settle in the west field")
		}
		*now = now.Add(time.Minute)
		if !w.checkResidentRetryProbe(e) {
			t.Fatalf("the token should hold while training in the target area: %s", w.residentRetryProbeBreak(e))
		}
		w.noteResidentCharacterDown(e, west)
		if !w.residentDownBlocked(e, west.Index) {
			t.Fatal("a first down while training in the retried area should block it")
		}
	})
}

// Codex on 91d9cad26: a live token is not enough; a probe down must be
// physically on the trip. Before departure, or on the target's map with
// training reassigned elsewhere or before a spot is chosen, a down counts
// only under the normal rule.
func TestResidentDecisionRetryProbeCountsOnlyDownsOnTheTrip(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != 300 {
			t.Skip("no Jiru fields")
		}
		start := func() {
			r.downGuard, r.nativeRouteID = residentDownGuard{}, ""
			r.training.replacementFloor, r.training.assigned = 0, false
			w.placeOnFloor(e, 300, 424, 147, e.dir) // in the west field, outside the target
			r.downGuard.startRetry(r, east.Index, 300, *now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, id: residentOptionRetrySpot, at: *now}
			*now = now.Add(time.Minute)
		}
		normal := func(name string, alive bool) {
			t.Helper()
			w.noteResidentCharacterDown(e, west)
			if w.residentDownBlocked(e, east.Index) || w.residentDownBlocked(e, west.Index) || len(r.downGuard.downs[west.Index]) != 1 {
				t.Fatalf("%s: the down should count once, normally, where it happened: %+v", name, r.downGuard)
			}
			if got := w.checkResidentRetryProbe(e); got != alive {
				t.Fatalf("%s: token alive %v, want %v (%s)", name, got, alive, w.residentRetryProbeBreak(e))
			}
		}

		// Before departure: no route or spot chosen yet.
		start()
		normal("before departure", true)

		// On the target's map after setting off, with training reassigned
		// to an anchor in another field.
		start()
		r.training.replacement, r.training.replacementFloor = aiWaypoint{x: 527, y: 148}, 300
		if !w.checkResidentRetryProbe(e) { // set off toward the east field
			t.Fatal("the walk to the east field should be on the trip")
		}
		r.training.replacementFloor = 0
		r.training.assigned, r.training.floor, r.training.anchor = true, 300, aiWaypoint{x: 424, y: 147}
		normal("reassigned anchor", false)

		// The last leg after a route, before a spot is chosen.
		if route := residentNativeRouteByID("giiru-danna-training"); route != nil && route.Destination.Floor == 300 {
			start()
			r.downGuard.startRetry(r, route.Destination.Encounter, 300, *now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
			r.nativeRouteID = route.ID
			if !w.checkResidentRetryProbe(e) {
				t.Fatal("the route should be on the trip")
			}
			r.nativeRouteID = ""
			if dest := w.residentEncounterArea(route.Destination.Encounter); dest != nil && dest.Index != west.Index {
				w.noteResidentCharacterDown(e, west)
				if w.residentDownBlocked(e, dest.Index) || !w.checkResidentRetryProbe(e) {
					t.Fatal("a down on the last leg before a spot is chosen is no probe down, and the token stays")
				}
			}
		}

		// Heading for a spot in the target field: a down on the way is.
		start()
		r.training.replacement, r.training.replacementFloor = aiWaypoint{x: 527, y: 148}, 300
		w.noteResidentCharacterDown(e, west)
		if !w.residentDownBlocked(e, east.Index) || w.residentDownBlocked(e, west.Index) || r.downGuard.probe != nil {
			t.Fatalf("a down walking to the target field should block it and end the probe: %+v", r.downGuard)
		}
	})
}

// Codex's three checks on 91d9cad26: an ordinary down never blocks the old
// target. Each counts once, normally, in the area where it happened.
func TestResidentDecisionRetryProbeNeverBlocksTheOldTargetOffTheTrip(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
		if east == nil || west == nil || east.Floor != 300 {
			t.Skip("no Jiru fields")
		}
		ordinary := func(name string, down *data.EncountArea, target int) {
			t.Helper()
			w.noteResidentCharacterDown(e, down)
			if w.residentDownBlocked(e, target) || (down != nil && w.residentDownBlocked(e, down.Index)) {
				t.Fatalf("%s: an ordinary down must not block: %+v", name, r.downGuard)
			}
			if down != nil && len(r.downGuard.downs[down.Index]) != 1 {
				t.Fatalf("%s: the down should count once where it happened: %+v", name, r.downGuard)
			}
		}

		// 1. Cross-map: waiting for the route, an ordinary down off the map.
		if route := residentNativeRouteByID("giiru-danna-training"); route != nil && e.floor != route.Destination.Floor {
			r.downGuard, r.nativeRouteID = residentDownGuard{}, ""
			r.downGuard.startRetry(r, route.Destination.Encounter, route.Destination.Floor, *now)
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
			*now = now.Add(time.Minute)
			local := w.game.Battle.AreaAt(e.floor, e.x, e.y)
			ordinary("before the route starts", local, route.Destination.Encounter)
			if !w.checkResidentRetryProbe(e) {
				t.Fatal("the token stays alive while the route is still to be chosen")
			}
		}

		// The real local retry toward the west field, as in the replay.
		setupRetry := func() {
			r.downGuard, r.nativeRouteID = residentDownGuard{}, ""
			r.training.replacementFloor, r.training.assigned = 0, false
			w.placeOnFloor(e, 300, 527, 148, e.dir)
			monster := w.residentAreaMonsterLevel(e, west)
			if monster <= 0 {
				t.Skip("no monsters in the west field")
			}
			e.char.Level, e.char.HP, e.char.Charm = monster+3, -1, 100
			pet := w.petAt(e, e.pets.Battle)
			prepareRetryPair(e, pet)
			pet.HP = w.petMaxHP(pet)
			loadout := w.residentTrainingLoadout(e)
			r.training.known = map[int]residentTrainingSample{west.Index: {UnsafeLoadout: &loadout,
				UnsafeUntil: now.Add(-3 * time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
			retry, ok := w.residentDangerRetryAt(e, west)
			if !ok || !retry.local {
				t.Skip("the west field is not a local retry here")
			}
			if !w.runResidentDangerRetry(e, retry, *now) {
				t.Fatal("the retry should run")
			}
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
			*now = now.Add(time.Minute)
			if !w.checkResidentRetryProbe(e) {
				t.Fatalf("the walk should be on the trip: %s", w.residentRetryProbeBreak(e))
			}
		}

		// 2. Arrived and training, with the anchor still in the target
		// field, the resident steps out and goes down in the next field.
		setupRetry()
		anchor := r.training.replacement
		w.placeOnFloor(e, 300, anchor.x, anchor.y, e.dir)
		w.grindAIResident(e, anchor)
		if !w.checkResidentRetryProbe(e) {
			t.Fatalf("training in the target field is on the trip: %s", w.residentRetryProbeBreak(e))
		}
		r.training.assigned, r.training.floor, r.training.anchor = true, 300, anchor
		w.placeOnFloor(e, 300, 527, 148, e.dir) // the east field
		ordinary("left the area with its anchor kept", east, west.Index)

		// 3. A same-map walk whose target is dropped, no new one chosen; the
		// resident stays on the map and goes down in the next field.
		setupRetry()
		r.training.replacementFloor, r.training.assigned = 0, false
		if got := w.residentRetryProbeBreak(e); got != "left the retry trip" {
			t.Fatalf("a dropped walk target should end the token, got %q", got)
		}
		ordinary("target dropped on the same map", east, west.Index)
	})
}

// retryFixtureWest readies the replay resident at (527,148) for a careful
// retry of an old report on Jiru's west field, like the real executor sees it.
func retryFixtureWest(t *testing.T, w *World, e *entity, now *time.Time) (*data.EncountArea, residentDangerRetry) {
	t.Helper()
	r := e.aiActor.resident
	east, west := w.residentEncounterArea(312), w.residentEncounterArea(470)
	if east == nil || west == nil || east.Floor != 300 {
		t.Skip("no Jiru fields")
	}
	r.downGuard, r.nativeRouteID = residentDownGuard{}, ""
	r.training.replacementFloor, r.training.assigned = 0, false
	w.placeOnFloor(e, 300, 527, 148, e.dir)
	monster := w.residentAreaMonsterLevel(e, west)
	if monster <= 0 {
		t.Skip("no monsters in the west field")
	}
	e.char.Level, e.char.HP, e.char.Charm = monster+3, -1, 100
	pet := w.petAt(e, e.pets.Battle)
	prepareRetryPair(e, pet)
	pet.HP = w.petMaxHP(pet)
	loadout := w.residentTrainingLoadout(e)
	r.training.known = map[int]residentTrainingSample{west.Index: {UnsafeLoadout: &loadout,
		UnsafeUntil: now.Add(-3 * time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
	retry, ok := w.residentDangerRetryAt(e, west)
	if !ok || !retry.local {
		t.Skip("the west field is not a local retry here")
	}
	return west, retry
}

// With STONEAGE_AI_DANGER_RETRY unset (the default) nothing on the retry
// path runs through the real decision entry: no option, no token, the
// danger evidence stays, and downs block only by the ordinary rule.
func TestResidentDecisionDangerRetryOffByDefault(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		west, _ := retryFixtureWest(t, w, e, now)
		before := r.training.known[west.Index]
		d := residentTrainingDiagnosis{Level: e.char.Level, Gaps: []residentGapCount{{Gap: residentGapRoute, Spots: 3}}}
		if !slices.ContainsFunc(w.residentDecisionOptions(e, d), func(o residentDecisionOption) bool { return o.Kind == residentOptionRetrySpot }) {
			t.Skip("the fixture offers no retry even with the flag on")
		}
		w.aiActors.dangerRetry = false // the production default
		for round := range 12 {
			w.stepResidentWaitCap(e)
			*now = now.Add(5 * time.Minute)
			if r.downGuard.probe != nil {
				t.Fatalf("round %d: no retry token may exist with the flag off", round)
			}
			after := r.training.known[west.Index]
			if after.UnsafeLoadout == nil || !after.UnsafeUntil.Equal(before.UnsafeUntil) {
				t.Fatalf("round %d: the danger evidence must stay: %+v", round, after)
			}
		}
		if slices.ContainsFunc(w.residentDecisionOptions(e, d), func(o residentDecisionOption) bool { return o.Kind == residentOptionRetrySpot }) ||
			w.aiActors.decisions.ByKind[residentOptionRetrySpot] != 0 {
			t.Fatal("the retry is never offered or chosen with the flag off")
		}
		// Downs block only by the ordinary three-down rule.
		w.noteResidentCharacterDown(e, west)
		w.noteResidentCharacterDown(e, west)
		if w.residentDownBlocked(e, west.Index) {
			t.Fatal("two downs must not block")
		}
		w.noteResidentCharacterDown(e, west)
		if !w.residentDownBlocked(e, west.Index) {
			t.Fatal("the third down blocks as on ai-game")
		}
	})
}

// Codex blocker 2 on 2bff1f683: the evidence the retry set aside comes back
// when the token ends before the probe succeeds; a newer record wins; a
// probe that ran its course keeps it cleared.
func TestResidentDecisionRetryRestoresTheEvidenceWhenItEndsEarly(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		run := func() (*data.EncountArea, residentTrainingSample) {
			west, retry := retryFixtureWest(t, w, e, now)
			old := r.training.known[west.Index]
			if !w.runResidentDangerRetry(e, retry, *now) || r.training.known[west.Index].UnsafeLoadout != nil {
				t.Fatal("the retry should run and set the report aside")
			}
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
			return west, old
		}
		restored := func(name string, west *data.EncountArea, old residentTrainingSample) {
			t.Helper()
			got := r.training.known[west.Index]
			if r.downGuard.probe != nil || got.UnsafeLoadout == nil || !got.UnsafeUntil.Equal(old.UnsafeUntil) ||
				w.residentTrainingSpotAllowed(e, west) {
				t.Fatalf("%s: the old evidence should hold ordinary spot choice again: %+v", name, got)
			}
		}
		// A shared assist takes over before departure.
		west, old := run()
		r.sharedAssist = &residentSharedAssist{entity: e}
		w.checkResidentRetryProbe(e)
		restored("takeover", west, old)
		r.sharedAssist = nil
		// The trip never sets off.
		west, old = run()
		r.training.replacementFloor = 0
		w.placeOnFloor(e, 300, 600, 600, e.dir)
		*now = now.Add(residentRetryProbeStart)
		w.checkResidentRetryProbe(e)
		if r.downGuard.probe == nil {
			restored("never set off", west, old)
		}
		// Reassigned elsewhere before departure.
		west, old = run()
		r.training.replacement = aiWaypoint{x: 527, y: 150}
		w.checkResidentRetryProbe(e)
		restored("reassigned", west, old)
		// A newer record at the same place is kept.
		west, _ = run()
		newer := residentTrainingSample{UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}
		r.training.known[west.Index] = newer
		r.returning = true
		w.checkResidentRetryProbe(e)
		r.returning = false
		if got := r.training.known[west.Index]; !got.UnsafeUntil.Equal(newer.UnsafeUntil) || got.UnsafeLoadout != nil {
			t.Fatalf("the newer record should win: %+v", got)
		}
		// The probe ran its course in the area: the evidence stays cleared.
		west, _ = run()
		anchor := r.training.replacement
		w.placeOnFloor(e, 300, anchor.x, anchor.y, e.dir)
		w.checkResidentRetryProbe(e)
		*now = now.Add(residentDangerRetryProbe)
		w.checkResidentRetryProbe(e)
		if r.downGuard.probe != nil || r.training.known[west.Index].UnsafeLoadout != nil {
			t.Fatal("a probe that ran its course in the area keeps the report cleared")
		}
	})
}

// Codex blocker 1 on 2bff1f683: an old training anchor left in another field
// is no reassignment; a down on the way still blocks, and a real
// reassignment still does not.
func TestResidentDecisionRetryKeepsAnOldAnchorFromBefore(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		east := w.residentEncounterArea(312)
		for _, reassign := range []bool{false, true} {
			west, retry := retryFixtureWest(t, w, e, now)
			r.training.assigned, r.training.floor, r.training.anchor = true, 300, aiWaypoint{x: 527, y: 148} // east field
			if !w.runResidentDangerRetry(e, retry, *now) {
				t.Fatal("the retry should run")
			}
			r.decision.active = &residentDecisionActive{kind: residentOptionRetrySpot, at: *now}
			*now = now.Add(time.Minute)
			if !w.checkResidentRetryProbe(e) {
				t.Fatalf("the old anchor must not end the token: %s", w.residentRetryProbeBreak(e))
			}
			if reassign {
				r.training.anchor = aiWaypoint{x: 530, y: 150}
			}
			w.noteResidentCharacterDown(e, east)
			if blocked := w.residentDownBlocked(e, west.Index); blocked == reassign {
				t.Fatalf("reassigned=%v: blocked=%v", reassign, blocked)
			}
		}
	})
}

func TestResidentDecisionSeparatesPersonalPayout(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		kind := residentOptionLowerSpot
		pace := w.residentIdleSpeed(*now)
		run := func(mult int, verified bool) {
			a := &residentDecisionActive{at: *now, measureAt: now.Add(residentDecisionOutcomeAfter), level: e.char.Level, exp: e.char.Exp, trans: e.char.Trans, kind: kind, area: 42, pace: pace, score: residentScoreTotal(e.aiActor.resident)}
			e.aiActor.resident.decision.active = a
			e.char.Exp += 30 * mult
			e.aiActor.resident.training.points += float64(15 * mult)
			receipt := &residentPracticeBase{Pace: pace, Score: 5, XPPerMinute: 10}
			end := now.Add(3 * time.Minute)
			a.observePractice(43, *now, end, receipt)
			a.observePractice(42, now.Add(-time.Minute), end, receipt)
			a.observePractice(42, *now, end, &residentPracticeBase{Pace: pace + 1, Score: 50, XPPerMinute: 100})
			if verified {
				a.observePractice(42, *now, end, receipt)
				a.observePractice(42, *now, end, receipt)
			}
			*now = a.measureAt
			w.settleResidentDecision(e, *now, false)
		}
		run(10, false)
		if w.trainingReturnFor(kind).count != 0 {
			t.Fatal("missing proof affected ranking")
		}
		run(1, true)
		run(10, true)
		stats := w.aiActors.decisions.Outcomes[kind]
		if stats.Count != 3 || stats.XPPerHour != 630 || stats.ScorePerHour != 315 {
			t.Fatalf("actual stats changed: %+v", stats)
		}
		learned := w.trainingReturnFor(kind)
		if learned.count != 2 || learned.xpPerHour != 90 || learned.scorePerHour != 45 {
			t.Fatalf("wrong comparable yields: %+v", learned)
		}
		opt := residentDecisionOption{Kind: kind, GainPerHour: 15}
		w.applyResidentDecisionLearning(&opt)
		if opt.GainPerHour != 35 || opt.XPPerHour != 90 || w.residentExpectedXP(opt) != 90 {
			t.Fatalf("payout leaked into ranking: %+v", opt)
		}
		e.char.Exp = 0
		r := e.aiActor.resident
		a := &residentDecisionActive{kind: kind, at: *now, measureAt: now.Add(residentDecisionOutcomeAfter), level: e.char.Level, trans: e.char.Trans, pace: pace}
		r.decision.active = a
		a.observePractice(42, *now, now.Add(3*time.Minute), &residentPracticeBase{Pace: pace, Score: 5, XPPerMinute: 10})
		e.char.Exp = w.game.Battle.NextLevelExp(e.char.Level) * 9 / 10
		*now = a.measureAt
		w.settleResidentDecision(e, *now, false)
		if w.aiActors.decisions.OutlierOutcomes != 1 || w.trainingReturnFor(kind).count != 3 || w.trainingReturnFor(kind).xpPerHour != 90 {
			t.Fatal("actual outlier changed verified training evidence")
		}
		// A delayed settlement must neither dilute the window nor add later XP.
		late := &residentDecisionActive{kind: kind, at: *now, measureAt: now.Add(residentDecisionOutcomeAfter), level: e.char.Level, exp: e.char.Exp, trans: e.char.Trans, pace: pace}
		r.decision.active = late
		receipt := &residentPracticeBase{Pace: pace, Score: 5, XPPerMinute: 10}
		late.observePractice(42, *now, now.Add(3*time.Minute), receipt)
		late.observePractice(42, late.measureAt, late.measureAt.Add(5*time.Minute), receipt)
		*now = late.measureAt.Add(residentDecisionOutcomeAfter)
		w.settleResidentDecision(e, *now, false)
		if got := w.trainingReturnFor(kind); got.count != 4 || got.xpPerHour != 90 || got.scorePerHour != 45 {
			t.Fatalf("late settlement distorted the original window: %+v", got)
		}
		w.residentPace = &residentPacing{hostLimit: pace + 1}
		if w.trainingReturnFor(kind).count != 0 {
			t.Fatal("mixed idle speeds")
		}
	})
}

func TestResidentDecisionPendingPaceChange(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "off")
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		runs := map[string]int{}
		pace := w.residentIdleSpeed(*now)
		for _, replied := range []bool{true, false} {
			opts := testOptions(100, 95, runs)
			r.decision.pending = &residentDecisionPending{pace: pace, started: now.Add(-residentDecisionModelTimeout), options: opts, diag: testDiagnosis(), asked: true, replied: replied}
			w.residentPace = &residentPacing{hostLimit: pace + 1}
			if w.continueResidentDecision(e, &r.waitCap, *now) || r.decision.pending != nil || len(runs) != 0 {
				t.Fatal("ran old pace choice after speed changed")
			}
		}
	})
}

// Crossing the gate preserves the episode, progress ends it. Both retire
// its question on observation, even if there is no next decision step.
func TestResidentDecisionMeteredAtTrainingGate(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		beforeCallback, progress bool
		want                     residentMeteredReplies
	}{
		{"none", false, false, residentMeteredReplies{Applied: 1}},
		{"gate_before_callback", true, false, residentMeteredReplies{StaleAtCallback: 1}},
		{"gate_after_callback", false, false, residentMeteredReplies{DroppedAfterDelivery: 1}},
		{"progress_before_callback", true, true, residentMeteredReplies{StaleAtCallback: 1}},
		{"progress_after_callback", false, true, residentMeteredReplies{DroppedAfterDelivery: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, requests := decisionResident(t, w, `{"goal":"pet_train"}`)
				r := e.aiActor.resident
				w.stepResidentWaitCap(e)
				start := r.waitCap.since
				*now = now.Add(residentWaitRemedyAfter)
				runs := map[string]int{}
				w.decideResidentTraining(e, &r.waitCap, *now, testDiagnosis(), testOptions(100, 95, runs), -1)
				q := r.decision.pending
				if q == nil || !q.asked || q.replied || r.waitCap.reason != residentVillageWait {
					t.Fatal("expected one unanswered village question")
				}
				// Wait for the worker to post the reply without draining the world.
				brain := w.aiActors.brain
				select {
				case brain.decisions <- struct{}{}:
					<-brain.decisions
				case <-time.After(10 * time.Second):
					t.Fatal("decision worker did not return")
				}
				select {
				case req := <-requests:
					for _, fact := range []string{`"diagnosis"`, `"lower_spot"`, `"pet_train"`} {
						if !strings.Contains(req.input, fact) {
							t.Fatalf("missing decision input %s", fact)
						}
					}
				default:
					t.Fatal("missing model request")
				}
				*now = now.Add(5 * time.Second)
				retire := func() {
					t.Helper()
					if tc.progress {
						e.char.Level++
						r.training.gateLayover = false
						c, _ := w.observeResidentWait(e, *now)
						if c.since.Equal(start) || r.decision.pending != nil {
							t.Fatal("progress must retire the old question immediately")
						}
						return
					}
					if !w.warpForAny(e, fishingOutskirts, 114, 663, false) {
						t.Fatal("cannot place resident outside the gate")
					}
					r.training.gateLayover = false
					w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "复查路线", Result: "无路"})
					if r.decision.pending != q {
						t.Fatal("question disappeared before the gate observation")
					}
					c, waiting := w.observeResidentWait(e, *now)
					if !waiting || c.reason != residentTrainingRouteStall || !c.since.Equal(start) || r.decision.pending != nil {
						t.Fatal("expected the same wait and a retired village question")
					}
				}
				if tc.beforeCallback {
					retire()
				}
				w.drain()
				if q.replied == tc.beforeCallback || q.replied && q.reply.Goal != residentOptionPetTrain || e.aiActor.planning {
					t.Fatal("reply did not match the current question")
				}
				if q.replied && w.residentDecisionStats().MeteredReplies != (residentMeteredReplies{}) {
					t.Fatal("a delivered reply is still pending until it runs or is dropped")
				}
				if tc.name == "none" {
					w.stepResidentTrainingDecision(e, &r.waitCap, *now)
				} else if !tc.beforeCallback {
					retire()
				}
				if r.decision.pending != nil {
					t.Fatal("question still pending")
				}
				w.dropResidentDecisionQuestion(e) // cleanup must not count the same reply again
				s := w.residentDecisionStats().clone()
				if s.MeteredReplies != tc.want {
					t.Fatalf("metered replies = %+v, want %+v", s.MeteredReplies, tc.want)
				}
				t.Logf("metered=%d delivered=%t model=%d actions=%d fallback=%d", s.ModelMetered, q.replied, s.Model, len(runs), s.Fallback)
				if s.ModelCalls != 1 || s.ModelMetered != 1 || s.InputTokens != 240 || s.OutputTokens != 32 ||
					s.ModelInvalid != 0 || s.ModelTimeout != 0 || s.Fallback != 0 || s.NotApplied != 0 {
					t.Fatal("expected one metered reply and no fallback or rejected execution")
				}
				if tc.name == "none" {
					if s.Decisions != 1 || s.Model != 1 || runs[residentOptionPetTrain] != 1 || len(runs) != 1 || r.decision.active == nil {
						t.Fatal("the current choice should start once")
					}
				} else if s.Decisions != 0 || s.Model != 0 || len(runs) != 0 || r.decision.active != nil || len(r.decision.tried) != 0 {
					t.Fatal("a retired question started an action or recorded a trial")
				}
			})
		})
	}
}

func TestResidentDecisionMeteredExecutionRejected(t *testing.T) {
	w, _, _ := setup(t)
	var e *entity
	calls := 0
	w.Do(func() {
		var clock *time.Time
		e, clock, _ = decisionResident(t, w, `{"goal":"pet_train"}`)
		w.stepResidentWaitCap(e)
		*clock = clock.Add(residentWaitRemedyAfter)
		opts := testOptions(100, 95, map[string]int{})
		opts[1].run = func(*World, *entity, *residentWaitCap, time.Time) bool {
			calls++
			return false
		}
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *clock, testDiagnosis(), opts, -1)
	})
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		r := e.aiActor.resident
		w.stepResidentTrainingDecision(e, &r.waitCap, w.now())
		w.stepResidentTrainingDecision(e, &r.waitCap, w.now())
		s := w.residentDecisionStats()
		if calls != 1 || s.Model != 1 || s.NotApplied != 1 || s.ModelMetered != 1 ||
			s.MeteredReplies != (residentMeteredReplies{NotApplied: 1}) || r.decision.active != nil {
			t.Fatalf("rejected choice must not start practice: calls=%d, stats=%+v", calls, s)
		}
	})
}

// Retry lifecycle fixtures need actual combat stats as well as levels.
func prepareRetryPair(e *entity, pet *Pet) {
	e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 180, 180, 180, 100
	pet.Level, pet.VariableAI = e.char.Level, 10000
	pet.Vital, pet.Str, pet.Tgh, pet.Dex = 18000, 18000, 18000, 10000
}
