package world

import (
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func TestFriendRing(t *testing.T) {
	w, db, g := setup(t)
	def := g.Items[1682]
	if def == nil || def.UseFunc != "ITEM_LoverSelectUser" || def.Target != 1 || def.Field != 2 || def.Uses != 10 || def.CanPile {
		t.Fatalf("ring template %+v", def)
	}
	a, cl := petOwner(t, w, db, "ringer", 10, 60)
	b, bc := petOwner(t, w, db, "partner", 10, 60)
	c, _ := petOwner(t, w, db, "third", 10, 60)
	id := int(a.ID)
	const slot = data.EquipSlots
	giveItem(w, id, 1682)
	giveItem(w, id, 1682)
	w.Do(func() { w.joinPartyMain(w.players[int(b.ID)], w.players[id]) })
	for _, bad := range []int{0, 1, 5, 6, 8, 11, -1} {
		w.ItemUse(id, slot, bad)
	}
	w.Do(func() {
		it := w.players[id].inv[slot]
		if it.Arg != "" || it.Uses != 0 {
			t.Errorf("invalid bind %+v", it)
		}
	})
	cl.take()
	w.ItemUse(id, slot, 7)
	inv, ok := find[*proto.Inventory](cl.take())
	if !ok || len(inv.Items) < 2 || inv.Items[0].Target != 0 || !strings.Contains(inv.Items[0].Name, b.Name) || inv.Items[1].Target != 1 {
		t.Fatalf("bind %+v", inv)
	}
	<-w.Leave(id, cl)
	row, err := db.GetCharacter(t.Context(), a.AccountID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(row, cl)
	<-w.Leave(int(b.ID), bc)
	w.Do(func() {
		p := w.players[id]
		w.joinPartyMain(w.players[int(c.ID)], p)
		w.players[int(c.ID)].name = b.Name
	})
	w.ItemUse(id, slot, 0)
	w.ItemUse(id, slot, 7)
	w.Enter(b, bc)
	w.Do(func() {
		p, to := w.players[id], w.players[int(b.ID)]
		to.name = "renamed"
		to.x = 52
		for _, floor := range []int{32021, 8213, 850, 30695, 60034} {
			p.floor = floor
			w.itemUse(p, slot, 0)
			p.floor, to.floor = 1000, floor
			if !w.friendRingBlocked(to) {
				t.Errorf("allowed destination %d", floor)
			}
			w.itemUse(p, slot, 0)
			to.floor = 1000
		}
		for _, pair := range [][2]int{{117, 1000}, {1000, 1042}, {1000, 887}, {1000, 999999}} {
			p.floor, to.floor = pair[0], pair[1]
			w.itemUse(p, slot, 0)
			p.floor, to.floor = 1000, 1000
		}
		if p.party == nil || p.inv[slot].Uses != 10 || p.x != a.X {
			t.Error("refusal changed state")
		}
		owner := p.char.ID
		p.char.ID = 99999999
		w.itemUse(p, slot, 0)
		p.char.ID = owner
		if p.party == nil || p.inv[slot].Uses != 10 || p.x != a.X {
			t.Error("failed save changed state")
		}
	})
	w.ItemUse(id, slot, 0)
	row, err = db.GetCharacter(t.Context(), a.AccountID, a.ID)
	if err != nil || row.X != 52 || parseInventory(row.Items)[slot].Uses != 9 {
		t.Fatalf("arrival %v %d", err, row.X)
	}
	w.Do(func() {
		p, third := w.players[id], w.players[int(c.ID)]
		it := p.inv[slot]
		if p.party != nil || third.party != nil || third.x != c.X || p.x != 52 || it.Uses != 9 || !strings.Contains(it.Name, "renamed") || !strings.Contains(it.Memo, "9次") {
			t.Errorf("warp %+v", it)
		}
	})
	for i := 0; i < 9; i++ {
		w.ItemUse(id, slot, 0)
	}
	<-w.Leave(id, cl)
	row, err = db.GetCharacter(t.Context(), a.AccountID, a.ID)
	if err != nil || parseInventory(row.Items)[slot] != nil || parseInventory(row.Items)[slot+1] == nil {
		t.Fatal("last use did not remove exactly one ring", err)
	}
}
