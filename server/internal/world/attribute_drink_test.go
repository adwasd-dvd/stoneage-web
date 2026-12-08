package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestNativeAttributeDrinks(t *testing.T) {
	w, db, g := setup(t)
	const beer, cocktail = 20599, 20600
	for id, arg := range map[int]string{beer: "PROPERTY-", cocktail: "PROPERTY+"} {
		if d := g.Items[id]; d == nil || d.Argument != arg || d.UseFunc != "ITEM_useRecovery" || d.Field != 2 {
			t.Fatalf("missing native drink %d: %+v", id, d)
		}
	}
	c, _ := petOwner(t, w, db, "drink test", 40, 100)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, g, 1), 10)
	const bag = data.EquipSlots

	for _, drink := range []struct{ item, offset int }{{cocktail, 1}, {beer, 3}} {
		for i := range 4 {
			w.Do(func() {
				e := w.players[id]
				var base [4]int
				base[i] = 10
				e.char.Earth, e.char.Water, e.char.Fire, e.char.Wind = base[0], base[1], base[2], base[3]
				e.inv[bag] = w.newItem(g.Items[drink.item])
			})
			w.ItemUse(id, bag, 0)
			w.Do(func() {
				e := w.players[id]
				var want [4]int
				want[i] = 9
				want[(i+drink.offset)%4] = 1
				if got := [4]int{e.char.Earth, e.char.Water, e.char.Fire, e.char.Wind}; got != want || e.inv[bag] != nil {
					t.Errorf("drink %d element %d: got %v, want %v and consumed drink", drink.item, i, got, want)
				}
			})
		}
	}

	giveItem(w, id, cocktail)
	w.ItemUse(id, bag, pet+1)
	w.Do(func() {
		e := w.players[id]
		if e.inv[bag] == nil {
			t.Error("pet target must not consume the drink")
		}
		e.char.Earth, e.char.Water, e.char.Fire, e.char.Wind = 6, 4, 0, 0
	})
	w.ItemUse(id, bag, 0)
	w.Do(func() {
		e := w.players[id]
		if e.char.Earth != 6 || e.char.Water != 4 || e.inv[bag] != nil {
			t.Error("mixed field use must spend the item without shifting attributes")
		}
		e.char.Earth, e.char.Water = 10, 0
		e.inv[bag] = w.newItem(g.Items[cocktail])
		en := enemyFighter(w, petEnemy(t, g, 1), 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	w.BattleCommand(id, "item", 0, bag)
	w.Do(func() {
		e := w.players[id]
		if e.inv[bag] == nil || e.char.Earth != 10 || e.char.Water != 0 {
			t.Error("battle must not consume a field-only drink")
		}
		if e.fight != nil {
			w.endBattle(e.fight.room, 0)
		}
	})
	w.ItemUse(id, bag, 0)
	if !w.Flush(3 * time.Second) {
		t.Fatal("failed to save changed attributes")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Earth != 9 || saved.Water != 1 || parseInventory(saved.Items)[bag] != nil {
		t.Errorf("saved drink result: Earth=%d Water=%d", saved.Earth, saved.Water)
	}
}
