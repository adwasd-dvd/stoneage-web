package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func remedyRecorded(p *aiActorProfile, prefix string) bool {
	for _, m := range p.history {
		if m.Kind == "脱困补救" && strings.HasPrefix(m.Text, prefix) {
			return true
		}
	}
	return false
}

// Remedy (a): a carried pet that meets the route's loyalty replaces the
// battle pet, and the history names the remedy (#523).
func TestResidentSwapsInLoyalPetForRouteAndRecordsRemedy(t *testing.T) {
	withRouteRequirement(t, "jaruga-namida-training", 70, 0)
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Charm = 53, 100
		route := residentNativeRouteByID("jaruga-namida-training")
		mainSlot := e.pets.Battle
		pet := w.petAt(e, mainSlot)
		pet.Level, pet.VariableAI = 45, -6000
		pet.HP = w.petMaxHP(pet)
		backup := *pet
		backup.VariableAI = 10000
		slot := e.pets.free()
		if slot < 0 {
			t.Fatal("scenario needs a free pet slot")
		}
		e.pets.Pets[slot] = &backup
		if w.residentRoutePetReady(e, route, e.pets.Battle) || !w.residentRoutePetReady(e, route, slot) {
			t.Fatalf("scenario: battle loyalty=%d backup loyalty=%d", w.petLoyalty(e, pet), w.petLoyalty(e, &backup))
		}
		if !w.equipResidentRoutePet(e, route) || e.pets.Battle != slot {
			t.Fatal("the loyal pet should take the battle slot")
		}
		if !remedyRecorded(p, "换上符合") {
			t.Errorf("the swap should be recorded as a remedy: %+v", p.history)
		}
		// A loyal but far weaker pet is not a remedy: the battle pet picker
		// would swap it straight back.
		weak := backup
		weak.Level, weak.Vital, weak.Str, weak.Tgh, weak.Dex = 12, 100, 100, 100, 100
		weak.HP = w.petMaxHP(&weak)
		e.pets.Pets[slot], e.pets.Battle = &weak, mainSlot
		if w.residentBattlePetValue(e, &weak)*2 >= w.residentBattlePetValue(e, pet) {
			t.Fatalf("scenario: weak value %d, main value %d", w.residentBattlePetValue(e, &weak), w.residentBattlePetValue(e, pet))
		}
		if got := w.residentRoutePetSlot(e, route); got >= 0 {
			t.Errorf("a far weaker loyal pet should not be swapped in for the route, got slot %d", got)
		}
		if !w.residentSeaPetRouteReady(e, slot) || w.residentSeaPetRouteReady(e, mainSlot) {
			t.Fatalf("scenario: only the weak pet should meet the sea loyalty (main %d, weak %d)",
				w.petLoyalty(e, pet), w.petLoyalty(e, &weak))
		}
		if got := w.residentSeaPetSlot(e); got == slot {
			t.Error("a far weaker loyal pet should not be swapped in for the sea either")
		}
	})
}

// Remedy (b): when loyalty several native levels away opens a route, the
// resident plans a practice stint for it instead of waiting (#523).
func TestResidentPlansMultiLevelPracticeForRouteLoyalty(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		w.rnd = rand.New(rand.NewPCG(15, 937))
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		anchor := residentAbuSixthHunt
		e := w.placeAIActor(p, 10006, anchor.x, anchor.y)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Gold = 53, -1, 60, 3000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 39, 0
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 8500, 8500, 8500, 6000
		pet.HP = w.petMaxHP(pet)
		// Keep the sea closed so the named route is what practice can open.
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1,
		}}
		// Require the loyalty the pet reaches only after three native levels.
		probe := *pet
		loyalty := []int{w.petLoyalty(e, &probe)}
		for range 3 {
			probe.Level++
			probe.addVariableAI(battle.AIFixPetLevelUp)
			loyalty = append(loyalty, w.petLoyalty(e, &probe))
		}
		if loyalty[3] <= loyalty[2] || loyalty[3] > 100 {
			t.Fatalf("scenario: loyalty does not grow per level: %v", loyalty)
		}
		for _, id := range []string{"giiru-forde-south-training", "giiru-danna-forde-return-training",
			"giiru-danna-training", "giiru-forde-training", "jaruga-namida-shallows-training",
			"jaruga-namida-reef-training", "jaruga-namida-deep-training"} {
			if residentNativeRouteByID(id) != nil {
				withRouteRequirement(t, id, 101, 0)
			}
		}
		withRouteRequirement(t, "jaruga-namida-training", loyalty[3], 0)
		plan := w.residentAbuPetPractice(e)
		if plan.nextRoute == nil || plan.nextRoute.ID != "jaruga-namida-training" || plan.target != pet.Level+3 {
			t.Fatalf("expected a three-level practice plan for Namida, got target %d route %+v (loyalty %v)", plan.target, plan.nextRoute, loyalty)
		}
		w.commitResidentAbuPractice(e, plan)
		if !remedyRecorded(p, "去练宠") {
			t.Errorf("the practice should be recorded as a remedy: %+v", p.history)
		}
		before := len(p.history)
		w.commitResidentAbuPractice(e, plan)
		if len(p.history) != before {
			t.Error("renewing the same practice plan should not repeat the record")
		}
	})
}

