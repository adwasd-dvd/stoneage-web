package world

import (
	"context"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestEquipmentSuitThroughPlayerInventory(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "test suit", 80, 60)
	const weapon, helmet, armour = 1338, 1339, 1340
	for _, id := range []int{weapon, helmet, armour} {
		if def := g.Items[id]; def == nil || def.SuitCode != 1 {
			t.Fatalf("item %d is missing suit code 1: %+v", id, def)
		}
	}
	id := int(c.ID)
	bag := data.EquipSlots
	w.Do(func() {
		e := w.players[id]
		*e.inv = inventory{}
		for i, itemID := range []int{weapon, helmet, armour} {
			e.inv[bag+i] = &Item{ID: itemID}
		}
	})
	w.ItemMove(id, bag, data.SlotArm)
	w.ItemMove(id, bag+1, data.SlotHead)
	var before workStats
	w.Do(func() {
		before = w.stats(w.players[id])
	})
	w.ItemUse(id, bag+2, 0)
	w.Do(func() {
		e := w.players[id]
		e.inv = parseInventory(e.inv.String())
		f := w.playerFighter(e, 0)
		if f.Atk != before.Atk+before.Atk*30/100 || f.MaxHP != before.MaxHP || f.Suit.RoundHP != 50 {
			t.Errorf("three-piece stats: attack %d (before %d), max HP %d (before %d), recovery %d",
				f.Atk, before.Atk, f.MaxHP, before.MaxHP, f.Suit.RoundHP)
		}
	})
	w.ItemMove(id, data.SlotBody, bag+2)
	w.Do(func() {
		f := w.playerFighter(w.players[id], 0)
		if f.Atk != before.Atk || f.Suit.RoundHP != 0 {
			t.Errorf("removed piece left its suit active: attack %d, recovery %d", f.Atk, f.Suit.RoundHP)
		}
	})
}

func TestEquipmentSuitFirstCompleteGroupAndLastArgument(t *testing.T) {
	w := &World{game: &data.Game{Items: map[int]*data.ItemDef{
		1: {SuitCode: 20, Argument: "MSTR:10|SUITSTRP:25"},
		2: {SuitCode: 19, Argument: "HP:70"},
		3: {SuitCode: 20, Argument: "MSTR:17"},
		4: {SuitCode: 19, Argument: "HP:70"},
		5: {SuitCode: 19, Argument: "MP:15"},
		6: {SuitCode: 20, Argument: "MSTR:18|FSTR:25"},
	}}}
	inv := &inventory{}
	for slot := range 6 {
		inv[slot] = &Item{ID: slot + 1}
	}
	stats := workStats{Atk: 100}
	w.readEquipmentSuit(inv).apply(&stats)
	if stats.Atk != 174 || stats.Suit.RoundHP != 0 || stats.Suit.RoundMP != 0 {
		t.Fatalf("first complete suit, last argument: %+v", stats)
	}
	inv[0] = nil
	stats = workStats{Atk: 100}
	w.readEquipmentSuit(inv).apply(&stats)
	if stats.Atk != 100 || stats.Suit.RoundHP != 70 || stats.Suit.RoundMP != 15 {
		t.Fatalf("remaining complete suit: %+v", stats)
	}
}
func TestEquipmentSuitWaterBreathEndsOnUnequip(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "test diving suit", 80, 60)
	id := int(c.ID)
	bag := data.EquipSlots
	w.Do(func() {
		e := w.players[id]
		*e.inv = inventory{}
		for i, itemID := range []int{1690, 1691, 1692} {
			e.inv[bag+i] = &Item{ID: itemID}
		}
	})
	w.ItemMove(id, bag, data.SlotArm)
	w.ItemMove(id, bag+1, data.SlotHead)
	w.ItemUse(id, bag+2, 0)
	w.Do(func() {
		e := w.players[id]
		e.inv = parseInventory(e.inv.String())
		e.water = 0
		w.loginAttach(e)
		e.floor, e.char.HP = 151, 50
		w.tickWater(e)
		if e.water != -1 || e.char.HP != 50 {
			t.Errorf("complete water suit on login: water=%d HP=%d", e.water, e.char.HP)
		}
	})
	w.ItemMove(id, data.SlotBody, bag+2)
	w.Do(func() {
		e := w.players[id]
		w.tickWater(e)
		if e.water != 0 || e.char.HP >= 50 {
			t.Errorf("incomplete water suit: water=%d HP=%d", e.water, e.char.HP)
		}
	})
}

func TestEquipmentSuitDurabilityRetainsWorkValuesUntilLoginOrEquipChange(t *testing.T) {
	w, db, g := setup(t)
	c, client := petOwner(t, w, db, "worn suit", 80, 60)
	id := int(c.ID)
	bag := data.EquipSlots
	equip := func() {
		w.Do(func() {
			e := w.players[id]
			*e.inv = inventory{}
			e.equipmentSuit = equipmentSuit{}
			for slot, itemID := range []int{1338, 1339, 1340} {
				e.inv[bag+slot] = &Item{ID: itemID, Dur: 1}
			}
		})
		w.ItemUse(id, bag, 0)
		w.ItemUse(id, bag+1, 0)
		w.ItemUse(id, bag+2, 0)
	}
	breakWeapon := func() {
		w.Do(func() {
			e := w.players[id]
			enemy := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
			w.startBattleWith(e, []*battle.Fighter{enemy}, nil, nil)
			ft := e.fight
			fighter := ft.b.F[ft.slot]
			ft.b.OnHit(fighter, enemy, 100)
			if e.inv[data.SlotArm] != nil {
				t.Error("real suit weapon did not disappear at zero durability")
			}
			w.afterMemberTurn(e, nil)
			if fighter.Suit.RoundHP != 50 {
				t.Errorf("durability removed suit recovery during battle: %+v", fighter.Suit)
			}
			w.endBattle(ft.room, 0)
			if stats := w.stats(e); stats.Suit.RoundHP != 50 {
				t.Errorf("battle end unexpectedly called a suit callback: %+v", stats.Suit)
			}
		})
	}

	equip()
	breakWeapon()
	w.ItemMove(id, data.SlotHead, -1)
	w.Do(func() {
		if stats := w.stats(w.players[id]); stats.Suit.RoundHP != 0 {
			t.Errorf("unequipping another piece did not clear the broken suit: %+v", stats.Suit)
		}
	})

	equip()
	breakWeapon()
	w.Leave(id, client)
	flushSaves(w)
	saved, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotArm] != nil || w.stats(e).Suit.RoundHP != 0 {
			t.Error("relogin restored the broken equipment or retained the stale suit work values")
		}
	})
}
