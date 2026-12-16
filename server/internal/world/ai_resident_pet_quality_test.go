package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// TestResidentPetDownsCloseTheSpot reproduces the #601 run 4 loop (#610): a
// resident's battle pet keeps going down at one spot while the character
// wins. Three pet downs within the window, through the real battle end,
// make the resident leave and close the spot; ordinary spot choice and the
// decision point avoid it until the cooldown ends.
func TestResidentPetDownsCloseTheSpot(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		e.char.Level, e.char.HP, e.char.Charm = 52, -1, 100
		r := e.aiActor.resident
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if pet == nil || area == nil {
			t.Skip("fixture requires a pet and the native Danna encounter")
		}
		petDown := func() {
			pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
			e.pets.Battle = slot
			r.returning = false
			foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 20, HP: 100, MaxHP: 100, Atk: 1}
			w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
			ft := e.fight
			if ft == nil || !ft.b.F[ft.slot+5].Alive() {
				t.Fatal("fixture requires the pet in the native battle")
			}
			foe.HP, ft.b.F[ft.slot+5].HP = 0, 0
			w.endBattle(ft.room, 0)
			now = now.Add(5 * time.Minute)
		}
		petDown()
		petDown()
		if w.residentDownBlocked(e, area.Index) {
			t.Fatal("two pet downs must not close the spot yet")
		}
		petDown()
		if !w.residentPetDownBlocked(e, area.Index) || w.aiActors.decisions.PetDownBlocks != 1 {
			t.Fatalf("the third pet down within the window should close the spot: %+v", r.downGuard)
		}
		if !r.returning || r.training.assigned {
			t.Fatal("the resident should leave the spot")
		}
		// Healed, with a different loadout, it still may not go back.
		pet.HP = w.petMaxHP(pet)
		e.char.Tgh += 30
		if w.residentTrainingSpotAllowed(e, area) {
			t.Fatal("ordinary spot choice must avoid the spot in cooldown")
		}
		spot := w.residentCheckTrainingArea(e, e, "但丁遇敌区", 0, 0, area, nil)
		if !slices.ContainsFunc(spot.Failures, func(f residentCheckFailure) bool {
			return f.Check == residentCheckDanger && f.Gap == residentGapPetQuality && strings.Contains(f.Detail, residentPetQualityName)
		}) || spot.lower != nil {
			t.Fatalf("the decision point should name the pet quality gap and drop the spot: %+v", spot)
		}
		now = now.Add(residentDownBlockCooldown + time.Minute)
		if w.residentDownBlocked(e, area.Index) {
			t.Fatal("the block should end after its cooldown")
		}
	})
}

// #610: floor-wide danger reports and per-area pet cooldowns share the
// same guard. Alternating spots must not pool losses or reset either count.
func TestResidentPetDownsStayLocalToEachArea(t *testing.T) {
	w, _, game := setup(t)
	checked := false
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		clock := w.now
		defer func() { w.now = clock }()
		now := clock()
		w.now = func() time.Time { return now }
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		first := game.Battle.AreaAt(e.floor, e.x, e.y)
		other := slices.IndexFunc(game.Battle.Areas, func(a data.EncountArea) bool {
			return first != nil && a.Floor == first.Floor && a.Index != first.Index
		})
		if other < 0 {
			t.Error("fixture needs two Danna encounter areas")
			return
		}
		second := &game.Battle.Areas[other]
		for range 2 {
			w.noteResidentPetDown(e, first)
			w.noteResidentPetDown(e, second)
		}
		if w.residentDownBlocked(e, first.Index) || w.residentDownBlocked(e, second.Index) {
			t.Error("two losses per area must not block either area")
		}
		w.noteResidentPetDown(e, first)
		if !w.residentPetDownBlocked(e, first.Index) || w.residentDownBlocked(e, second.Index) {
			t.Error("only the first area reached three losses")
		}
		now = now.Add(time.Minute)
		w.noteResidentPetDown(e, second)
		for range 3 {
			w.noteResidentPetDown(e, first)
		}
		if !w.residentPetDownBlocked(e, second.Index) || w.aiActors.decisions.PetDownBlocks != 2 {
			t.Errorf("expected one block per area, got %d", w.aiActors.decisions.PetDownBlocks)
		}
		now = now.Add(residentDownBlockCooldown - time.Minute)
		if w.residentDownBlocked(e, first.Index) || !w.residentPetDownBlocked(e, second.Index) {
			t.Error("the first cooldown should expire on time, one minute before the second")
		}
		checked = true
	})
	if n := w.Panics(); n != 0 || !checked {
		t.Fatalf("pet cooldown check completed=%t, recovered panics=%d", checked, n)
	}
}

