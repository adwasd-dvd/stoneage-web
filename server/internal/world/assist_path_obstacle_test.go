package world

import (
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// While the walk waits for a companion, the companion can leave something
// behind that never steps aside. The wait then ends at its next search and the
// player gets control back. Only companions in the way keep the first deadline.
func TestAssistWaitEndsAtObstacle(t *testing.T) {
	const startStep, blocker, plain = 3, 1, 2
	for _, tc := range []struct {
		name     string
		kind     string // path, tile or learned
		item     int    // dropped by the companion through ItemDrop
		on       bool   // dropped on the tile the companion just left, not before it
		stays    bool   // the companion does not leave
		around   bool   // row 1 is open and a second companion stands in it
		npc      bool   // an NPC takes the tile instead of an item
		handBack bool
	}{
		{name: "path/blocker", kind: "path", item: blocker, handBack: true},
		{name: "path/blocker, companion stays", kind: "path", item: blocker, stays: true, handBack: true},
		{name: "path/blocker on the left tile", kind: "path", item: blocker, on: true, handBack: true},
		{name: "path/npc", kind: "path", npc: true, handBack: true},
		{name: "path/plain item", kind: "path", item: plain},
		{name: "path/only the companion", kind: "path", stays: true},
		{name: "path/blocker, way around", kind: "path", item: blocker, around: true},
		{name: "tile/blocker before the goal", kind: "tile", item: blocker, handBack: true},
		{name: "tile/blocker, companion stays", kind: "tile", item: blocker, stays: true, handBack: true},
		{name: "tile/blocker on the goal", kind: "tile", item: blocker, on: true, handBack: true},
		{name: "tile/npc", kind: "tile", npc: true, handBack: true},
		{name: "tile/plain item", kind: "tile", item: plain},
		{name: "tile/plain item on the goal", kind: "tile", item: plain, on: true},
		{name: "tile/only the companion", kind: "tile", stays: true},
		{name: "learned/blocker", kind: "learned", item: blocker, on: true, handBack: true},
		{name: "learned/npc", kind: "learned", npc: true, handBack: true},
		{name: "learned/plain item", kind: "learned", item: plain, on: true},
		{name: "learned/only the companion", kind: "learned", stays: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, e, client, now := assistWalkFixture(1)
			w.cmds, w.saves, w.log = make(chan func()), make(chan func(), 8), slog.New(slog.NewTextHandler(io.Discard, nil))
			defer func() { // World.safe hides a panic from the test
				if n := w.panics.Load(); n != 0 {
					t.Errorf("%d panics", n)
				}
			}()
			e.visible, e.inv, e.char.Gold = map[int]bool{}, &inventory{}, 5000
			w.game.Items = map[int]*data.ItemDef{
				blocker: {ID: blocker, Type: data.ItemOther, Name: "障碍物", BlocksWalk: true},
				plain:   {ID: plain, Type: data.ItemOther, Name: "普通道具"},
			}
			// One tile wide, with a pocket below the companion.
			at := 5
			if tc.kind == "learned" {
				at = 2
			}
			w.game.Tiles[9] = data.TileAttr{}
			f := w.game.Floors[1]
			f.H, f.Tiles, f.Objs = 2, slices.Repeat([]uint16{1}, 32), make([]uint16, 32)
			for x := range f.W {
				if x != at && !tc.around {
					f.Tiles[f.W+x] = 9
				}
			}

			end := 13
			task := &playerAssistTask{state: "running"}
			e.assistTask = task
			walk := func() { w.stepPlayerJourney(e, task) }
			if tc.kind == "learned" {
				task.journey = &learnedAssistRoute{ID: "busy", Trace: learnedWalkTrace(1, end)}
			} else {
				if tc.kind == "tile" {
					end = at
				}
				task.training = &playerAssistTraining{step: startStep, budget: 77}
				route := activities.Route{Floor: 1, At: activities.Point{end, 0}, Action: activities.RouteWalk}
				walk = func() { w.walkPlayerAssistRoute(e, task, route, aiWaypoint{x: end}) }
			}
			companion := func(id, x, y int) *entity {
				o := &entity{id: id, kind: "player", floor: 1, x: x, y: y, dir: slices.Index(MOVE[:], [2]int{-1, 0}),
					stepTokens: StepBurst, client: &fakeClient{}, pets: &petBag{}, inv: &inventory{}, visible: map[int]bool{}}
				w.players[id] = o
				w.addToFloor(o)
				return o
			}
			do := func(f func()) {
				go func() { (<-w.cmds)() }()
				f()
			}
			move := func(o *entity, dx, dy int) {
				t.Helper()
				x, y := o.x+dx, o.y+dy
				do(func() { w.Move(o.id, o.x, o.y, slices.Index(MOVE[:], [2]int{dx, dy})) })
				if o.x != x || o.y != y {
					t.Fatalf("companion at %d,%d, not %d,%d", o.x, o.y, x, y)
				}
			}
			var dropped *entity
			drop := func(o *entity, x, y int) {
				t.Helper()
				o.inv[data.EquipSlots] = &Item{ID: tc.item}
				do(func() { w.ItemDrop(o.id, data.EquipSlots) })
				for _, g := range w.floors[1] {
					if g.ground != nil && g.x == x && g.y == y {
						dropped = g
					}
				}
				if dropped == nil || o.inv[data.EquipSlots] != nil || w.blockedByGround(1, x, y) != (tc.item == blocker) {
					t.Fatalf("nothing dropped on %d,%d", x, y)
				}
			}
			second := func() { // one actor tick a second later
				*now = now.Add(time.Second)
				w.advanceAssistTask(e, task)
			}
			held := func(when string) {
				t.Helper()
				if tr := task.training; task.state != "paused" || e.floor != 1 || e.x != 1 || e.y != 0 || e.char.Gold != 5000 ||
					tr != nil && (tr.step != startStep || tr.budget != 77 || tr.confirmTicket) || task.confirmTravelTicket {
					t.Fatalf("%s: %+v at %d,%d, gold %d", when, task.result(), e.x, e.y, e.char.Gold)
				}
			}

			other := companion(2, at, 0)
			var beside *entity
			if tc.around {
				beside = companion(3, at, 1)
			}
			walk()
			held("start")
			tile := task.resume.tile
			if tile == nil || !tile.until.Equal(now.Add(30*time.Second)) || tile.detour != (tc.kind == "path") {
				t.Fatalf("no wait: %+v", task.result())
			}
			until := tile.until
			second()
			held("companion in the way")
			if task.resume.tile == nil {
				t.Fatalf("gave up on a companion: %+v", task.result())
			}

			switch {
			case tc.npc:
				move(other, 0, 1)
				dropped = &entity{id: 90, kind: "npc", floor: 1, x: at, npc: &data.NPC{Type: "npcgen_man", Function: "ItemShop"}}
				w.addToFloor(dropped)
			case tc.item != 0 && tc.on:
				move(other, 0, 1)
				other.dir = slices.Index(MOVE[:], [2]int{0, -1})
				drop(other, at, 0)
			case tc.item != 0:
				drop(other, at-1, 0)
				if !tc.stays && !tc.around {
					move(other, 0, 1)
				}
			}

			client.take()
			second()
			if tc.stays && !tc.handBack || tc.around {
				for now.Add(2 * time.Second).Before(until) {
					held("companion in the way")
					if tile := task.resume.tile; tile == nil || !tile.until.Equal(until) {
						t.Fatalf("wait changed: %+v", task.result())
					}
					second()
				}
				if tc.around { // the other row clears just before the deadline
					move(beside, 1, 0)
					second()
				} else {
					second()
					second()
					held("deadline")
					if task.resume.auto() {
						t.Fatalf("waited past the deadline: %+v", task.result())
					}
					return
				}
			}
			if !tc.handBack {
				if task.state != "running" || e.x != 1 {
					t.Fatalf("not released: %+v at %d", task.result(), e.x)
				}
			} else {
				held("obstacle")
				msg := lastAssistStatus(client)
				if task.resume.auto() || msg == nil || msg.Resume != "" || msg.PauseKind != string(assistReasonPath) || msg.HelpID == "" {
					t.Fatalf("still waits with %v left: %+v", until.Sub(*now), msg)
				}
				if dropped.kind == "npc" {
					w.removeFromFloor(dropped)
				} else {
					w.removeGround(dropped)
				}
				if tc.stays {
					move(other, 0, 1)
				}
				for range 35 { // clear again, before and after the old deadline
					second()
					held("went on by itself")
				}
				do(func() { w.AssistTaskControl(e.id, proto.AssistTaskControl{Action: "resume"}) })
			}
			for range 40 {
				if e.x == end && e.y == 0 {
					return
				}
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				walk()
				if w.blockedByGround(e.floor, e.x, e.y) {
					t.Fatalf("walked over the obstacle at %d,%d", e.x, e.y)
				}
			}
			t.Fatalf("did not arrive: %+v at %d,%d", task.result(), e.x, e.y)
		})
	}
}

// Both searches cover the whole blocked area, so several actor ticks within
// one second must share them.
func TestAssistWaitSearchesOncePerSecond(t *testing.T) {
	for kind, end := range map[string]int{"path": 13, "tile": 5} {
		t.Run(kind, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{}}
			e.assistTask = task
			w.addToFloor(&entity{id: 2, kind: "player", floor: 1, x: 5})
			w.walkPlayerAssistRoute(e, task, activities.Route{Floor: 1, At: activities.Point{end, 0}, Action: activities.RouteWalk}, aiWaypoint{x: end})
			before := w.playerRoutes.generation
			for range 50 {
				*now = now.Add(100 * time.Millisecond)
				w.advanceAssistTask(e, task)
			}
			if n := w.playerRoutes.generation - before; task.state != "paused" || !task.resume.auto() || n < 5 || n > 10 {
				t.Fatalf("%d searches in 5 seconds: %+v", n, task.result())
			}
		})
	}
}
