package world

import (
	"fmt"
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSTW2540FieldChoiceDefaultAndPossession(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "stw-2540-field-compat", 80, 80)
	id := int(c.ID)
	const slot = data.ItemSlots - 1
	for _, tc := range []struct {
		name                        string
		id                          int
		health, selected, wantDebit bool
		edit                        func(*Item)
	}{
		{name: "ordinary dish default", id: 12639, health: true, wantDebit: true},
		{name: "ordinary dish old key", id: 12639, health: true, selected: true, wantDebit: true},
		{name: "MP soup old key", id: 12517, selected: true, wantDebit: true},
		{name: "all target MP pill old key", id: 1596, selected: true, wantDebit: true},
		{name: "mixed effect old key", id: 1840, health: true, selected: true, wantDebit: true},
		{name: "hero drug default refused", id: 2186, health: true},
		{name: "hero drug old key", id: 2186, health: true, selected: true, wantDebit: true},
		{name: "battle drug default refused", id: 2187, health: true},
		{name: "battle drug old key", id: 2187, health: true, selected: true, wantDebit: true},
		{name: "ordinary dish instance retained", id: 12639, health: true, edit: func(it *Item) { it.Memo = "备用口粮" }},
		{name: "retained instance explicitly chosen", id: 12639, health: true, selected: true, wantDebit: true, edit: func(it *Item) { it.Memo = "备用口粮" }},
		{name: "marked item old key refused", id: 12639, health: true, selected: true, edit: func(it *Item) { it.QuestReward = true }},
		{name: "renamed item old key refused", id: 12639, health: true, selected: true, edit: func(it *Item) { it.Name = "备餐" }},
		{name: "changed effect old key refused", id: 12639, health: true, selected: true, edit: func(it *Item) { it.Arg = "体1000" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cl.take()
			w.Do(func() {
				e, d := w.players[id], g.Items[tc.id]
				if d == nil {
					t.Errorf("missing loaded item %d", tc.id)
					return
				}
				e.pets.Battle, e.pets.Ride = -1, -1
				e.char.HP, e.char.MP, e.char.ProfessionBaseMP = 1, 1, 150
				e.inv = &inventory{}
				it := w.newItem(d)
				it.Pile = 1
				if tc.edit != nil {
					tc.edit(it)
				}
				e.inv[slot] = it
				w.sendInventory(e)
			})
			bag, ok := find[*proto.Inventory](cl.take())
			if !ok || len(bag.Items) != 1 || bag.Items[0].Slot != slot {
				t.Fatal("missing held item")
			}
			x := bag.Items[0]
			key := x.FieldMPKey
			if tc.health {
				key = x.FieldHPKey
			}
			if key == "" {
				t.Fatal("native effect/possession disappeared")
			}
			if !tc.selected {
				key = ""
			}
			w.Do(func() {
				e := w.players[id]
				a := fieldRecovery{medicine: true, stwField: true}
				if tc.health {
					a.healHP, a.hpKey = 95, key
				} else {
					a.stwMP, a.mpKey = 95, key
				}
				before, gold := e.inv[slot], e.char.Gold
				took := w.recoverWithAssist(e, a)
				healed := e.char.MP > 1
				if tc.health {
					healed = e.char.HP == -1 || e.char.HP > 1
				}
				if took != tc.wantDebit || healed != tc.wantDebit || (e.inv[slot] == nil) != tc.wantDebit ||
					(!tc.wantDebit && (e.inv[slot] != before || e.char.HP != 1 || e.char.MP != 1)) || e.char.Gold != gold ||
					(tc.id == 1840 && e.char.MP <= 1) {
					t.Errorf("wanted consumption=%v; selected=%v heal=%v still held=%v", tc.wantDebit, took, healed, e.inv[slot] != nil)
				}
			})
			out, gotInventory := find[*proto.Inventory](cl.take())
			if gotInventory != tc.wantDebit || gotInventory && len(out.Items) != 0 || w.Panics() != 0 {
				t.Error("inventory settlement did not match the same dose")
			}
		})
	}
}

