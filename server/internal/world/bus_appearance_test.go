package world

import (
	"context"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestTransportPassengerAppearance(t *testing.T) {
	for _, tc := range []struct {
		vehicle, route string
		voluntary      bool
		keepsMount     bool
	}{
		{"Bus", "routename1", true, true},
		{"Airplane", "福尔德～西吉鲁区", true, false},
		{"Airplane", "福尔德～西吉鲁区", false, false},
	} {
		name := tc.vehicle + "/arrival"
		if tc.voluntary {
			name = tc.vehicle + "/leave"
		}
		t.Run(name, func(t *testing.T) {
			w, db, game := setup(t)
			n := findNPC(t, w, tc.vehicle, tc.route)
			char, client := besideNPC(t, w, db, "mounted passenger", n)
			observer, observerClient := besideNPC(t, w, db, "platform observer", n)
			slot := givePet(t, w, int(char.ID), petByTemp(t, game, 193), 1)
			w.Do(func() {
				p := w.players[int(char.ID)]
				o := w.players[int(observer.ID)]
				p.char.Level, p.char.Gold = 100, 10_000
				p.char.Sprite = 100000
				w.setMountedPet(p, slot)
				mounted := p.sprite
				if mounted == p.char.Sprite {
					t.Error("fixture did not enable the tiger appearance")
					return
				}
				w.refreshView(o)
				client.take()
				observerClient.take()
				w.busTalk(p, n)
				if p.party == nil || p.party.leader() != n {
					t.Error("passenger did not board")
					return
				}
				if tc.keepsMount {
					if p.sprite != mounted || p.pets.Ride != slot {
						t.Error("the mammoth graphic exception should keep the rider appearance and pet")
					}
				} else {
					messages := client.take()
					look, _ := find[*proto.ObjSprite](messages)
					seen, _ := find[*proto.ObjSprite](observerClient.take())
					pets, _ := find[*proto.Pets](messages)
					if look == nil || look.Sprite != n.sprite || seen == nil || seen.ID != p.id ||
						seen.Sprite != n.sprite || pets == nil || pets.Ride != -1 || p.char.Sprite != 100000 || p.pets.Ride != -1 {
						t.Errorf("aircraft appearance should reach the passenger and observer: self=%+v observer=%+v", look, seen)
					}
					clock := w.now()
					w.now = func() time.Time { return clock }
					w.busStart(n)
					route := n.bus.routes[n.bus.cur]
					for range len(route.path) + len(route.points) {
						w.busLoop(n)
					}
					if p.floor == o.floor || p.sprite != n.sprite || n.bus.mode != 3 {
						t.Error("passenger should keep the transport appearance across the map change")
					}
				}
				client.take()
				if tc.voluntary {
					w.leaveParty(p, true)
				} else {
					at := n.bus.at.Truncate(time.Second).Add(busArrived + time.Second)
					w.now = func() time.Time { return at }
					w.busLoop(n)
				}
				look, _ := find[*proto.ObjSprite](client.take())
				if p.party != nil {
					t.Error("passenger remained in the transport party")
				}
				if tc.keepsMount {
					if p.sprite != mounted || p.pets.Ride != slot {
						t.Error("leaving the mammoth should preserve the mounted pet")
					}
				} else if look == nil || look.Sprite != 100000 || p.sprite != 100000 || p.pets.Ride != -1 {
					t.Errorf("leaving the aircraft should restore the actor's appearance on the client: %+v", look)
				}
			})
			if !w.Flush(time.Second) {
				t.Fatal("passenger state did not reach the store")
			}
			saved, err := db.GetCharacter(context.Background(), char.AccountID, char.ID)
			wantRide := -1
			if tc.keepsMount {
				wantRide = slot
			}
			if err != nil || saved.Sprite != 100000 || parsePets(saved.Pets).Ride != wantRide {
				t.Errorf("stored base appearance or ride state changed incorrectly, err = %v", err)
			}
		})
	}
}

func TestTransportPassengerGraphicRules(t *testing.T) {
	vehicle := &entity{bus: &bus{}}
	p := &entity{party: &party{}}
	p.party.slots[0], p.party.slots[1] = vehicle, p
	for _, tc := range []struct{ graphic, base, want int }{
		{100355, 100000, 0},
		{100461, 100060, 0},
		{100362, 100060, 100362},
		{100348, 100067, 102065},
		{100348, 99900, 102062},
		{100348, 100245, 102073},
	} {
		vehicle.sprite, p.char.Sprite = tc.graphic, tc.base
		if got := p.passengerSprite(); got != tc.want {
			t.Errorf("graphic %d with base %d: got %d, want %d", tc.graphic, tc.base, got, tc.want)
		}
	}
}
