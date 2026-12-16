package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// staleDangerAreas finds an area whose usual monsters are at or a little below
// the character's level and still give full-rate experience, and one whose
// monsters are above it.
func staleDangerAreas(t *testing.T, w *World, e *entity) (lower, stronger *data.EncountArea) {
	t.Helper()
	for i := range w.game.Battle.Areas {
		area := &w.game.Battle.Areas[i]
		if area.ZOrder <= 0 || area.ProbMax <= 0 {
			continue
		}
		monster := w.residentAreaMonsterLevel(e, area)
		switch {
		case lower == nil && monster >= e.char.Level-12 && monster <= e.char.Level &&
			w.residentTrainingAreaFitsStandard(e, area):
			lower = area
		case stronger == nil && monster >= e.char.Level+3 && monster <= e.char.Level+12:
			stronger = area
		}
	}
	if lower == nil || stronger == nil {
		t.Skip("the test data has no suitable lower and stronger areas")
	}
	return lower, stronger
}

func TestResidentStaleDangerReportLiftsOnlyAtLowerSpots(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level = 60
		lower, stronger := staleDangerAreas(t, w, e)
		loadout := w.residentTrainingLoadout(e) // the same build: no improvement
		report := func(age time.Duration) residentTrainingSample {
			return residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-age), UnsafeLevel: e.char.Level, UnsafeParty: 1}
		}
		cases := []struct {
			name   string
			area   *data.EncountArea
			sample residentTrainingSample
			want   bool
		}{
			{"fresh report at a lower spot", lower, report(time.Hour), true},
			{"report just under the lifetime", lower, report(residentDangerReportLifetime - time.Minute), true},
			{"stale report at a lower spot", lower, report(residentDangerReportLifetime + time.Minute), false},
			{"stale report at a stronger spot", stronger, report(48 * time.Hour), true},
			{"report without a time (legacy)", lower, residentTrainingSample{UnsafeLoadout: &loadout}, true},
		}
		for _, tc := range cases {
			if !w.residentRecentTrainingDanger(e, tc.sample) {
				t.Fatalf("%s: the loadout rule itself should still close the area", tc.name)
			}
			if got := w.residentTrainingAreaDanger(e, tc.area, tc.sample); got != tc.want {
				t.Errorf("%s: danger = %v, want %v", tc.name, got, tc.want)
			}
		}
		// A stronger loadout lifts any report, as before.
		if !w.residentTrainingLoadout(e).improvesOn(residentTrainingLoadout{}) {
			t.Fatal("the fixture loadout should improve on an empty one")
		}
		if w.residentTrainingAreaDanger(e, stronger, residentTrainingSample{UnsafeLoadout: &residentTrainingLoadout{}, UnsafeUntil: *now}) {
			t.Error("an improved loadout should still lift a fresh report")
		}
	})
}

func TestResidentStaleDangerReportNeedsAnObedientPet(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level = 60
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Skip("the fixture resident has no battle pet")
		}
		lower, _ := staleDangerAreas(t, w, e)
		loadout := w.residentTrainingLoadout(e)
		stale := residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-24 * time.Hour), UnsafeLevel: 60, UnsafeParty: 1}
		pet.Level, e.char.Charm = 60, 0
		if w.petLoyalty(e, pet) >= residentSafeBattleLoyalty {
			t.Skip("could not lower the pet's loyalty in this data")
		}
		if !w.residentTrainingAreaDanger(e, lower, stale) {
			t.Error("a disobedient battle pet should keep the old report in force")
		}
	})
}

func TestResidentStaleDangerReportIsRenewedByANewLoss(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level = 60
		lower, _ := staleDangerAreas(t, w, e)
		r := e.aiActor.resident
		loadout := w.residentTrainingLoadout(e)
		r.training.known = map[int]residentTrainingSample{lower.Index: {
			UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-24 * time.Hour), UnsafeLevel: 60, UnsafeParty: 1}}
		clean := w.residentTrainingSpotAllowed(e, lower)
		r.training.known[lower.Index] = residentTrainingSample{}
		if w.residentTrainingSpotAllowed(e, lower) != clean {
			t.Fatal("a stale report at a lower spot should judge the spot like no report")
		}
		if !clean {
			t.Skip("the lower area fails other checks in this data")
		}
		r.training.known[lower.Index] = residentTrainingSample{
			UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-24 * time.Hour), UnsafeLevel: 60, UnsafeParty: 1}
		w.markResidentTrainingRisk(e, lower, 1, &loadout, residentTrainingWithdrawal)
		if w.residentTrainingSpotAllowed(e, lower) {
			t.Error("a new loss must close the spot again for a full lifetime")
		}
		*now = now.Add(residentDangerReportLifetime + time.Minute)
		if !w.residentTrainingSpotAllowed(e, lower) {
			t.Error("the renewed report should lift after another lifetime")
		}
		// The decision point's diagnosis agrees with spot choice.
		if spot := w.residentCheckTrainingArea(e, e, "lower", 0, 0, lower, nil); hasDangerFailure(spot) {
			t.Errorf("diagnosis still names the stale report: %+v", spot.Failures)
		}
		*now = now.Add(-residentDangerReportLifetime)
		if spot := w.residentCheckTrainingArea(e, e, "lower", 0, 0, lower, nil); !hasDangerFailure(spot) {
			t.Errorf("diagnosis should name the fresh report: %+v", spot.Failures)
		}
	})
}

