package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func goalSegmentResident(t *testing.T, w *World, floor, x, y int) (*aiActorProfile, *entity) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.aiActors.nextTick = w.now().Add(time.Hour)
	w.RecordAIHistory = true
	p := w.aiActors.profiles[aiCompanionProfiles]
	e := w.placeAIActor(p, floor, x, y)
	if e == nil {
		t.Fatal("could not place resident")
	}
	e.char.Level, e.char.HP = 30, -1
	e.pets.Battle, e.pets.Ride = -1, -1
	e.inv = &inventory{}
	return p, e
}

func abuSixthFloorDestination(t *testing.T, w *World) residentTrainingDestination {
	t.Helper()
	d, ok := w.playerTrainingDestination("abu-sixth-floor-training")
	if !ok || d.script == nil {
		t.Fatal("abu sixth floor route missing")
	}
	return d
}

// With goal segments on, the resident's native route step hands the route
// to the shared executor as a goal segment; the plan layer reads it back
// when it ends. Without the flag the resident's own route loop runs.
func TestResidentRouteTrainsThroughSharedGoalSegment(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10006, 25, 50)
		r := p.resident
		d := abuSixthFloorDestination(t, w)

		w.travelResidentNativeRoute(e, d)
		if r.sharedAssist != nil || e.assistTask != nil {
			t.Fatalf("without the flag the resident's own route must run: shared=%v", r.sharedAssist)
		}
		r.nativeRouteID, r.nativeRouteStep = "", 0

		w.EnableResidentGoalSegments()
		if !w.travelResidentNativeRoute(e, d) || r.sharedAssist == nil || e.assistTask != r.sharedAssist.task {
			t.Fatal("the route must start in the shared executor")
		}
		run := r.sharedAssist
		goal := run.task.training.goal
		if goal == nil || goal.cond.Gain != 1 || goal.cond.Minutes != residentGoalMinutes || r.nativeRouteID != "" {
			t.Fatalf("expected a gain-one-level goal segment: %+v", goal)
		}
		e.char.Level++
		w.tickPlayerAssistTasks()
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || run.task.result().State != assistTaskCompleted {
			t.Fatalf("reached goal must finish and return to the plan layer: %+v", run.task.result())
		}
		if last := p.history[len(p.history)-1]; last.Kind != "辅助完成" || !strings.Contains(last.Text, "目标达成") && !strings.Contains(last.Text, "已完成") {
			t.Errorf("completion entry: %+v", last)
		}

		// A lagging battle pet catches up first.
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.Level = e.char.Level - 10
		e.pets.Pets[0], e.pets.Battle = pet, 0
		r.lastScript = ""
		if !w.travelResidentNativeRoute(e, d) || r.sharedAssist == nil {
			t.Fatal("second goal segment did not start")
		}
		run = r.sharedAssist
		if c := run.task.training.goal.cond; c.PetBelowChar != 5 || c.Gain != 0 {
			t.Errorf("a lagging battle pet must set the goal: %+v", c)
		}

		// The time limit hands the segment back; the resident's own loop
		// takes the same route for a while.
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		now = now.Add(residentGoalMinutes * time.Minute)
		w.tickPlayerAssistTasks()
		if got := run.task.result(); got.Reason != assistReasonGoalLimit {
			t.Fatalf("expected a goal limit pause: %+v", got)
		}
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || r.sharedAssistHandback.reason != assistReasonGoalLimit {
			t.Fatalf("goal limit must hand back: %+v", r.sharedAssistHandback)
		}
		w.travelResidentNativeRoute(e, d)
		if r.sharedAssist != nil || e.assistTask != nil {
			t.Error("after a handback the resident's own route loop must take over")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("resident goal segment panicked")
	}
}

// A Lv.1 capture the resident chose runs as the shared capture task, and
// the resident's server-side battle captures exactly its target.
func TestResidentCaptureRunsThroughSharedExecutor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		spot := babyHuntSpots[0]
		p, e := goalSegmentResident(t, w, spot.floor, spot.x, spot.y)
		e.char.Level = max(30, spot.minLevel)
		r := p.resident
		w.EnableResidentGoalSegments()
		if !w.startResidentGoalCapture(e, aiWaypoint{x: spot.x, y: spot.y}, "目标") {
			t.Fatalf("capture did not start in the shared executor: %+v", p.history[len(p.history)-1])
		}
		task := e.assistTask
		if r.sharedAssist == nil || task == nil || task.capture == nil || task.capture.spot != spot {
			t.Fatal("expected the shared capture task for the chosen spot")
		}
		area := w.game.Battle.AreaAt(spot.floor, spot.x, spot.y)
		e.fight = &fight{room: &battleRoom{practiceArea: area, members: []*entity{e}}}
		defer func() { e.fight = nil }()
		if _, template := task.assistCaptureTarget(e.fight); template != spot.temp {
			t.Fatalf("battle target %d, want %d", template, spot.temp)
		}
		target := &battle.Fighter{Level: 1, Seed: &battle.PetSeed{TempNo: spot.temp}}
		if command := w.residentGoalCaptureCommand(e, target, 3); command == nil || command.Kind != battle.Capture || command.Target != 3 {
			t.Errorf("resident must capture its Lv.1 target: %+v", command)
		}
		other := &battle.Fighter{Level: 1, Seed: &battle.PetSeed{TempNo: spot.temp + 1}}
		grown := &battle.Fighter{Level: 5, Seed: &battle.PetSeed{TempNo: spot.temp}}
		if w.residentGoalCaptureCommand(e, other, 3) != nil || w.residentGoalCaptureCommand(e, grown, 3) != nil {
			t.Error("resident must leave other enemies alone")
		}
	})
}

