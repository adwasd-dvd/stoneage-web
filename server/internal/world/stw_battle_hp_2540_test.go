package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSTW2540BattleHPLoadedCompatibility(t *testing.T) {
	g := testWorldGame(t)
	w := &World{game: g}
	e := &entity{inv: &inventory{}}
	const slot = data.ItemSlots - 1
	// Prior 71 exact regressions, split by cause. 13031 was a commented row,
	// not an ItemDef. No dummy record or test skip for it.
	kindOnly := []int{1872, 12530, 12548, 12549, 12558, 12559, 12570, 12577, 12578,
		12580, 12635, 12639, 12641, 12671, 12677, 12678, 12686, 12687, 12688, 12689,
		12690, 12691, 12697, 12700, 12701, 12702, 12709, 12710, 12727, 12766, 12792,
		12827, 12831, 12845, 12848, 12849, 12852, 12853, 12865, 12866, 12867, 12874,
		12875, 12876, 12877, 12878, 12879, 12884, 12887, 12899, 12900, 12901, 13109,
		13111, 20660, 20661, 20662, 20663, 20664, 22244}
	vanish := []int{1797, 2074, 2076, 2078, 2085, 2401, 2456, 20201, 20202, 20203, 20204}
	var loaded, kept int
	var oldKind, oldVanish, otherHP []int
	for id, d := range g.Items {
		if stwRecoveryAmount(d, true, true) == 0 || d.Target < 0 || d.Target > 2 ||
			(d.Type != data.ItemDish && d.Type != data.ItemOther) {
			continue
		}
		it := &Item{ID: id, Pile: 1}
		e.inv[slot], e.char.Level = it, d.Level
		guard := fmt.Sprintf("%s:%s:%d", it.dropGuard(), necklaceID(it), it.count())
		hint := w.stwHumanRecoveryHint(e, it, d)
		if got := w.validBattleDose(e, slot, guard); got != hint {
			t.Errorf("%d: guarded receipt=%v, owner hint=%v", id, got, hint)
		}
		if strings.Contains(d.Name, "阿布的水") || !strings.Contains(d.Memo, "耐久力") {
			if hint {
				otherHP = append(otherHP, id)
			}
			continue
		}
		loaded++
		if !stwRecoveryStock(it, d) {
			if d.VanishDrop {
				oldVanish = append(oldVanish, id)
			} else {
				oldKind = append(oldKind, id)
			}
		}
		want := !slices.Contains(vanish, id) || id == 2401 // no active claim in this profile
		if hint != want {
			t.Errorf("%d: normal owner hint=%v, want %v", id, hint, want)
		}
		if hint {
			kept++
		}
	}
	slices.Sort(oldKind)
	slices.Sort(oldVanish)
	slices.Sort(otherHP)
	if loaded != 299 || g.Items[13031] != nil || kept != 289 || !slices.Equal(oldKind, kindOnly) || !slices.Equal(oldVanish, vanish) ||
		!slices.Equal(otherHP, []int{12888, 12896, 12897}) {
		t.Fatalf("loaded=%d kept=%d old-kind=%v old-vanish=%v outside-old=%v", loaded, kept, oldKind, oldVanish, otherHP)
	}
	for _, id := range []int{12531, 12532, 12533, 12575, 12741} {
		d, it := g.Items[id], &Item{ID: id, Merged: true}
		if w.stwHumanRecoveryHint(e, it, d) || !w.stwSelectableMeat(it, d) {
			t.Errorf("%d: explicit 1375 must not become battle auto-HP", id)
		}
	}
	d := *g.Items[2187]
	d.Memo = "耐久力回复"
	if stwRecoveryAmount(&d, true, true) != 3000 || w.stwHumanRecoveryHint(e, &Item{ID: 2187}, &d) {
		t.Fatal("2187: real effect or changing the memo is not new automatic permission")
	}
}

