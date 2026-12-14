package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestRandomGiftTables(t *testing.T) {
	w, _, g := setup(t)
	bad := map[int]bool{13039: true, 21117: true, 21119: true, 22535: true}
	total := 0
	for id, d := range g.Items {
		if d.UseFunc != "ITEM_useMaxRedSocksNew" {
			continue
		}
		total++
		list, ok := w.boxRewards(d.Argument, 20, false)
		if ok == bad[id] {
			t.Errorf("gift %d valid=%t", id, ok)
		}
		if id == 22534 && (len(list) != 9 || list[0].ID != 20666 || list[2].ID != 20666 || list[8].ID != 22535) {
			t.Error("gift weights or nested box changed")
		}
	}
	if total != 21 {
		t.Fatalf("pack has %d random gifts", total)
	}
	for _, arg := range []string{"", "0|1956", "2|1956", "1|0", "1|", "1|1956x", "2|*1956|1956", "1|-1", "1|999999999999999999999"} {
		if _, ok := w.boxRewards(arg, 20, false); ok {
			t.Errorf("accepted %q", arg)
		}
	}
	if list, ok := w.boxRewards("21"+strings.Repeat("|1956", 20)+"|bad", 20, false); !ok || len(list) != 20 {
		t.Error("20 reward cap")
	}
}

func TestRandomGiftUse(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "randomgift", 60, 60)
	id := int(c.ID)
	for _, box := range []int{13039, 21117, 21119, 22535} {
		slot := bagSlot(w, id, g.Items[box])
		var before string
		w.Do(func() { before = w.players[id].inv.String() })
		for range 2 {
			cl.take()
			w.ItemUse(id, slot, 0)
			if !strings.Contains(fmtMsgs(cl.take()), "未消耗") {
				t.Errorf("box %d missing refusal", box)
			}
			w.Do(func() {
				if w.players[id].inv.String() != before {
					t.Error("invalid gift changed inventory")
				}
			})
		}
	}
	slot := bagSlot(w, id, g.Items[26070])
	var guard, before, after string
	w.Do(func() {
		e := w.players[id]
		for w.freeBagSlots(e) > 0 {
			w.addItem(e.inv, w.newItem(g.Items[1959]))
		}
		guard = e.inv[slot].dropGuard()
		before = e.inv.String()
	})
	w.ItemUse(id, slot, 1)
	w.CheckedItemUse(id, slot, 0, guard+"x")
	w.Do(func() {
		if w.players[id].inv.String() != before {
			t.Error("wrong target or stale request")
		}
	})
	cl.take()
	w.CheckedItemUse(id, slot, 0, guard)
	if _, ok := find[*proto.Inventory](cl.take()); !ok {
		t.Error("no refresh")
	}
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil || w.freeBagSlots(e) != 0 {
			t.Error("lost gift")
			return
		}
		switch e.inv[slot].ID {
		case 26071, 26072, 26073, 26074, 26080:
		default:
			t.Errorf("unexpected gift %d", e.inv[slot].ID)
		}
		after = e.inv.String()
	})
	w.CheckedItemUse(id, slot, 0, guard)
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		if w.players[id].inv.String() != after {
			t.Error("stale use or relog changed inventory")
		}
	})
}
