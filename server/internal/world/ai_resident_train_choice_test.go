package world

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// #633: a waiting resident with a usable training option takes it, unless
// other work clearly beats it; the trip back to the hub never wins over it.
// Work of about equal worth goes to the model, which chooses by personality.

func TestResidentDecisionKeepsAUsableTrainingOption(t *testing.T) {
	opt := func(id, kind string, gain float64) residentDecisionOption {
		return residentDecisionOption{ID: id, Kind: kind, GainPerHour: gain}
	}
	ids := func(opts []residentDecisionOption) []string {
		var out []string
		for _, o := range opts {
			out = append(out, o.ID)
		}
		return out
	}
	all := func() []residentDecisionOption {
		return []residentDecisionOption{
			opt("activity:freight", residentOptionActivity, 70), // better, but not clearly
			opt("activity:quest", residentOptionActivity, 200),  // clearly better
			opt("activity:shop", residentOptionActivity, 10),    // clearly worse
			opt(residentOptionHubTravel, residentOptionHubTravel, 400),
			opt(residentOptionPetTrain, residentOptionPetTrain, 60),
			opt(residentOptionTrainSpot, residentOptionTrainSpot, 50),
		}
	}
	got := residentPreferTraining(all())
	if want := []string{"activity:freight", "activity:quest", residentOptionPetTrain, residentOptionTrainSpot}; !slices.Equal(ids(got), want) {
		t.Fatalf("with a training option the hub trip and clearly worse work leave: got %v want %v", ids(got), want)
	}
	if i := slices.IndexFunc(got, residentResumesTraining); i < 0 || !got[i].Training || got[0].Training {
		t.Fatalf("the training option should be marked for the model: %+v", got)
	}
	// Without a training option nothing is removed: the hub trip is how a
	// remote resident gets back to training (#570).
	noTraining := all()[:5]
	if got := residentPreferTraining(slices.Clone(noTraining)); len(got) != 5 || got[3].Training {
		t.Fatalf("without a training option the list stays as it is: %v", ids(got))
	}
	// A lower-tier spot counts as training too.
	lower := append(all()[:5], opt(residentOptionLowerSpot, residentOptionLowerSpot, 50))
	if got := ids(residentPreferTraining(lower)); slices.Contains(got, residentOptionHubTravel) || slices.Contains(got, "activity:shop") ||
		!slices.Contains(got, "activity:freight") {
		t.Fatalf("a lower-tier spot also keeps the hub trip and clearly worse work out: %v", got)
	}

	// The fallback puts training before other fights and remedies, but
	// recovery still comes first when fighting is unsafe.
	w := &World{aiActors: &aiActorRoster{}}
	opts := []residentDecisionOption{
		opt("activity:forage", residentOptionActivity, 90),
		opt(residentOptionPetClinic, residentOptionPetClinic, 120),
		opt(residentOptionTrainSpot, residentOptionTrainSpot, 50),
	}
	opts[0].ID = residentOptionActivity + ":forage"
	opts[0].XPPerHour = 5000
	if got := opts[w.residentFallbackChoice(opts, testDiagnosis())].ID; got != residentOptionTrainSpot {
		t.Fatalf("the fallback should take the training option first, got %s", got)
	}
	unsafe := testDiagnosis()
	unsafe.Gaps = append(unsafe.Gaps, residentGapCount{Gap: residentGapSupplies, Spots: 1})
	if got := opts[w.residentFallbackChoice(opts, unsafe)].ID; got != residentOptionPetClinic {
		t.Fatalf("unsafe fighting should still send the resident to recover, got %s", got)
	}

	// A disobedient battle pet gets its loyalty fixed before any fight.
	loyal := append(slices.Clone(opts), opt(residentOptionPetLoyalty, residentOptionPetLoyalty, 10))
	disobedient := testDiagnosis()
	disobedient.disobedient = true
	if got := loyal[w.residentFallbackChoice(loyal, disobedient)].ID; got != residentOptionPetLoyalty {
		t.Fatalf("a pet that would attack its owner should be fixed first, got %s", got)
	}
	if got := loyal[w.residentFallbackChoice(loyal, testDiagnosis())].ID; got != residentOptionTrainSpot {
		t.Fatalf("an obedient pet leaves the training option first, got %s", got)
	}

	// An obvious fix runs before a training option only when it clearly
	// beats it.
	fixes := []residentDecisionOption{opt(residentOptionBag, residentOptionBag, 60), opt(residentOptionTrainSpot, residentOptionTrainSpot, 50)}
	if residentDominatesTraining(fixes, 0) {
		t.Fatal("a fix of about equal worth must not run before the training option")
	}
	fixes[0].GainPerHour = 200
	if !residentDominatesTraining(fixes, 0) || !residentDominatesTraining(fixes[:1], 0) {
		t.Fatal("a clearly better fix, or one without a training option, still runs")
	}
}

