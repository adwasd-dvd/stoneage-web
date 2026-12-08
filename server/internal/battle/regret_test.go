package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestRegretNativeDefenseAndFollowUp(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{640, 789} {
		skill := book.Skills[id]
		if skill == nil || skill.Func != "PETSKILL_Regret" {
			t.Fatalf("missing native Regret skill %d", id)
		}
		run := func(ownerGuards bool, quick int, absorb bool) []Event {
			b := New(rnd(41))
			attacker := &Fighter{Slot: 5, Pet: true, Loyalty: 100, Level: 50, Atk: 200, Def: 100, Quick: quick, HP: 1000, MaxHP: 1000}
			attacker.NeglectGuard = 50
			owner := &Fighter{Slot: 10, Player: true, Level: 50, Def: 80, Quick: 1, HP: 1000, MaxHP: 1000,
				Ride: &Mount{HP: 1000, MaxHP: 1000, Def: 300}}
			target := &Fighter{Slot: 15, Pet: true, Loyalty: 100, Level: 50, Def: 50, Quick: 1, HP: 1000, MaxHP: 1000}
			for _, f := range []*Fighter{attacker, owner, target} {
				b.Add(f)
			}
			owner.Def, target.Def = 150, 170
			owner.guard = ownerGuards
			if absorb {
				owner.Absorb = 1
				owner.HP = 500
			} else {
				owner.status[StStone] = 2
			}
			target.status[StStone] = 2
			command := b.setup(attacker, Command{Kind: Attack, Target: target.Slot, Skill: skill})
			var events []Event
			b.skillAttack(attacker, command, &events)
			return events
		}
		open, guarded := run(false, 1, false), run(true, 1, false)
		for _, events := range [][]Event{open, guarded} {
			if len(events) != 2 || events[0].Target != 15 || events[1].Target != 10 {
				t.Fatalf("skill %d did not hit the pet and owner: %+v", id, events)
			}
			// GMSV uses fixed defense 50 and 80, halves them through the
			// equipment ignore-defense term, then rolls with attack 260.
			// The defender's current work defense is used only for any
			// additional critical damage. The owner then takes 80%.
			for i, hit := range events {
				damage := hit.Damage
				def, extra := 25, 85
				if i == 1 {
					def, extra = 40, 75
				}
				if hit.Result != Critical {
					extra = 0
				}
				low, high := (2*(260-def)-17)*70/100+extra, (2*(260-def)+17)*70/100+extra
				if i == 1 {
					low, high = low*8/10, high*8/10
					damage += hit.PetDamage - 1 // Remove the native rider split's extra point.
				}
				if damage < low || damage > high || hit.Guarded {
					t.Errorf("skill %d hit %d dealt %d, range %d–%d, guarded=%t", id, i, damage, low, high, hit.Guarded)
				}
			}
		}
		if guarded[1].Damage != open[1].Damage {
			t.Errorf("skill %d owner's guard changed follow-up damage from %d to %d", id, open[1].Damage, guarded[1].Damage)
		}
		critical := run(true, 2400, false)
		if len(critical) != 2 || critical[1].Result != Critical {
			t.Fatalf("skill %d missed the owner's forced critical case: %+v", id, critical)
		}
		followUp := critical[1].Damage + critical[1].PetDamage - 1
		if followUp < 296 || followUp > 315 {
			t.Errorf("skill %d critical follow-up dealt %d, want 296–315", id, followUp)
		}
		absorbed := run(false, 1, true)
		if len(absorbed) != 2 || absorbed[1].Result != Absorbed ||
			absorbed[1].Damage < 296 || absorbed[1].Damage > 319 || absorbed[1].HP != 500+absorbed[1].Damage {
			t.Errorf("skill %d existing absorption must use unscaled damage: %+v", id, absorbed)
		}
	}
}
