package world

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func TestPetGiftPools(t *testing.T) {
	w, _, g := setup(t)
	fixes := map[int][]int{20810: {1479, 2547}, 26083: {18039, 18042, 18043}, 26342: {2547}}
	total := 0
	for id, d := range g.Items {
		if d.UseFunc != "ITEM_MysteriousGift" {
			continue
		}
		total++
		want := fixes[id]
		if want == nil {
			fields := strings.Split(d.Argument, "|")
			for _, v := range fields[1:] {
				want = append(want, data.Atoi(v))
			}
		}
		var got []int
		for _, e := range w.petBoxEnemies(d) {
			got = append(got, e.ID)
		}
		if len(got) == 0 || !slices.Equal(got, want) {
			t.Errorf("gift %d: %v, want %v", id, got, want)
		}
	}
	if total != 122 {
		t.Fatalf("checked %d pet gifts", total)
	}
	d := *g.Items[20810]
	if !strings.Contains(invItem(40, w.newItem(&d), &d).Memo, "50%") {
		t.Error("missing odds")
	}
	for _, s := range []string{"2|1479|", "2|1479", "1|0", "1|1479x", "2|1479|999999", "0|1479", "-1|1479", "bad"} {
		d.Argument = s
		if w.residentPetBoxUsable(&d) {
			t.Errorf("accepted %q", s)
		}
	}
	d.Argument = "21" + strings.Repeat("|1479", 19) + "|2547|bad"
	if list := w.petBoxEnemies(&d); len(list) != 20 || list[19].ID != 2547 {
		t.Error("cap or duplicate weights changed")
	}
}

func TestPetGiftClaim(t *testing.T) {
	w, db, g := setup(t)
	for _, box := range []int{20810, 26083, 26342} {
		t.Run(strconv.Itoa(box), func(t *testing.T) {
			c, cl := petOwner(t, w, db, "box"+strconv.Itoa(box), 60, 100)
			id := int(c.ID)
			const slot = 40
			w.Do(func() {
				p := w.players[id]
				def := g.Items[box]
				p.inv[slot] = w.newItem(def)
				original := p.inv[slot]
				invalid := *def
				invalid.Argument = "2|1479|"
				w.mysteriousGift(p, slot, &invalid)
				if p.inv[slot] != original || p.pets.free() != 0 {
					t.Error("invalid pool changed state")
					return
				}
				for i := range p.pets.Pets {
					p.pets.Pets[i] = w.petFromEnemy(g.Battle.Enemies[1479])
				}
				w.itemUse(p, slot, 0)
				if p.inv[slot] != original {
					t.Error("full pet bag consumed gift")
					return
				}
				p.pets.Pets[0] = nil
				seen := map[int]bool{}
				for range 48 {
					p.inv[slot] = w.newItem(def)
					p.pets.Pets[0] = nil
					w.itemUse(p, slot, 0)
					pet := p.pets.Pets[0]
					if pet == nil || pet.Level != 1 || p.inv[slot] != nil || box != 26083 && pet.Owner != c.ID {
						t.Errorf("invalid claim %d", box)
						return
					}
					seen[pet.TempNo] = true
					if len(seen) == len(w.petBoxEnemies(def)) {
						break
					}
				}
				for _, e := range w.petBoxEnemies(def) {
					if !seen[e.TempNo] {
						t.Errorf("missing template %d", e.TempNo)
					}
				}
			})
			<-w.Leave(id, cl)
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			pet := parsePets(row.Pets).Pets[0]
			if pet == nil || pet.Level != 1 || box != 26083 && pet.Owner != c.ID || parseInventory(row.Items)[slot] != nil {
				t.Error("gift or owner did not persist")
			}
		})
	}
}
