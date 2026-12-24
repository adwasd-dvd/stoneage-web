package world

import (
	"testing"

	"sa/server/internal/data"
)

func TestRuriClientFootprint(t *testing.T) {
	w, _, g := setup(t)
	f := g.Floors[21003]
	if f == nil || f.Objs[8*f.W+33] != 10024 || !g.Tiles.CanStep(f, 34, 7, 34, 8) {
		t.Fatal("expected native GMSV step into the middle of the object")
	}
	w.Do(func() {
		if got := w.landingView(&entity{}, -1, 0, 0); got != nil {
			t.Error("missing floor must have no landing view")
		}
		if got := w.mapRegion(f.ID, 33, 8, 36, 9).Walk; got != "000" {
			t.Errorf("three-cell mask = %q, want 000", got)
		}
		if got := w.mapRegion(f.ID, 34, 8, 35, 9).Walk; got != "0" {
			t.Errorf("anchor outside the request: got %q, want 0", got)
		}
		v := w.landingView(&entity{}, f.ID, 34, 7)
		if v == nil {
			t.Error("missing landing view")
			return
		}
		i := (8-v.Y1)*(v.X2-v.X1) + 33 - v.X1
		if got := v.Walk[i : i+3]; got != "000" {
			t.Errorf("landing mask = %q, want 000", got)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// The blocked object at (1,2) extends right and up. Two bridges overlap
// it, one before and one after the anchor in scan order.
func TestClientFootprintEdges(t *testing.T) {
	f := &data.Floor{ID: 1, W: 5, H: 4, Tiles: make([]uint16, 20), Objs: []uint16{
		2, 0, 0, 0, 0,
		101, 0, 0, 0, 0,
		0, 100, 0, 0, 0,
		0, 0, 102, 0, 0,
	}}
	for i := range f.Tiles {
		f.Tiles[i] = 1
	}
	game := &data.Game{
		Floors: map[int]*data.Floor{1: f},
		Warps:  map[int]map[[2]int]data.Warp{1: {{3, 1}: {}}},
		Tiles: data.TileSet{
			0:   {Walkable: 1},
			1:   {Walkable: 1},
			2:   {Walkable: 0},
			100: {HitW: 3, HitH: 2},
			101: {HitW: 2, HitH: 2, Walkable: 2},
			102: {HitW: 1, HitH: 2, Walkable: 2},
		},
	}
	w := &World{game: game}
	full := w.mapRegion(1, 0, 0, 5, 4)
	if want := "01111" + "11021" + "10101" + "11111"; full.Walk != want {
		t.Fatalf("full walk = %s, want %s", full.Walk, want)
	}
	for y := -1; y <= f.H; y++ {
		for x := -1; x <= f.W; x++ {
			want := byte('0')
			if f.In(x, y) {
				want = full.Walk[y*f.W+x]
			}
			if got := w.mapRegion(1, x, y, x+1, y+1).Walk; got != string(want) {
				t.Errorf("single cell (%d,%d) = %s, want %c", x, y, got, want)
			}
		}
	}
	for _, smaller := range []data.TileAttr{{HitW: 2, HitH: 2}, {HitW: 3, HitH: 1}} {
		game.Tiles[100] = smaller
		next := &World{game: game}
		if next.floorVer(1) == full.Ver {
			t.Error("object dimensions did not invalidate cached walk")
		}
	}
}
