package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestRescuerWaitsForFollowingRound(t *testing.T) {
	for _, departure := range []string{"stays", "knockout", "flight", "escape"} {
		t.Run(departure, func(t *testing.T) {
			w, db, _ := setup(t)
			h := data.Hometowns[0]
			leader := newChar(t, db, "caller", h.Floor, h.X, h.Y)
			rescuer := newChar(t, db, "rescuer", h.Floor, h.X, h.Y)
			callerClient, rescueClient := &fakeClient{}, &fakeClient{}
			w.Enter(leader, callerClient)
			w.Enter(rescuer, rescueClient)
			callerID, rescuerID := int(leader.ID), int(rescuer.ID)

			var room *battleRoom
			var reserveHP int
			w.Do(func() {
				caller, helper := w.players[callerID], w.players[rescuerID]
				caller.char.HP, helper.char.HP = -1, -1
				caller.char.Vital, caller.char.Tgh = 100, 60
				helper.pets.Battle = 0
				helper.pets.Pets[0] = &Pet{Name: "救援战宠", HP: 20, Level: 1, Vital: 500, VariableAI: 10000}
				foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 100, MaxHP: 100, Atk: 20,
					Tactics: "at:1;2;3"}
				w.startBattleWith(caller, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
				room = caller.fight.room
				room.help = true
				w.rescueEntry(helper, caller)
				reserveHP = room.b.F[1].HP
			})
			if _, ok := find[*proto.BattleStart](rescueClient.take()); ok {
				t.Fatal("rescuers should not open the command menu during the current round")
			}
			w.BattleCommand(rescuerID, "attack", battle.EnemySlot(0), -1)
			w.BattlePetCommand(rescuerID, -1, -1)
			w.Do(func() {
				helper := w.players[rescuerID]
				if room.turn != 0 || helper.fight.cmd != nil || helper.fight.petCmd != nil {
					t.Error("pending rescue commands should be ignored")
				}
				f := room.b.F[0]
				switch departure {
				case "knockout":
					f.HP = 0
				case "flight":
					f.HP, f.Flown = 0, true
				case "escape":
					f.Escaped = true
				}
				caller := w.players[callerID]
				caller.fight.cmd = &battle.Command{Kind: battle.Guard}
				w.tryResolve(room)
				if room.turn != 1 || helper.fight == nil || helper.fight.rescuePending || room.b.F[1].HP != reserveHP {
					t.Error("the round must finish without targeting or waiting for the rescuer")
				}
				if stillInBattle := caller.fight != nil; stillInBattle != (departure == "stays") {
					t.Errorf("caller still fighting = %t after %s", stillInBattle, departure)
				}
				if departure == "flight" {
					pos := w.elderPos(caller)
					if caller.floor != pos.Floor || caller.x != pos.X || caller.y != pos.Y {
						t.Error("a blown-away caller should return to the record point")
					}
				}
			})
			msgs := rescueClient.take()
			if start, ok := find[*proto.BattleStart](msgs); !ok || start.MySlot != 1 {
				t.Fatalf("expected the rescuer to enter at the round boundary: %+v", msgs)
			}
			if _, ok := find[*proto.BattleTurn](msgs); ok {
				t.Fatal("rescuer should not receive playback of the round before joining")
			}
			msgs = callerClient.take()
			if departure == "stays" {
				if _, ok := find[*proto.BattleJoin](msgs); !ok {
					t.Fatal("original participants should see the rescuer and pet enter")
				}
			} else {
				want := "lose"
				if departure == "escape" {
					want = "escape"
				}
				if end, ok := find[*proto.BattleEnd](msgs); !ok || end.Result != want {
					t.Fatalf("caller should leave with %q, got %+v", want, end)
				}
			}
		})
	}
}
