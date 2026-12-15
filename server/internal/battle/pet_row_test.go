package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

// The 8.5 W command sends a row number, even when the caster is on the second side.
// Test the real status callback, independently of the roll or any resistance effect.
func TestPetBarrierRowTargets(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set STONEAGE_TEST_DATA")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, caster := range []int{5, 15} {
		for row, number := range []int{26, 25, 23, 24} {
			b := New(rnd(2))
			for i := 0; i < Slots; i++ {
				f := &Fighter{Slot: i, HP: 100, MaxHP: 100, Pet: i%10 >= 5}
				b.Add(f)
				switch i % 5 {
				case 2:
					f.HP = 0
				case 3:
					f.Escaped = true
				case 4:
					f.hidden = true
				}
			}
			pet := b.F[caster]
			for _, id := range []int{644, 645} {
				s := book.Skills[id]
				if s == nil || s.Func != "PETSKILL_Barrier" || id == 644 && s.Target != 11 || id == 645 && s.Target != 8 {
					t.Fatalf("fixture %d", id)
				}
				cmd := b.setup(pet, Command{Kind: Attack, Skill: s, Target: number})
				if cmd.Kind != Magic || cmd.Target != number {
					t.Fatalf("skill %d lost row %d", id, number)
				}
				if id == 645 {
					var ev []Event
					b.act(pet, cmd, &ev)
					if len(ev) != 2 || ev[0].Target != row*5 || ev[1].Target != row*5+1 {
						t.Fatalf("caster %d row %d: %+v", caster, number, ev)
					}
				}
			}
		}
	}
}
