package world

import (
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Use a real legacy encounter and its exit. No positive additem is present
// in the current pack, so exercise that branch on a private copy only.
func TestLegacyEnemySeats(t *testing.T) {
	for _, departure := range []string{"flown", "escaped", "leader escaped"} {
		t.Run(departure, func(t *testing.T) {
			w, db, _ := setup(t)
			n := findNPC(t, w, "NPCEnemy", "king/event69_15.arg")
			boss, def := *n, *n.npc
			boss.npc = &def
			def.Arg += "|additem:11826"
			msg, ok := data.ArgField(def.Arg, "endmsg")
			if !ok || msg == "" || n.floor != 30691 {
				t.Fatal("guard definition")
			}
			leader, first := besideNPC(t, w, db, "seatlead", n)
			peer, second := besideNPC(t, w, db, "seatpeer", n)
			third, extra := besideNPC(t, w, db, "seatextra", n)
			clients := []*fakeClient{first, second, extra}
			out := 2
			if departure == "leader escaped" {
				out = 0
			}
			w.Do(func() {
				group := []*entity{w.players[int(leader.ID)], w.players[int(peer.ID)], w.players[int(third.ID)]}
				for _, m := range group[1:] {
					w.joinPartyMain(m, group[0])
				}
				if !w.npcEnemyBattleIn(group[0], &boss) || len(group[0].fight.room.members) != 3 {
					t.Error("battle")
					return
				}
				for _, cl := range clients {
					cl.take()
				}
				room := group[0].fight.room
				f := room.b.F[group[out].fight.slot]
				if departure == "flown" {
					f.Flown = true
					f.HP = 0
				} else {
					f.Escaped = true
				}
				w.endBattle(room, 0)
				for i, m := range group {
					times := 0
					for _, packet := range clients[i].take() {
						if talk, ok := packet.(*proto.NpcTalk); ok && talk.ID == n.id && talk.Text == msg {
							times++
						}
					}
					want := 1
					if i == out {
						want = 0
					}
					if times != want || w.countItem(m, 11826) != want {
						t.Errorf("seat %d: messages=%d items=%d", i, times, w.countItem(m, 11826))
					}
					if i == out {
						if m.floor == 30696 {
							t.Errorf("recalled seat %d", i)
						}
					} else if m.floor != 30696 || m.x != 16 || m.y != 14 || m.party != nil {
						t.Errorf("seat %d landing %d grouped=%v", i, m.floor, m.party != nil)
					}
				}
			})
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			saved, err := db.GetCharacter(t.Context(), peer.AccountID, peer.ID)
			if err != nil {
				t.Fatal(err)
			}
			if saved.Floor != 30696 || saved.X != 16 || saved.Y != 14 {
				t.Error("lost landing")
			}
			<-w.Leave(int(peer.ID), second)
			w.Enter(saved, second)
			w.Do(func() {
				if m := w.players[int(peer.ID)]; m.floor != 30696 || w.countItem(m, 11826) != 1 || m.party != nil {
					t.Error("rejoin")
				}
			})
		})
	}
}

func TestLegacyEnemySpectator(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "NPCEnemy", "king/event69_15.arg")
	lead, a := besideNPC(t, w, db, "guardlead", n)
	follower, b := besideNPC(t, w, db, "guardspectator", n)
	helper, c := besideNPC(t, w, db, "guardrescue", n)
	w.Do(func() {
		l, f, h := w.players[int(lead.ID)], w.players[int(follower.ID)], w.players[int(helper.ID)]
		w.joinPartyMain(f, l)
		a.take()
		b.take()
		c.take()
		w.npcEnemyDying(l, n, []*entity{l, h})
		if _, ok := find[*proto.NpcTalk](b.take()); ok || f.floor != 30691 || l.floor != 30696 || h.floor != 30696 || f.party != nil {
			t.Error("wrong settlement roster")
		}
		for _, cl := range []*fakeClient{a, c} {
			if land, ok := find[*proto.EnterFloor](cl.take()); !ok || land.Floor != 30696 {
				t.Error("no map notification")
			}
		}
	})
}

// Enumerate the effective pack rather than counting files. This probes
// settlement, not access requirements or the strength of the encounters.
func TestLegacyEnemyExits(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("requires game and reference data")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Load the same area and quest overlays as the encounter tests.
	game, err := data.Load(base)
	must(err)
	must(game.ApplyFishingArea(pack))
	must(game.ApplyAngelMissionData(pack))
	must(game.RestoreTearSeaFisher(pack))
	_, err = game.RestoreHighLevelLoot(pack)
	must(err)
	_, err = game.RestoreVerifiedCaptureAreas(pack)
	must(err)
	_, err = game.RestoreGemTrainer(pack)
	must(err)
	_, err = game.RestoreQuestChainSources(pack)
	must(err)
	game.ApplyTrainingEconomy()
	w, db, _ := setupWithGame(t, game)
	var group []*entity
	for _, name := range []string{"routelead", "routepeer", "routeaid"} {
		c := newChar(t, db, name, 2000, 64, 58)
		w.Enter(c, &fakeClient{})
		w.Do(func() { group = append(group, w.players[int(c.ID)]) })
	}
	w.Do(func() {
		var guards []*entity
		for _, floor := range w.floors {
			for _, n := range floor {
				if n.npc != nil && n.npc.Function == "NPCEnemy" && w.npcEnemyValid(n) && !strings.Contains(n.npc.Arg, "NEWNPCENEMY") && npcArgNum(n.npc.Arg, "dieact") == 1 {
					guards = append(guards, n)
				}
			}
		}
		if len(guards) == 0 {
			t.Error("no legacy exits")
			return
		}
		count := 0
		for _, n := range guards {
			l, peer, helper := group[0], group[1], group[2]
			for _, m := range group {
				w.placeOnFloor(m, n.floor, n.x, n.y, 0)
			}
			w.joinPartyMain(peer, l)
			w.npcEnemyDying(l, n, group)
			together := n.floor == 30007 && n.x == 16 && n.y == 11 || n.floor == 32010 && n.x == 54 && n.y == 30 || n.floor == 32020 && n.x == 20 && n.y == 9
			if together {
				count++
			}
			if l.isLeader() != together || peer.party != l.party || helper.party != nil {
				t.Errorf("party at %d (%d,%d)", n.floor, n.x, n.y)
			}
			for _, m := range group {
				if m.floor != npcArgNum(n.npc.Arg, "warpfl") || m.x != npcArgNum(n.npc.Arg, "warpx") || m.y != npcArgNum(n.npc.Arg, "warpy") {
					t.Errorf("wrong exit at %d (%d,%d)", n.floor, n.x, n.y)
				}
				m.client.(*fakeClient).take()
			}
			w.leaveParty(l, false)
		}
		t.Logf("legacy exits=%d party exceptions=%d", len(guards), count)
	})
}
