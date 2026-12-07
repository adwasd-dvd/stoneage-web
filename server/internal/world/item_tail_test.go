package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestCompactItemTailInWorld(t *testing.T) {
	w, db, g := setup(t)
	const meat, logoutItem, vanishItem, keptItem = 2971, 26345, 18902, 1
	for _, id := range []int{meat, logoutItem, vanishItem, keptItem} {
		if g.Items[id] == nil {
			t.Skipf("item %d is absent from this data pack", id)
		}
	}
	admin := newChar(t, db, "itemtailadmin", 1000, 47, 82)
	sender := &gmClient{account: "itemtailadmin"}
	recipient, _ := petOwner(t, w, db, "itemtailreceiver", 20, 80)
	w.GMs = map[string]bool{"itemtailadmin": true}
	w.Enter(admin, sender)
	a, r := int(admin.ID), int(recipient.ID)
	ps := givePet(t, w, a, petEnemy(t, g, 1), 1)
	bagSlot := func(e *entity, id int) int {
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if it := e.inv[i]; it != nil && it.ID == id {
				return i
			}
		}
		return -1
	}
	w.GmCommand(a, "/item 2971")
	var mailSlot int
	w.Do(func() {
		e, rx := w.players[a], w.players[r]
		e.book[0], rx.book[0] = &addressEntry{ID: recipient.ID, Name: recipient.Name}, &addressEntry{ID: admin.ID, Name: admin.Name}
		e.pets.Pets[ps].Dex = 30000 // Eliminate the flight delay so the test observes a delivered item.
		if mailSlot = bagSlot(e, meat); mailSlot < 0 {
			t.Fatal("GM acquisition did not create the compact-table item")
		}
	})
	w.PetMail(a, 0, ps, mailSlot, "compact item")
	for start := time.Now(); ; {
		delivered := false
		w.Do(func() { delivered = bagSlot(w.players[r], meat) >= 0 })
		if delivered {
			break
		}
		if time.Since(start) >= 2*time.Second {
			t.Fatal("the compact-table pet-mail flag did not allow item delivery")
		}
		time.Sleep(time.Millisecond)
	}
	w.GmCommand(a, "/item 2971 2")
	w.Do(func() {
		e := w.players[a]
		var slots []int
		for s, it := range e.inv {
			if it != nil && it.ID == meat {
				slots = append(slots, s)
			}
		}
		if len(slots) != 2 {
			t.Fatalf("expected two compact-table ingredients, got %v", slots)
		}
		ingredients := g.Items[meat].Ings
		if len(ingredients) != 1 || ingredients[0].Name != "肉" || ingredients[0].Value != 10 {
			t.Fatalf("the cooking ingredients were not recovered: %+v", ingredients)
		}
		if got := w.petMerge(e, e.pets.Pets[ps], slots); got != 1 {
			t.Fatalf("cooking the recovered ingredients did not produce an item: %d", got)
		}
	})
	w.GmCommand(a, "/item 18902")
	w.GmCommand(a, "/item 26345")
	w.GmCommand(a, "/item 1")
	var dropSlot int
	w.Do(func() {
		e := w.players[a]
		dropSlot = bagSlot(e, vanishItem)
		if dropSlot < 0 || bagSlot(e, logoutItem) < 0 || bagSlot(e, keptItem) < 0 {
			t.Fatal("missing an inventory fixture")
		}
	})
	w.ItemDrop(a, dropSlot)
	w.Do(func() {
		e := w.players[a]
		if e.inv[dropSlot] != nil {
			t.Fatal("discarded compact-table item was not removed")
		}
		for _, o := range w.floors[e.floor] {
			if o.ground != nil && o.ground.item != nil && o.ground.item.ID == vanishItem {
				t.Fatal("the discard-vanish item could still be picked up")
			}
		}
	})
	w.Leave(a, sender)
	flushSaves(w)
	current, err := db.GetCharacter(t.Context(), admin.AccountID, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundKept := false
	for _, it := range parseInventory(current.Items) {
		if it != nil && it.ID == logoutItem {
			t.Fatal("the compact-table logout item remained in the saved inventory")
		}
		if it != nil && it.ID == keptItem {
			foundKept = true
		}
	}
	if !foundKept {
		t.Fatal("ordinary inventory was lost alongside the logout item")
	}
}
