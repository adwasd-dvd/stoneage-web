package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestCombinedPetGroup(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set STONEAGE_TEST_DATA")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []int{0, 1} {
		b := New(rnd(6))
		b.Magics, b.AttMagics = book.Magics, book.AttMagics
		for _, slot := range []int{0, 5, 10, 15} {
			b.Add(&Fighter{Slot: slot, HP: 500, MaxHP: 1000, Pet: slot%10 == 5, Player: slot%10 == 0})
		}
		pet := b.F[10*side+5]
		other := (1 - side) * 10
		for _, tc := range []struct{ id, click, want int }{
			{629, other, 21 - side}, {630, other + 5, 21 - side}, {658, 21 - side, 21 - side},
			{637, pet.Slot, 20 + side}, {646, pet.Slot, 20 + side}, {648, 20 + side, 20 + side},
			{654, other, 22}, {669, other, 22}, {682, other, 22}, {688, other, 22}, {689, other, 22},
			{632, other, other}, {655, pet.Slot, pet.Slot},
		} {
			s := book.Skills[tc.id]
			if s == nil {
				t.Fatal(tc.id)
			}
			c, ok := b.skillMagic(pet, s, tc.click)
			if !ok || c.Target != tc.want {
				t.Errorf("skill %d side %d got %d want %d", tc.id, side, c.Target, tc.want)
				continue
			}
			if tc.id == 629 || tc.id == 630 || tc.id == 658 {
				var ev []Event
				b.castMagic(pet, c, &ev)
				if len(ev) != 2 || ev[0].Target+ev[1].Target != 2*other+5 {
					t.Errorf("skill %d events %+v", tc.id, ev)
				}
			}
		}
		if _, ok := b.skillMagic(pet, book.Skills[802], other); ok {
			t.Fatal("missing combined pool produced a spell")
		}
		for _, target := range []int{21 - side, other} {
			for _, slot := range []int{0, 5, 10, 15} {
				b.F[slot].HP = 500
			}
			seen := false
			for i := 0; i < 100; i++ {
				c, ok := b.skillMagic(pet, book.Skills[627], target)
				if !ok {
					t.Fatal("627 missing spell")
				}
				if c.Target != 21-side {
					t.Fatalf("627 magic %d side %d got target %d want %d", c.Magic.ID, side, c.Target, 21-side)
				}
				if c.Magic.ID != 21 {
					continue
				}
				var ev []Event
				b.castMagic(pet, c, &ev)
				if len(ev) != 2 || b.F[other].HP <= 500 || b.F[other+5].HP <= 500 || pet.HP != 500 || b.F[side*10].HP != 500 {
					t.Fatalf("627 healed wrong side: %+v", ev)
				}
				seen = true
				break
			}
			if !seen {
				t.Fatal("missing recovery draw")
			}
		}
	}
}
