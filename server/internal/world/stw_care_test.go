package world

import (
	"testing"

	"sa/server/internal/proto"
)

func TestSTWCareGuards(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "care-owner", 50, 80)
	id := int(c.ID)
	egg := enemyPet(t, w, petEnemy(t, g, 1).ID, 1, c.ID)
	egg.Egg = &PetEgg{Target: 1001, Feeds: 3}
	standby := givePet(t, w, id, petEnemy(t, g, 1), 10)
	var slot int
	w.Do(func() {
		w.Rules.PetFusion = true
		e := w.players[id]
		e.char.ProfessionBaseMP, e.char.MP, e.char.HP = 150, 25, 1
		slot = w.addPet(e, egg)
		e.inv = &inventory{}
		e.inv[9], e.inv[10] = &Item{ID: stackTestMeat}, &Item{ID: stackTestMeat}
		e.inv[11], e.inv[12] = w.newItem(g.Items[1510]), w.newItem(g.Items[1548])
	})
	cl.take()
	w.Do(func() {
		w.sendInventory(w.players[id])
		w.sendPets(w.players[id])
	})
	msgs := cl.take()
	inv, ok := find[*proto.Inventory](msgs)
	roster, got := find[*proto.Pets](msgs)
	if !ok || !got || len(inv.Items) != 4 || len(roster.Pets) != 2 ||
		inv.Items[0].Flags&64 == 0 || inv.Items[3].Flags&128 == 0 || inv.Items[2].Flags&128 != 0 {
		t.Fatal("missing owner hints")
	}
	stack := inv.Items[0].Guard + ":stack:1:1"
	mp, nutrient := inv.Items[2].Guard, inv.Items[3].Guard
	lock := "battle:" + roster.Pets[standby].FeedGuard
	feed := nutrient + ":egg:1:3:" + roster.Pets[slot].FeedGuard
	w.CheckedItemMove(id, 9, 11, stack)
	w.CheckedItemMove(id, 9, 10, inv.Items[0].Guard+":stack:1:2")
	w.CheckedItemUse(id, 11, 0, mp+":mp:1")
	w.CheckedItemUse(id, 12, slot+1, feed+"-stale")
	w.CheckedItemUse(id, 12, standby+1, feed)
	w.PetState(id, standby, lock)
	w.Do(func() {
		e := w.players[id]
		if e.inv[9] == nil || e.inv[10] == nil || e.inv[11] == nil || e.inv[11].ID != 1510 ||
			e.inv[12] == nil || egg.Egg.Feeds != 3 || e.pets.Battle != -1 {
			t.Error("stale inputs moved or consumed a supply or summoned a resting pet")
		}
		e.pets.Standby = 1 << standby
	})
	w.CheckedItemMove(id, 9, 10, stack)
	w.CheckedItemUse(id, 11, 0, mp+":mp:45")
	w.CheckedItemUse(id, 12, slot+1, feed)
	w.PetState(id, standby, lock+"-stale")
	w.Do(func() {
		e := w.players[id]
		if e.inv[9] != nil || e.inv[10] == nil || e.inv[10].count() != 2 || e.inv[11] != nil ||
			e.char.MP <= 25 || e.inv[12] != nil || egg.Egg.Feeds != 2 || e.pets.Battle != -1 {
			t.Error("expected merge, MP recovery, feeding and stale lock rejection")
		}
	})
	w.PetState(id, standby, lock)
	w.Do(func() {
		if w.players[id].pets.Battle != standby {
			t.Error("expected locked standby in vacant slot")
		}
	})
}
