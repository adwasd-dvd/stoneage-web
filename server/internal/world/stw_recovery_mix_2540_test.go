package world

import (
	"fmt"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSTW2540MixedMeatOnlyForDesignatedFieldUse(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "stw-2540-mixed-meat", 50, 80)
	id := int(c.ID)
	for _, tc := range []struct{ id, hp int }{{12531, 390}, {12532, 250}, {12533, 150}, {12575, 300}, {12741, 100}} {
		d := g.Items[tc.id]
		if d == nil || d.Type != data.ItemDish || stwRecoveryAmount(d, false, true) != tc.hp {
			t.Fatalf("not the loaded HP dish for %d: %+v", tc.id, d)
		}
		for _, slot := range []int{data.EquipSlots, data.EquipSlots + 15, data.ItemSlots - 1} {
			t.Run(fmt.Sprintf("%d/%d", tc.id, slot), func(t *testing.T) {
				other := data.EquipSlots + (slot-data.EquipSlots+1)%data.BagSlots
				var dose, spare *Item
				var maxHP int
				w.Do(func() {
					e := w.players[id]
					e.inv = &inventory{}
					dose = w.newItem(d)
					dose.Merged = true
					replacement := *dose
					spare = &replacement
					e.inv[slot], e.inv[other], e.char.HP = dose, spare, 1
					maxHP, _ = w.maxHPMP(e)
					autoGuard := fmt.Sprintf("%s:%s:%d", dose.dropGuard(), necklaceID(dose), dose.count())
					if stwRecoveryStock(dose, d) || stwRecoveryUsable(e, dose, d, false, true) ||
						w.validBattleDose(e, slot, autoGuard) || w.stwDiscardable(dose, d) || plainPoolItem(dose, d) {
						t.Error("real mixed dish entered unrelated automatic use, discard or pool")
					}
					w.sendInventory(e)
				})
				bag, ok := find[*proto.Inventory](cl.take())
				if !ok || len(bag.Items) != 2 || w.Panics() != 0 {
					t.Fatal("missing two live items in owner inventory")
				}
				x := bag.Items[0]
				if x.Slot != slot {
					x = bag.Items[1]
				}
				if x.Slot != slot || x.ID != tc.id || x.Flags&stwMeatSelectionFlag == 0 ||
					x.Flags&(stwRecoveryStockFlag|256) != 0 || x.Pile != 1 ||
					x.FieldHPKey == "" || x.Guard == "" || x.Instance == "" {
					t.Fatalf("expected designated-only hint on real cooked dish: %+v", x)
				}
				token := fmt.Sprintf("%s:meat:%s:%d", x.Guard, x.Instance, x.Pile)
				reject := func(slotArg, target int, guard string, assignment func(*entity), restore func(*entity)) {
					t.Helper()
					var beforeHP, beforeDose, beforeSpare int
					var atSlot, atOther *Item
					w.Do(func() {
						e := w.players[id]
						assignment(e)
						beforeHP, beforeDose, beforeSpare = e.char.HP, dose.count(), spare.count()
						atSlot, atOther = e.inv[slot], e.inv[other]
					})
					w.CheckedItemUse(id, slotArg, target, guard)
					w.Do(func() {
						e := w.players[id]
						if e.inv[slot] != atSlot || e.inv[other] != atOther || e.char.HP != beforeHP ||
							dose.count() != beforeDose || spare.count() != beforeSpare {
							t.Error("rejected request changed slot, stack or HP")
						}
						restore(e)
					})
					if _, ok := find[*proto.Inventory](cl.take()); ok {
						t.Error("rejected request emitted inventory settlement")
					}
				}
				none := func(*entity) {}
				changes := func(e *entity) { e.inv[slot], e.inv[other] = e.inv[other], e.inv[slot] }
				reject(slot, 1, token, none, none)
				reject(other, 0, token, none, none)
				reject(slot, 0, token, changes, changes)
				reject(slot, 0, fmt.Sprintf("%s:meat:%s:2", x.Guard, x.Instance), none, none)
				reject(slot, 0, token, func(e *entity) { e.char.HP = -1 }, func(e *entity) { e.char.HP = 1 })
				var protected string
				w.Do(func() {
					dose.QuestReward = true
					protected = fmt.Sprintf("%s:meat:%s:%d", dose.dropGuard(), x.Instance, x.Pile)
				})
				reject(slot, 0, protected, none, func(*entity) { dose.QuestReward = false })

				w.CheckedItemUse(id, slot, 0, token)
				w.CheckedItemUse(id, slot, 0, token)
				w.Do(func() {
					e := w.players[id]
					hp := e.char.HP
					if hp == -1 {
						hp = maxHP
					}
					// Native useRecoveryField rolls the nominal dose in the 90–110%
					// band, then clamps. Do not substitute a fixed heal expectation.
					lo, hi := min(maxHP, 1+tc.hp*9/10), min(maxHP, 1+tc.hp*11/10+1)
					if hp <= 1 || hp < lo || hp > hi || e.inv[slot] != nil || e.inv[other] != spare || spare.count() != 1 {
						t.Errorf("designated dose or replay: HP %d not in [%d,%d], slots=%v/%v", hp, lo, hi, e.inv[slot] != nil, e.inv[other] == spare)
					}
				})
				bagCount, hpReceipt := 0, false
				for _, m := range cl.take() {
					switch x := m.(type) {
					case *proto.Inventory:
						bagCount++
						if len(x.Items) != 1 || x.Items[0].Slot != other || x.Items[0].Pile != 1 {
							t.Error("inventory receipt did not show a single debit")
						}
					case *proto.Status:
						hpReceipt = hpReceipt || x.HP > 1
					}
				}
				if bagCount != 1 || !hpReceipt || w.Panics() != 0 {
					t.Fatalf("receipts inventory=%d healed=%v panics=%d", bagCount, hpReceipt, w.Panics())
				}
			})
		}
	}
}

