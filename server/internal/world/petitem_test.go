package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// 宠物身上的道具（CHAR_movePetItem）：忠诚变动值不够、种类不对、等级不够都装不上；装上后能力加到宠物身上；
// 宠物身上的不能丢；战斗中挨打会磨损。
func TestPetItem(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "petitem", 10, 60)
	id := int(c.ID)
	ps := givePet(t, w, id, petEnemy(t, g, 1), 1)
	var head, claw *data.ItemDef
	for _, d := range g.Items {
		if d.Level < 1 || d.Durability <= 0 {
			continue
		}
		switch data.PetEquipSlot(d.Type) {
		case 0:
			if head == nil || d.ID < head.ID {
				head = d
			}
		case data.PetSlotClaw:
			if claw == nil || d.ID < claw.ID {
				claw = d
			}
		}
	}
	if head == nil {
		t.Skip("没有宠物头部装备")
	}
	bag := data.EquipSlots
	var p *Pet
	w.Do(func() {
		e := w.players[id]
		p = e.pets.Pets[ps]
		e.inv[bag] = w.newItem(head)
		p.VariableAI = 0
	})
	cl.take()
	w.PetItemEquip(id, ps, bag, -1)
	w.Do(func() {})
	if msgs := fmtMsgs(cl.take()); !strings.Contains(msgs, "无法训服宠物装备该物品。") {
		t.Fatalf("忠诚变动值不到 100 不能装：%s", msgs)
	}
	w.Do(func() { p.VariableAI = 100 })
	w.PetItemEquip(id, ps, bag, -1)
	w.Do(func() {})
	if msgs := fmtMsgs(cl.take()); !strings.Contains(msgs, "宠物等级尚未到达装备该项物品！") {
		t.Fatalf("等级不够不能装：%s", msgs)
	}
	var before int
	w.Do(func() {
		p.Level = head.Level
		d, _ := w.petDerive(p)
		before = d.Atk + d.Def + d.Quick + d.HP
	})
	w.PetItemEquip(id, ps, bag, 1) // 头部装备放到翼那一格
	w.Do(func() {})
	if msgs := fmtMsgs(cl.take()); !strings.Contains(msgs, "无法装备该项物品。") {
		t.Fatalf("放错格应装不上：%s", msgs)
	}
	w.PetItemEquip(id, ps, bag, -1)
	w.Do(func() {
		e := w.players[id]
		if p.item(0) == nil || e.inv[bag] != nil {
			t.Fatalf("应装到头部：%+v", p.Items)
		}
		d, _ := w.petDerive(p)
		mods := 0
		for i := 0; i < 4; i++ {
			mods += p.item(0).Mods[[]int{data.ModAtk, data.ModDef, data.ModQuick, data.ModHP}[i]]
		}
		if !strings.ContainsAny(head.Argument, "攻防敏体") && d.Atk+d.Def+d.Quick+d.HP != before+mods {
			t.Errorf("能力应加上道具：%d + %d ≠ %d", before, mods, d.Atk+d.Def+d.Quick+d.HP)
		}
		if pi := w.petInfo(e, ps); len(pi.Items) != 1 || pi.Items[0].Slot != 0 {
			t.Errorf("宠物资料应带身上的道具：%+v", pi.Items)
		}
	})
	if msgs := fmtMsgs(cl.take()); !strings.Contains(msgs, "装备"+head.Name) {
		t.Errorf("应说装备了：%s", msgs)
	}
	w.PetItemEquip(id, ps, 0, -2)
	w.Do(func() {})
	if msgs := fmtMsgs(cl.take()); !strings.Contains(msgs, "无法丢弃宠物身上的物品。") {
		t.Errorf("宠物身上的不能丢：%s", msgs)
	}

	// 战斗中挨打磨损身上的道具
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = ps
		en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
		ft := e.fight
		dur := itemDur(head, p.item(0))
		w.battleCrush(e, ft, en, ft.b.F[ft.slot+5], 10)
		if got := itemDur(head, p.item(0)); got >= dur {
			t.Errorf("宠物挨打应磨损头部装备：%d → %d", dur, got)
		}
	})

	// 拿下来
	w.Do(func() { w.players[id].fight = nil })
	w.PetItemEquip(id, ps, 0, bag+1)
	w.Do(func() {
		if p.Items != nil || w.players[id].inv[bag+1] == nil {
			t.Errorf("应拿回道具栏：%+v", p.Items)
		}
	})
	if msgs := fmtMsgs(cl.take()); !strings.Contains(msgs, "卸下"+head.Name) {
		t.Errorf("应说卸下：%s", msgs)
	}
}

// Group 42 has an empty argument on the head piece. Check item ownership
// through the normal equip path without assuming a set bonus.
func TestPetItemGroup42Relog(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order [2]int
	}{
		{"head first", [2]int{0, 1}},
		{"chest first", [2]int{1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			c, cl := petOwner(t, w, db, "petpair", 60, 60)
			id := int(c.ID)
			ps := givePet(t, w, id, petEnemy(t, g, 1), 60)
			ids := [2]int{22552, 22553}
			slots := [2]int{0, 3}
			for i, itemID := range ids {
				if def := g.Items[itemID]; def == nil || data.PetEquipSlot(def.Type) != slots[i] {
					t.Fatalf("missing or misplaced pet equipment %d", itemID)
				}
			}
			w.Do(func() {
				e := w.players[id]
				e.pets.Pets[ps].VariableAI = 100
				for i, itemID := range ids {
					e.inv[data.EquipSlots+i] = w.newItem(g.Items[itemID])
				}
			})
			var equipped [2]bool
			check := func(stage string) {
				w.Do(func() {
					e := w.players[id]
					p := e.pets.Pets[ps]
					if p == nil {
						t.Errorf("%s: missing pet", stage)
						return
					}
					for i, itemID := range ids {
						worn := p.item(slots[i])
						bag := w.countItem(e, itemID)
						total := bag
						for _, it := range p.Items {
							if it != nil && it.ID == itemID {
								total += it.count()
							}
						}
						if total != 1 || equipped[i] && (worn == nil || worn.ID != itemID) ||
							!equipped[i] && (worn != nil || bag != 1) {
							t.Errorf("%s: item %d equipped=%t, bag=%d, total=%d", stage, itemID, equipped[i], bag, total)
						}
					}
				})
			}
			relog := func() {
				t.Helper()
				<-w.Leave(id, cl)
				row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				cl = &fakeClient{}
				w.Enter(row, cl)
				check("after login")
			}
			for _, i := range tc.order {
				w.PetItemEquip(id, ps, data.EquipSlots+i, -1)
				equipped[i] = true
				check("after equip")
			}
			relog()
			for _, i := range tc.order {
				w.PetItemEquip(id, ps, slots[i], data.EquipSlots+i)
				equipped[i] = false
				check("after removal")
				relog()
			}
			if n := w.Panics(); n != 0 {
				t.Fatalf("world recovered %d panics during equipment checks", n)
			}
		})
	}
}
