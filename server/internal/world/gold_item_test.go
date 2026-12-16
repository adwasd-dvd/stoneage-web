package world

import (
	"fmt"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestGoldItemLimits(t *testing.T) {
	w, db, g := setup(t)
	for _, id := range []int{20807, 20808, 20809, 24141, 24142, 24143, 26091, 26092, 26093, 26136} {
		d := g.Items[id]
		if d == nil || d.UseFunc != "ITEM_Gold" || d.Field != 2 || d.Target != 0 {
			t.Fatal(id)
		}
		it := &Item{ID: id}
		it.Memo = "原说明"
		if m := invItem(40, it, d).Memo; !strings.HasPrefix(m, "超额作废，满额时仍消耗一件。") || !strings.Contains(m, "原说明") || it.Memo != "原说明" {
			t.Errorf("memo %d: %q", id, m)
		}
	}
	for i, x := range []struct {
		trans, initial, want, left int
		msg                        string
	}{
		{0, 999950, 1000000, 1, "实际到账50S，超出9999950S作废"},
		{0, 1000000, 1000000, 1, "实际到账0S，超出10000000S作废"},
		{3, 0, 10000000, 1, "你的石币增加10000000S"},
		{4, 1, 10000001, 1, "你的石币增加10000000S"},
		{0, 1000001, 1000001, 2, "未消耗"},
	} {
		c, cl := petOwner(t, w, db, fmt.Sprint("coin", i), 60, 80)
		id := int(c.ID)
		w.Do(func() {
			e := w.players[id]
			e.char.Trans = x.trans
			e.char.Gold = x.initial
			e.inv[40] = w.newItem(g.Items[24143])
			e.inv[40].Pile = 2
			w.itemsChanged(e)
		})
		cl.take()
		w.CheckedItemUse(id, 40, 0, "stale")
		w.ItemUse(id, 40, 0)
		msgs := cl.take()
		if got := fmtMsgs(msgs); !strings.Contains(got, x.msg) || (x.want-x.initial < 10000000 && strings.Contains(got, "增加10000000S")) {
			t.Errorf("%d receipt %q", i, got)
		}
		if inv, ok := find[*proto.Inventory](msgs); x.left == 1 && (!ok || inv.Gold != x.want) {
			t.Errorf("%d inventory", i)
		}
		<-w.Leave(id, cl)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			e := w.players[id]
			if e.char.Gold != x.want || e.inv[40] == nil || e.inv[40].count() != x.left {
				t.Errorf("%d relog gold=%d item=%+v", i, e.char.Gold, e.inv[40])
			}
		})
	}
}
