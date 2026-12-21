package world

import (
	"reflect"
	"sa/server/internal/proto"
	"testing"
)

func TestLandingView(t *testing.T) {
	w, client, id, _, _ := gapPlayer(t, "landing")
	w.Do(func() {
		e := w.players[id]
		client.take()
		w.placeOnFloor(e, 2011, 15, 21, 0)
		enter, ok := find[*proto.EnterFloor](client.take())
		if !ok || enter.Landing == nil {
			t.Error("no inline map on transfer")
			return
		}
		v := enter.Landing
		if v.X1 != 0 || v.Y1 != 6 || v.X2 > 31 || v.Y2 > 37 || v.X2 <= 15 || v.Y2 <= 21 {
			t.Errorf("bad viewport %d %d %d %d", v.X1, v.Y1, v.X2, v.Y2)
		}
		expected := w.mapRegion(2011, v.X1, v.Y1, v.X2, v.Y2)
		if !reflect.DeepEqual(expected.Tiles, v.Tiles) || !reflect.DeepEqual(expected.Objs, v.Objs) || v.Walk != expected.Walk || expected.Ver != enter.MapVer {
			t.Error("different from requested data")
		}
		if w.landingView(e, 2011, 12, 12) != nil {
			t.Error("same map")
		}
		w.placeOnFloor(e, 2000, 103, 80, 0)
		if w.landingView(e, 2011, 15, 21) != nil {
			t.Error("resent warm landing")
		}
		if w.landingView(e, 2011, 16, 21) == nil {
			t.Error("missed distinct landing")
		}
		if w.landingView(e, 2011, -1, -1) != nil {
			t.Error("invalid landing")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
