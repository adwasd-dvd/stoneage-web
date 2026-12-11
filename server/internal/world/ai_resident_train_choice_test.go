package world

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// #633: a waiting resident with a usable training option takes it, unless
// other work clearly beats it; the trip back to the hub never wins over it.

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
			opt("activity:freight", residentOptionActivity, 70),  // better, but not clearly
			opt("activity:quest", residentOptionActivity, 200),   // clearly better
			opt(residentOptionHubTravel, residentOptionHubTravel, 400),
			opt(residentOptionPetTrain, residentOptionPetTrain, 60),
			opt(residentOptionTrainSpot, residentOptionTrainSpot, 50),
		}
	}
	got := residentPreferTraining(all())
	if want := []string{"activity:quest", residentOptionPetTrain, residentOptionTrainSpot}; !slices.Equal(ids(got), want) {
		t.Fatalf("with a training option only clearly better work and remedies stay: got %v want %v", ids(got), want)
	}
	if i := slices.IndexFunc(got, residentResumesTraining); i < 0 || !got[i].Training || got[0].Training {
		t.Fatalf("the training option should be marked for the model: %+v", got)
	}
	// Without a training option nothing is removed: the hub trip is how a
	// remote resident gets back to training (#570).
	noTraining := all()[:4]
	if got := residentPreferTraining(slices.Clone(noTraining)); len(got) != 4 || got[2].Training {
		t.Fatalf("without a training option the list stays as it is: %v", ids(got))
	}
	// A lower-tier spot counts as training too.
	lower := append(all()[:4], opt(residentOptionLowerSpot, residentOptionLowerSpot, 50))
	if got := ids(residentPreferTraining(lower)); slices.Contains(got, residentOptionHubTravel) || slices.Contains(got, "activity:freight") {
		t.Fatalf("a lower-tier spot also keeps the hub trip and weaker work out: %v", got)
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