func TestResidentPetDownsExpireAtWindowBoundary(t *testing.T) {
	w, _, game := setup(t)
	checked := false
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		clock := w.now
		defer func() { w.now = clock }()
		now := clock()
		w.now = func() time.Time { return now }
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		area := game.Battle.AreaAt(300, 356, 178)
		if e == nil || area == nil {
			t.Error("fixture needs a resident in the Danna encounter area")
			return
		}

		// The first down expires exactly as the third arrives. The second
		// is still inside the window when the fourth arrives a second later.
		w.noteResidentPetDown(e, area)
		now = now.Add(2 * time.Second)
		w.noteResidentPetDown(e, area)
		now = now.Add(residentPetDownBlockWindow - 2*time.Second)
		w.noteResidentPetDown(e, area)
		if w.residentDownBlocked(e, area.Index) || w.aiActors.decisions.PetDownBlocks != 0 {
			t.Error("counted a down exactly one window old")
		}
		now = now.Add(time.Second)
		w.noteResidentPetDown(e, area)
		if !w.residentPetDownBlocked(e, area.Index) || w.aiActors.decisions.PetDownBlocks != 1 {
			t.Error("three unexpired pet downs should close the area once")
		}
		now = now.Add(residentDownBlockCooldown)
		if w.residentDownBlocked(e, area.Index) {
			t.Error("area still closed at the cooldown deadline")
		}
		for i := 1; i <= 2; i++ {
			w.noteResidentPetDown(e, area)
			if w.residentDownBlocked(e, area.Index) || w.aiActors.decisions.PetDownBlocks != 1 {
				t.Errorf("area closed again after only %d new pet downs", i)
			}
			now = now.Add(time.Minute)
		}
		w.noteResidentPetDown(e, area)
		if !w.residentPetDownBlocked(e, area.Index) || w.aiActors.decisions.PetDownBlocks != 2 {
			t.Error("third new pet down should trigger exactly one more block")
		}
		checked = true
	})
	if n := w.Panics(); n != 0 || !checked {
		t.Fatalf("window check completed=%t, recovered panics=%d", checked, n)
	}
}

// TestResidentPetDownsOutsideTheWindowDoNotClose keeps the count to downs
// close together.
func TestResidentPetDownsOutsideTheWindowDoNotClose(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Skip("fixture requires the native Danna encounter")
		}
		for range 3 {
			w.noteResidentPetDown(e, area)
			now = now.Add(residentPetDownBlockWindow/2 + time.Minute)
		}
		if w.residentDownBlocked(e, area.Index) {
			t.Fatal("pet downs spread over more than the window must not close the spot")
		}
	})
}

