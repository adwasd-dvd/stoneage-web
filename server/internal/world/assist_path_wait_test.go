package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The one-tile-wide corridor has no way around whoever stands at (5,0).
func TestAssistBlockedPathWait(t *testing.T) {
	for _, mode := range []string{"clears", "timeout", "manual", "moved", "npc", "ground", "wall", "resident"} {
		t.Run(mode, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			route := activities.Route{Floor: 1, At: activities.Point{13, 0}, Action: activities.RouteWalk}
			goal := aiWaypoint{x: 13}
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{}}
			e.assistTask = task
			block := &entity{id: 2, kind: "player", floor: 1, x: 5}
			switch mode {
			case "npc":
				block.kind = "npc"
			case "ground":
				block.kind, block.ground = "item", &ground{blocksWalk: true}
				w.blockingGround = map[[3]int]int{{1, 5, 0}: 1}
			case "wall":
				w.game.Tiles[9] = data.TileAttr{}
				w.game.Floors[1].Tiles[7] = 9
			case "resident":
				e.aiActor = &aiActorProfile{}
			}
			w.addToFloor(block)
			w.walkPlayerAssistRoute(e, task, route, goal)
			if task.state != "paused" || task.reason != assistReasonPath || e.x != 1 {
				t.Fatalf("not paused in place: %+v at %d", task.result(), e.x)
			}
			if slices.Contains([]string{"npc", "ground", "wall", "resident"}, mode) {
				if task.resume.auto() {
					t.Fatal("waited for an obstacle that cannot move aside")
				}
				return
			}
			wait := task.resume.tile
			if wait == nil || !wait.detour {
				t.Fatalf("no wait: %+v", task.result())
			}
			*now = now.Add(2 * time.Second)
			if w.assistResumeMet(e, task.resume) {
				t.Fatal("resumed through a player")
			}
			switch mode {
			case "timeout":
				*now = now.Add(30 * time.Second)
			case "manual":
				w.pausePlayerAssistTaskFor(e, assistReasonUser, "手动暂停")
			case "moved":
				e.x = 2
			}
			w.removeFromFloor(block)
			if mode == "clears" && w.assistResumeMet(e, task.resume) {
				t.Fatal("searched twice within a second")
			}
			*now = now.Add(time.Second)
			if got := w.assistResumeMet(e, task.resume); got != (mode == "clears") {
				t.Fatalf("resume = %v", got)
			}
			if mode != "clears" {
				return
			}
			w.resumePlayerAssistTask(e, task, "继续")
			w.walkPlayerAssistRoute(e, task, route, goal)
			if task.state != "running" || e.x != 2 {
				t.Fatalf("did not continue: %+v at %d", task.result(), e.x)
			}
		})
	}
}

func TestAssistLearnedMoveWaitsForPlayer(t *testing.T) {
	for _, kind := range []string{"player", "npc"} {
		t.Run(kind, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			task := &playerAssistTask{state: "running"}
			e.assistTask = task
			block := &entity{id: 2, kind: kind, floor: 1, x: 2}
			w.addToFloor(block)
			from, to := assistRoutePoint{1, 1, 0}, assistRoutePoint{1, 2, 0}
			trace := []assistRouteMove{{From: from, Through: to, To: to}}
			w.stepPlayerLearnedTrace(e, task, trace, "route")
			if task.state != "paused" || task.resume.auto() != (kind == "player") {
				t.Fatalf("pause %+v", task.result())
			}
			if kind == "npc" {
				return
			}
			w.removeFromFloor(block)
			*now = now.Add(time.Second)
			if !w.assistResumeMet(e, task.resume) {
				t.Fatal("still waiting after the tile cleared")
			}
			w.resumePlayerAssistTask(e, task, "继续")
			w.stepPlayerLearnedTrace(e, task, trace, "route")
			if e.x != 2 || task.state != "running" {
				t.Fatalf("did not continue: %+v at %d", task.result(), e.x)
			}
		})
	}
}

// A timed exit keeps its own opening-hours handling. Players moving aside
// must not restart the walk, whether the exit was shut from the start or shut
// while they stood in the way.
func TestAssistTimedExitIsNotAwaited(t *testing.T) {
	const night, dusk, lastNight, morning = 2100, 1200, 3690, 3700 // seconds after saEra
	for _, tc := range []struct {
		name, period  string
		start, clears int64
		checkpoint    bool
		waits         bool
	}{
		{"closed", "N", dusk, dusk + 5, false, false},
		{"closing", "N", lastNight, morning, false, false},
		{"open", "N", night, night + 5, false, false},
		{"closed beyond checkpoint", "N", dusk, dusk + 5, true, false},
		{"untimed", "", dusk, dusk + 5, false, true},
		{"untimed beyond checkpoint", "", dusk, dusk + 5, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			*now = time.Unix(saEra+tc.start, 0)
			exit := data.Warp{ToFloor: 2, ToX: 1, Period: tc.period}
			w.game.Warps = map[int]map[[2]int]data.Warp{1: {{13, 0}: exit}}
			if tc.name == "closing" {
				if w.warpClosedReason(exit) != "" {
					t.Fatal("exit should start open")
				}
			}
			route := activities.Route{Floor: 1, At: activities.Point{13, 0}, Action: activities.RouteWarp, To: 2}
			if tc.checkpoint {
				route.Checkpoints, route.ExactCheckpoints = []activities.Point{{9, 0}}, true
			}
			goal := aiWaypoint{x: 13, exitFloor: 2}
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{}}
			e.assistTask = task
			block := &entity{id: 2, kind: "player", floor: 1, x: 5}
			w.addToFloor(block)
			warped := 0
			walk := func() { w.walkPlayerAssistRouteStep(e, task, route, goal, func() { warped++ }) }
			walk()
			if task.state != "paused" || task.reason != assistReasonPath || e.x != 1 {
				t.Fatalf("not paused in place: %+v at %d", task.result(), e.x)
			}
			if task.resume.auto() != tc.waits {
				t.Errorf("auto resume = %v, want %v", task.resume.auto(), tc.waits)
			}
			w.removeFromFloor(block)
			*now = time.Unix(saEra+tc.clears, 0)
			if tc.name == "closing" && w.warpClosedReason(exit) == "" {
				t.Fatal("exit should have closed")
			}
			w.advanceAssistTask(e, task)
			if got := task.state == "running"; got != tc.waits {
				t.Fatalf("running = %v, want %v: %+v", got, tc.waits, task.result())
			}
			if !tc.waits {
				if e.floor != 1 || e.x != 1 || warped != 0 {
					t.Fatalf("moved to %d:%d, warps %d", e.floor, e.x, warped)
				}
				return
			}
			for range 30 {
				if e.floor != 1 || task.state != "running" {
					break
				}
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				walk()
			}
			if e.floor != 2 || warped != 1 {
				t.Fatalf("did not reach the exit: %+v at %d:%d, warps %d", task.result(), e.floor, e.x, warped)
			}
		})
	}
}
