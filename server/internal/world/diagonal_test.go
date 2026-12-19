package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// #2523: the destination is open in both cases. Only the approach is blocked.
func TestFishingDiagonalSteps(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("requires fishing area data")
	}
	g, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		floor, x, y int
		detour      []int
	}{
		{"shop", 2000, 81, 45, nil},
		{"east", 100, 116, 656, []int{5, 3}},
	} {
		floor, x, y := tc.floor, tc.x, tc.y
		f := g.Floors[floor]
		if !g.Tiles.Walkable(f, x+1, y-1) || g.Tiles.Walkable(f, x, y-1) ||
			g.Tiles.Walkable(f, x+1, y) != (tc.detour != nil) {
			t.Fatal("unexpected corner terrain", tc.name)
		}
		t.Run(tc.name+"/player", func(t *testing.T) {
			w, db, _ := setupWithGame(t, g)
			c := newChar(t, db, "walker", floor, x, y)
			id, cl := int(c.ID), &fakeClient{}
			w.Enter(c, cl)
			cl.take()
			w.Move(id, x, y, 4)
			if pos, ok := find[*proto.PosCorrect](cl.take()); !ok || pos.X != x || pos.Y != y || pos.Dir != 4 {
				t.Fatal("missing correction to origin", pos)
			}
			w.Move(id, x, y, 0)
			w.Do(func() {
				if e := w.players[id]; e.floor != floor || e.x != x-1 || e.y != y+1 {
					t.Error("open diagonal did not land")
				}
			})
			if _, ok := find[*proto.PosCorrect](cl.take()); ok {
				t.Fatal("unexpected correction on open diagonal")
			}
		})
		t.Run(tc.name+"/resident", func(t *testing.T) {
			w, _, _ := setupWithGame(t, g)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.Rules.EncounterRate = 0
				w.aiActors.nextTick = w.now().Add(time.Hour)
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
				if e == nil || e.aiActor.resident == nil || e.x != x || e.y != y {
					t.Error("resident setup")
					return
				}
				cl := &fakeClient{}
				e.client = cl
				goal := aiWaypoint{x: x + 1, y: y - 1}
				// Even a route learned before the fix must not bypass terrain.
				to := assistRoutePoint{floor, goal.x, goal.y}
				step := assistRouteMove{From: assistRoutePoint{floor, x, y}, Through: to, To: to}
				if _, valid := w.assistMoveDirection(step); valid {
					t.Error("accepted an obsolete diagonal")
				}
				path := w.aiResidentPath(e, goal)
				if !slices.Equal(path, tc.detour) {
					t.Errorf("unexpected path %v", path[:min(len(path), 4)])
					return
				}
				if len(path) == 0 {
					w.walkAIResidentWithWarp(e, goal, nil)
					if e.x != x || e.y != y {
						t.Error("moved without a path")
					}
					goal = aiWaypoint{x: x - 1, y: y + 1}
					path = []int{0}
				}
				for _, d := range path {
					nx, ny := e.x+MOVE[d][0], e.y+MOVE[d][1]
					w.walkAIResidentWithWarp(e, goal, nil)
					if e.floor != floor || e.x != nx || e.y != ny {
						t.Errorf("step %d landed at (%d,%d)", d, e.x, e.y)
					}
				}
				if _, ok := find[*proto.PosCorrect](cl.take()); ok {
					t.Error("resident tried a blocked step")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