func TestSTW2540BattleHPLiveRestrictions(t *testing.T) {
	g := testWorldGame(t)
	w := &World{game: g}
	for _, tc := range []struct{ id, ticket int }{{12580, 20111}, {12831, 20114}, {12849, 20025},
		{12874, 20023}, {12875, 20023}, {12876, 20023}, {12877, 20023}, {12878, 20023}, {12879, 20023}, {12884, 20055}} {
		e := &entity{inv: &inventory{}}
		d, it := g.Items[tc.id], &Item{ID: tc.id, Merged: true}
		e.char.Level = d.Level
		if !w.stwHumanRecoveryHint(e, it, d) {
			t.Errorf("%d: potential NPC use alone should not block an ordinary cooked dose", tc.id)
		}
		e.inv[data.EquipSlots] = &Item{ID: tc.ticket}
		if w.stwHumanRecoveryHint(e, it, d) {
			t.Errorf("%d: reserved by current exchange %d", tc.id, tc.ticket)
		}
	}
	e := &entity{inv: &inventory{}}
	check := func(id int) bool { return w.stwHumanRecoveryHint(e, &Item{ID: id}, g.Items[id]) }
	if !check(2401) || check(2456) {
		t.Error("ordinary non-reserved Haro herb or permanent capture-bait exclusion")
	}
	for _, ev := range []int{1, 87} {
		e.setEventNow(ev)
		if check(2401) {
			t.Errorf("Haro herb was not reserved in event %d", ev)
		}
		e.clearEventNow(ev)
	}
	e.setEventDone(87)
	if check(2401) {
		t.Error("lost 20122 keeps the herb reserved")
	}
	e.inv[data.EquipSlots] = &Item{ID: 20122}
	if !check(2401) {
		t.Error("replacement already held: the herb is no longer reserved")
	}
	e.setEventNow(63)
	if check(12849) {
		t.Error("event 63 reserves the mushroom before its last hand-in")
	}
	e.inv[data.EquipSlots] = &Item{ID: 18542}
	if !check(12849) {
		t.Error("event 63 hand-in already held, no active mushroom reserve")
	}
}

func TestSTW2540BattleHPDoesNotTrustDescriptionOrChangeOtherLanes(t *testing.T) {
	w, e := &World{}, &entity{inv: &inventory{}}
	d := &data.ItemDef{ID: 12639, Type: data.ItemDish, UseFunc: "ITEM_useRecovery", Name: "饭团",
		Memo: "耐久力回复", Argument: "体50", Level: 10, Target: 1}
	it := &Item{ID: d.ID, Merged: true}
	e.char.Level = 9
	if w.stwHumanRecoveryHint(e, it, d) {
		t.Error("below minimum level")
	}
	e.char.Trans = 1
	if !w.stwHumanRecoveryHint(e, it, d) || stwRecoveryStock(it, d) || w.stwSelectableMeat(it, d) {
		t.Fatal("native reincarnation gate or HP-only separation changed")
	}
	for _, tc := range []struct {
		name string
		edit func(*Item, *data.ItemDef)
	}{
		{"zero HP", func(_ *Item, d *data.ItemDef) { d.Argument = "体0" }},
		{"foreign target", func(_ *Item, d *data.ItemDef) { d.Target = 3 }},
		{"field only", func(_ *Item, d *data.ItemDef) { d.Field = 2 }},
		{"special effect", func(_ *Item, d *data.ItemDef) { d.Argument = "PROPERTY体50" }},
		{"rewritten effect", func(it *Item, _ *data.ItemDef) { it.Arg = "体100" }},
		{"pretty memo", func(it *Item, d *data.ItemDef) { it.Memo, d.Memo = d.Memo, "体50" }},
		{"invalid count", func(it *Item, _ *data.ItemDef) { it.Pile = -1 }},
		{"angel mission", func(it *Item, _ *data.ItemDef) { it.AngelMissionID = 123 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j, def := *it, *d
			tc.edit(&j, &def)
			if w.stwHumanBattleHP(e, &j, &def) {
				t.Fatal("non-ordinary battle HP must not acquire auto permission")
			}
		})
	}
	for _, other := range []*data.ItemDef{
		{ID: 1500, Type: data.ItemOther, UseFunc: "ITEM_useRecovery", Name: "气力回复药", Argument: "气50", Target: 1},
		{ID: 1508, Type: data.ItemOther, UseFunc: "ITEM_useRessurect", Name: "复活药", Target: 101},
	} {
		it := &Item{ID: other.ID}
		if !stwRecoveryStock(it, other) || !w.stwHumanRecoveryHint(e, it, other) || w.stwHumanBattleHP(e, it, other) {
			t.Errorf("%s: previous non-HP hint does not change", other.Name)
		}
	}
}