// Remedy (c): a pet that misses one route's loyalty still trains on a route
// whose requirement it meets, rather than waiting (#523).
func TestResidentTakesLowerLoyaltyRouteWhenHigherOneIsShort(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		door := r.circuit.returnVillage[r.doorOffset]
		e := w.placeAIActor(p, fishingOutskirts, door.x, door.y)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Gold = 61, -1, 100, 200000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 300, 300, 300, 120
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 55, 10000
		pet.HP = w.petMaxHP(pet)
		ready := func() (residentTrainingDestination, bool) { return w.residentNativeTrainingDestination(e) }
		first, ok := ready()
		if !ok || first.script == nil {
			t.Skip("no native route opens for this resident in the test data")
		}
		withRouteRequirement(t, first.script.ID, 101, 0)
		second, ok := ready()
		if !ok || second.script == nil || second.script.ID == first.script.ID {
			t.Fatalf("a route the pet still qualifies for should be chosen instead of waiting, got %+v ok=%v", second.script, ok)
		}
		if !w.residentRoutePetReady(e, second.script, e.pets.Battle) {
			t.Error("the fallback route must be one the pet meets")
		}
	})
}

// A sea pet chosen for departure stays chosen: the battle pet picker must not
// swap a stronger but disloyal pet back before the resident reaches the sea
// route, which replay 5 showed as endless swapping (#523).
func TestResidentKeepsSeaDeparturePetUntilTheSeaRoute(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Charm = 54, 100
		mainSlot := e.pets.Battle
		strong := w.petAt(e, mainSlot)
		strong.Level, strong.VariableAI = 40, -6000
		strong.Vital, strong.Str, strong.Tgh, strong.Dex = 9000, 14000, 9000, 7000
		strong.HP = w.petMaxHP(strong)
		loyal := *strong
		loyal.Level, loyal.VariableAI = 30, 10000
		loyal.Vital, loyal.Str, loyal.Tgh, loyal.Dex = 5000, 5000, 5000, 4000
		loyal.HP = w.petMaxHP(&loyal)
		slot := e.pets.free()
		e.pets.Pets[slot] = &loyal
		if w.residentSeaPetRouteReady(e, mainSlot) || !w.residentSeaPetRouteReady(e, slot) {
			t.Fatalf("scenario: strong loyalty %d, loyal loyalty %d", w.petLoyalty(e, strong), w.petLoyalty(e, &loyal))
		}
		if v, s := w.residentBattlePetValue(e, &loyal), w.residentBattlePetValue(e, strong); v*2 < s || v*115 > s*100 {
			t.Fatalf("scenario: the reserve must be worthy but clearly weaker (reserve %d, strong %d)", v, s)
		}
		w.equipResidentSeaPet(e)
		if e.pets.Battle != slot {
			t.Fatal("the loyal reserve should be chosen for the sea")
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot {
			t.Error("the battle pet picker should not undo the sea departure pet")
		}
	})
}

// The reef declares its own pet level requirement (90% of the resident's
// level). A pet short of it is remedied, by a practice stint toward the reef
// or by a route the pet does meet, and the resident does not just wait (#523).
func TestResidentRemediesReefPetLevelShortfall(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		w.rnd = rand.New(rand.NewPCG(15, 937))
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		anchor := residentAbuSixthHunt
		e := w.placeAIActor(p, 10006, anchor.x, anchor.y)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Gold = 53, -1, 100, 3000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
		reef := residentNativeRouteByID("jaruga-namida-reef-training")
		if reef == nil || reef.MinPetLevelPercent != 90 {
			t.Fatalf("the reef should declare its 90%% pet level requirement: %+v", reef)
		}
		need := (e.char.Level*reef.MinPetLevelPercent + 99) / 100
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = need-2, 10000
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 8500, 8500, 8500, 6000
		pet.HP = w.petMaxHP(pet)
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1,
		}}
		if w.residentRoutePetReady(e, reef, e.pets.Battle) {
			t.Fatal("scenario: the pet should be short of the reef's level requirement")
		}
		door := r.circuit.returnVillage[r.doorOffset]
		probe := *e
		probe.floor, probe.x, probe.y = fishingOutskirts, door.x, door.y
		d, ready := w.residentNativeTrainingDestination(&probe)
		plan := w.residentAbuPetPractice(e)
		switch {
		case ready && d.script != nil && d.script.ID == reef.ID:
			t.Fatal("a pet short of the reef's own level requirement must not be taken to the reef")
		case ready && d.script != nil:
			// A route the pet meets: the resident trains there instead of waiting.
			if !w.residentRoutePetReady(&probe, d.script, probe.pets.Battle) && residentRouteNeedsPet(d.script) {
				t.Errorf("the fallback route %s must be one the pet meets", d.script.Title)
			}
		case plan.nextRoute != nil && plan.target >= need:
			// Practice toward the reef's requirement.
		default:
			t.Fatalf("expected a lower route or practice toward pet Lv%d, got neither (plan %+v)", need, plan)
		}
	})
}
