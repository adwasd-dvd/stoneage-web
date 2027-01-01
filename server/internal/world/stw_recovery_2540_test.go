package world

import (
	"fmt"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSTW2540RecoveryEffectsAndStock(t *testing.T) {
	w := &World{}
	for idx, n := range []int{20, 35, 65, 80, 130, 180, 230, 280, 330, 400} {
		id := 12888 + idx
		t.Run(fmt.Sprint(id), func(t *testing.T) {
			memo, image := "耐久力回复", 24008
			if id == 12888 || id == 12896 || id == 12897 {
				memo = "耐回复"
			}
			if id == 12891 {
				image = 24490
			}
			d := &data.ItemDef{ID: id, Name: "料理肉", Memo: memo, Type: data.ItemDish, Target: 1,
				Image: image, CanMergeTo: true, Ings: []data.Ingredient{{Name: "肉", Value: 90}},
				UseFunc: "ITEM_useRecovery", Argument: fmt.Sprintf("体%d", n)}
			it := &Item{ID: id, Merged: true}
			for _, combat := range []bool{false, true} {
				if hp, mp := stwRecoveryAmount(d, combat, true), stwRecoveryAmount(d, combat, false); hp != n || mp != 0 {
					t.Errorf("combat=%v effects hp=%d mp=%d, want %d/0", combat, hp, mp, n)
				}
			}
			if !w.stwSelectableMeat(it, d) || fieldMedicineKey(it, d, true) == "" ||
				w.stwDiscardable(it, d) || plainPoolItem(it, d) {
				t.Fatal("eating eligibility must not open automatic discard or pooled stock")
			}
			if id == 12891 {
				d.Ings[0].Name = "糖"
				if w.stwSelectableMeat(it, d) {
					t.Fatal("the 24490 image alone is not a meat recipe")
				}
			}
		})
	}
	base := data.ItemDef{ID: 12889, Name: "一口肉", Type: data.ItemDish, Target: 1, Image: 24008,
		UseFunc: "ITEM_useRecovery", Argument: "体35"}
	for _, tc := range []struct {
		name string
		edit func(*data.ItemDef, *Item)
	}{
		{"pure-mp", func(d *data.ItemDef, i *Item) { d.Argument = "气35" }},
		{"loyalty", func(d *data.ItemDef, i *Item) { d.Argument = "忠35" }},
		{"memo-only", func(d *data.ItemDef, i *Item) { d.UseFunc, d.Memo = "", "耐久力恢复" }},
		{"broken", func(d *data.ItemDef, i *Item) { d.Argument = "体0" }},
		{"hurt", func(d *data.ItemDef, i *Item) { d.Argument = "体-35" }},
		{"field-special", func(d *data.ItemDef, i *Item) { d.Argument = "解猪体35" }},
		{"arena-only", func(d *data.ItemDef, i *Item) { d.Field = 1 }},
		{"wrong-kind", func(d *data.ItemDef, i *Item) { d.Type = data.ItemMetal }},
		{"not-a-self-dose", func(d *data.ItemDef, i *Item) { d.Target = 2 }},
		{"cake", func(d *data.ItemDef, i *Item) { d.Name = "肉蛋糕" }},
		{"chocolate", func(d *data.ItemDef, i *Item) { d.Name = "肉巧克力" }},
		{"quest", func(d *data.ItemDef, i *Item) { i.QuestReward = true }},
		{"mission", func(d *data.ItemDef, i *Item) { i.AngelMissionID = 1 }},
		{"renamed", func(d *data.ItemDef, i *Item) { i.Name = "别名" }},
		{"logout-limited", func(d *data.ItemDef, i *Item) { d.DropAtLogout = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, it := base, Item{ID: base.ID, Merged: true}
			tc.edit(&d, &it)
			if w.stwSelectableMeat(&it, &d) {
				t.Fatal("invalid choice became designated HP meat")
			}
		})
	}
	if stwRecoveryStock(&Item{ID: base.ID}, nil) || w.stwSelectableMeat(nil, &base) {
		t.Fatal("unknown item or definition")
	}
	for _, tc := range []struct {
		arg                string
		fieldHP, fieldMP   int
		battleHP, battleMP int
	}{
		{"体-1", 0, 0, -1, 0}, {"气1", 0, 1, 0, -1}, {"全", -1, -1, 0, 0},
		{"气80体20", 20, 80, 20, 0}, {"PROPERTY体20", 0, 0, 20, 0},
	} {
		d := base
		d.Argument = tc.arg
		got := [4]int{stwRecoveryAmount(&d, false, true), stwRecoveryAmount(&d, false, false), stwRecoveryAmount(&d, true, true), stwRecoveryAmount(&d, true, false)}
		if want := [4]int{tc.fieldHP, tc.fieldMP, tc.battleHP, tc.battleMP}; got != want {
			t.Errorf("%s effects = %v, want %v", tc.arg, got, want)
		}
	}
}

func TestSTW2540WorldDesignatedMeatAndFieldLimit(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "stw-2540-field", 50, 80)
	id := int(c.ID)
	const first, last = data.EquipSlots, data.ItemSlots - 1
	var a, b *Item
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		a, b = w.newItem(g.Items[12889]), w.newItem(g.Items[12889])
		a.Pile, b.Pile, a.Merged, b.Merged = 2, 2, true, true
		e.inv[first], e.inv[last], e.char.HP = a, b, 1
		w.sendInventory(e)
	})
	bag, ok := find[*proto.Inventory](cl.take())
	if w.Panics() != 0 || !ok || len(bag.Items) != 2 {
		t.Fatal("no actual two-instance bag packet")
	}
	for i, slot := range []int{first, last} {
		x := bag.Items[i]
		if x.Slot != slot || x.ID != 12889 || x.Guard == "" || x.Instance == "" || x.Pile != 2 || x.Flags&256 != 0 ||
			x.Flags&(stwRecoveryStockFlag|stwMeatSelectionFlag) != stwRecoveryStockFlag|stwMeatSelectionFlag ||
			x.FieldHPKey == "" || x.BattleRecovery != "hp" || x.BattleRecoveryAmount != 35 {
			t.Fatalf("wrong owner hints for cooked meat: %+v", x)
		}
	}
	x, y := bag.Items[0], bag.Items[1]
	if x.Guard != y.Guard || x.Instance == y.Instance || x.FieldHPKey != y.FieldHPKey {
		t.Fatal("same kind and appearance are not the same instance")
	}
	token := fmt.Sprintf("%s:meat:%s:%d", y.Guard, y.Instance, y.Pile)
	check := func(hpIncreased bool, firstCount, lastCount int) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if (e.char.HP == -1 || e.char.HP > 1) != hpIncreased ||
				e.inv[first].count() != firstCount || e.inv[last].count() != lastCount {
				t.Errorf("want HP increase=%v and piles %d/%d, got HP %d and %d/%d", hpIncreased,
					firstCount, lastCount, e.char.HP, e.inv[first].count(), e.inv[last].count())
			}
		})
		if w.Panics() != 0 {
			t.Fatal("world caught a panic")
		}
	}
	w.CheckedItemUse(id, first, 0, token)
	w.CheckedItemUse(id, last, 1, token) // cannot use 1375 on a pet
	check(false, 2, 2)
	w.Do(func() { w.players[id].inv[first], w.players[id].inv[last] = b, a })
	w.CheckedItemUse(id, last, 0, token)
	check(false, 2, 2)
	w.Do(func() { w.players[id].inv[first], w.players[id].inv[last] = a, b })
	w.CheckedItemUse(id, last, 0, token)
	w.CheckedItemUse(id, last, 0, token) // stale original count
	check(true, 2, 1)
	if _, ok := find[*proto.Inventory](cl.take()); !ok {
		t.Fatal("no inventory receipt for the single debit")
	}

	w.Do(func() {
		e := w.players[id]
		maxHP, _ := w.maxHPMP(e)
		e.inv[first], e.inv[last] = w.newItem(g.Items[13030]), w.newItem(g.Items[12896])
		e.inv[last].Merged = true
		e.char.HP = maxHP / 2
		a := fieldRecovery{medicine: true, stwField: true, limitMedicineHP: true, medicineHP: 50}
		a.medicineHP = 100 * e.char.HP / maxHP
		if got := w.assistHealingSlot(e, a, nil, maxHP, e.char.HP); got != -1 {
			t.Errorf("upper bound reached: got slot %d", got)
		}
		a.medicineHP = 95
		if got := w.assistHealingSlot(e, a, nil, maxHP, e.char.HP); got != last {
			t.Errorf("short-description meat should beat excluded cake, got slot %d", got)
		}
		a.hpKey = fieldMedicineKey(e.inv[first], w.itemDef(e.inv[first]), true)
		if a.hpKey == "" || w.assistHealingSlot(e, a, nil, maxHP, e.char.HP) != -1 {
			t.Error("effect/key on a cake is not automatic-use permission")
		}
		a.hpKey = fieldMedicineKey(e.inv[last], w.itemDef(e.inv[last]), true)
		before := e.char.HP
		if !w.assistHealTarget(e, a, nil, 0, maxHP, before) || e.inv[last] != nil || e.inv[first] == nil ||
			(e.char.HP != -1 && e.char.HP <= before) {
			t.Error("authorized field choice did not heal and debit only the last slot")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world caught a panic during the field selection")
	}
}

func TestSTW2540BattleTargetsAndLiveDose(t *testing.T) {
	var b battle.Battle
	e := &entity{fight: &fight{b: &b}, inv: &inventory{}}
	d := &data.ItemDef{ID: 12891, Name: "丸丸肉", Memo: "耐久力80前后回复", Type: data.ItemDish, Image: 24490, Target: 1,
		UseFunc: "ITEM_useRecovery", Argument: "体80", CanMergeTo: true, Ings: []data.Ingredient{{Name: "肉", Value: 90}}}
	w := &World{game: &data.Game{Items: map[int]*data.ItemDef{d.ID: d}}}
	const slot = data.ItemSlots - 1
	i := &Item{ID: d.ID, Merged: true, Pile: 2}
	e.inv[slot] = i
	guard := fmt.Sprintf("%s:%s:%d", i.dropGuard(), necklaceID(i), i.count())
	b.F[0] = &battle.Fighter{HP: 100, MaxHP: 100, Player: true}
	b.F[5] = &battle.Fighter{HP: 50, MaxHP: 100, Pet: true}
	b.F[10] = &battle.Fighter{HP: 50, MaxHP: 100}
	if !w.validSTWBattleDose(e, slot, 5, guard) || w.validSTWBattleDose(e, slot, 0, guard) ||
		w.validSTWBattleDose(e, slot, 10, guard) || w.validSTWBattleDose(e, slot, 20, guard) ||
		w.validSTWBattleDose(e, slot, -1, guard) {
		t.Fatal("wrong recipient for an own-side single-target dose")
	}
	b.F[0].Ride = &battle.Mount{HP: 50, MaxHP: 100}
	if !w.validSTWBattleDose(e, slot, 0, guard) {
		t.Fatal("hurt mount can receive the rider's dose")
	}
	b.F[0].Toxicated, b.F[5].Flown = true, true
	if w.validSTWBattleDose(e, slot, 0, guard) || w.validSTWBattleDose(e, slot, 5, guard) {
		t.Fatal("poisoned rider or flown pet accepted")
	}
	b.F[5].Flown = false
	d.Level = 10
	if w.validSTWBattleDose(e, slot, 5, guard) {
		t.Fatal("under-level dose accepted")
	}
	e.char.Level = 10
	j := *i
	e.inv[slot] = &j
	if w.validSTWBattleDose(e, slot, 5, guard) {
		t.Fatal("identical replacement accepted the old token")
	}
	e.inv[slot] = i
	i.Pile--
	if w.validSTWBattleDose(e, slot, 5, guard) {
		t.Fatal("changed count accepted the old token")
	}
}

func TestSTW2540BattleWorldCookedDose(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "stw-2540-battle", 60, 80)
	id := int(c.ID)
	od := petEnemy(t, g, 1)
	petSlot := givePet(t, w, id, od, 30)
	const slot = data.ItemSlots - 1
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		e.inv[slot] = w.newItem(g.Items[12891])
		e.inv[slot].Merged, e.inv[slot].Pile = true, 2
		e.pets.Battle = petSlot
		en := enemyFighter(w, od, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		e.fight.b.F[5].HP = 1
	})
	cl.take()
	dose := func() string {
		t.Helper()
		w.Do(func() { w.sendInventory(w.players[id]) })
		msg, ok := find[*proto.Inventory](cl.take())
		if !ok || len(msg.Items) != 1 || msg.Items[0].Slot != slot || msg.Items[0].Flags&256 != 0 || msg.Items[0].BattleRecoveryAmount != 80 {
			t.Fatal("no real cooked-meat effect and identity at slot 45")
		}
		i := msg.Items[0]
		return fmt.Sprintf("%s:%s:%d", i.Guard, i.Instance, i.Pile)
	}
	round := func(guard string, replace, want bool) {
		t.Helper()
		w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "item", Item: slot, Target: 5, DoseGuard: guard})
		if replace {
			w.Do(func() {
				e := w.players[id]
				i := *e.inv[slot]
				e.inv[slot] = &i
			})
		}
		w.BattlePetCommand(id, -1, 0)
		if _, ok := find[*proto.BattleTurn](cl.take()); !ok || w.Panics() != 0 {
			t.Fatal("no BattleTurn or the World caught a panic")
		}
		w.Do(func() {
			e := w.players[id]
			remaining := 2
			if want {
				remaining = 1
			}
			if e.fight == nil || e.inv[slot] == nil || e.inv[slot].count() != remaining || (e.fight.b.F[5].HP > 1) != want {
				t.Errorf("want pet healed=%v and pile=%d", want, remaining)
			}
		})
	}
	old := dose()
	round(old, true, false)  // replacement after acceptance
	round(old, false, false) // the same old token is still stale next round
	round(dose(), false, true)
	if w.Panics() != 0 {
		t.Fatal("world caught a panic")
	}
}
