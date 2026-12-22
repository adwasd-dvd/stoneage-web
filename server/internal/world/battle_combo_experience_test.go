package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

type comboQuarterRoll struct{}

func (comboQuarterRoll) Uint64() uint64 { return 0x3000000000000081 }

func TestNonsharedComboExperienceSettlesAndSaves(t *testing.T) {
	t.Run("pet remains active", func(t *testing.T) { testNonsharedExperience(t, true, false, false) })
	t.Run("pet is recalled", func(t *testing.T) { testNonsharedExperience(t, true, true, false) })
}

func TestNonsharedOrdinaryPetExperienceSurvivesReplacement(t *testing.T) {
	t.Run("replacement stays active", func(t *testing.T) { testNonsharedExperience(t, false, true, false) })
	t.Run("original pet returns", func(t *testing.T) { testNonsharedExperience(t, false, true, true) })
}

func testNonsharedExperience(t *testing.T, combo, recall, returnOriginal bool) {
	w, db, g := setup(t)
	rider, riderClient := petOwner(t, w, db, "combo-rider", 25, 100)
	ally, allyClient := petOwner(t, w, db, "combo-ally", 20, 100)
	riderID, allyID := int(rider.ID), int(ally.ID)
	mount := givePet(t, w, riderID, petByTemp(t, g, 193), 30)
	active := givePet(t, w, allyID, petEnemy(t, g, 1), 25)
	replacement := -1
	if !combo {
		replacement = givePet(t, w, allyID, petEnemy(t, g, 1), 25)
	}
	w.Do(func() {
		w.Rules.ShareExp = false
		w.players[riderID].pets.Pets[mount].VariableAI = 10000
	})
	w.PetRide(riderID, mount)

	foe, last := battle.EnemySlot(0), battle.EnemySlot(1)
	w.Do(func() {
		a, b := w.players[riderID], w.players[allyID]
		b.pets.Battle = active
		if replacement >= 0 {
			b.pets.Standby = 1<<replacement | 1<<active
		}
		b.pets.Pets[active].VariableAI = 9990
		b.pets.Pets[active].Skills[0] = 1 // Native normal attack.
		w.joinPartyMain(b, a)
		enemies := []*battle.Fighter{
			{Slot: foe, Name: "combo foe", HP: 5, MaxHP: 300, Exp: 150, Level: 20, Tactics: "gu:1"},
		}
		if recall {
			enemies = append(enemies, &battle.Fighter{
				Slot: last, Name: "last foe", HP: 5, MaxHP: 300, Level: 20, Tactics: "gu:1",
			})
		}
		w.startBattleWith(a, enemies, nil, nil)
		if a.fight == nil || b.fight == nil || a.fight.b.F[a.fight.slot].Ride == nil || b.fight.pet != active {
			t.Error("expected both owners, the active pet and mount")
			return
		}
		f := a.fight.b
		f.Rnd = rand.New(comboQuarterRoll{})
		h, pet := f.F[a.fight.slot], f.F[b.fight.slot+5]
		h.Quick, h.Ride.Quick, h.FixAtk = 1600, 1600, 2000
		pet.Quick, pet.FixAtk = 1000, 2000
	})
	if t.Failed() {
		return
	}

	riderCommand := "attack"
	wantRiderXP, wantMountXP, wantComboStrikes := 150, 60, 2
	if !combo {
		riderCommand = "guard"
		wantRiderXP, wantMountXP, wantComboStrikes = 0, 0, 0
	}
	w.BattleCommand(riderID, riderCommand, foe, -1)
	w.BattleCommand(allyID, "guard", -1, -1)
	w.BattlePetCommand(allyID, 0, foe)
	riderMessages, allyMessages := riderClient.take(), allyClient.take()
	turn, ok := find[*proto.BattleTurn](riderMessages)
	if !ok {
		t.Fatal("missing battle turn")
	}
	combined := 0
	for _, event := range turn.Events {
		if event.Skill == "合击" {
			combined++
		}
	}
	if combined != wantComboStrikes {
		t.Fatalf("wanted %d combo strikes, found %d: %+v", wantComboStrikes, combined, turn.Events)
	}

	if recall {
		w.BattleCommand(riderID, "guard", -1, -1)
		w.BattleCommand(allyID, "pet", -1, replacement)
		w.BattlePetCommand(allyID, -1, -1)
		w.Do(func() {
			e := w.players[allyID]
			if e.fight == nil || e.fight.pet != replacement || e.fight.recalledPetExp[active] != 150 {
				t.Error("expected the recall to retain the pet's accrued experience")
			}
		})
		if t.Failed() {
			return
		}
		if returnOriginal {
			w.BattleCommand(riderID, "guard", -1, -1)
			w.BattleCommand(allyID, "pet", -1, active)
			w.BattlePetCommand(allyID, -1, -1)
			w.Do(func() {
				if e := w.players[allyID]; e.fight == nil || e.fight.pet != active {
					t.Error("the original pet did not return to battle")
				}
			})
			if t.Failed() {
				return
			}
		}
		w.BattleCommand(riderID, "attack", last, -1)
		w.BattleCommand(allyID, "guard", -1, -1)
		if replacement >= 0 {
			w.BattlePetCommand(allyID, -1, -1)
		}
		riderMessages, allyMessages = riderClient.take(), allyClient.take()
	}

	for _, tc := range []struct {
		name                 string
		messages             []proto.Message
		pet, wantXP, wantPet int
	}{
		{name: "rider", messages: riderMessages, pet: mount, wantXP: wantRiderXP, wantPet: wantMountXP},
		{name: "guarding ally", messages: allyMessages, pet: active, wantPet: 150},
	} {
		end, ok := find[*proto.BattleEnd](tc.messages)
		if !ok || end.Result != "win" || end.Exp != tc.wantXP {
			t.Fatalf("%s: want character experience=%d, got %+v", tc.name, tc.wantXP, end)
		}
		petAward := 0
		for _, pet := range end.Pets {
			if pet.Slot == tc.pet {
				petAward += pet.Exp
			} else if pet.Exp != 0 {
				t.Fatalf("%s: experience went to a replacement pet: %+v", tc.name, end.Pets)
			}
		}
		if petAward != tc.wantPet {
			t.Fatalf("%s: want pet experience=%d, got %+v", tc.name, tc.wantPet, end.Pets)
		}
	}
	w.Leave(riderID, riderClient)
	w.Leave(allyID, allyClient)
	if !w.Flush(3 * time.Second) {
		t.Fatal("save did not finish")
	}
	savedRider, err := db.GetCharacter(t.Context(), rider.AccountID, rider.ID)
	if err != nil {
		t.Fatal(err)
	}
	savedAlly, err := db.GetCharacter(t.Context(), ally.AccountID, ally.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := parsePets(savedRider.Pets).Pets[mount].Exp; got != wantMountXP || savedRider.Exp != wantRiderXP {
		t.Fatalf("rider save: character=%d mount=%d", savedRider.Exp, got)
	}
	pets := parsePets(savedAlly.Pets)
	pet := pets.Pets[active]
	if pet.Exp != 150 || pet.VariableAI != 9990+battle.AIFixPetWin || savedAlly.Exp != 0 {
		t.Fatalf("ally save: character=%d pet experience=%d loyalty=%d", savedAlly.Exp, pet.Exp, pet.VariableAI)
	}
	if replacement >= 0 && pets.Pets[replacement].Exp != 0 {
		t.Fatal("replacement inherited the recalled pet's experience")
	}
}