// A goal script is a plan-layer choice too: with goal segments on, the
// script bid starts it in the shared executor with its own goal.
func TestResidentPlanRunsGoalScript(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 2000, 61, 59)
		maxHP, maxMP := w.maxHPMP(e)
		e.char.Level, e.char.HP, e.char.MP = 70, maxHP, maxMP
		programs := loadStitchedPilot(t, w)
		w.aiActors.scripts = map[string]*activities.Script{}
		for _, program := range programs {
			w.aiActors.scripts[program.ID] = program
		}
		program := w.aiActors.scripts["goal-fishing-turtle-lv80"]
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{2000: {{program: program,
			anchor: program.Anchor, trial: residentScriptTrialReady(program)}}}
		bid := residentBid{Goal: "script", Script: program.ID}
		if w.runResidentScoredAction(e, bid) && p.resident.sharedAssist != nil {
			t.Fatal("goal scripts must wait for the goal segment flag")
		}
		w.EnableResidentGoalSegments()
		if !w.runResidentScoredAction(e, bid) || p.resident.sharedAssist == nil {
			t.Fatal("plan layer did not start the goal script")
		}
		if g := e.assistTask.training.goal; g == nil || g.cond.CharLevel != 80 || !g.cond.Return {
			t.Errorf("goal script must run with its own goal: %+v", g)
		}
	})
}

// The flag is off by default, and both retry windows end exactly at their
// deadline: a second before it the resident's own loop keeps the work.
func TestResidentGoalSegmentRetryBoundaries(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10006, 25, 50)
		r := p.resident
		if w.residentGoalSegmentsReady(e, "x") {
			t.Fatal("goal segments must be off by default")
		}
		w.EnableResidentGoalSegments()
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		start := now

		r.sharedAssistHandback = residentSharedAssistHandback{id: "x", reason: assistReasonGoalLimit, at: start}
		now = start.Add(residentGoalRetry - time.Second)
		if w.residentGoalSegmentsReady(e, "x") {
			t.Error("a handed-back route must wait out the retry window")
		}
		if !w.residentGoalSegmentsReady(e, "y") {
			t.Error("a handback holds only its own route")
		}
		now = start.Add(residentGoalRetry)
		if !w.residentGoalSegmentsReady(e, "x") {
			t.Error("the handback window ends exactly at its deadline")
		}

		r.sharedGoalRetry = now.Add(time.Minute)
		now = r.sharedGoalRetry.Add(-time.Second)
		if w.residentGoalSegmentsReady(e, "y") {
			t.Error("a refused start must wait out its retry")
		}
		now = r.sharedGoalRetry
		if !w.residentGoalSegmentsReady(e, "y") {
			t.Error("the refusal retry ends exactly at its deadline")
		}
	})
}

// A goal segment and a care script share the resident's single assist hold:
// whichever holds first, the other is refused, and after a handback the hold
// is free again.
func TestResidentGoalSegmentAndCareScriptShareOneHold(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10006, 25, 50)
		r := p.resident
		w.EnableResidentGoalSegments()
		e.char.Gold = 100000
		d := abuSixthFloorDestination(t, w)
		r.downGuard.probe = &residentRetryProbe{}
		if w.startResidentGoalTraining(e, d) {
			t.Error("guarded retry lost after native arrival")
			return
		}
		r.downGuard.probe = nil
		if !w.startResidentGoalTraining(e, d) || r.sharedAssist == nil || e.assistTask.training.goal == nil {
			t.Fatal("goal segment did not hold")
		}
		goalTask := e.assistTask
		care := proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: e.char.Gold}
		if run, result := w.holdResidentAssist(e, care, charmCareScript.Title); run != nil || result.Reason != assistReasonTaskActive ||
			e.assistTask != goalTask {
			t.Fatalf("a care script must not start over a goal segment: %+v", result)
		}
		// Hand the goal back at its limit.
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		now = now.Add(residentGoalMinutes * time.Minute)
		w.tickPlayerAssistTasks()
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || e.assistTask != nil {
			t.Fatalf("the goal limit must hand back and free the hold: %+v", r.sharedAssistHandback)
		}
		// Now a care script holds (as holdResidentAssist leaves it; the charm
		// shop is not reachable from this floor); a goal segment is refused.
		run := &residentSharedAssist{entity: e, task: &playerAssistTask{state: "running"}, id: charmCareScript.ID,
			title: charmCareScript.Title, startedAt: w.now(), care: careCharm}
		r.sharedAssist, e.assistTask = run, run.task
		r.sharedAssistHandback = residentSharedAssistHandback{}
		if w.startResidentGoalTraining(e, d) || r.sharedAssist != run || e.assistTask != run.task {
			t.Fatal("a goal segment must not start over a care script")
		}
	})
}
