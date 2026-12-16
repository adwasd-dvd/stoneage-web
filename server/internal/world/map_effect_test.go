package world

import (
	"maps"
	"testing"

	"sa/server/internal/proto"
)

func TestMapEffect(t *testing.T) {
	w, db, g := setup(t)
	a, ac := petOwner(t, w, db, "pumpkin", 20, 40)
	b, bc := petOwner(t, w, db, "watcher", 20, 40)
	c, cc := petOwner(t, w, db, "other", 20, 40)
	id := int(a.ID)
	w.Do(func() {
		w.placeOnFloor(w.players[int(c.ID)], 2000, 40, 40, 0)
		w.placeOnFloor(w.players[int(b.ID)], 1000, 10, 10, 0)
	})
	check := func(client *fakeClient, want int) {
		t.Helper()
		n := 0
		for _, m := range client.take() {
			if fx, ok := m.(*proto.MapEffect); ok {
				n++
				if fx.Animation != want || fx.Effect != 8 || fx.Floor != 1000 {
					t.Errorf("unexpected effect %+v", fx)
				}
			}
		}
		if (want == 0 && n != 0) || (want != 0 && n != 1) {
			t.Fatalf("want %d, received %d effects", want, n)
		}
	}
	for _, tc := range []struct{ id, anim int }{{20671, 101878}, {20672, 101877}, {20764, 101883}} {
		slot := bagSlot(w, id, g.Items[tc.id])
		var guard string
		w.Do(func() {
			it := w.players[id].inv[slot]
			it.Pile = 2
			guard = it.dropGuard()
		})
		w.CheckedItemUse(id, slot, 0, guard+"x")
		w.ItemUse(id, slot, 1)
		check(ac, 0)
		check(bc, 0)
		check(cc, 0)
		for left := 1; left >= 0; left-- {
			w.CheckedItemUse(id, slot, 0, guard)
			check(ac, tc.anim)
			check(bc, tc.anim)
			check(cc, 0)
			w.Do(func() {
				e := w.players[id]
				if w.countItem(e, tc.id) != left {
					t.Errorf("remaining %d", left)
				}
			})
		}
	}
	w.Do(func() { w.placeOnFloor(w.players[int(c.ID)], 1000, 47, 82, 0) })
	check(cc, 0)
	<-w.Leave(id, ac)
	saved, err := db.GetCharacter(t.Context(), a.AccountID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, ac)
	check(ac, 0)
	w.Do(func() {
		for _, item := range []int{20671, 20672, 20764} {
			if w.countItem(w.players[id], item) != 0 {
				t.Error("restored spent item")
			}
		}
	})
}

func TestMapEffectMissingAnimation(t *testing.T) {
	_, _, g := setup(t)
	game := *g
	game.Items = maps.Clone(g.Items)
	def := *g.Items[20764]
	def.Argument = "999999"
	game.Items[def.ID] = &def
	w, db, _ := setupWithGame(t, &game)
	c, cl := petOwner(t, w, db, "invalid-fx", 20, 40)
	id := int(c.ID)
	slot := bagSlot(w, id, &def)
	w.ItemUse(id, slot, 0)
	msgs := cl.take()
	if _, ok := find[*proto.MapEffect](msgs); ok || !chatHas(msgs, "无法播放") {
		t.Error("invalid effect accepted")
	}
	w.Do(func() {
		if w.players[id].inv[slot] == nil {
			t.Error("item consumed")
		}
	})
}