func hasDangerFailure(spot residentSpotCheck) bool {
	for _, f := range spot.Failures {
		if f.Check == residentCheckDanger && f.Detail == residentTrainingDangerReason {
			return true
		}
	}
	return false
}

func TestResidentStaleDangerReportHoldsAfterAFreshLossOnTheFloor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level = 60
		lower, _ := staleDangerAreas(t, w, e)
		var neighbour *data.EncountArea
		for i := range w.game.Battle.Areas {
			// A neighbour about as strong: not clearly stronger than lower (#633).
			if area := &w.game.Battle.Areas[i]; area.Floor == lower.Floor && area.Index != lower.Index &&
				w.residentAreaMonsterLevel(e, area) < w.residentAreaMonsterLevel(e, lower)+residentFreshLossWeakerMargin {
				neighbour = area
				break
			}
		}
		if neighbour == nil {
			t.Skip("the lower area has no neighbour on its floor")
		}
		loadout := w.residentTrainingLoadout(e)
		stale := residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-24 * time.Hour), UnsafeLevel: 60, UnsafeParty: 1}
		r := e.aiActor.resident
		r.training.known = map[int]residentTrainingSample{lower.Index: stale}
		if w.residentTrainingAreaDanger(e, lower, stale) {
			t.Fatal("a stale report alone should lift")
		}
		r.training.known[neighbour.Index] = residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-time.Minute), UnsafeLevel: 60, UnsafeParty: 1}
		if !w.residentTrainingAreaDanger(e, lower, stale) {
			t.Error("a fresh loss elsewhere on the floor should keep the old report in force")
		}
		delete(r.training.known, neighbour.Index)
		r.training.known[-lower.Floor] = residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-time.Minute)}
		if !w.residentTrainingAreaDanger(e, lower, stale) {
			t.Error("a fresh loss at the floor's entrance should keep the old report in force")
		}
	})
}

// TestResidentStaleDangerReportLiftsBelowAFreshLoss: after a fresh loss at a
// strong area, an area of the same floor whose monsters are clearly weaker is
// the lower spot to retreat to (#633), so its old report lifts as usual.
func TestResidentStaleDangerReportLiftsBelowAFreshLoss(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level = 70
		var weak, strong *data.EncountArea
		for i := range w.game.Battle.Areas {
			a := &w.game.Battle.Areas[i]
			if a.ZOrder <= 0 || a.ProbMax <= 0 {
				continue
			}
			monster := w.residentAreaMonsterLevel(e, a)
			if monster <= 0 || monster > e.char.Level {
				continue
			}
			for j := range w.game.Battle.Areas {
				b := &w.game.Battle.Areas[j]
				if b.Floor == a.Floor && b.Index != a.Index && b.ProbMax > 0 &&
					w.residentAreaMonsterLevel(e, b) >= monster+residentFreshLossWeakerMargin {
					weak, strong = a, b
					break
				}
			}
			if weak != nil {
				break
			}
		}
		if weak == nil {
			t.Skip("the test data has no floor with a clearly weaker area")
		}
		loadout := w.residentTrainingLoadout(e)
		stale := residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-24 * time.Hour), UnsafeLevel: 70, UnsafeParty: 1}
		fresh := residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-time.Minute), UnsafeLevel: 70, UnsafeParty: 1}
		r := e.aiActor.resident
		r.training.known = map[int]residentTrainingSample{weak.Index: stale, strong.Index: fresh}
		if w.residentTrainingAreaDanger(e, weak, stale) {
			t.Error("a clearly weaker area should stay open after a fresh loss at a stronger one")
		}
		if !w.residentTrainingAreaDanger(e, strong, fresh) {
			t.Error("the area just lost at stays closed")
		}
		r.training.known[-weak.Floor] = residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-time.Minute)}
		if !w.residentTrainingAreaDanger(e, weak, stale) {
			t.Error("a fresh loss without a known area still closes the whole floor")
		}
	})
}

