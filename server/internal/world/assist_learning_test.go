package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestLearnedAssistRouteSharedAndRestored(t *testing.T) {
	w, _, _ := setup(t)
	start := assistRoutePoint{100, 509, 592}
	goal := aiWaypoint{x: 534, y: 604}
	var path []int
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], start.Floor, start.X, start.Y)
		path = w.aiResidentPath(resident, goal)
		if len(path) < 4 || len(path) > assistFragmentLimit {
			t.Errorf("test needs a walkable short route, got %d steps", len(path))
			return
		}
		program := &activities.Script{ID: "learn-test", Title: "学习测试", Code: [][]string{{"end"}}}
		w.startResidentScript(resident, program)
		resident.aiActor.resident.script.earnedXP = 1
		now := w.now()
		oldClock := w.now
		defer func() { w.now = oldClock }()
		w.now = func() time.Time { return now }
		for _, dir := range path {
			now = now.Add(time.Second)
			w.movePlayer(resident, resident.x, resident.y, dir)
		}
		w.finishResidentScript(resident, "已走通", true)
		profile := resident.aiActor
		w.removeAIActor(profile)

		// The scheduler can respawn the actor at its saved endpoint between
		// world commands. Prove that this genuinely blocks the fragment, then
		// keep the test actor offline while verifying storage and reuse.
		w.startAIResident(profile)
		if other := profile.entity; other == nil || !goal.reached(other.x, other.y) {
			t.Errorf("expected resident to respawn at the saved endpoint")
		}
		player := &entity{floor: start.Floor, x: start.X, y: start.Y}
		if got := w.learnedAssistPath(player, goal); len(got) != 0 {
			t.Errorf("learned route ignored its occupied endpoint: %v", got)
		}
		profile.suspended = true
		w.removeAIActor(profile)
		if len(w.learnedRoutes) != 1 {
			t.Errorf("expected one reusable fragment, got %d", len(w.learnedRoutes))
		}
	})
	if t.Failed() {
		return
	}
	barrier := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(barrier) } })
	select {
	case <-barrier:
	case <-time.After(5 * time.Second):
		t.Fatal("learned route did not reach storage")
	}
	w.Do(func() {
		clear(w.learnedRoutes)
		w.loadLearnedAssistRoutes()
		if len(w.learnedRoutes) != 1 {
			t.Errorf("expected one verified fragment after reload, got %d", len(w.learnedRoutes))
		}
		player := &entity{floor: start.Floor, x: start.X, y: start.Y}
		var plan assistHelpPlan
		w.offerPathRetry(player, goal, &plan)
		if !plan.LearnedPath || !plan.PathReachableNow || !slices.Contains(plan.Options, "retry") {
			t.Errorf("reloaded route missing from help: %+v", plan)
		}
		if got := w.learnedAssistPath(player, goal); !slices.Equal(got, path) {
			for _, route := range w.learnedRoutes {
				for _, move := range route.Trace {
					if !w.aiWalkable(move.Through.Floor, move.Through.X, move.Through.Y) {
						t.Logf("saved trace currently blocked at %+v", move.Through)
						break
					}
				}
			}
			t.Errorf("player learned route = %v, want %v", got, path)
		}
		if got := w.learnedAssistPath(player, aiWaypoint{x: goal.x, y: goal.y, exitFloor: 1100}); len(got) != 0 {
			t.Errorf("ordinary route was used for a portal goal: %v", got)
		}
	})
}

func TestOptimizeAssistTraceRemovesOnlyClosedLoops(t *testing.T) {
	a, b, c, d := assistRoutePoint{100, 1, 1}, assistRoutePoint{100, 2, 1}, assistRoutePoint{100, 2, 2}, assistRoutePoint{100, 3, 1}
	trace := []assistRouteMove{{a, b, b}, {b, c, c}, {c, b, b}, {b, d, d}}
	want := []assistRouteMove{trace[0], trace[3]}
	if got := optimizeAssistTrace(trace); !slices.Equal(got, want) {
		t.Fatalf("optimized route = %v, want %v", got, want)
	}
}
