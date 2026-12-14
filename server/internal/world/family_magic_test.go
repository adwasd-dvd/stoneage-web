package world

import (
	"testing"

	"sa/server/internal/proto"
)

func TestFamilyRecoveryMagicInventory(t *testing.T) {
	w, db, game := setup(t)
	leader, _ := petOwner(t, w, db, "折扣族长", 30, 60)
	member, client := petOwner(t, w, db, "折扣成员", 10, 60)
	l, m := int(leader.ID), int(member.ID)
	givePet(t, w, l, petEnemy(t, game, 1), 5)
	w.Do(func() {
		w.players[l].char.Gold = 25000
		w.players[l].setEventDone(4)
		e := w.players[m]
		e.inv[0] = w.newItem(game.Items[2997])
		e.inv[0].Magic = &[2]int{10, 8}
		client.take()
		w.sendInventory(e)
	})
	key := ""
	check := func(mp int) {
		t.Helper()
		inv, ok := findLast[*proto.Inventory](client.take())
		if !ok {
			t.Fatalf("missing inventory for MP %d", mp)
		}
		for _, it := range inv.Items {
			if it.Slot != 0 {
				continue
			}
			if it.MagicMp != mp || it.FieldSpiritKey == "" || key != "" && it.FieldSpiritKey != key {
				t.Fatalf("MP=%d want %d or selection changed", it.MagicMp, mp)
			}
			key = it.FieldSpiritKey
			return
		}
		t.Fatal("missing equipped magic")
	}
	check(8)
	w.Family(l, "A|折扣家族|0|0|主旨|0")
	w.Family(m, "J|0|1|折扣家族|0")
	check(5)
	w.Family(l, "M|折扣成员|1|1")
	if _, ok := find[*proto.Inventory](client.take()); ok {
		t.Fatal("unchanged family price refreshed inventory")
	}
	w.Family(l, "M|折扣成员|1|-1")
	check(8)
}
