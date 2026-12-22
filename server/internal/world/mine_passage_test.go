package world

import (
	"testing"
	"time"
)

func TestMinePassage(t *testing.T) {
	w, db, _ := setup(t)
	worker := npcAt(t, w, 10603, 39, 23, "矿工")
	c := newChar(t, db, "mine-passage", 10603, 38, 23)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		if !worker.passableVillager() || w.game.Tiles.CanStep(w.game.Floors[e.floor], 38, 23, 39, 24) {
			t.Error("expected the worker in the only legal passage")
		}
		if path := w.aiResidentPath(e, aiWaypoint{x: 39, y: 23}); len(path) != 0 {
			t.Error("cannot stop on the worker")
		}
		path := w.aiResidentPath(e, aiWaypoint{x: 41, y: 24})
		if len(path) == 0 || MOVE[path[0]][0] != 1 || MOVE[path[0]][1] != 0 {
			t.Errorf("expected to walk through the worker, got %v", path)
		}
		if path := w.aiResidentPath(e, aiWaypoint{x: 43, y: 24}); len(path) != 0 {
			t.Error("must challenge the rock first")
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for _, dir := range path {
			x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
			now = now.Add(baseWalkStep)
			w.movePlayer(e, e.x, e.y, dir)
			if e.x != x || e.y != y {
				t.Errorf("movement stopped before (%d,%d)", x, y)
				return
			}
		}
		if e.x != 41 || e.y != 24 || len(w.aiResidentPath(e, aiWaypoint{x: 43, y: 24})) != 0 {
			t.Error("unexpected passage beyond worker")
		}
	})
}
