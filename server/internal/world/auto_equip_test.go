package world

import (
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestAutoEquipDecorations(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "auto-decor", 80, 80)
	id := int(c.ID)
	const a, b, from = data.SlotDeco1, data.SlotDeco2, data.ItemSlots - 1
	for _, tc := range []struct{ first, second, want int }{
		{0, 0, a}, {1231, 0, a}, {0, 1231, b}, {1300, 0, b}, {0, 1300, a},
		{1231, 1300, a}, {1300, 1231, b},
	} {
		for _, assist := range []bool{false, true} {
			var old, next, other *Item
			cl.take()
			w.Do(func() {
				e := w.players[id]
				for i := data.EquipSlots; i <= from; i++ {
					e.inv[i] = w.newItem(g.Items[1221])
				}
				e.inv[a], e.inv[b] = nil, nil
				if tc.first != 0 {
					e.inv[a] = w.newItem(g.Items[tc.first])
				}
				if tc.second != 0 {
					e.inv[b] = w.newItem(g.Items[tc.second])
				}
				e.inv[from] = w.newItem(g.Items[1231])
				old, next, other = e.inv[tc.want], e.inv[from], e.inv[a+b-tc.want]
				w.sendInventory(e)
			})
			inv, ok := find[*proto.Inventory](cl.take())
			if !ok || len(inv.Items) == 0 || inv.Items[len(inv.Items)-1].Slot != from || inv.Items[len(inv.Items)-1].Equip != tc.want {
				t.Fatalf("bad client preview %+v", tc)
			}
			if assist {
				w.CheckedItemMove(id, from, -1, inv.Items[len(inv.Items)-1].Guard)
			} else {
				w.ItemUse(id, from, 0)
			}
			w.Do(func() {
				e := w.players[id]
				if e.inv[tc.want] != next || e.inv[from] != old || e.inv[a+b-tc.want] != other {
					t.Errorf("wrong swap %+v assist=%v", tc, assist)
				}
			})
		}
	}
}
