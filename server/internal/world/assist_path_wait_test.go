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
