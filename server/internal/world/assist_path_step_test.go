package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// A companion steps out of the way, the script walks up, and the companion
// steps back onto a cell of the path already chosen. Both use ordinary moves.
// (4,1) is the only recess, unless a row is open to walk around.
func TestAssistCachedStepRechecksPlayers(t *testing.T) {
	const startStep = 3
	for _, tc := range []struct {
		name  string
		block int // where the companion first stands; 0 for not in the way
		goal  int
		hand  bool // paused and continued by the player
		open  bool // row 1 is open, so there is a way around
		stay  bool // the companion stays aside
		timed bool // the way leads to an exit with opening hours
	}{
		{name: "released", block: 4, goal: 8},
		{name: "released, stays aside", block: 4, goal: 8, stay: true},
		{name: "by hand", block: 4, goal: 8, hand: true},
		{name: "by hand, stays aside", block: 4, goal: 8, hand: true, stay: true},
		{name: "far goal tile", block: 8, goal: 8},
		{name: "far goal tile, stays aside", block: 8, goal: 8, stay: true},
		{name: "never waited", goal: 8},
		{name: "way around", goal: 8, open: true},
		{name: "timed exit", goal: 8, timed: true},
		{name: "timed exit, stays aside", goal: 8, timed: true, stay: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			w.cmds = make(chan func())
			e.visible = map[int]bool{}
			f := w.game.Floors[1]
			f.H, f.Tiles, f.Objs = 2, slices.Repeat([]uint16{1}, 32), make([]uint16, 32)
			w.game.Tiles[9] = data.TileAttr{}
			for x := range 16 {
				if x != 4 && x != tc.block && !tc.open {
					f.Tiles[16+x] = 9
				}
			}
			route := activities.Route{Floor: 1, At: activities.Point{tc.goal, 0}, Action: activities.RouteWalk}
			goal := aiWaypoint{x: tc.goal}
			if tc.timed {
				w.game.Warps = map[int]map[[2]int]data.Warp{1: {{tc.goal, 0}: {ToFloor: 2, ToX: 1, Period: "M"}}}
				route.Action, route.To, goal.exitFloor = activities.RouteWarp, 2, 2
			}
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{step: startStep, budget: 77}}
			e.assistTask, e.char.Gold = task, 5000
			walk := func() { w.walkPlayerAssistRoute(e, task, route, goal) }
			control := func(action string) {
				go func() { (<-w.cmds)() }()
				w.AssistTaskControl(e.id, proto.AssistTaskControl{Action: action})
			}
			person := func(id, x, y int) *entity {
				o := &entity{id: id, kind: "player", floor: 1, x: x, y: y, stepTokens: StepBurst, client: &fakeClient{}, pets: &petBag{}, visible: map[int]bool{}}
				w.players[id] = o
				w.addToFloor(o)
				return o
			}
			move := func(o *entity, dir int) {
				t.Helper()
				x, y := o.x+MOVE[dir][0], o.y+MOVE[dir][1]
				w.movePlayer(o, o.x, o.y, dir)
				if o.x != x || o.y != y {
					t.Fatalf("companion at %d,%d, not %d,%d", o.x, o.y, x, y)
				}
			}
			up, down := slices.Index(MOVE[:], [2]int{0, -1}), slices.Index(MOVE[:], [2]int{0, 1})
			other := person(2, 4, 1)
			beat := func() {
				t.Helper()
				*now = now.Add(300 * time.Millisecond)
				x, y := e.x, e.y
				w.tickAssistWalks()
				if task.state == "running" && e.x == x && e.y == y && !(goal.exitFloor == 0 && goal.reached(x, y)) {
					walk()
				}
				if e.floor == 1 && other.x == e.x && other.y == e.y && (e.x != x || e.y != y) {
					t.Fatalf("walked onto the companion at %d,%d", x, y)
				}
			}
			if tc.block > 0 {
				blocker := other
				if tc.block != 4 {
					blocker = person(3, tc.block, 0)
				} else {
					move(other, up)
				}
				walk()
				if task.state != "paused" || !task.resume.auto() || e.x != 1 {
					t.Fatalf("no wait: %+v at %d", task.result(), e.x)
				}
				if tc.hand {
					control("pause")
				}
				move(blocker, down)
				if tc.hand {
					control("resume")
				} else {
					*now = now.Add(2 * time.Second)
					w.advanceAssistTask(e, task)
				}
				if task.state != "running" {
					t.Fatalf("not released: %+v", task.result())
				}
			}
			for range 20 {
				if e.x == 3 {
					break
				}
				beat()
			}
			if e.x != 3 || e.y != 0 || len(task.path) < 2 {
				t.Fatalf("no cached path at %d,%d: %+v", e.x, e.y, task.result())
			}
			if !tc.stay {
				move(other, up)
			}
			for range 20 {
				beat()
			}
			switch {
			case tc.stay || tc.open:
				if goal.exitFloor == 0 && (e.x != tc.goal || e.y != 0) || goal.exitFloor != 0 && e.x <= 4 && e.floor == 1 {
					t.Fatalf("did not arrive: %+v at %d,%d", task.result(), e.x, e.y)
				}
			case tc.timed:
				if e.x != 3 || task.state != "paused" || task.resume.auto() {
					t.Fatalf("waited for a timed exit: %+v at %d", task.result(), e.x)
				}
			default:
				if e.x != 3 || task.state != "paused" || !task.resume.auto() || task.resume.tile.seconds != 30 {
					t.Fatalf("no new wait: %+v at %d", task.result(), e.x)
				}
				move(other, down)
				for range 30 {
					if task.state == "paused" {
						w.advanceAssistTask(e, task)
					}
					beat()
				}
				if e.x != tc.goal {
					t.Fatalf("did not go on: %+v at %d", task.result(), e.x)
				}
			}
			if tr := task.training; e.assistTask != task || tr == nil || tr.step != startStep || tr.budget != 77 || tr.confirmTicket || task.confirmTravelTicket || e.char.Gold != 5000 {
				t.Fatalf("step, budget or consent changed: %+v %+v gold %d", task, tr, e.char.Gold)
			}
		})
	}
}
