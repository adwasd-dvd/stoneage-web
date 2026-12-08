package world

import (
	"math/rand/v2"
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestEquipmentResistanceRollAndBattle(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "resistance student", 50, 60)
	id, bag := int(c.ID), data.EquipSlots
	var roll [6]int
	w.Do(func() {
		game := *w.game
		game.Items = map[int]*data.ItemDef{
			1: {ID: 1, Type: data.ItemHelm, Resist: [6][2]int{{100, 100}, {24, 32}, {-10, -10}, {18, 18}, {0, 0}, {7, 7}}},
			2: {ID: 2, Type: data.ItemSpear},
			3: {ID: 3, Type: data.ItemAxe, Resist: [6][2]int{{20, 20}, {-10, -10}, {-9, -9}, {11, 11}, {12, 12}, {-7, -7}}},
			4: {ID: 4, Type: data.ItemPetHead, Resist: [6][2]int{{40, 40}, {10, 10}}},
		}
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.ProfessionSkills = professionFighter, `[{"ID":43,"Proficiency":10000}]`
		e.inv[bag] = w.newItem(game.Items[1])
		roll = *e.inv[bag].Resist
		if roll[1] < 24 || roll[1] > 32 || roll[2] != -10 {
			t.Fatalf("invalid recorded resistance roll: %v", roll)
		}
		legacy := parseInventory(`[{"id":1}]`)[0]
		if got := itemStatusResist(legacy, game.Items[1]); got != [6]int{100, 28, -10, 18, 0, 7} {
			t.Fatalf("legacy item did not use a stable fallback: %v", got)
		}
		e.inv[bag+1], e.inv[bag+2] = w.newItem(game.Items[2]), w.newItem(game.Items[3])
	})
	w.ItemMove(id, bag, -1)
	w.ItemMove(id, bag+1, -1)
	w.ItemMove(id, bag+2, -1)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if r := e.inv[data.SlotHead].Resist; r == nil || *r != roll {
			t.Fatalf("saved roll was replaced at login: %v", r)
		}
		want := []int{100, roll[1] - 5, -14, 23, 6, 4}
		if f := w.playerFighter(e, 0); !slices.Equal(f.Resist[battle.StPoison:battle.StConfusion+1], want) {
			t.Fatalf("incorrect status resistance at battle entry: %v, want %v", f.Resist, want)
		}
		p := &Pet{Level: 25, HP: 100, Vital: 2000, Resist: [6]int{85, -18}}
		p.Items = make([]*Item, data.PetItemSlots)
		p.Items[0] = w.newItem(w.game.Items[4])
		e.pets.Pets[0], e.pets.Battle = p, 0
		if f := w.petFighter(e, 0, 5); f.Resist[battle.StPoison] != 100 || f.Resist[battle.StParalysis] != -8 ||
			p.Resist != [6]int{85, -18} {
			t.Fatalf("pet template and equipment resistance were not combined once: %v / %v", f.Resist, p.Resist)
		}
	})
	poisonHits := func() int {
		hits := 0
		w.Do(func() {
			for seed := uint64(1); seed <= 60; seed++ {
				e := w.players[id]
				b := battle.New(rand.New(rand.NewPCG(seed, 12)))
				b.PvP = true
				target := w.playerFighter(e, 0)
				source := &battle.Fighter{Slot: 10, Player: true, HP: 100, MP: 100, Luck: 1, Quick: 100}
				b.Add(target)
				b.Add(source)
				events := b.Resolve(map[int]battle.Command{
					0:  {Kind: battle.Guard},
					10: {Kind: battle.Magic, Target: 0, Magic: &data.Magic{Func: "MAGIC_StatusChange", Option: "毒 turn 2 成 80"}},
				})
				for _, event := range events {
					if event.Kind == battle.Magic && event.Result == battle.MagicHit && event.Status == battle.StPoison {
						hits++
					}
				}
			}
		})
		return hits
	}
	if got := poisonHits(); got != 0 {
		t.Fatalf("100 poison resistance should block every cast, got %d hits", got)
	}
	w.ItemMove(id, data.SlotHead, -1)
	if got := poisonHits(); got == 0 {
		t.Fatal("removing the helmet did not restore vulnerability to poison casts")
	}
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[0]
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 1000, MaxHP: 1000}}, nil, nil)
		ft := e.fight
		w.setDur(e, ft, e.inv[:], data.SlotShield, w.game.Items[3], 0, false)
		w.setDur(e, ft, p.Items, 0, w.game.Items[4], 0, true)
		w.afterMemberTurn(e, nil)
		if got := ft.b.F[ft.slot].Resist[battle.StPoison]; got != 0 {
			t.Fatalf("broken offhand still grants %d poison resistance", got)
		}
		if got := ft.b.F[ft.slot+5].Resist[battle.StPoison]; got != 85 {
			t.Fatalf("broken pet equipment did not revert resistance to the pet's base: %d", got)
		}
	})
}
