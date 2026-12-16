package world

import (
	"context"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestTransportTicketAdmissionAndCollection(t *testing.T) {
	for _, tc := range []struct {
		function string
		pickup   string
	}{
		{"Bus", "|pickupitem:0"},
		{"Airplane", "|pickupitem:1"},
		{"Airplane", ""},
	} {
		t.Run(tc.function+tc.pickup, func(t *testing.T) {
			w, db, _ := setup(t)
			n := findNPC(t, w, tc.function, "routename1")
			char, client := besideNPC(t, w, db, "ticket passenger", n)
			w.Do(func() {
				p := w.players[int(char.ID)]
				p.char.Gold, p.char.Level = 100, 100
				p.inv = &inventory{}
				def := *n.npc
				def.Arg = "routenum:1|routeto1:10,10;11,10|needstone:17|allowitem:13061,13062|denieditem:13063|msg_allowitem:请准备两种乘车票。" + tc.pickup
				vehicle := *n
				vehicle.npc = &def
				vehicle.bus = w.newBus(&vehicle)
				vehicle.floor, vehicle.x, vehicle.y = n.floor, n.x, n.y
				first := data.EquipSlots
				p.inv[first] = &Item{ID: 13061, Pile: 2}

				client.take()
				w.busBoard(p, &vehicle)
				reply, _ := find[*proto.NpcTalk](client.take())
				if p.party != nil || p.char.Gold != 100 ||
					reply == nil || reply.Text != "请准备两种乘车票。" {
					t.Error("missing a required ticket must reject boarding without charging")
				}
				p.inv[first+1] = &Item{ID: 13062, Pile: 2}
				p.inv[first+2] = &Item{ID: 13063}
				w.busBoard(p, &vehicle)
				if p.party != nil || p.char.Gold != 100 {
					t.Error("a forbidden item must still prevent admission")
				}
				p.inv[first+2] = &Item{ID: 1528} // ITEM_WARES in the current catalog
				w.busBoard(p, &vehicle)
				if p.party != nil || p.char.Gold != 100 {
					t.Error("cargo must still prevent admission")
				}
				p.inv[first+2] = nil
				p.char.Gold = 16
				client.take()
				w.busBoard(p, &vehicle)
				if _, sent := find[*proto.Inventory](client.take()); sent || p.party != nil || p.char.Gold != 16 {
					t.Error("insufficient fare must not charge, board or refresh inventory")
				}
				p.char.Gold = 100
				w.busBoard(p, &vehicle)
				w.busTalk(p, &vehicle)
				if p.party == nil || p.party.leader() != &vehicle || p.char.Gold != 83 ||
					w.countItem(p, 13061) != 2 || w.countItem(p, 13062) != 2 {
					t.Error("boarding must charge exactly one fare and leave the tickets untouched")
					return
				}

				w.leaveParty(&vehicle, false)
				if p.party != nil || w.countItem(p, 13061) != 2 || w.countItem(p, 13062) != 2 {
					t.Error("end-of-route disband must not collect tickets")
				}
				p.floor, p.x, p.y = vehicle.floor, vehicle.x, vehicle.y
				w.busBoard(p, &vehicle)
				w.leaveParty(p, true)
				want := 2
				if tc.pickup != "" {
					want = 1
				}
				if p.party != nil || w.countItem(p, 13061) != want || w.countItem(p, 13062) != want || p.char.Gold != 66 {
					t.Error("leaving separately should collect one of each configured ticket, when enabled")
				}
			})
			if !w.Flush(time.Second) {
				t.Fatal("transport fare write did not drain")
			}
			saved, err := db.GetCharacter(context.Background(), char.AccountID, char.ID)
			if err != nil || saved.Gold != 66 {
				t.Fatalf("spent fare was not saved: gold = %d, %v", saved.Gold, err)
			}
		})
	}
}
