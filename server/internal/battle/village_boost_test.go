package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestVillageDuckTargetAndExpiry(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("needs battle data")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	skill := book.Skills[595]
	if skill == nil || skill.Target != data.MagicTargetMyself {
		t.Fatal(skill)
	}
	b, pet := skillBattle(8, bigFoe(10))
	for _, target := range []int{0, 10, -1} {
		events := petUse(b, skill, target)
		if pet.skillDuck != 0 {
			t.Fatalf("wrong target %d activated dodge: %d", target, pet.skillDuck)
		}
		for _, ev := range events {
			if ev.Actor == pet.Slot && (ev.Kind == StatChange || ev.Result == MagicHit) {
				t.Fatal(ev)
			}
		}
	}
	for _, step := range []struct {
		cast         bool
		turns, delta int
	}{{true, 3, 60}, {true, 2, 0}, {false, 1, 0}, {false, 0, -60}, {true, 3, 60}} {
		var events []Event
		if step.cast {
			events = petUse(b, skill, pet.Slot)
		} else {
			events = petUse(b, nil, 10)
		}
		count := 0
		for _, ev := range events {
			if ev.Actor != pet.Slot {
				continue
			}
			if ev.Kind == StatChange {
				count++
				if ev.Target != pet.Slot || ev.Stat != 37 || ev.StatVal != step.delta {
					t.Fatal(step, ev)
				}
			}
		}
		if pet.skillDuck != step.turns || step.delta != 0 && count != 1 || step.delta == 0 && count != 0 {
			t.Fatal(step, pet.skillDuck, events)
		}
	}
}