func TestSTW2540BattleHPOwnerWireAndDebit(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "stw-2540-battle-hp-compat", 60, 80)
	id := int(c.ID)
	od := petEnemy(t, g, 1)
	ps := givePet(t, w, id, od, 30)
	const slot = data.ItemSlots - 1
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = ps
		en := enemyFighter(w, od, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
	})
	for _, tc := range []struct {
		name                  string
		item, target          int
		before, after         func(*entity)
		hint, accepted, debit bool
	}{
		{name: "meal own side", item: 12687, target: 20, hint: true, accepted: true, debit: true},
		{name: "meal enemy side", item: 12687, target: 21, hint: true},
		{name: "rice ball pet", item: 12639, target: 5, hint: true, accepted: true, debit: true},
		{name: "rice ball full pet", item: 12639, target: 5, hint: true, before: func(e *entity) {
			e.fight.b.F[5].HP = e.fight.b.F[5].MaxHP
		}},
		{name: "unreserved mushroom", item: 12849, target: 5, hint: true, accepted: true, debit: true},
		{name: "reserve after receipt", item: 12849, target: 5, hint: true, accepted: true, after: func(e *entity) { e.setEventNow(63) }},
		{name: "reserve before receipt", item: 12849, target: 5, before: func(e *entity) { e.setEventNow(63) }},
		{name: "Haro herb in quest", item: 2401, target: 5, before: func(e *entity) { e.setEventNow(1) }},
		{name: "capture bait", item: 2456, target: 5},
		{name: "battle drug not old HP", item: 2187, target: 5},
		{name: "protected instance", item: 12639, target: 5, before: func(e *entity) { e.inv[slot].QuestReward = true }},
		{name: "same kind replacement", item: 12639, target: 5, hint: true, accepted: true, after: func(e *entity) {
			replacement := *e.inv[slot]
			e.inv[slot] = &replacement
		}},
		{name: "changed count", item: 12639, target: 5, hint: true, accepted: true, after: func(e *entity) { e.inv[slot].Pile++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cl.take()
			var hp, pile int
			w.Do(func() {
				e := w.players[id]
				e.inv = &inventory{}
				e.char.NowEvents = ""
				e.inv[slot] = w.newItem(g.Items[tc.item])
				e.inv[slot].Pile = 2
				e.fight.b.F[0].HP, e.fight.b.F[5].HP = 1, 1
				if tc.before != nil {
					tc.before(e)
				}
				hp = e.fight.b.F[5].HP
				w.sendInventory(e)
			})
			bag, ok := find[*proto.Inventory](cl.take())
			if !ok || len(bag.Items) != 1 || bag.Items[0].Guard == "" || bag.Items[0].Instance == "" {
				t.Fatal("owner inventory did not expose a live instance")
			}
			i := bag.Items[0]
			if (i.Flags&stwRecoveryStockFlag != 0) != tc.hint || i.BattleRecovery != "hp" {
				t.Errorf("effect and 512 must stay distinct: %+v", i)
			}
			guard := fmt.Sprintf("%s:%s:%d", i.Guard, i.Instance, i.Pile)
			w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "item", Item: slot, Target: tc.target, DoseGuard: guard})
			w.Do(func() {
				e := w.players[id]
				if (e.fight.cmd != nil && e.fight.cmd.Kind == battle.UseItem) != tc.accepted {
					t.Errorf("wrong receipt, wanted accepted=%v", tc.accepted)
				}
				if tc.after != nil {
					tc.after(e)
				}
				pile = e.inv[slot].count()
			})
			w.BattlePetCommand(id, -1, 0)
			out := cl.take()
			if _, ok := find[*proto.BattleTurn](out); !ok || w.Panics() != 0 {
				t.Fatal("no battle turn or world caught a panic")
			}
			if tc.debit {
				pile--
				receipt, ok := find[*proto.Inventory](out)
				if !ok || len(receipt.Items) != 1 || receipt.Items[0].Pile != pile || receipt.Items[0].Instance != i.Instance {
					t.Error("missing authoritative debit for the same live stack")
				}
			}
			w.Do(func() {
				e := w.players[id]
				if e.inv[slot] == nil || e.inv[slot].count() != pile || (e.fight.b.F[5].HP > hp) != tc.debit {
					t.Errorf("want pile=%d and HP gain=%v", pile, tc.debit)
				}
			})
		})
	}
}
