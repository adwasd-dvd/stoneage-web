package world

import "testing"

func TestRuriClientFootprint(t *testing.T) {
	w, _, g := setup(t)
	f := g.Floors[21003]
	if f == nil || f.Objs[8*f.W+33] != 10024 || !g.Tiles.CanStep(f, 34, 7, 34, 8) {
		t.Fatal("expected native GMSV step into the middle of the object")
	}
	w.Do(func() {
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
