package world

import (
	"encoding/json"
	"strings"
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

// Diagnostic keys are a closed set of activity categories. Goal labels can
// carry a pet's custom name, so the same activity under different names must
// bump one counter and no name may reach the status (#525 review).
func TestResidentSpotDiagKeysIgnoreDisplayNames(t *testing.T) {
	w, _, _ := setup(t)
	names := []string{"小白龙", "Mochi", "阿布之王"}
	w.Do(func() {
		e, trial, _ := spotTrial(t, w)
		area := trial.area
		trial.start = time.Time{} // no window open
		trial.assigned = false
		w.EnableResidentPacing()
		for _, name := range names {
			e.aiActor.resident.activity = ""
			e.aiActor.goal = "村外带练" + name
			markResidentActivity(e, activityPetPractice)
			e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
			w.observeResidentPracticeBattle(e, area, []*battle.Fighter{{Name: "乌力"}})
			e.fight = nil
		}
		// A label without a tag falls back to state, never to its text.
		e.aiActor.resident.activity = ""
		e.aiActor.goal = "培养" + names[0] + "到 Lv.20"
		e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
		w.observeResidentPracticeBattle(e, area, nil)
		e.fight = nil
	})
	status := w.ResidentStatus(1)
	spots := status.MeasuredSpots
	if spots["no_window:pet_practice"] != 3 || spots["no_window:other"] != 1 || spots["battles_no_window"] != 4 {
		t.Fatalf("expected one pet_practice counter for every name, got %v", spots)
	}
	allowed := map[residentActivity]bool{}
	for _, a := range []residentActivity{activityAssistTraining, activityAssistCapture, activityAssistOther,
		activityScript, activityNativeRoute, activityDelivery, activityForage, activityPetPractice, activityExplore,
		activityTraining, activityTrainingTravel, activityResupply, activitySocial, activityQuest, activityEconomy, activityOther} {
		allowed[a] = true
	}
	for key := range spots {
		for _, prefix := range []string{"no_window:", "left_for:"} {
			if rest, ok := strings.CutPrefix(key, prefix); ok && !allowed[residentActivity(rest)] {
				t.Errorf("key %q is not an activity category", key)
			}
		}
	}
	// The aggregate block, as published in the status JSON.
	raw, err := json.Marshal(map[string]any{"measured_spots": status.MeasuredSpots})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range append(names, "村外带练", "培养") {
		if strings.Contains(string(raw), name) {
			t.Errorf("measured_spots leaks display text %q", name)
		}
	}
}

func TestResidentActivityOfUsesStateNotLabels(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, trial, _ := spotTrial(t, w)
		trial.start, trial.assigned = time.Time{}, false
		r := e.aiActor.resident
		e.aiActor.goal = "前往练级点 (1,2)"
		if got := residentActivityOf(e); got != activityOther {
			t.Fatalf("an untagged label should be other, got %q", got)
		}
		r.intent.Goal = "forage"
		if got := residentActivityOf(e); got != activityForage {
			t.Fatalf("the planner intent should map to forage, got %q", got)
		}
		r.intent.Goal = "某个新名字"
		if got := residentActivityOf(e); got != activityOther {
			t.Fatalf("an unknown intent should be other, got %q", got)
		}
		r.nativeRouteID = "route"
		if got := residentActivityOf(e); got != activityNativeRoute {
			t.Fatalf("a native route should win, got %q", got)
		}
	})
}
