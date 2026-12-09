package world

import (
	"context"
	"strings"
	"testing"
	"time"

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
	arm, body := 0, 0
	for id, def := range w.game.Items {
		switch data.EquipSlot(def.Type) {
		case data.SlotArm:
			if (arm == 0 || id < arm) && w.canEquip(e, &Item{ID: id}, data.SlotArm) == nil {
				arm = id
			}
		case data.SlotBody:
			if (body == 0 || id < body) && w.canEquip(e, &Item{ID: id}, data.SlotBody) == nil {
				body = id
			}
		}
	}
	if arm == 0 || body == 0 {
		t.Skip("no basic gear in the test data")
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
		// It feeds the ladder: the episode is escalated and the option tried.
		if r.waitCap.stage != residentWaitRemedy || w.aiActors.waitEscalations.Episodes != 1 ||
			len(r.waitCap.remedies) != 1 || !strings.Contains(r.waitCap.remedies[0], "低一档") {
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
			if runs[residentOptionLowerSpot] != 1 || stats.ModelInvalid != 1 || stats.Fallback != 1 || stats.Model != 0 {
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
		for i := range w.aiActors.brain.planningCalls {
			w.aiActors.brain.planningCalls[i] = *now
		}
		runs := map[string]int{}
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), testOptions(100, 95, runs), -1)
		stats := w.aiActors.decisions
		if runs[residentOptionLowerSpot] != 1 || stats.ModelBudget != 1 || stats.ModelCalls != 0 || len(requests) != 0 ||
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
		// Twenty minutes and one and a half levels later: 450% per hour.
		e.char.Level++
		e.char.Exp = w.game.Battle.NextLevelExp(e.char.Level) / 2
		r.training.points += 30
		*now = now.Add(residentDecisionOutcomeAfter - time.Minute)
		w.settleResidentDecision(e, *now, false)
		if r.decision.active == nil {
			t.Fatal("the outcome must wait for its window")
		}
		*now = now.Add(time.Minute)
		w.settleResidentDecision(e, *now, false)
		stat := w.aiActors.decisions.Outcomes[residentOptionLowerSpot]
		if r.decision.active != nil || stat.Count != 1 || stat.XPPerHour <= 0 ||
			stat.LevelPercentPerHour < 445 || stat.LevelPercentPerHour > 455 || stat.ScorePerHour != 90 {
			t.Fatalf("the outcome should record XP, level and score per hour: %+v", stat)
		}
		events := decisionEvents(e, "练级决策结果")
		if len(events) != 1 || events[0].Decision.Outcome == nil || events[0].Decision.Outcome.Minutes != 20 {
			t.Fatalf("the outcome should be a structured history event: %+v", events)
		}
		// The next estimate of the same kind blends in what happened.
		opt := residentDecisionOption{Kind: residentOptionLowerSpot, GainPerHour: 10}
		w.applyResidentDecisionLearning(&opt)
		if opt.Source != "learned" || opt.GainPerHour != 50 {
			t.Fatalf("learning should blend the prior with the realized outcome: %+v", opt)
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
		pet.Level, pet.HP = 60, w.petMaxHP(pet)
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
		// spot: an ordinary option, which waits for the remedy rung.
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
			r.circuit.homeFloor = -2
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
		if !hub.run(w, e, &r.waitCap, *now) || e.floor != r.circuit.villageFloor {
			t.Fatalf("the hub trip should take the resident home, now on floor %d", e.floor)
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