// TestResidentDiagnosisNamesPetQuality: a high-level pet with weak stats
// passes the level check but not the stats one; the decision point names
// "宠物素质不足" and offers an owned pet that holds the area. A strong pet of
// the same level gets no such gap.
func TestResidentDiagnosisNamesPetQuality(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		equipBasicGear(t, w, e)
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		if pet == nil {
			t.Skip("the fixture resident has no battle pet")
		}
		set := func(p *Pet, raw int) {
			p.Level, p.Vital, p.Str, p.Tgh, p.Dex = 120, raw, raw, raw, raw
			p.HP, p.VariableAI = w.petMaxHP(p), 10000
		}
		qualityGap := func(d residentTrainingDiagnosis) string {
			for _, spot := range d.Spots {
				for _, f := range spot.Failures {
					if f.Check == residentCheckPetQuality && f.Gap == residentGapPetQuality {
						return f.Detail
					}
				}
			}
			return ""
		}
		set(pet, 100)
		d := w.diagnoseResidentTraining(e, residentVillageWait)
		if detail := qualityGap(d); !d.hasGap(residentGapPetQuality) || !strings.HasPrefix(detail, residentPetQualityName) ||
			len(d.qualityAreas) == 0 {
			t.Fatalf("a high-level weak pet should name the pet quality gap: gaps %v detail %q", d.Gaps, detail)
		}
		if d.hasGap(residentGapPet) && hasCheck(d, residentCheckPetLevel, residentGapPet) {
			t.Fatalf("the pet's level fits, so no level gap: %v", d.Gaps)
		}
		// Diagnosis only (#617): a local spot whose only problem is the
		// pet's quality stays a candidate, at its normal risk.
		home := *e
		w.placeOnFloor(e, 300, 356, 178, e.dir)
		if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil {
			spot := w.residentCheckTrainingArea(e, e, "达那", 0, 0, area, nil)
			if !slices.ContainsFunc(spot.Failures, func(f residentCheckFailure) bool { return f.Check == residentCheckPetQuality }) {
				t.Fatalf("the weak pet should name the quality gap at Danna: %+v", spot)
			}
			if spot.lower == nil || spot.lower.risk != "low" {
				t.Fatalf("the quality gap must neither drop nor discount the spot: %+v %+v", spot, spot.lower)
			}
		}
		w.placeOnFloor(e, home.floor, home.x, home.y, e.dir)
		// A strong pet already owned is the remedy.
		spare := -1
		for i := range e.pets.Pets {
			if e.pets.Pets[i] == nil && i != e.pets.Ride {
				spare = i
				break
			}
		}
		if spare < 0 {
			t.Skip("no free pet slot")
		}
		strong := *pet
		strong.Items = nil
		e.pets.Pets[spare] = &strong
		e.pets.Standby &^= 1 << spare
		set(&strong, 1_000_000)
		opts := w.residentDecisionOptions(e, d)
		i := slices.IndexFunc(opts, func(o residentDecisionOption) bool { return o.Kind == residentOptionPetSwap })
		if i < 0 || opts[i].Fixes != residentGapPetQuality {
			t.Fatalf("expected a pet swap option for the quality gap: %+v", opts)
		}
		if j := slices.IndexFunc(opts, func(o residentDecisionOption) bool { return o.Kind == residentOptionPetCatch }); j >= 0 &&
			opts[j].Fixes != residentGapPetQuality && !d.hasGap(residentGapPet) {
			t.Fatalf("pet catch should fix the quality gap: %+v", opts[j])
		}
		if !opts[i].run(w, e, &e.aiActor.resident.waitCap, w.now()) || e.pets.Battle != spare {
			t.Fatalf("the swap should put the strong pet out: battle %d", e.pets.Battle)
		}
		if d := w.diagnoseResidentTraining(e, residentVillageWait); d.hasGap(residentGapPetQuality) {
			t.Fatalf("a strong pet of the same level should not name the quality gap: %q", qualityGap(d))
		}
	})
}

// TestResidentPetSwapSticks: the normal pet choice ranks pets without the
// target area. After a pet_swap it must not swap back on the next ticks while
// the target area is unchanged, even when it ranks the old pet higher; once
// the target moves elsewhere the normal choice resumes.
func TestResidentPetSwapSticks(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		equipBasicGear(t, w, e)
		r := e.aiActor.resident
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		if pet == nil {
			t.Skip("the fixture resident has no battle pet")
		}
		set := func(p *Pet, raw int) {
			p.Level, p.Vital, p.Str, p.Tgh, p.Dex = 120, raw, raw, raw, raw
			p.HP, p.VariableAI = w.petMaxHP(p), 10000
		}
		set(pet, 100)
		spare := -1
		for i := range e.pets.Pets {
			if e.pets.Pets[i] == nil && i != e.pets.Ride {
				spare = i
				break
			}
		}
		if spare < 0 {
			t.Skip("no free pet slot")
		}
		strong := *pet
		strong.Items = nil
		e.pets.Pets[spare] = &strong
		e.pets.Standby &^= 1 << spare
		set(&strong, 1_000_000)
		d := w.diagnoseResidentTraining(e, residentVillageWait)
		opts := w.residentDecisionOptions(e, d)
		i := slices.IndexFunc(opts, func(o residentDecisionOption) bool { return o.Kind == residentOptionPetSwap })
		if i < 0 || !opts[i].run(w, e, &r.waitCap, *now) || e.pets.Battle != spare || r.petSwap == nil {
			t.Fatalf("expected the pet swap to run: %+v", opts)
		}
		// The normal choice now ranks the old pet clearly higher.
		set(pet, 5_000_000)
		for range 3 {
			*now = now.Add(time.Minute)
			w.improveResidentBattlePet(e)
			if e.pets.Battle != spare {
				t.Fatalf("the normal pet choice swapped back while the target was the same: battle %d", e.pets.Battle)
			}
		}
		// A new target elsewhere ends the hold.
		r.training.assigned, r.training.area = true, r.petSwap.area+1
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot || r.petSwap != nil {
			t.Fatalf("with a new target the normal choice should resume: battle %d", e.pets.Battle)
		}
	})
}

