package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestOneWayAirplanesReturnWithoutPassengers(t *testing.T) {
	for _, route := range []string{"福尔德～西吉鲁区", "福尔德～北吉鲁区"} {
		t.Run(route, func(t *testing.T) {
			w, db, _ := setup(t)
			n := findNPC(t, w, "Airplane", route)
			char, cl := besideNPC(t, w, db, "passenger", n)
			id := int(char.ID)
			w.Do(func() {
				b := n.bus
				if b == nil || !b.airplane || !b.oneway {
					t.Error("expected a one-way airplane")
					return
				}
				p := w.players[id]
				p.char.Level, p.char.Gold = 100, 10_000
				clock := w.now()
				w.now = func() time.Time { return clock }
				path := b.routes[b.cur].path
				w.busTalk(p, n)
				if p.party == nil || p.party.leader() != n {
					t.Error("passenger must be aboard at the origin")
					return
				}
				cl.take()
				w.busStart(n)
				if sound, _ := find[*proto.Sound](cl.take()); sound == nil || sound.Se != 77 {
					t.Errorf("departure sound: %+v", sound)
				}
				for range len(path) + len(b.routes[b.cur].points) {
					w.busLoop(n)
				}
				if b.mode != 3 || n.floor != path[len(path)-1][0] || p.floor != n.floor {
					t.Error("the flight and passenger must arrive at the destination")
					return
				}
				if sound, _ := find[*proto.Sound](cl.take()); sound == nil || sound.Se != 77 {
					t.Errorf("arrival sound: %+v", sound)
				}
				clock = b.at.Truncate(time.Second).Add(busArrived + time.Second - time.Millisecond)
				w.busLoop(n)
				if p.party == nil || b.mode != 3 {
					t.Error("normal disembarkation must wait for the arrival animation")
				}
				clock = clock.Add(time.Millisecond)
				w.busLoop(n)
				terminal := [3]int{p.floor, p.x, p.y}
				if p.party != nil || n.party != nil || b.mode != 1 || !b.reverse || n.floor != terminal[0] {
					t.Error("airplane must release passengers and start its return from the destination")
				}
				gold := p.char.Gold
				w.busBoard(p, n)
				if p.party != nil || p.char.Gold != gold {
					t.Error("the return flight does not accept passengers")
				}
				overOcean := false
				for range len(path) + len(b.routes[b.cur].points) {
					w.busLoop(n)
					overOcean = overOcean || n.floor == 999
				}
				if !overOcean || n.floor != path[0][0] || b.mode != 3 || [3]int{p.floor, p.x, p.y} != terminal {
					t.Error("the empty airplane must fly back along its route while the passenger stays at the destination")
				}
				clock = b.at.Truncate(time.Second).Add(busArrived + time.Second)
				w.busLoop(n)
				if b.mode != 0 || b.reverse || b.step != 0 || [3]int{n.floor, n.x, n.y} != path[0] {
					t.Error("the airplane must wait for passengers again at its origin")
				}
			})
		})
	}
}

func TestTransportSoundSettings(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		const route = "routenum:1|routeto1:100,10,10;100,12,12"
		for _, tc := range []struct {
			function, extra string
			sound           int
			enabled         bool
		}{
			{"Bus", "", 60, true},
			{"Airplane", "", 77, true},
			{"Airplane", "|WAVE:42", 42, true},
			{"Airplane", "|WAVE:42|seflg:0", 42, false},
		} {
			n := &entity{floor: 100, npc: &data.NPC{Function: tc.function, Arg: route + tc.extra}}
			b := w.newBus(n)
			if b == nil || b.sound != tc.sound || b.se != tc.enabled {
				t.Errorf("%s %q sound settings: %+v", tc.function, tc.extra, b)
			}
		}
	})
}