// trainChoiceOptions are a usable training spot and freight work, whose
// actions only count their runs; the list passes through the training filter
// like the decision point's candidates.
func trainChoiceOptions(train, freight float64, runs map[string]int) []residentDecisionOption {
	run := func(id string) func(*World, *entity, *residentWaitCap, time.Time) bool {
		return func(*World, *entity, *residentWaitCap, time.Time) bool { runs[id]++; return true }
	}
	return residentPreferTraining([]residentDecisionOption{
		{ID: "activity:freight", Kind: residentOptionActivity, Label: "运货", GainPerHour: freight, Risk: "low", Source: "estimate", run: run("activity:freight")},
		{ID: residentOptionHubTravel, Kind: residentOptionHubTravel, Label: "回枢纽村", GainPerHour: 400, Risk: "low", Source: "estimate", run: run(residentOptionHubTravel)},
		{ID: residentOptionTrainSpot, Kind: residentOptionTrainSpot, Label: "练级点", GainPerHour: train, Risk: "low", Source: "measured", run: run(residentOptionTrainSpot)},
	})
}

func TestResidentDecisionAsksTheModelBetweenTrainingAndCloseWork(t *testing.T) {
	w, _, _ := setup(t)
	var requests chan loreRequest
	var e *entity
	runs := map[string]int{}
	w.Do(func() {
		var now *time.Time
		e, now, requests = decisionResident(t, w, `{"goal":"activity:freight","reason":"性格偏好跑商，两者收益接近"}`)
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		opts := trainChoiceOptions(100, 110, runs)
		if len(opts) != 2 || slices.ContainsFunc(opts, func(o residentDecisionOption) bool { return o.Kind == residentOptionHubTravel }) {
			t.Fatalf("close work stays and the hub trip leaves: %+v", opts)
		}
		// The single obvious fix, only about as good as the training option,
		// does not run by itself either.
		opts = append(opts, residentDecisionOption{ID: residentOptionPetTrain, Kind: residentOptionPetTrain, Fixes: residentGapPet,
			GainPerHour: 95, run: func(*World, *entity, *residentWaitCap, time.Time) bool { runs[residentOptionPetTrain]++; return true }})
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), opts, len(opts)-1)
		if e.aiActor.resident.decision.pending == nil || len(runs) != 0 || w.aiActors.decisions.ModelCalls != 1 {
			t.Fatalf("training against close work should go to the model: %v %+v", runs, w.aiActors.decisions)
		}
	})
	select {
	case request := <-requests:
		for _, want := range []string{`"activity:freight"`, `"training":true`} {
			if !strings.Contains(request.input, want) {
				t.Fatalf("model input misses %s", want)
			}
		}
		// training is information only; a close choice follows personality.
		if !strings.Contains(request.instructions, "training 为 true") || strings.Contains(request.instructions, "优先选") ||
			!strings.Contains(request.instructions, "personality") {
			t.Fatalf("the model should choose close options by personality, not be told to prefer training: %s", request.instructions)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the model was not asked")
	}
	// The model's non-training choice is honored.
	waitActorCondition(t, w, func() bool {
		p := e.aiActor.resident.decision.pending
		return p != nil && p.replied
	})
	w.Do(func() {
		r := e.aiActor.resident
		w.stepResidentTrainingDecision(e, &r.waitCap, w.now())
		stats := w.aiActors.decisions
		if runs["activity:freight"] != 1 || len(runs) != 1 || stats.Model != 1 || stats.Fallback != 0 || r.decision.pending != nil {
			t.Fatalf("the model's choice of close work should run: %v %+v", runs, stats)
		}
		if events := decisionEvents(e, "练级决策"); len(events) != 1 || events[0].Decision.Source != "model" ||
			!strings.Contains(events[0].Text, "性格偏好跑商") {
			t.Fatalf("the model's reason should be recorded: %+v", events)
		}
	})
}

