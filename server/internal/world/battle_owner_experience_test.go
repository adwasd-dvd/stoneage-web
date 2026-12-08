package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestBattlePetExperienceRequiresLivingOwnerAtSettlement(t *testing.T) {
	for _, tc := range []struct {
		name    string
		shared  bool
		revive  bool
		wantExp int
	}{
		{name: "shared with knocked-out owner", shared: true},
		{name: "last hit with knocked-out owner"},
		{name: "shared after revival", shared: true, revive: true, wantExp: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			owner, client := petOwner(t, w, db, "petowner", 20, 100)
			ally, allyClient := petOwner(t, w, db, "petally", 20, 100)
			ownerID, allyID := int(owner.ID), int(ally.ID)
			petSlot := givePet(t, w, ownerID, petEnemy(t, g, 1), 20)
			if tc.revive {
				giveItem(w, allyID, 1530) // Native resurrection medicine.
			}
			first, last := battle.EnemySlot(0), battle.EnemySlot(1)
			var ownerSlot int
			w.Do(func() {
				w.Rules.ShareExp = tc.shared
				a, b := w.players[ownerID], w.players[allyID]
				a.pets.Battle = petSlot
				w.joinPartyMain(b, a)
				e := []*battle.Fighter{
					{Slot: first, Name: "first foe", HP: 1, MaxHP: 1, Exp: 100, Level: 20, Tactics: "gu:1"},
					{Slot: last, Name: "second foe", HP: 1, MaxHP: 1, Exp: 100, Level: 20, Tactics: "gu:1"},
				}
				w.startBattleWith(a, e, nil, nil)
				if a.fight == nil || b.fight == nil || a.fight.pet != petSlot {
					t.Error("expected both teammates and the battle pet to enter")
					return
				}
				ownerSlot = a.fight.slot
				p := a.fight.b.F[ownerSlot+5]
				p.FixAtk, p.FixQuick = 2000, 2000
				h := b.fight.b.F[b.fight.slot]
				h.FixAtk, h.FixQuick = 2000, 2000
			})
			if t.Failed() {
				return
			}
			w.BattleCommand(ownerID, "guard", -1, -1)
			w.BattleCommand(allyID, "guard", -1, -1)
			w.BattlePetCommand(ownerID, 0, first)
			w.Do(func() {
				ft := w.players[ownerID].fight
				if ft == nil || ft.b.F[first].KilledBy != ownerSlot+5 {
					t.Error("the pet did not defeat the first enemy")
					return
				}
				// Isolate the battle-end condition after experience has accrued.
				ft.b.F[ownerSlot].HP = 0
			})
			if t.Failed() {
				return
			}

			if tc.revive {
				w.BattlePetCommand(ownerID, -1, -1)
				w.BattleCommand(allyID, "item", ownerSlot, data.EquipSlots)
				w.Do(func() {
					ft := w.players[ownerID].fight
					if ft == nil || !ft.b.F[ownerSlot].Alive() {
						t.Error("the original resurrection item did not revive the owner")
					}
				})
				if t.Failed() {
					return
				}
				w.BattleCommand(ownerID, "guard", -1, -1)
			}
			w.BattlePetCommand(ownerID, -1, -1)
			w.BattleCommand(allyID, "attack", last, -1)
			end, ok := find[*proto.BattleEnd](client.take())
			allyEnd, allyOK := find[*proto.BattleEnd](allyClient.take())
			if !ok || end.Result != "win" || !allyOK || allyEnd.Exp <= 0 {
				t.Fatalf("team should win and the ally should receive experience: owner=%+v ally=%+v", end, allyEnd)
			}
			if tc.wantExp == 0 {
				if end.Exp != 0 || len(end.Pets) != 0 {
					t.Fatalf("knocked-out owner should receive no reward: %+v", end)
				}
			} else if len(end.Pets) != 1 || end.Pets[0].Slot != petSlot || end.Pets[0].Exp != tc.wantExp {
				t.Fatalf("revived owner should receive the pet experience: %+v", end.Pets)
			}
			w.Leave(ownerID, client)
			if !w.Flush(3 * time.Second) {
				t.Fatal("save did not finish")
			}
			saved, err := db.GetCharacter(t.Context(), owner.AccountID, owner.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := parsePets(saved.Pets).Pets[petSlot].Exp; got != tc.wantExp {
				t.Fatalf("saved pet experience=%d, want %d", got, tc.wantExp)
			}
		})
	}
}