func TestSTW2540MixedMeatRequiresActiveMeatRecipeAndOrdinaryDose(t *testing.T) {
	w := &World{}
	def := data.ItemDef{ID: 12575, Name: "肉料理", Type: data.ItemDish, Target: 1, Image: 24452, CanMergeTo: true,
		Ings: []data.Ingredient{{Name: "盐", Value: 2}, {Name: "肉", Value: 2}}, UseFunc: "ITEM_useRecovery", Argument: "体300"}
	for _, tc := range []struct {
		name string
		edit func(*data.ItemDef, *Item)
	}{
		{"name-and-icon-only", func(d *data.ItemDef, _ *Item) { d.Ings = d.Ings[:1] }},
		{"no-actual-meat", func(d *data.ItemDef, _ *Item) { d.Ings[1].Value = 0 }},
		{"not-a-result", func(d *data.ItemDef, _ *Item) { d.CanMergeTo = false }},
		{"empty-use-function", func(d *data.ItemDef, _ *Item) { d.UseFunc = "" }},
		{"pure-mp", func(d *data.ItemDef, _ *Item) { d.Argument = "气300" }},
		{"loyalty", func(d *data.ItemDef, _ *Item) { d.Argument = "忠300" }},
		{"no-hp", func(d *data.ItemDef, _ *Item) { d.Argument = "体0" }},
		{"battle-only", func(d *data.ItemDef, _ *Item) { d.Field = 1 }},
		{"side-target", func(d *data.ItemDef, _ *Item) { d.Target = 2 }},
		{"renamed", func(_ *data.ItemDef, i *Item) { i.Name = "改名" }},
		{"modified-argument", func(_ *data.ItemDef, i *Item) { i.Arg = "体300" }},
		{"protected", func(_ *data.ItemDef, i *Item) { i.QuestReward = true }},
		{"restricted", func(d *data.ItemDef, _ *Item) { d.VanishDrop = true }},
		{"cake", func(d *data.ItemDef, _ *Item) { d.Name = "肉蛋糕" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, i := def, Item{ID: def.ID, Merged: true}
			d.Ings = append([]data.Ingredient(nil), def.Ings...)
			tc.edit(&d, &i)
			if w.stwSelectableMeat(&i, &d) {
				t.Error("non-ordinary or ineffective item acquired designated eligibility")
			}
		})
	}
}