func TestResidentDecisionTrainingChoiceWithoutTheModel(t *testing.T) {
	// Training that clearly beats the work is taken by the rule.
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, requests := decisionResident(t, w, `{"goal":"activity:freight","reason":"x"}`)
		w.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		w.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), trainChoiceOptions(200, 60, runs), -1)
		stats := w.aiActors.decisions
		if runs[residentOptionTrainSpot] != 1 || len(runs) != 1 || stats.Rule != 1 || stats.ModelCalls != 0 || len(requests) != 0 ||
			e.aiActor.resident.decision.pending != nil {
			t.Fatalf("dominant training should run without the model: %v %+v", runs, stats)
		}
	})
	// Close work without any model: the fallback takes training first.
	w2, _, _ := setup(t)
	w2.Do(func() {
		e, now, _ := decisionResident(t, w2, "")
		w2.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		w2.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, testDiagnosis(), trainChoiceOptions(100, 110, runs), -1)
		stats := w2.aiActors.decisions
		if runs[residentOptionTrainSpot] != 1 || len(runs) != 1 || stats.ModelUnavailable != 1 || stats.ModelCalls != 0 {
			t.Fatalf("without a model the fallback should take training: %v %+v", runs, stats)
		}
	})
	// An urgent remedy is taken by the rule even when training is about as
	// good: recovery when fighting is unsafe.
	w3, _, _ := setup(t)
	w3.Do(func() {
		e, now, requests := decisionResident(t, w3, `{"goal":"train_spot","reason":"x"}`)
		w3.stepResidentWaitCap(e)
		*now = now.Add(residentWaitRemedyAfter)
		runs := map[string]int{}
		opts := append(trainChoiceOptions(100, 10, runs), residentDecisionOption{ID: residentOptionClinic, Kind: residentOptionClinic,
			Fixes: residentGapSupplies, GainPerHour: 90, run: func(*World, *entity, *residentWaitCap, time.Time) bool { runs[residentOptionClinic]++; return true }})
		unsafe := testDiagnosis()
		unsafe.Gaps = append(unsafe.Gaps, residentGapCount{Gap: residentGapSupplies, Spots: 1})
		w3.decideResidentTraining(e, &e.aiActor.resident.waitCap, *now, unsafe, opts, -1)
		if runs[residentOptionClinic] != 1 || len(runs) != 1 || w3.aiActors.decisions.ModelCalls != 0 || len(requests) != 0 {
			t.Fatalf("unsafe fighting should be treated first by the rule: %v %+v", runs, w3.aiActors.decisions)
		}
	})
}

func TestResidentDecisionTakesAFreedTrainingSpotEarly(t *testing.T) {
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
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 1_000_000, 1_000_000, 1_000_000, 1_000_000
		pet.HP = w.petMaxHP(pet)
		r.nextPetQuest = now.Add(time.Hour)
		d := w.diagnoseResidentTraining(e, residentVillageWait)
		opts := w.residentDecisionCandidates(e, d, *now)
		i := slices.IndexFunc(opts, func(o residentDecisionOption) bool {
			return o.Kind == residentOptionTrainSpot && strings.Contains(o.Label, "练级传送员")
		})
		if i < 0 {
			t.Fatalf("a fitting transport stop should be an option: %+v", opts)
		}
		if residentObviousFix(d, opts) >= 0 {
			t.Fatalf("the case is not about an obvious fix: %+v", d.Gaps)
		}
		w.stepResidentWaitCap(e)
		*now = now.Add(30 * time.Second)
		w.stepResidentWaitCap(e)
		if w.aiActors.decisions.Decisions != 0 {
			t.Fatal("the training option still waits for a few rechecks")
		}
		// Well before the remedy rung the open spot is taken.
		*now = now.Add(residentDecisionObviousAfter)
		if now.Sub(r.waitCap.since) >= residentWaitRemedyAfter {
			t.Fatal("the check must run before the remedy rung")
		}
		w.stepResidentWaitCap(e)
		stats := w.aiActors.decisions
		events := decisionEvents(e, "练级决策")
		if stats.Decisions != 1 || stats.ByKind[residentOptionTrainSpot] != 1 || len(events) != 1 ||
			events[0].Decision.Kind != residentOptionTrainSpot || stats.ModelCalls != 0 {
			t.Fatalf("the freed spot should be taken early by the rules: %+v %+v", stats, events)
		}
		if stats.NotApplied != 0 || r.training.gateTransport.floor == 0 && e.floor == fishingVillage {
			t.Fatalf("the resident should head for the training transport: %+v", r.training.gateTransport)
		}
	})
}
