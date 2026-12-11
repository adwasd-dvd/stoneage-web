package world

import (
	"testing"
	"time"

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
			if area := &w.game.Battle.Areas[i]; area.Floor == lower.Floor && area.Index != lower.Index {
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