func TestResidentPetDuelFollowsTheDamageFormula(t *testing.T) {
	strong := residentCombatStats{atk: 200, def: 150, quick: 80, hp: 900}
	weak := residentCombatStats{atk: 20, def: 15, quick: 10, hp: 90}
	if !residentPetWinsDuel(strong, weak) || residentPetWinsDuel(weak, strong) {
		t.Fatal("the stronger side should win a one-on-one exchange")
	}
	if hit := residentExpectedHit(100, 200); hit != .5 {
		t.Fatalf("defense above attack leaves 0..1 damage, got %v", hit)
	}
	if hit := residentExpectedHit(100, 50); hit != 2*(100-35) {
		t.Fatalf("a clear hit is 2×(attack − 70%% defense), got %v", hit)
	}
}

// TestResidentPetSwapEndsWhenTheMoveTargetChanges (Codex on #617): the move
// entry writes the new target before the resident sets off. A move to
// another area ends a pet_swap hold at once, before departure; a move within
// the same area keeps it.
func TestResidentPetSwapEndsWhenTheMoveTargetChanges(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		r := e.aiActor.resident
		w.placeOnFloor(e, 300, 356, 178, e.dir)
		here := game.Battle.AreaAt(e.floor, e.x, e.y)
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		if here == nil || pet == nil {
			t.Skip("fixture requires the Danna encounter and a battle pet")
		}
		var other *data.EncountArea
		var otherAnchor aiWaypoint
		for _, area := range w.aiActors.training[e.floor] {
			if area.Index == here.Index {
				continue
			}
			if anchor, ok := w.residentAreaAnchor(e, &area, residentDecisionLocalRange); ok {
				a := area
				other, otherAnchor = &a, anchor
				break
			}
		}
		hereAnchor, ok := w.residentAreaAnchor(e, here, residentDecisionLocalRange)
		if other == nil || !ok {
			t.Skip("no second reachable area near Danna")
		}
		set := func(p *Pet, raw int) {
			p.Level, p.Vital, p.Str, p.Tgh, p.Dex = 120, raw, raw, raw, raw
			p.HP, p.VariableAI = w.petMaxHP(p), 10000
		}
		spare := -1
		for i := range e.pets.Pets {
			if e.pets.Pets[i] == nil && i != e.pets.Ride {
				spare = i
				break
			}
		}
		if spare < 0 {
			t.Skip("no free pet slot")
		}
		swapped := *pet
		swapped.Items = nil
		e.pets.Pets[spare] = &swapped
		e.pets.Standby &^= 1 << spare
		set(&swapped, 1_000_000)
		set(pet, 5_000_000) // the normal choice ranks the old pet higher
		hold := func() {
			e.pets.Battle = spare
			r.petSwap = &residentPetSwapHold{pet: &swapped, area: here.Index, until: now.Add(residentPetSwapHoldFor)}
			r.training.assigned, r.training.start, r.training.replacementFloor = false, time.Time{}, 0
			r.returning = false
		}
		move := func(area *data.EncountArea, anchor aiWaypoint) {
			spot := residentLowerSpot{name: "test", floor: e.floor, area: area.Index, anchor: anchor}
			if !w.runResidentTrainingCandidate(e, &r.waitCap, spot, *now) {
				t.Fatal("the move entry should accept a reachable local spot")
			}
		}
		hold()
		move(here, hereAnchor)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != spare || r.petSwap == nil {
			t.Fatalf("a move within the target area keeps the hold: battle %d", e.pets.Battle)
		}
		hold()
		move(other, otherAnchor)
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot || r.petSwap != nil {
			t.Fatalf("a move to another area should end the hold before departure: battle %d", e.pets.Battle)
		}
	})
}