func TestSTW2540MixedMeatKeepsOnlyExplicitLegacyFieldKeys(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "stw-2540-legacy-meat", 80, 80)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		const picked = data.ItemSlots - 1
		const reserve = data.EquipSlots
		for _, itemID := range []int{12531, 12532, 12533, 12575, 12741} {
			e.inv = &inventory{}
			d := g.Items[itemID]
			if d == nil {
				t.Errorf("missing mixed item %d", itemID)
				continue
			}
			e.inv[picked] = w.newItem(d)
			e.inv[picked].Merged = true
			e.inv[reserve] = w.newItem(g.Items[12639])
			if got := w.pickRecoverySlot(e, true, false, 100, recoverySelection{first: true}, false); got != reserve {
				t.Errorf("%d: default must leave mixed item intact, got %d", itemID, got)
			}
			key := recoveryKey(d.ID, d.Name, d.Memo, d.Argument) // identical to the old keyed selector
			if got := w.pickRecoverySlot(e, true, false, 100, recoverySelection{key: key, first: true}, false); got != picked {
				t.Errorf("%d: old explicit key did not select current dish: %d", itemID, got)
			}
			e.inv[reserve] = nil
			if got := w.pickRecoverySlot(e, true, false, 100, recoverySelection{first: true}, false); got != -1 {
				t.Errorf("%d: default must not fall back to the mixed item", itemID)
			}
			e.inv[picked].Memo = "耐久力"
			if got := w.pickRecoverySlot(e, true, false, 100, recoverySelection{key: key, first: true}, false); got != -1 {
				t.Errorf("%d: changed variant silently inherited the old key", itemID)
			}
			if got := w.pickRecoverySlot(e, true, false, 100, recoverySelection{first: true}, false); got != -1 {
				t.Errorf("%d: a label granted new automatic consumption", itemID)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world caught a panic")
	}
}

