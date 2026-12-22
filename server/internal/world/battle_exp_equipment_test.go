package world

import (
	"math"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestEquipmentExperienceSettlesOriginalItems(t *testing.T) {
	w, db, g := setup(t)
	const ring, bracelet = 2849, 19549
	if d := g.Items[ring]; d == nil || d.Argument != "EXPUP50" {
		t.Fatalf("missing original experience ring: %+v", d)
	}
	if d := g.Items[bracelet]; d == nil || d.Argument != "EXPUP 宠 100" {
		t.Fatalf("missing original trainer bracelet: %+v", d)
	}
	c, client := petOwner(t, w, db, "equip-xp", 25, 100)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, g, 1), 25)
	mount := givePet(t, w, id, petByTemp(t, g, 193), 25)
	recalled := givePet(t, w, id, petEnemy(t, g, 1), 25)
	giveItem(w, id, ring)
	giveItem(w, id, bracelet)
	w.Do(func() {
		e := w.players[id]
		e.char.HP = -1
		e.pets.Battle = recalled
		e.pets.Standby = 1 << pet
		for _, slot := range []int{pet, mount, recalled} {
			e.pets.Pets[slot].VariableAI = 10000
		}
		e.addExp = addExp{power: 40, secs: 60}
		w.Rules.ExpRate, w.Rules.EquipmentExpRate = 2, 3
		if got := w.battleExperience(e, 101, 25, MaxLevel, expCharacter); got != 282 {
			t.Errorf("bag gear must not grant experience: %d", got)
		}
	})
	w.ItemMove(id, data.EquipSlots, data.SlotDeco1)
	w.ItemMove(id, data.EquipSlots+1, data.SlotDeco2)
	w.PetRide(id, mount)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotDeco1] == nil || e.inv[data.SlotDeco2] == nil {
			t.Error("native inventory move did not equip the experience items")
			return
		}
		en := enemyFighter(w, petEnemy(t, g, 1), 25, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		ft := e.fight
		if ft == nil || ft.b.F[0].Ride == nil || ft.b.F[5] == nil || ft.pet != recalled {
			t.Error("fight did not create character, battle pet, and mount")
			return
		}
		ft.b.F[5].SharedExp = 101
	})
	w.BattleCommand(id, "pet", -1, pet)
	w.BattlePetCommand(id, -1, -1)
	w.Do(func() {
		ft := w.players[id].fight
		if ft == nil || ft.pet != pet || ft.recalledPetExp[recalled] != 101 {
			t.Error("native swap did not retain the recalled pet's experience")
			return
		}
		ft.b.F[0].SharedExp = 101
		ft.b.F[5].SharedExp = 101
		ft.b.F[0].Ride.SharedExp = 101
		w.endBattle(ft.room, 0)
	})
	checkAward := func(want map[int]int) {
		t.Helper()
		end, ok := find[*proto.BattleEnd](client.take())
		if !ok || end.Exp != 433 {
			t.Fatalf("character award got %+v, want 433", end)
		}
		for _, p := range end.Pets {
			if n, ok := want[p.Slot]; !ok || p.Exp != n {
				t.Errorf("pet %d awarded %d, expected %d", p.Slot, p.Exp, n)
			}
			delete(want, p.Slot)
		}
		if len(want) != 0 {
			t.Errorf("missing awards: %v", want)
		}
	}
	checkAward(map[int]int{pet: 736, recalled: 736, mount: 433})

	w.Do(func() {
		w.Rules.ShareExp = false
		e := w.players[id]
		first := enemyFighter(w, petEnemy(t, g, 1), 25, battle.EnemySlot(0))
		second := enemyFighter(w, petEnemy(t, g, 1), 25, battle.EnemySlot(1))
		w.startBattleWith(e, []*battle.Fighter{first, second}, nil, func(string, []*entity) {})
		first.HP, first.KilledBy, first.KilledRide, first.Exp = 0, 0, true, 101
		second.HP, second.KilledBy, second.Exp = 0, 5, 101
		w.endBattle(e.fight.room, 0)
	})
	checkAward(map[int]int{pet: 736, mount: 258})
}

func TestEquipmentExperienceOriginalRules(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "equip-edge", 1000, 47, 82)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.inv[data.SlotDeco1] = &Item{ID: 2849}
		e.inv[data.SlotDeco2] = &Item{ID: 2858}
		for _, tc := range []struct {
			rate, raw, level, want int
		}{
			{0, 110, 10, 110},
			{1, 9, 10, 13}, // Add 4.5 and 0.9 separately, rounding each.
			{1, 100, MaxLevel, 0},
			{math.MaxInt32, math.MaxInt32, 10, math.MaxInt32},
		} {
			w.Rules.EquipmentExpRate = tc.rate
			if got := w.battleExperience(e, tc.raw, tc.level, MaxLevel, expCharacter); got != tc.want {
				t.Errorf("rate %d, raw %d, level %d: got %d, want %d", tc.rate, tc.raw, tc.level, got, tc.want)
			}
		}
	})
	for _, tc := range []struct {
		arg       string
		recipient experienceRecipient
		want      int
	}{
		{"EXPUP 人 20", expCharacter, 20}, {"EXPUP 人 20", expBattlePet, 0},
		{"EXPUP 宠 30", expMount, 0}, {"EXPUP 骑 40", expMount, 40},
		{"EXPUP 骑 40", expCharacter, 0}, {"宠 999", expBattlePet, 0},
	} {
		if got := equipmentExpPercent(tc.arg, tc.recipient); got != tc.want {
			t.Errorf("arg %q recipient %q: got %d, want %d", tc.arg, tc.recipient, got, tc.want)
		}
	}
}
