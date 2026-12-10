package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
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

// A capture task carries a training destination to approach its target, so
// encounters on the way must count by the task's declared kind (capture),
// while a plain training task still counts as training (#525 review).
func TestResidentAssistBattlesCountByDeclaredTaskKind(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.Rules.EncounterRate = 1
		w.EnableResidentPacing()
		start := func(floor, x, y int, id string) *entity {
			t.Helper()
			for _, offset := range MOVE {
				if _, warp := game.WarpAt(floor, x+offset[0], y+offset[1]); !warp &&
					game.Tiles.Walkable(game.Floors[floor], x+offset[0], y+offset[1]) {
					x, y = x+offset[0], y+offset[1]
					break
				}
			}
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
			e.char.Level, e.char.HP = 120, -1
			e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex, e.char.Charm = 350, 100, 200, 100, 100
			if handle, result := w.startAssistTask(e, proto.AssistTaskControl{ID: id}); handle == nil || e.assistTask != handle {
				t.Fatalf("%s did not start: %+v", id, result)
			}
			return e
		}
		battleOnTheWay := func(e *entity) {
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			index := -1
			if area != nil {
				index = area.Index
			}
			e.fight = &fight{room: &battleRoom{members: []*entity{e}}}
			w.observeResidentPracticeBattle(e, index, []*battle.Fighter{{Name: "乌力"}})
			e.fight = nil
		}

		capture := start(3300, 43, 67, "capture:191")
		// The gold-cave capture approaches its target with a training
		// destination (assist_capture.go stepPlayerAssistCapture). That needs
		// the imported route catalogue, so attach the same approach here.
		capture.assistTask.training = &playerAssistTraining{destination: residentTrainingDestination{floor: 3300}, step: -1}
		if task := capture.assistTask; task.capture == nil || task.training == nil || task.kind != assistKindCapture {
			t.Fatalf("expected a capture task that approaches with a training destination, got kind %q capture %v training %v",
				task.kind, task.capture != nil, task.training != nil)
		}
		battleOnTheWay(capture)
		// A task built without a declared kind still puts capture first.
		kind := capture.assistTask.kind
		capture.assistTask.kind = ""
		if got := assistTaskActivity(capture.assistTask); got != activityAssistCapture {
			t.Errorf("both fields set without a kind should be capture, got %q", got)
		}
		capture.assistTask.kind = kind
		w.cancelAssistTask(capture, capture.assistTask)
		w.removeAIActor(capture.aiActor)

		training := start(10006, 25, 50, "abu-sixth-floor-training")
		if task := training.assistTask; task.capture != nil || task.training == nil || task.kind != assistKindTraining {
			t.Fatalf("expected a plain training task, got kind %q", task.kind)
		}
		battleOnTheWay(training)
	})
	spots := w.ResidentStatus(1).MeasuredSpots
	if spots["no_window:assist_capture"] != 1 || spots["no_window:assist_training"] != 1 {
		t.Fatalf("expected one capture and one training encounter, got %v", spots)
	}
}
