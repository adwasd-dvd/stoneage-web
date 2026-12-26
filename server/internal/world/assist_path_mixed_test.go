package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// A path may cross a dialogue-only villager, but never a player who has since
// joined that villager. The queued step and the actor tick run separately, so
// a new search cannot hide what the queued step did.
func TestAssistCachedStepRechecksSharedTile(t *testing.T) {
	const startStep = 3
	for _, tc := range []struct {
		name    string
		npc     string // villager, blocker, guard or none on the crossed tile
		late    bool   // the NPC turns up after the path was chosen
		alone   bool   // the companion stays aside
		open    bool   // row 1 is open, so there is a way around
		timed   bool   // the way leads to an exit with opening hours
		expires bool   // the companion never leaves
		goal    int    // tiles past the start, 7 unless set
	}{
		{name: "villager and player", npc: "villager"},
		{name: "villager and player, never leaves", npc: "villager", expires: true},
		{name: "villager and player, way around", npc: "villager", open: true},
		{name: "villager and player, timed exit", npc: "villager", timed: true},
		{name: "player only", npc: "none"},
		{name: "player only, way around", npc: "none", open: true},
		{name: "villager only", npc: "villager", alone: true},
		{name: "villager only, timed exit", npc: "villager", alone: true, timed: true},
		{name: "blocking npc only", npc: "blocker", alone: true},
		{name: "blocking npc only, way around", npc: "blocker", alone: true, open: true},
		{name: "exact goal shared", npc: "villager", late: true, goal: 3},
		{name: "bridge guard and player", npc: "guard", late: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			w.cmds = make(chan func())
			e.visible = map[int]bool{}
			w.game.Tiles[9] = data.TileAttr{}
			// The crossed tile is three steps ahead: (4,0), or the bridge.
			floor, sx, y := 1, 1, 0
			f := w.game.Floors[1]
			f.H, f.Tiles, f.Objs = 2, slices.Repeat([]uint16{1}, 32), make([]uint16, 32)
			if tc.npc == "guard" {
				floor, sx, y = 100, 469, 297
				f = &data.Floor{ID: 100, W: 480, H: 299, Tiles: slices.Repeat([]uint16{9}, 480*299), Objs: make([]uint16, 480*299)}
				for x := range 480 {
					f.Tiles[y*480+x] = 1
				}
				w.game.Floors[100] = f
				delete(w.floors[1], e.id)
				e.floor, e.x, e.y = floor, sx, y
				w.addToFloor(e)
			}
			cross := sx + 3
			for x := range f.W {
				if !tc.open {
					f.Tiles[(y+1)*f.W+x] = 9
				}
			}
			f.Tiles[(y+1)*f.W+cross] = 1
			if tc.goal == 0 {
				tc.goal = 7
			}
			end := sx + tc.goal
			route := activities.Route{Floor: floor, At: activities.Point{end, y}, Action: activities.RouteWalk}
			goal := aiWaypoint{x: end, y: y}
			if tc.timed {
				w.game.Warps = map[int]map[[2]int]data.Warp{floor: {{end, y}: {ToFloor: 2, ToX: 1, Period: "M"}}}
				route.Action, route.To, goal.exitFloor = activities.RouteWarp, 2, 2
			}
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{step: startStep, budget: 77}}
			e.assistTask, e.char.Gold = task, 5000
			defer func() {
				if tr := task.training; e.assistTask != task || tr == nil || tr.step != startStep || tr.budget != 77 || tr.confirmTicket || task.confirmTravelTicket || e.char.Gold != 5000 {
					t.Errorf("step, budget or consent changed: %+v %+v gold %d", task, tr, e.char.Gold)
				}
			}()

			npc := &entity{id: 90, kind: "npc", floor: floor, x: cross, y: y, npc: &data.NPC{Type: "npcgen_man", Function: "TownPeople"}}
			switch tc.npc {
			case "blocker":
				npc.npc = &data.NPC{Type: "npcgen_man", Function: "ItemShop"}
			case "guard":
				npc.name, npc.npc = "坏心眼的愿藏", &data.NPC{Function: "NPCEnemy"}
			}
			if tc.npc != "none" && !tc.late {
				w.addToFloor(npc)
			}
			other := &entity{id: 2, kind: "player", floor: floor, x: cross, y: y + 1, stepTokens: StepBurst, client: &fakeClient{}, pets: &petBag{}, visible: map[int]bool{}}
			if tc.npc == "blocker" {
				other.x = 15 // leave the way around the NPC free
			}
			w.players[2] = other
			w.addToFloor(other)
			move := func(dir int) {
				t.Helper()
				x, ny := other.x+MOVE[dir][0], other.y+MOVE[dir][1]
				go func() { (<-w.cmds)() }()
				w.MoveFromEntry(other.id, other.x, other.y, dir, 0)
				if other.x != x || other.y != ny {
					t.Fatalf("companion at %d,%d, not %d,%d", other.x, other.y, x, ny)
				}
			}
			up, down := slices.Index(MOVE[:], [2]int{0, -1}), slices.Index(MOVE[:], [2]int{0, 1})
			apart := func() {
				t.Helper()
				if e.floor == floor && e.x == other.x && e.y == other.y {
					t.Fatalf("walked onto the companion at %d,%d", e.x, e.y)
				}
			}
			queued := func() { // only the step already on its way
				t.Helper()
				*now = now.Add(300 * time.Millisecond)
				w.tickAssistWalks()
				apart()
			}
			actor := func() { // only the slower task tick
				t.Helper()
				if task.state == "paused" {
					w.advanceAssistTask(e, task)
				} else if !(goal.exitFloor == 0 && goal.reached(e.x, e.y)) && e.floor == floor {
					w.walkPlayerAssistRoute(e, task, route, goal)
				}
				apart()
			}
			arrive := func() {
				t.Helper()
				for range 30 {
					queued()
					actor()
				}
				if tc.timed {
					// Past the villager and up to the exit, which is shut at this hour.
					if e.floor != floor || e.x != end-1 || e.y != y || task.detail != "入口仅在游戏内早晨开放，开放后可继续" {
						t.Fatalf("not at the shut exit: %+v at %d,%d", task.result(), e.x, e.y)
					}
				} else if e.x != end || e.y != y {
					t.Fatalf("did not arrive: %+v at %d,%d", task.result(), e.x, e.y)
				}
			}

			actor()
			if tc.npc == "blocker" {
				if tc.open {
					arrive()
				} else if e.x != sx || task.state != "paused" || task.resume.auto() {
					t.Fatalf("waited for an NPC: %+v at %d", task.result(), e.x)
				}
				return
			}
			queued()
			walk, waiting := w.assistWalks[e]
			if e.x != cross-1 || e.y != y || !waiting || walk.step == nil || len(task.path) == 0 || MOVE[task.path[0]] != [2]int{1, 0} || tc.goal > 3 && len(task.path) < 2 {
				t.Fatalf("no cached step onto %d,%d: %v at %d,%d", cross, y, task.path, e.x, e.y)
			}
			if tc.late {
				w.addToFloor(npc)
			}
			if !tc.alone {
				move(up)
			}
			queued()
			switch {
			case tc.alone: // a villager is walked past at full pace
				if e.x != cross || task.state != "running" {
					t.Fatalf("held by a villager: %+v at %d", task.result(), e.x)
				}
				arrive()
				return
			case tc.npc == "guard":
				if e.x != cross-1 || task.state != "paused" || task.resume.auto() || task.detail != bridgePrompt {
					t.Fatalf("no guard prompt: %+v at %d", task.result(), e.x)
				}
				return
			case tc.goal == 3:
				if e.x != cross-1 || task.state != "paused" || task.resume.auto() {
					t.Fatalf("waited for an NPC on the goal: %+v at %d", task.result(), e.x)
				}
				return
			}
			if e.x != cross-1 || e.y != y || len(task.path) != 0 || task.state != "running" {
				t.Fatalf("kept the old path: %v %+v at %d,%d", task.path, task.result(), e.x, e.y)
			}
			if _, again := w.assistWalks[e]; again {
				t.Fatal("queued another step on the dropped path")
			}
			actor()
			if tc.open {
				if e.x == cross-1 && e.y == y || task.state != "running" {
					t.Fatalf("no way around: %+v at %d,%d", task.result(), e.x, e.y)
				}
				arrive()
				return
			}
			if tc.timed {
				if e.x != cross-1 || task.state != "paused" || task.resume.auto() {
					t.Fatalf("waited for a timed exit: %+v at %d", task.result(), e.x)
				}
				return
			}
			tile := task.resume.tile
			if e.x != cross-1 || task.state != "paused" || tile == nil || !tile.detour || tile.seconds != 30 || !tile.until.Equal(now.Add(30*time.Second)) {
				t.Fatalf("no wait: %+v at %d", task.result(), e.x)
			}
			until := tile.until
			*now = now.Add(10 * time.Second)
			actor()
			if task.state != "paused" {
				t.Fatalf("went on while blocked: %+v", task.result())
			}
			// Aside and straight back before a step: still the same 30 seconds.
			move(down)
			*now = now.Add(2 * time.Second)
			w.advanceAssistTask(e, task)
			if task.state != "running" || e.x != cross-1 {
				t.Fatalf("not released: %+v at %d", task.result(), e.x)
			}
			move(up)
			for range 3 {
				queued()
				actor()
			}
			if tile = task.resume.tile; e.x != cross-1 || task.state != "paused" || tile == nil || !tile.until.Equal(until) {
				t.Fatalf("deadline moved: %+v at %d", task.result(), e.x)
			}
			if tc.expires {
				*now = until
				actor()
				if e.x != cross-1 || task.state != "paused" || task.resume.auto() {
					t.Fatalf("still waiting: %+v at %d", task.result(), e.x)
				}
				move(down)
				actor()
				if e.x != cross-1 || task.state != "paused" {
					t.Fatalf("went on by itself: %+v at %d", task.result(), e.x)
				}
				go func() { (<-w.cmds)() }()
				w.AssistTaskControl(e.id, proto.AssistTaskControl{Action: "resume"})
			} else {
				move(down)
			}
			arrive()
		})
	}
}
