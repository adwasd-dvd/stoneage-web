package world

import (
	"fmt"
	"testing"

	"sa/server/internal/proto"
)

func TestSTWMailGuards(t *testing.T) {
	w, db, g := setup(t)
	const meat = 2971
	if def := g.Items[meat]; def == nil || !def.CanPetMail {
		t.Fatal("missing mail fixture")
	}
	sender, cl := petOwner(t, w, db, "parcel-from", 20, 80)
	recipient, _ := petOwner(t, w, db, "parcel-to", 20, 80)
	id := int(sender.ID)
	slot := givePet(t, w, id, petEnemy(t, g, 1), 10)
	cl.take()
	var attachment *Item
	w.Do(func() {
		e, r := w.players[id], w.players[int(recipient.ID)]
		e.book[0], r.book[0] = cardOf(r), cardOf(e)
		e.inv = &inventory{}
		attachment = w.newItem(g.Items[meat])
		e.inv[9], e.inv[10] = attachment, w.newItem(g.Items[meat])
		w.sendAddressBook(e)
		w.sendInventory(e)
		w.sendPets(e)
	})
	msgs := cl.take()
	inv, ok := find[*proto.Inventory](msgs)
	book, ready := find[*proto.AddressBook](msgs)
	bag, got := find[*proto.Pets](msgs)
	if !ok || !ready || !got || len(inv.Items) != 2 || len(bag.Pets) != 1 || len(book.Entries) < 1 ||
		book.Entries[0].Guard == "" || inv.Items[0].Instance == "" || bag.Pets[0].FeedGuard == "" {
		t.Fatal("missing mail identities")
	}
	item := inv.Items[0]
	guard := fmt.Sprintf("%s:%s:%s:%s:%d/1", book.Entries[0].Guard, bag.Pets[0].FeedGuard, item.Instance, item.Guard, item.Pile)
	w.CheckedPetMail(id, 0, slot, 10, "test", guard)
	w.CheckedPetMail(id, 0, slot, -1, "test", guard)
	w.CheckedPetMail(id, 0, slot, 9, "test", guard+"0")
	w.Do(func() {
		e := w.players[id]
		card, pet := e.book[0], e.pets.Pets[slot]
		if e.inv[9] != attachment || e.inv[10] == nil || pet.Away {
			t.Error("sent a stale item or spent reserve")
		}
		if !w.validMailGuard(e, 0, slot, 9, guard) {
			t.Error("valid guard refused")
		}
		e.inv[53], e.inv[9] = e.inv[9], nil
		e.inv[24], e.inv[10] = e.inv[10], nil
		if !w.validMailGuard(e, 0, slot, 53, guard) || w.validMailGuard(e, 0, slot, 54, guard) {
			t.Error("third-page attachment or second-page reserve")
		}
		e.inv[10], e.inv[24] = e.inv[24], nil
		e.inv[9], e.inv[53] = e.inv[53], nil
		mustStop := func(what string) {
			if w.validMailGuard(e, 0, slot, 9, guard) {
				t.Error("failed to detect change in", what)
			}
		}
		copyItem := *attachment
		e.inv[9] = &copyItem
		mustStop("item identity")
		e.inv[9] = attachment
		count := attachment.Pile
		attachment.Pile = item.Pile + 1
		mustStop("stack size")
		attachment.Pile = count
		copyCard := *card
		e.book[0] = &copyCard
		mustStop("card")
		e.book[0] = card
		other := *pet
		e.pets.Pets[slot] = &other
		mustStop("pet")
		e.pets.Pets[slot] = pet
		e.pets.Standby = 1 << slot
		mustStop("pet state")
		e.pets.Standby = 0
	})
	w.CheckedPetMail(id, 0, slot, 9, "test", guard)
	w.CheckedPetMail(id, 0, slot, 9, "test", guard)
	w.Do(func() {
		e := w.players[id]
		if e.inv[9] != nil || e.inv[10] == nil {
			t.Error("expected one guarded dispatch")
		}
	})
}