// TestResidentSeaPassageReportExpiresLikeAnAreaReport: the sea passage
// report used to close the Giiru routes until the loadout improved (#633).
func TestResidentSeaPassageReportExpiresLikeAnAreaReport(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level, e.char.Charm = 60, 100
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 55, 10000
		pet.HP = w.petMaxHP(pet)
		sea := &residentDungeons[2]
		area := w.game.Battle.AreaAt(sea.floor, sea.hunt.x, sea.hunt.y)
		if area == nil || w.residentAreaMonsterLevel(e, area) > e.char.Level {
			t.Skip("the sea passage area is missing or above the character")
		}
		loadout := w.residentTrainingLoadout(e)
		r := e.aiActor.resident
		r.training.known = map[int]residentTrainingSample{-sea.floor: {UnsafeLoadout: &loadout,
			UnsafeUntil: now.Add(-time.Hour), UnsafeLevel: 60, UnsafeParty: 1}}
		if w.residentReadyForSea(e) {
			t.Fatal("a fresh sea report should still close the passage")
		}
		r.training.known[-sea.floor] = residentTrainingSample{UnsafeLoadout: &loadout,
			UnsafeUntil: now.Add(-residentDangerReportLifetime - time.Minute), UnsafeLevel: 60, UnsafeParty: 1}
		if !w.residentReadyForSea(e) {
			t.Error("a sea report older than the lifetime should no longer close the passage")
		}
	})
}

// otherFloorArea finds an encounter area on another floor than area.
func otherFloorArea(t *testing.T, w *World, area *data.EncountArea) *data.EncountArea {
	t.Helper()
	for i := range w.game.Battle.Areas {
		if other := &w.game.Battle.Areas[i]; other.Floor != area.Floor && other.Floor != 0 {
			return other
		}
	}
	t.Skip("the test data has no area on another floor")
	return nil
}

// TestResidentStaleDangerReportHoldsAfterAFreshOwnDown: in the #633 replay
// 9 of 36 downs followed an earlier one on the same floor. A pet down, or a
// character down, of this resident on the floor within the report lifetime
// keeps the floor's old reports in force; a down elsewhere or an older one
// does not.
func TestResidentStaleDangerReportHoldsAfterAFreshOwnDown(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level = 60
		lower, _ := staleDangerAreas(t, w, e)
		elsewhere := otherFloorArea(t, w, lower)
		loadout := w.residentTrainingLoadout(e)
		stale := residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-24 * time.Hour), UnsafeLevel: 60, UnsafeParty: 1}
		r := e.aiActor.resident
		r.training.known = map[int]residentTrainingSample{lower.Index: stale}
		if w.residentTrainingAreaDanger(e, lower, stale) {
			t.Fatal("a stale report alone should lift")
		}
		cases := []struct {
			name string
			down func()
			age  time.Duration
			want bool
		}{
			{"fresh pet down on the floor", func() { w.noteResidentPetDown(e, lower) }, time.Minute, true},
			{"fresh character down on the floor", func() { w.noteResidentCharacterDown(e, lower) }, time.Minute, true},
			{"pet down just under the lifetime", func() { w.noteResidentPetDown(e, lower) }, residentDangerReportLifetime - time.Minute, true},
			{"fresh pet down on another floor", func() { w.noteResidentPetDown(e, elsewhere) }, time.Minute, false},
			{"fresh character down on another floor", func() { w.noteResidentCharacterDown(e, elsewhere) }, time.Minute, false},
			{"pet down older than the lifetime", func() { w.noteResidentPetDown(e, lower) }, residentDangerReportLifetime + time.Minute, false},
			{"character down older than the lifetime", func() { w.noteResidentCharacterDown(e, lower) }, residentDangerReportLifetime + time.Minute, false},
		}
		start := *now
		for _, tc := range cases {
			r.downGuard = residentDownGuard{}
			*now = start
			tc.down()
			*now = start.Add(tc.age)
			if got := w.residentTrainingAreaDanger(e, lower, stale); got != tc.want {
				t.Errorf("%s: danger = %v, want %v", tc.name, got, tc.want)
			}
			if !tc.want {
				continue
			}
			// Spot choice and the decision point's diagnosis agree, and the
			// careful retry does not send the resident back either.
			if w.residentTrainingSpotAllowed(e, lower) {
				t.Errorf("%s: spot choice should keep the area closed", tc.name)
			}
			if spot := w.residentCheckTrainingArea(e, e, "lower", 0, 0, lower, nil); !hasDangerFailure(spot) {
				t.Errorf("%s: diagnosis should name the report: %+v", tc.name, spot.Failures)
			}
			if _, ok := w.residentDangerRetryAt(e, lower); ok {
				t.Errorf("%s: no careful retry on a floor of a fresh own down", tc.name)
			}
		}
	})
}