func TestSTW2540Event63RefreshRejectsStaleDoseAndKeepsNextChoice(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "stw-2540-event63-stock", 60, 80)
	id := int(c.ID)
	npc := qMustNPC(t, w, "ExChangeMan", "file:poru/boy02", 5500, 12, 18)
	qPlace(w, cl, id, qpos{npc.floor, npc.x - 1, npc.y}, 0)
	const first, next = data.EquipSlots, data.ItemSlots - 1
	od := petEnemy(t, g, 1)
	ps := givePet(t, w, id, od, 30)
	cl.take()
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		e.inv[first], e.inv[next] = w.newItem(g.Items[12849]), w.newItem(g.Items[12639])
		e.inv[first].Pile, e.inv[next].Pile = 2, 2
		e.pets.Battle = ps
		w.sendInventory(e)
	})
	read := func(out []proto.Message, firstEligible bool) []proto.InvItem {
		t.Helper()
		var bags []*proto.Inventory
		for _, m := range out {
			if b, ok := m.(*proto.Inventory); ok {
				bags = append(bags, b)
			}
		}
		if len(bags) != 1 || len(bags[0].Items) != 2 {
			t.Fatal("wanted precisely one two-item inventory snapshot")
		}
		x := bags[0].Items
		if x[0].Slot != first || x[1].Slot != next || (x[0].Flags&stwRecoveryStockFlag != 0) != firstEligible || x[1].Flags&stwRecoveryStockFlag == 0 {
			t.Errorf("wrong selectable stock: want first=%v next=true", firstEligible)
		}
		return x
	}
	old := read(cl.take(), true)
	w.Talk(id, npc.id)
	out := cl.take()
	win, ok := find[*proto.NpcWindow](out)
	if !ok || win.Buttons&BtnYes == 0 {
		t.Fatal("no native Event 63 prompt")
	}
	if _, changed := find[*proto.Inventory](out); changed {
		t.Fatal("prompt alone refreshed the bag")
	}
	w.NpcWindowReply(id, npc.id, win.Seq, BtnYes, "")
	out = cl.take()
	fresh := read(out, false)
	for i := range fresh {
		if fresh[i].Guard == "" || fresh[i].Instance == "" || fresh[i].Guard != old[i].Guard ||
			fresh[i].Instance != old[i].Instance || fresh[i].Pile != 2 || fresh[i].FieldHPKey != old[i].FieldHPKey {
			t.Fatal("event changed a live item or the old field key instead of only its hint")
		}
	}
	if ack, found := find[*proto.NpcWindow](out); found {
		w.NpcWindowReply(id, npc.id, ack.Seq, BtnOK, "")
	}
	w.Do(func() {
		e := w.players[id]
		if !e.eventNow(63) || w.hasItem(e, 18542) || w.hasItem(e, 20025) {
			t.Error("wrong reservation state at the NPC handoff")
		}
		en := enemyFighter(w, od, 10, battle.EnemySlot(0))
		en.HP, en.MaxHP, en.Tactics = 9999, 9999, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{en}, nil, func(string, []*entity) {})
		e.fight.b.F[5].HP = 1
	})
	cl.take()
	command := func(i proto.InvItem) {
		w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "item", Item: i.Slot, Target: 5,
			DoseGuard: fmt.Sprintf("%s:%s:%d", i.Guard, i.Instance, i.Pile)})
	}
	command(old[0])
	w.BattlePetCommand(id, -1, 0)
	out = cl.take()
	if _, ok := find[*proto.BattleTurn](out); !ok {
		t.Fatal("stale command did not finish the turn")
	}
	if _, debit := find[*proto.Inventory](out); debit {
		t.Fatal("stale command created a debit receipt")
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight.b.F[5].HP != 1 || e.inv[first].count() != 2 || e.inv[next].count() != 2 {
			t.Error("stale command debited, healed or was silently redirected")
		}
	})
	command(fresh[1])
	w.BattlePetCommand(id, -1, 0)
	after := read(cl.take(), false)
	if after[0].Pile != 2 || after[1].Pile != 1 || after[1].Instance != fresh[1].Instance || w.Panics() != 0 {
		t.Fatal("next round did not debit exactly one legal dose")
	}
	w.Do(func() {
		if w.players[id].fight.b.F[5].HP <= 1 {
			t.Error("legal next-round dose did not heal")
		}
	})
}

func TestSTW2540NewbieExchangeQualificationIsNotReservation(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "stw-2540-newbie-fare", 15, 80)
	for _, tc := range []struct {
		file string
		id   int
	}{{"worksell_4014.conf", 12874}, {"worksell_1014.conf", 12879}} {
		npc := qMustNPC(t, w, "WarpMan", "file:add80/sa60/newbie/"+tc.file, 0, 0, 0)
		w.Do(func() {
			e := w.players[int(c.ID)]
			e.inv = &inventory{}
			const slot = data.EquipSlots
			d := g.Items[tc.id]
			e.inv[slot] = w.newItem(d)
			_, quest, found := strings.Cut(npc.npc.Arg, "TALKEVENT5")
			quest, _, _ = strings.Cut(quest, "OVER")
			free, has := data.ArgField(quest, "FREE")
			if !found || !has || !w.passCheck(e, free) || !w.stwHumanBattleHP(e, e.inv[slot], d) {
				t.Error("being allowed to offer a dish is not a running quest or a reserved dose")
			}
			e.inv[slot+1] = w.newItem(g.Items[20023])
			if w.stwHumanBattleHP(e, e.inv[slot], d) {
				t.Error("actual quest ticket did not reserve the dose")
			}
		})
	}
	if w.Panics() != 0 {
		t.Fatal("world caught a panic")
	}
}
