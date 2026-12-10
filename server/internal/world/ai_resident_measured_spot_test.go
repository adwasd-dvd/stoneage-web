package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
)

// spotTrial puts one resident in training at its current encounter area on
// the fishing outskirts, with a controllable clock.
func spotTrial(t *testing.T, w *World) (*entity, *residentTrainingTrial, *time.Time) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	now := w.now()
	w.now = func() time.Time { return now }
	w.aiActors.nextTick = now.Add(24 * time.Hour)
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 118, 663)
	e.char.Level = 13
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil {
		t.Fatal("expected an encounter area at the fishing outskirts")
	}
	trial := &e.aiActor.resident.training
	trial.area, trial.floor, trial.assigned = area.Index, e.floor, true
	trial.begin(now)
	return e, trial, &now
}

func spotBattle(w *World, e *entity, trial *residentTrainingTrial, xp int) {
	e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
	w.observeResidentPracticeBattle(e, trial.area, []*battle.Fighter{{Name: "乌力"}})
	e.fight = nil
	trial.spotXP += xp
	trial.exp += xp
	trial.outcome.Wins++
}

// A resident who walks home (or is carried there after a defeat) before the
// window settles still measured the spot it fought at (#525).
func TestResidentWindowSettledOffFloorKeepsItsMeasuredSpot(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrial(t, w)
		floor, area := trial.floor, trial.area
		spotBattle(w, e, trial, 300)
		*now = now.Add(2 * time.Minute)
		spotBattle(w, e, trial, 300)
		e.floor = e.aiActor.resident.circuit.villageFloor // walked home to heal
		if e.floor == floor {
			t.Fatal("test needs a different settle floor")
		}
		w.pauseResidentTraining(e)
		diag := w.aiActors.spotDiag
		if diag[spotMeasured] != 1 || diag[spotFloorMoved] != 1 {
			t.Fatalf("expected a measured window that moved floors, got %v", diag)
		}
		known := trial.known[area]
		if known.Spot == nil || known.Floor != floor || known.Spot.XPPerMinute != 300 {
			t.Fatalf("expected the spot measured on floor %d at 300 XP/min, got %+v", floor, known)
		}
	})
}

// Judging on the window's floor does not relax safety: a defeat still marks
// the window unsafe for the forum, which resets the evidence.
func TestResidentWindowSettledAfterDefeatStaysUnsafe(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, now := spotTrial(t, w)
		floor := trial.floor
		spotBattle(w, e, trial, 300)
		*now = now.Add(2 * time.Minute)
		trial.losses, trial.outcome.Defeats = 1, 1
		e.floor = e.aiActor.resident.circuit.villageFloor
		elapsed := now.Sub(trial.start)
		score := trial.outcome.settle(elapsed)
		sample := residentTrainingSample{Spot: trial.spot}
		window := residentBBSTrainingWindow(e, trial, score, sample, elapsed)
		if window.floor != floor || !window.unsafe {
			t.Fatalf("forum window should keep floor %d and be unsafe, got floor %d unsafe %v", floor, window.floor, window.unsafe)
		}
	})
}

func TestResidentGoalKindIsAggregate(t *testing.T) {
	for goal, want := range map[string]string{
		"前往练级点 (12,34)": "前往练级点",
		"送货":            "送货",
		"培养佩露夏到 20 级":   "培养佩露夏到",
		"":              "none",
		"沿原生山路回渔村补给 · 第3步": "沿原生山路回渔村补给",
	} {
		if got := residentGoalKind(goal); got != want {
			t.Errorf("residentGoalKind(%q) = %q, want %q", goal, got, want)
		}
	}
}
