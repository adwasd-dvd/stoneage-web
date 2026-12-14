package world

import (
	"fmt"
	"sa/server/internal/data"
	"strings"
	"testing"
)

func TestPackMount(t *testing.T) {
	w, db, g := setup(t)
	for _, x := range []struct{ box, ring, book, pet, code, first, last int }{
		{26071, 26075, 25035, 105956, 56, 105957, 105961},
		{26072, 26076, 25039, 105962, 55, 105963, 105969},
		{26073, 26077, 25036, 105970, 57, 105971, 105975},
		{26074, 26078, 25041, 105976, 62, 105977, 105978},
		{26080, 26079, 25025, 105998, 40, 105999, 105999},
	} {
		c, cl := petOwner(t, w, db, fmt.Sprint("rider", x.box), 100, 100)
		id := int(c.ID)
		w.ItemUse(id, bagSlot(w, id, g.Items[x.box]), 0)
		use := func(item int) {
			slot := -1
			w.Do(func() {
				for i, it := range w.players[id].inv {
					if it != nil && it.ID == item {
						slot = i
					}
				}
			})
			if slot < data.EquipSlots {
				t.Fatal("missing reward", item)
			}
			w.ItemUse(id, slot, 0)
		}
		use(x.ring)
		w.Do(func() {
			e := w.players[id]
			p := e.pets.Pets[0]
			if p == nil || w.petSprite(p) != x.pet {
				t.Errorf("wrong pet %d", x.box)
				return
			}
			p.VariableAI = 10000
			if !strings.Contains(w.rideInfo(e, p), "骑乘书") {
				t.Errorf("missing book hint %d", x.box)
			}
		})
		w.PetRide(id, 0)
		w.Do(func() {
			if w.players[id].pets.Ride != -1 {
				t.Error("rode without book", x.box)
			}
		})
		use(x.book)
		relog := func() {
			<-w.Leave(id, cl)
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
		}
		relog()
		w.Do(func() {
			e := w.players[id]
			p := e.pets.Pets[0]
			if p == nil || w.petSprite(p) != x.pet || w.rideInfo(e, p) != "ok" || w.countItem(e, x.book) != 0 || w.countItem(e, x.ring) != 0 {
				t.Errorf("learning/relog %d", x.box)
			}
		})
		w.PetRide(id, 0)
		check := func() {
			w.Do(func() {
				e := w.players[id]
				if e.pets.Ride != 0 || e.sprite != x.first || w.mount(e) == nil {
					t.Errorf("mount %d slot %d sprite %d", x.box, e.pets.Ride, e.sprite)
				}
			})
		}
		check()
		relog()
		check()
		w.PetRide(id, -1)
		w.Do(func() {
			e := w.players[id]
			if e.pets.Ride != -1 || e.sprite != e.char.Sprite {
				t.Errorf("dismount %d", x.box)
			}
		})
		seen := map[int]bool{}
		for _, base := range []int{100000, 100020, 100040, 100060, 100080, 100100, 100120, 100140, 100160, 100180, 100200, 100220, 100400, 100700, 100810} {
			for _, code := range []int{x.code, x.code - 32, x.code + 32, x.code ^ 1} {
				var bits [3]uint32
				bits[code/32] = 1 << (code % 32)
				sprite := g.Ride.Sprite(base, base, x.pet, bits)
				if code != x.code {
					if sprite != 0 {
						t.Error("wrong certificate", x.box, code)
					}
					continue
				}
				if sprite < x.first || sprite > x.last {
					t.Errorf("wrong sprite %d for %d on %d", sprite, base, x.pet)
				}
				seen[sprite] = true
			}
		}
		if len(seen) != x.last-x.first+1 {
			t.Error("missing rider variant", x.box)
		}
	}
}
