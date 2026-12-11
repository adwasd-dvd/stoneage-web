package world

import (
	"strings"
	"testing"
	"time"
)

// #633 (#610 phase 2): a battle pet under the safe loyalty line of 20 gets the
// native remedy, a charm treatment at the village stylist, when the resident
// can afford one that brings a pet it carries back over the line.
func TestResidentRaisesCharmForADisobedientBattlePet(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingClinic, 11, 10)
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		// Lv.62 with charm 10: the pet's loyalty is 1.1 × charm, less 30 from
		// past falls, so it is 0 now and reaches 20 at charm 50.
		e.char.Level, e.char.HP, e.char.Charm = 62, -1, 10
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Skip("the fixture resident has no battle pet")
		}
		pet.Level, pet.ModAI, pet.VariableAI = 62, 100, -3000
		pet.HP = w.petMaxHP(pet)
		for i := range e.pets.Pets {
			if i != e.pets.Battle {
				e.pets.Pets[i] = nil
			}
		}
		e.pets.Ride, e.pets.Standby = -1, 0
		if loyalty := w.petLoyalty(e, pet); loyalty >= residentSafeBattleLoyalty {
			t.Fatalf("the setup needs a disobedient pet, loyalty %d", loyalty)
		}
		p.resident.training.known = map[int]residentTrainingSample{}

		// Too poor for the course: nothing to buy.
		e.char.Gold = w.residentCashReserve(e) + 1000
		if got := w.residentLoyaltyCharmPet(e); got != nil {
			t.Fatal("a course the resident cannot afford must not be started")
		}
		e.char.Gold = w.residentCashReserve(e) + 400_000
		if got := w.residentLoyaltyCharmPet(e); got != pet {
			t.Fatalf("the battle pet should get the charm treatment, got %v", got)
		}
		if purpose := w.residentCharmPurpose(e); purpose == "" {
			t.Fatal("the stylist trip needs a purpose")
		}

		// The decision point offers it for the loyalty gap, and also when
		// the pet was put away and only the pet gap shows.
		for _, gap := range []string{residentGapLoyalty, residentGapPet} {
			opts := w.residentDecisionOptions(e, residentTrainingDiagnosis{Level: e.char.Level,
				Gaps: []residentGapCount{{Gap: gap, Spots: 3}}})
			if !hasOption(opts, residentOptionPetLoyalty) {
				t.Fatalf("gap %s: the charm treatment should be offered: %+v", gap, opts)
			}
		}
		opts := w.residentDecisionOptions(e, residentTrainingDiagnosis{Level: e.char.Level,
			Gaps: []residentGapCount{{Gap: residentGapLoyalty, Spots: 3}}})
		var option residentDecisionOption
		for _, o := range opts {
			if o.ID == residentOptionPetLoyalty {
				option = o
			}
		}
		if !strings.Contains(option.Label, "恢复魅力") || !strings.Contains(option.Label, "20") {
			t.Fatalf("the option should name the charm treatment: %q", option.Label)
		}
		gold := e.char.Gold
		if !option.run(w, e, nil, now) {
			t.Fatal("the option should start the charm script")
		}
		runCareTask(t, w, e, &now)
		w.stepResidentSharedAssist(e)
		if loyalty := w.petLoyalty(e, pet); loyalty < residentSafeBattleLoyalty || e.char.Gold >= gold || e.char.Charm < 50 {
			t.Fatalf("the stylist should bring the pet back over the line: loyalty %d charm %d gold %d→%d",
				loyalty, e.char.Charm, gold, e.char.Gold)
		}
		if w.residentLoyaltyCharmPet(e) != nil {
			t.Fatal("an obedient pet needs no more charm for this purpose")
		}

		// A pet the charm cannot help (too many falls) gives way to another
		// carried pet the charm can help.
		e.char.Charm = 10
		pet.VariableAI = -10000
		spare := *pet
		spare.VariableAI = -3000
		slot := (e.pets.Battle + 1) % len(e.pets.Pets)
		e.pets.Pets[slot] = &spare
		if got := w.residentLoyaltyCharmPet(e); got != &spare {
			t.Fatalf("the charm should work for the pet it can help, got %v", got)
		}
		// A carried pet that already obeys needs no charm: the ordinary pet
		// choice puts it out.
		spare.VariableAI = 10000
		if got := w.residentLoyaltyCharmPet(e); got != nil {
			t.Fatalf("an obedient pet is already carried, got %v", got)
		}
	})
}
