package world

import (
	"maps"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSTWReleaseGuards(t *testing.T) {
	w, g, id, _, cl, _, _ := groundPair(t)
	slot := givePet(t, w, id, petEnemy(t, g, 1), 1)
	cl.take()
	var p *Pet
	w.Do(func() {
		e := w.players[id]
		p = e.pets.Pets[slot]
		if stwReleaseGuard(e, slot, p) != "" {
			t.Error("old pet offered for automatic release")
		}
		p.TempNo, p.Name = 1, "测试宠"
		p.stwCatch, p.stwSlot = stwCatchSerial.Add(1), stwSlotKey(e, slot, p)
		w.sendPets(e)
	})
	msg, ok := find[*proto.Pets](cl.take())
	if !ok || len(msg.Pets) != 1 || msg.Pets[0].ReleaseGuard == "" {
		t.Fatal("missing catch token")
	}
	token := msg.Pets[0].ReleaseGuard
	w.CheckedPetDrop(id, slot, token+"-stale")
	w.Do(func() {
		e := w.players[id]
		if e.pets.Pets[slot] != p {
			t.Error("stale release succeeded")
		}
		clone := *p
		e.pets.Pets[slot] = &clone
		if stwReleaseGuard(e, slot, &clone) != "" {
			t.Error("copy inherited permission")
		}
		e.pets.Pets[slot] = p
		p.FreeName = "保留"
	})
	w.CheckedPetDrop(id, slot, token)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Pets[slot] != p {
			t.Error("renamed pet discarded")
		}
		p.FreeName = ""
		e.pets.Battle = slot
	})
	w.CheckedPetDrop(id, slot, token)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Pets[slot] != p {
			t.Error("battle pet discarded")
		}
		e.pets.Battle, e.pets.Ride = -1, slot
	})
	w.CheckedPetDrop(id, slot, token)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Pets[slot] != p {
			t.Error("riding pet discarded")
		}
		e.pets.Ride = -1
	})
	w.CheckedPetDrop(id, slot, token)
	w.Do(func() {
		if w.players[id].pets.Pets[slot] != nil || p.stwCatch != 0 {
			t.Error("fresh unprotected catch was not released")
		}
	})
}

func TestSTWDiscardGuards(t *testing.T) {
	game := *testWorldGame(t)
	game.Items = maps.Clone(game.Items)
	const junk = 998877
	game.Items[junk] = &data.ItemDef{ID: junk, Name: "杂物测试", CanPetMail: true, Type: data.ItemOther}
	w, db, _ := setupWithGame(t, &game)
	c, cl := petOwner(t, w, db, "discard-test", 20, 80)
	id := int(c.ID)
	cl.take()
	var first *Item
	w.Do(func() {
		e := w.players[id]
		first = &Item{ID: junk}
		e.inv = &inventory{}
		e.inv[9], e.inv[10] = first, &Item{ID: junk, QuestReward: true}
		w.sendInventory(e)
	})
	msg, ok := find[*proto.Inventory](cl.take())
	if !ok || len(msg.Items) != 2 || msg.Items[0].Flags&256 == 0 || msg.Items[1].Flags&256 != 0 {
		t.Fatal("incorrect discard hints")
	}
	guard := msg.Items[0].Guard + ":stw:" + msg.Items[0].Instance
	w.Do(func() { w.players[id].inv[9] = &Item{ID: junk} })
	w.CheckedItemDrop(id, 9, guard, 1)
	w.Do(func() {
		e := w.players[id]
		if e.inv[9] == nil {
			t.Error("identical replacement discarded")
		}
		e.inv[9] = first
	})
	w.CheckedItemDrop(id, 9, guard, 1)
	w.Do(func() {
		e := w.players[id]
		if e.inv[9] != nil || len(e.dropCounts) <= 9 || e.dropCounts[9] != 1 {
			t.Error("fresh automatic drop did not receive original receipt")
		}
	})
}
