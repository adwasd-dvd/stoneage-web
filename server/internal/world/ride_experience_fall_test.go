package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestRideFallSettlesExperienceEarnedBeforeDismount(t *testing.T) {
	for _, share := range []bool{true, false} {
		name := "shared"
		if !share {
			name = "last hit"
		}
		t.Run(name, func(t *testing.T) {
			w, db, g := setup(t)
			tiger := petByTemp(t, g, 193)
			c, client := petOwner(t, w, db, "fallxp", 25, 100)
			id := int(c.ID)
			mount := givePet(t, w, id, tiger, 20)
			const trainerBracelet = 19549 // EXPUP 宠 100, ordinary pet only.
			giveItem(w, id, trainerBracelet)
			w.ItemMove(id, data.EquipSlots, data.SlotDeco1)
			w.Do(func() {
				w.Rules.ShareExp = share
				w.Rules.EquipmentExpRate = 1
				w.players[id].pets.Pets[mount].VariableAI = 10000
			})
			w.PetRide(id, mount)
			first, second := battle.EnemySlot(0), battle.EnemySlot(1)
			w.Do(func() {
				e := w.players[id]
				e.char.HP = -1
				e.pets.Pets[mount].HP = 1
				kill := enemyFighter(w, tiger, 20, first)
				defender := enemyFighter(w, tiger, 20, second)
				kill.HP, kill.Exp, kill.Tactics = 1, 100, "gu:1"
				defender.Exp, defender.Tactics = 100, "gu:1"
				w.startBattleWith(e, []*battle.Fighter{kill, defender}, nil, nil)
				if e.fight == nil || e.fight.b.F[0].Ride == nil || e.inv[data.SlotDeco1] == nil {
					t.Error("expected mounted combat with equipped trainer bracelet")
					return
				}
				player := e.fight.b.F[0]
				player.FixAtk, player.FixQuick = 2000, 2000
				player.HP, player.MaxHP = 400, 400
			})
			if t.Failed() {
				return
			}

			w.BattleCommand(id, "attack", first, -1)
			w.Do(func() {
				ft := w.players[id].fight
				if ft == nil || ft.b.F[first].HP > 0 || ft.b.F[0].Ride.Fell {
					t.Error("first enemy should fall while the player is mounted")
					return
				}
				enemy := ft.b.F[second]
				enemy.Tactics, enemy.FixAtk = "at:1;1;1|gu:0|es:0|rn:|wa:0;0;0;0;0;0;0;", 80
			})
			if t.Failed() {
				return
			}
			fell := false
			for range 10 {
				w.BattleCommand(id, "guard", -1, -1)
				w.Do(func() {
					ft := w.players[id].fight
					if ft != nil {
						fell = ft.b.F[0].Ride.Fell
					}
				})
				if fell {
					break
				}
			}
			if !fell {
				t.Fatal("the second enemy did not dismount the player")
			}

			w.BattleCommand(id, "attack", second, -1)
			end, ok := find[*proto.BattleEnd](client.take())
			if !ok || end.Result != "win" {
				t.Fatalf("expected victory: %+v", end)
			}
			// Only the first kill happened while mounted. At settlement the
			// dismounted pet receives the ordinary-pet equipment bonus.
			const wantExp = 120
			if len(end.Pets) != 1 || end.Pets[0].Slot != mount || end.Pets[0].Exp != wantExp {
				t.Fatalf("dismounted pet should receive %d experience, got %+v", wantExp, end.Pets)
			}
			w.Leave(id, client)
			if !w.Flush(3 * time.Second) {
				t.Fatal("save did not finish")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			pets := parsePets(saved.Pets)
			if p := pets.Pets[mount]; pets.Ride != -1 || p == nil || p.Exp != wantExp || p.HP != 1 {
				t.Fatalf("expected saved dismount and experience, ride=%d pet=%+v", pets.Ride, p)
			}
		})
	}
}
