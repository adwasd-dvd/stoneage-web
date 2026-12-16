package world

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestTransportWithFishingAreaData(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set original and fishing area data directories")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	defer close(w.saves)
	now := w.now()
	w.now = func() time.Time { return now }

	for _, tc := range []struct {
		name             string
		start, end, fare int
		channel          string
	}{
		{"玛丽娜丝～奇努伊", 2000, 6000, 1500, "party"},
		{"玛丽娜丝～奇努伊", 2000, 6000, 1500, "near"},
		{"萨姆吉尔～玛丽那丝之间", 100, 100, 50, ""},
	} {
		t.Run(tc.name+"/"+tc.channel, func(t *testing.T) {
			var vehicle *entity
			for _, n := range w.buses {
				if n.floor == tc.start && n.bus.routes[0].name == tc.name {
					vehicle = n
					break
				}
			}
			if vehicle == nil {
				t.Fatal("transport route did not load")
			}
			b := vehicle.bus
			path := b.routes[0].path
			for _, point := range path {
				f := game.Floors[point[0]]
				if f == nil || !f.In(point[1], point[2]) {
					t.Fatalf("route %s has invalid point %v", tc.name, point)
				}
			}
			client := &fakeClient{}
			defer func() {
				w.removeFromFloor(w.players[1])
				delete(w.players, 1)
			}()
			p := &entity{id: 1, char: store.Character{Level: 30, Gold: 5000}, kind: "player", client: client, visible: map[int]bool{}, inv: &inventory{}}
			p.floor, p.x, p.y = tc.start, vehicle.x-1, vehicle.y
			p.dir = moveDir(1, 0)
			w.players[p.id] = p
			w.addToFloor(p)
			if tc.channel == "party" {
				var guide *entity
				for _, n := range w.floors[tc.start] {
					if n.npc != nil && n.npc.Function == "TownPeople" && n.npc.Source == "genout/airway.create" {
						guide = n
						break
					}
				}
				if guide == nil {
					t.Fatal("station guide did not load")
				}
				p.x, p.y = guide.x, guide.y+1
				w.talkNPC(p, guide)
				var stationHint bool
				for _, m := range client.take() {
					if msg, ok := m.(*proto.ChatMsg); ok && strings.Contains(msg.Text, "(105,87) 正在候客") {
						stationHint = true
					}
				}
				if !stationHint || p.party != nil {
					t.Fatal("station guide should report the waiting flight without boarding the player")
				}
				p.x, p.y, p.dir = vehicle.x-1, vehicle.y, moveDir(1, 0)
			}
			w.chatLocked(p.id, "near", "go", 0, 0)
			if b.mode != 0 {
				t.Fatal("a non-passenger started the vehicle")
			}
			if tc.channel == "near" {
				p.x, p.y = vehicle.x, vehicle.y
				w.talkNPC(p, vehicle)
			} else {
				w.joinParty(p)
			}
			if p.party == nil || p.party.leader() != vehicle || p.char.Gold != 5000-tc.fare {
				t.Fatalf("boarding failed or charged an incorrect fare, balance %d", p.char.Gold)
			}
			if inv, ok := find[*proto.Inventory](client.take()); !ok || inv.Gold != 5000-tc.fare {
				t.Fatalf("missing or stale fare balance: %+v", inv)
			}
			var extra *entity
			var record data.Hometown
			if tc.channel == "party" {
				c := newChar(t, db, "flight-disembark", p.floor, p.x, p.y)
				c.Gold, c.Level, c.Hometown = 10000, 30, 0
				for id, h := range game.Elders {
					if id >= 0 && h.Floor == 2000 && game.Tiles.Walkable(game.Floors[h.Floor], h.X, h.Y) {
						c.Elder, record = id, h
						break
					}
				}
				if record.Floor == 0 {
					t.Fatal("fishing village record point missing")
				}
				extra = &entity{id: int(c.ID) + 500, kind: "player", floor: p.floor, x: p.x, y: p.y, dir: p.dir,
					char: c, client: &fakeClient{}, visible: map[int]bool{}, inv: &inventory{}}
				w.addToFloor(extra)
				defer w.removeFromFloor(extra)
				w.busBoard(extra, vehicle)
				if extra.party != vehicle.party || extra.party == nil {
					t.Fatal("extra passenger did not board")
				}
				x, y := extra.x, extra.y
				w.leaveParty(extra, true)
				if extra.party != nil || extra.floor != tc.start || extra.x != x || extra.y != y {
					t.Fatal("passenger leaving on walkable ground must stay where they are")
				}
				w.busBoard(extra, vehicle)
			}
			if tc.channel == "" {
				now = b.at.Truncate(time.Second).Add(b.wait)
				w.busLoop(vehicle)
				if b.mode != 0 {
					t.Fatal("vehicle left before the wait expired")
				}
				now = now.Add(time.Second)
				w.busLoop(vehicle)
			} else {
				w.chatLocked(p.id, tc.channel, " Go ", 0, 0)
			}
			if b.mode != 1 {
				t.Fatal("vehicle did not depart")
			}
			for range len(path) + len(b.routes[b.cur].points) {
				w.busLoop(vehicle)
				if p.floor != vehicle.floor || p.party == nil || p.party.leader() != vehicle {
					t.Fatal("passenger lost their vehicle en route")
				}
				if extra != nil && extra.party != nil && vehicle.floor == 999 {
					w.leaveParty(extra, true)
					if extra.party != nil || extra.floor != record.Floor || extra.x != record.X || extra.y != record.Y {
						t.Fatal("passenger leaving over the ocean did not return to their recorded point")
					}
					if !w.Flush(time.Second) {
						t.Fatal("position was not saved")
					}
					saved, err := db.GetCharacter(context.Background(), extra.char.AccountID, extra.char.ID)
					if err != nil || saved.Floor != record.Floor || saved.X != record.X || saved.Y != record.Y {
						t.Fatalf("record point was not persisted: (%d,%d,%d), %v", saved.Floor, saved.X, saved.Y, err)
					}
				}
			}
			if extra != nil && extra.floor != record.Floor {
				t.Fatal("flight never returned the passenger to their record point")
			}
			if vehicle.floor != tc.end || b.mode != 3 || chebyshev(p, vehicle) > 2 {
				t.Fatalf("did not arrive together at floor %d", tc.end)
			}
			if tc.start != tc.end {
				var received []int
				for _, msg := range client.take() {
					if enter, ok := msg.(*proto.EnterFloor); ok {
						received = append(received, enter.Floor)
					}
				}
				if len(received) != 4 || received[len(received)-1] != tc.end {
					t.Fatalf("unexpected client map transitions %v", received)
				}
			}
			now = b.at.Truncate(time.Second).Add(busArrived + time.Second)
			w.busLoop(vehicle)
			if p.party != nil || b.mode != 0 {
				t.Fatal("passenger did not disembark")
			}
			now = b.at.Truncate(time.Second).Add(b.wait + time.Second)
			w.busLoop(vehicle)
			for range len(path) + len(b.routes[b.cur].points) {
				w.busLoop(vehicle)
			}
			if vehicle.floor != tc.start || b.mode != 3 {
				t.Fatalf("vehicle failed to return to floor %d", tc.start)
			}
			now = b.at.Truncate(time.Second).Add(busArrived + time.Second)
			w.busLoop(vehicle)
		})
	}
}
