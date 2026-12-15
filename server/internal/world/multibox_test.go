package world

import (
	"maps"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestMultiBoxInvalidPack(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "boxes", 60, 60)
	id := int(c.ID)
	for _, box := range []int{18923, 26206, 27048} {
		d := g.Items[box]
		if d == nil || d.UseFunc != "ITEM_GetMultiItem" {
			t.Fatal(box)
		}
		slot := bagSlot(w, id, d)
		var before string
		w.Do(func() { before = w.players[id].inv.String() })
		cl.take()
		w.ItemUse(id, slot, 0)
		if !strings.Contains(fmtMsgs(cl.take()), "未消耗") {
			t.Errorf("missing refusal %d", box)
		}
		w.Do(func() {
			if w.players[id].inv.String() != before {
				t.Errorf("partial grant for %d", box)
			}
		})
	}
}

func TestMultiBoxCapacityAndReload(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "openbox", 60, 60)
	id := int(c.ID)
	// An isolated numeric configuration avoids changing any shipped rewards.
	local := *g
	local.Items = maps.Clone(g.Items)
	d := *g.Items[27048]
	d.Argument = "2|1956|1956|"
	local.Items[d.ID] = &d
	w.Do(func() { w.game = &local })
	slot := bagSlot(w, id, &d)
	var before string
	w.Do(func() {
		e := w.players[id]
		e.inv[slot].Pile = 2
		for w.freeBagSlots(e) > 1 {
			w.addItem(e.inv, w.newItem(g.Items[1959]))
		}
		before = e.inv.String()
	})
	cl.take()
	w.ItemUse(id, slot, 6)
	w.CheckedItemUse(id, slot, 0, "stale")
	w.Do(func() {
		if w.players[id].inv.String() != before {
			t.Error("wrong target or stale request changed inventory")
		}
	})
	w.ItemUse(id, slot, 0)
	if !strings.Contains(fmtMsgs(cl.take()), "不足") {
		t.Error("stack was counted as a free slot")
	}
	w.Do(func() {
		e := w.players[id]
		if e.inv.String() != before {
			t.Error("partial grant")
		}
		e.inv[data.ItemSlots-2] = nil
	})
	w.ItemUse(id, slot, 0)
	if _, ok := find[*proto.Inventory](cl.take()); !ok {
		t.Error("missing inventory")
	}
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil || e.inv[slot].count() != 1 || w.countItem(e, 1956) != 2 || w.freeBagSlots(e) != 0 {
			t.Error("retry or duplicates")
		}
		e.inv[data.ItemSlots-2] = nil
	})
	w.ItemUse(id, slot, 0)
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, d.ID) != 0 || w.countItem(e, 1956) != 3 || w.freeBagSlots(e) != 0 {
			t.Error("last box should free a slot; results must survive login")
		}
	})
}

func TestMultiBoxParser(t *testing.T) {
	w, _, _ := setup(t)
	for _, bad := range []string{"", "0|1956", "-1|1956", "2|1956", "2|1956|", "1|*1956", "2|*1956|1959", "2|1956|*1956", "2|*0|0", "3|*1956|*1956|1956", "11|*1956|" + strings.Repeat("1959|", 9) + "1956", "1|0", "2|1956|27019", "1|-1"} {
		if _, ok := w.multiBoxRewards(bad); ok {
			t.Error(bad)
		}
	}
	rewards, ok := w.multiBoxRewards("11|" + strings.Repeat("1956|", 10) + "27019")
	if !ok || len(rewards) != 10 {
		t.Error("ten item cap")
	}
}

func TestMultiBoxShippedRewards(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "packs", 60, 60)
	id := int(c.ID)
	for box, want := range map[int][]int{
		26071: {26075, 25035}, 26072: {26076, 25039}, 26073: {26077, 25036}, 26074: {26078, 25041}, 26080: {25025, 26079},
		26141: {26127, 26127, 26127},
		26374: {26254, 26259, 26264, 26249, 1956, 1959, 1960},
		26375: {26279, 26274, 26269, 26284, 1955, 1952, 1954},
		26376: {26299, 26294, 26289, 26304, 1950, 1949, 1948},
		26377: {26314, 26319, 26324, 26309, 1945, 1944, 1943},
		26402: {1959, 1960, 1956}, 26403: {1952, 1954, 1955}, 26404: {1949, 1948, 1950}, 26405: {1944, 1943, 1945},
	} {
		d := g.Items[box]
		if d == nil || d.UseFunc != "ITEM_GetMultiItem" || d.Field != 2 {
			t.Fatal(box)
		}
		w.Do(func() {
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				w.players[id].inv[i] = nil
			}
		})
		slot := bagSlot(w, id, d)
		cl.take()
		w.ItemUse(id, slot, 0)
		msgs := cl.take()
		if _, ok := find[*proto.Inventory](msgs); !ok || !strings.Contains(fmtMsgs(msgs), "获得物品") {
			t.Errorf("%d: missing inventory or receipt", box)
		}
		w.Do(func() {
			e := w.players[id]
			if w.freeBagSlots(e) != data.ItemSlots-data.EquipSlots-len(want) {
				t.Errorf("%d: wrong reward count", box)
			}
			for i, v := range want {
				it := e.inv[slot+i]
				if it == nil || it.ID != v || it.count() != 1 {
					t.Errorf("%d reward %d: want %d, got %+v", box, i, v, it)
				}
			}
		})
	}
}
