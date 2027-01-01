package world

import (
	"errors"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestNativeAccountItemDepot(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "PoolItemShop", "pis_1009_14_13")
	c, cl := besideNPC(t, w, db, "道具仓库存入", n)
	other, _ := besideNPC(t, w, db, "道具仓库他人", n)
	ctx := t.Context()
	sibling, err := db.CreateCharacter(ctx, store.Character{AccountID: c.AccountID, Name: "道具仓库取回",
		Level: 1, Sprite: c.Sprite, Floor: c.Floor, X: c.X, Y: c.Y})
	if err != nil {
		t.Fatal(err)
	}
	sc := &fakeClient{}
	w.Enter(sibling, sc)
	sid, id := int(sibling.ID), int(c.ID)
	w.Do(func() { w.placeOnFloor(w.players[sid], n.floor, n.x+1, n.y, 2) })
	sc.take()
	if !poolable(g.Items[0]) {
		t.Fatal("missing the depositable item from the actual data pack")
	}
	lockedID := -1
	for _, candidate := range g.Items {
		if !poolable(candidate) {
			lockedID = candidate.ID
			break
		}
	}
	if lockedID < 0 {
		t.Fatal("missing a protected item from the actual data pack")
	}
	const bagSlot = data.EquipSlots
	giveItem(w, id, 0)
	giveItem(w, id, lockedID)
	item := Item{ID: 0, Name: "批次甲", Memo: "自用品", Pile: 3, Dur: 3000, Crush: 1, Inlay: "1"}
	w.Do(func() {
		e := w.players[id]
		e.inv[bagSlot] = &item
		e.char.Gold = 100
		e.char.Pool = poolString([]*Item{{ID: 0, Name: "个人寄放"}})
		w.saveProgress(e)
	})
	open := func(charID int, client *fakeClient, choice string) *proto.ShopWindow {
		t.Helper()
		w.Talk(charID, n.id)
		menu, _ := find[*proto.NpcWindow](client.take())
		if menu == nil || menu.Seq != seqPoolStart || !strings.Contains(menu.Text, "使用仓库") {
			t.Fatalf("expected original depot entry, got %+v", menu)
		}
		w.NpcWindowReply(charID, n.id, menu.Seq, 0, "3")
		menu, _ = find[*proto.NpcWindow](client.take())
		if menu == nil || menu.Seq != seqItemDepotMenu {
			t.Fatalf("expected account depot menu, got %+v", menu)
		}
		w.NpcWindowReply(charID, n.id, menu.Seq, 0, choice)
		list, _ := find[*proto.ShopWindow](client.take())
		if list == nil {
			t.Fatal("missing account depot item list")
		}
		return list
	}
	list := open(id, cl, "1")
	windowWire2799(t, w, id, n.id, seqItemDepotAdd, list.Seq)
	if list.Rest != 50 || len(list.Items) != 2 ||
		list.Items[0].Price != 50 || list.Items[0].Pile != 3 || !list.Items[1].Sealed {
		t.Fatalf("incorrect original deposit listing: %+v", list)
	}
	w.NpcWindowReply(id, n.id, list.Seq, 0, itoa(list.Items[1].Slot))
	if !strings.Contains(fmtMsgs(cl.take()), "无法存入") {
		t.Fatal("protected item deposit was not rejected")
	}
	list = open(id, cl, "1")
	w.NpcWindowReply(id, n.id, list.Seq, 0, itoa(list.Items[0].Slot))
	if inv, _ := find[*proto.Inventory](cl.take()); inv == nil || inv.Gold != 50 || len(inv.Items) != 1 {
		t.Fatalf("deposit must move an entire stack and charge the vendor's fee once: %+v", inv)
	}
	list = open(sid, sc, "2")
	windowWire2799(t, w, sid, n.id, seqItemDepotGet, list.Seq)
	if len(list.Items) != 1 || list.Items[0].Name != item.Name || list.Items[0].Pile != item.Pile {
		t.Fatalf("the other character must see the same stack: %+v", list)
	}
	if foreign, err := db.GetItemDepot(ctx, other.AccountID); err != nil || foreign != "" {
		t.Fatal("other accounts must not see the item")
	}
	before, err := db.GetCharacter(ctx, c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	bad := before
	bad.Gold, bad.Items = 0, ""
	if err := db.CommitItemDepot(ctx, bad, "", "[]"); !errors.Is(err, store.ErrExists) {
		t.Fatalf("stale warehouse settlement must be refused: %v", err)
	}
	after, err := db.GetCharacter(ctx, c.AccountID, c.ID)
	if err != nil || after.Gold != before.Gold || after.Items != before.Items ||
		len(parsePool(after.Pool)) != 1 || parsePool(after.Pool)[0].Name != "个人寄放" {
		t.Fatalf("stale operation modified saved items or the personal pool: %v", err)
	}
	w.NpcWindowReply(sid, n.id, list.Seq, 0, itoa(list.Items[0].Slot))
	saved, err := db.GetCharacter(ctx, c.AccountID, sibling.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := parseInventory(saved.Items)[bagSlot]
	if saved.Gold != sibling.Gold || got == nil || *got != item {
		t.Fatalf("withdrawal changed the price or the item instance: %+v", got)
	}
	if state, err := db.GetItemDepot(ctx, c.AccountID); err != nil || state != "[]" {
		t.Fatal("withdrawal did not clear the warehouse slot")
	}
}