// TestResidentPartySupportDoesNotOverrideAFreshOwnDown: a party's support
// lifts a fresh report, but not on a floor where this resident itself just
// went down (#633).
func TestResidentPartySupportDoesNotOverrideAFreshOwnDown(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		e.char.Level = 60
		lower, _ := staleDangerAreas(t, w, e)
		elsewhere := otherFloorArea(t, w, lower)
		loadout := w.residentTrainingLoadout(e)
		fresh := residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-time.Hour), UnsafeLevel: 60, UnsafeParty: 1}
		r := e.aiActor.resident
		r.training.known = map[int]residentTrainingSample{lower.Index: fresh}
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], e.floor, e.x+1, e.y)
		peer.char.Level, peer.char.HP = e.char.Level, -1
		peer.char.Vital, peer.char.Str, peer.char.Tgh, peer.char.Dex = e.char.Vital+50, e.char.Str+200, e.char.Tgh+50, e.char.Dex
		e.party = &party{slots: [partyMax]*entity{e, peer}}
		peer.party = e.party
		if !w.residentTrainingHasSupport(e, loadout) {
			t.Fatal("the fixture teammate should give enough support")
		}
		if w.residentTrainingAreaDanger(e, lower, fresh) {
			t.Fatal("without an own down the party's support should lift the report")
		}
		w.noteResidentPetDown(e, elsewhere)
		if w.residentTrainingAreaDanger(e, lower, fresh) {
			t.Error("a down on another floor should not cancel the party's support")
		}
		w.noteResidentPetDown(e, lower)
		if !w.residentTrainingAreaDanger(e, lower, fresh) {
			t.Error("a fresh own pet down should keep the report in force despite the party")
		}
		if w.residentTrainingSpotAllowed(e, lower) {
			t.Error("spot choice should not send the party resident back to the floor")
		}
		r.downGuard = residentDownGuard{}
		w.noteResidentCharacterDown(e, lower)
		if !w.residentTrainingAreaDanger(e, lower, fresh) {
			t.Error("a fresh own character down should keep the report in force despite the party")
		}
		*now = now.Add(residentDangerReportLifetime + time.Minute)
		if w.residentTrainingAreaDanger(e, lower, fresh) {
			t.Error("after the lifetime the party's support should lift the report again")
		}
		// The rule judges this resident's own downs only.
		r.downGuard = residentDownGuard{}
		w.noteResidentPetDown(peer, lower)
		if w.residentTrainingAreaDanger(e, lower, fresh) {
			t.Error("a teammate's down is not this resident's own")
		}
	})
}

// TestResidentPartyWinPetDownMarksTheFloor: a battle-pet down in a party
// win, through the real battle end, is recorded as a fresh own down on the
// floor (#633), though it writes no danger report.
func TestResidentPartyWinPetDownMarksTheFloor(t *testing.T) {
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
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 300, 355, 178)
		peer.char.Level, peer.char.HP = 52, -1
		e.party = &party{slots: [partyMax]*entity{e, peer}}
		peer.party = e.party
		r := e.aiActor.resident
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if pet == nil || area == nil {
			t.Skip("fixture requires a pet and the native Danna encounter")
		}
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 20, HP: 100, MaxHP: 100, Atk: 1}
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		ft := e.fight
		if ft == nil || !ft.b.F[ft.slot+5].Alive() {
			t.Fatal("fixture requires the pet in the native battle")
		}
		if len(ft.room.members) < 2 {
			t.Skip("the party did not enter the battle together")
		}
		foe.HP, ft.b.F[ft.slot+5].HP = 0, 0
		w.endBattle(ft.room, 0)
		if at, ok := r.downGuard.floorDowns[area.Floor]; !ok || !at.Equal(now) {
			t.Fatalf("a pet down in a party win should mark the floor: %+v", r.downGuard.floorDowns)
		}
		if sample := r.training.known[area.Index]; sample.UnsafeLoadout != nil {
			t.Error("a pet down in a party win writes no danger report")
		}
		if !w.residentFreshOwnDownOnFloor(e, area.Floor) {
			t.Error("the floor should count as a fresh own down")
		}
	})
}
