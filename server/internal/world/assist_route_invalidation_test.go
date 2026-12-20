package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// A walking encounter can end inside movePlayer, before the route
// executor has had a chance to account for that step (#2556).
func TestAssistRouteAmbush(t *testing.T) {
	const floor, x, y = 10006, 25, 50
	w, db, g := setup(t)
	c := newChar(t, db, "ambush", floor, x, y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	d, ok := walkableStep(g, g.Floors[floor], x, y)
	if !ok {
		t.Fatal("missing approach to encounter")
	}
	w.Do(func() {
		e := w.players[int(c.ID)]
		w.Rules.EncounterRate = 1000
		e.assist.regularEncounters = true
		e.char.Luck = 1
		goal := aiWaypoint{x: x, y: y}
		route := activities.Route{Floor: floor, At: activities.Point{x, y}, Action: activities.RouteWalk}
		// Native enemy composition and initiative both consume the seeded
		// stream. Require an actual first-turn defeat, not a forced pause.
		for seed := range uint64(256) {
			w.placeOnFloor(e, floor, x+MOVE[d][0], y+MOVE[d][1], 0)
			e.stepTokens, e.lastStep, e.cep = StepBurst, time.Time{}, 120
			e.closeBattleScreen()
			e.char.HP = 1
			w.rnd = rand.New(rand.NewPCG(2556, seed))
			task := &playerAssistTask{state: "running", goal: goal, path: []int{(d + 4) % 8}, pathFloor: floor, pathX: e.x, pathY: e.y}
			e.assistTask = task
			cl.take()
			w.walkPlayerAssistRoute(e, task, route, goal)
			msgs := cl.take()
			start, started := find[*proto.BattleStart](msgs)
			end, ended := find[*proto.BattleEnd](msgs)
			if e.fight != nil {
				w.endBattle(e.fight.room, 1)
				continue
			}
			if !started || start.Surprise != 2 || !ended || end.Result != "lose" {
				continue
			}
			if task.state != "paused" || task.reason != assistReasonBattleLost || task.path != nil || !w.nextAssistWalk().IsZero() {
				t.Errorf("lost battle overwrote pause: %s/%s path=%v", task.state, task.reason, task.path)
			}
			if move, ok := find[*proto.ObjMove](msgs); e.floor == floor && (e.x == x && e.y == y) && (!ok || move.ID != e.id || move.X != x || move.Y != y) {
				t.Error("missing player position update")
			}
			t.Logf("native first-turn loss on seed %d", seed)
			return
		}
		t.Error("native first-turn defeat not exercised")
	})
	if w.Panics() != 0 {
		t.Fatal("panic after synchronous defeat")
	}
}

type routeCallbackClient struct {
	*fakeClient
	callback func()
}

func (cl *routeCallbackClient) Send(m proto.Message) {
	cl.fakeClient.Send(m)
	switch m.(type) {
	case *proto.EnterFloor, *proto.ObjMove:
		if f := cl.callback; f != nil {
			cl.callback = nil
			f()
		}
	}
}

func TestAssistRouteInvalidation(t *testing.T) {
	for _, mode := range []string{"pause", "stop", "replace-task", "replace-path", "warp", "normal"} {
		t.Run(mode, func(t *testing.T) {
			w, e, cl, _ := assistWalkFixture(3)
			task := &playerAssistTask{state: "running"}
			e.assistTask = task
			goal := aiWaypoint{x: 4}
			route := activities.Route{Floor: 1, At: activities.Point{4, 0}, Action: activities.RouteWalk}
			if mode == "warp" {
				w.game.Warps = map[int]map[[2]int]data.Warp{1: {{2, 0}: {ToFloor: 2, ToX: 8}}}
				goal = aiWaypoint{x: 2, exitFloor: 2}
				route = activities.Route{Floor: 1, At: activities.Point{2, 0}, To: 2, Action: activities.RouteWarp}
			}
			replacement := []int{1, 1, 1}
			e.client = &routeCallbackClient{fakeClient: cl, callback: func() {
				switch mode {
				case "pause", "warp":
					w.pausePlayerAssistTaskFor(e, assistReasonBattleLost, "interrupted")
				case "stop":
					task.state = "stopped"
					e.assistTask = nil
				case "replace-task":
					e.assistTask = &playerAssistTask{state: "running"}
				case "replace-path":
					task.path = replacement
				}
			}}
			warps := 0
			moved := w.walkPlayerAssistRouteStep(e, task, route, goal, func() { warps++ })
			if mode == "normal" {
				if !moved || len(task.path) != 2 || w.nextAssistWalk().IsZero() {
					t.Fatal("normal paced step did not continue")
				}
				return
			}
			if moved || warps != 0 || !w.nextAssistWalk().IsZero() {
				t.Fatal("continued invalidated route")
			}
			if mode == "replace-path" && (len(task.path) != len(replacement) || &task.path[0] != &replacement[0]) {
				t.Fatal("new path consumed")
			}
			if mode == "warp" && (e.floor != 2 || e.x != 8) {
				t.Fatal("actual landing lost")
			}
		})
	}
}
