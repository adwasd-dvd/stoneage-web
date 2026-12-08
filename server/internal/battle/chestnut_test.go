package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeChestnutAttack(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set original game data directory")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{614, 647} {
		skill := book.Skills[id]
		if skill == nil || skill.Func != "PETSKILL_AttackShoot" || skill.Option != "6|8" {
			t.Fatalf("missing original Chestnut Attack skill %d", id)
		}
	}
	skill := book.Skills[614]
	for _, tc := range []struct {
		name        string
		loyalty, hp int
		boost       bool
	}{
		{name: "ordinary shots", loyalty: 99, hp: 100},
		{name: "full loyalty rare eight", loyalty: 100, hp: 100, boost: true},
		{name: "full loyalty low HP eight", loyalty: 100, hp: 19, boost: true},
		{name: "20 HP does not trigger the low HP bonus", loyalty: 100, hp: 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seed uint64
			var expected *Battle
			for seed = 1; seed <= 5000; seed++ {
				expected = New(rnd(seed))
				if expected.randi(6, 8) != 7 {
					continue
				}
				if tc.loyalty < 100 {
					break
				}
				full := expected.randi(1, 300) == 300
				if tc.hp == 100 && full || tc.hp <= 20 && !full && expected.randi(1, 50) == 50 {
					break
				}
			}
			if seed > 5000 {
				t.Fatal("missing deterministic RNG fixture")
			}
			// At 20 HP the engine must not consume a low-HP bonus roll.
			if tc.hp == 20 {
				expected = New(rnd(seed))
				expected.randi(6, 8)
				expected.randi(1, 300)
			}
			wantShots := 7
			if tc.boost {
				wantShots = 8
			}
			wantSlots := []int{19}
			candidates := []int{10, 11}
			expected.randi(0, 1) // Preselected slot zero is replaced by the chosen target.
			for range wantShots - 1 {
				wantSlots = append(wantSlots, candidates[expected.randi(0, 1)])
			}
			b := New(rnd(seed))
			attacker := &Fighter{Slot: 5, Pet: true, Level: 50, Atk: 200, Quick: 1, HP: tc.hp, MaxHP: 100, Loyalty: tc.loyalty, Weapon: -1}
			b.Add(attacker)
			for _, slot := range []int{10, 11, 19} {
				b.Add(&Fighter{Slot: slot, Level: 50, Def: 40, Quick: 1, HP: 1500, MaxHP: 1500})
			}
			command := b.setup(attacker, Command{Kind: Attack, Target: 19, Skill: skill})
			if command.chestnutShots != wantShots || attacker.com != skillCom {
				t.Fatalf("unexpected charged shot count: %+v", command)
			}
			var events []Event
			b.skillAttack(attacker, command, &events)
			if len(events) != wantShots || attacker.Weapon != -1 {
				t.Fatalf("incorrect Chestnut attack: %+v", events)
			}
			for i, hit := range events {
				if hit.Target != wantSlots[i] || hit.Shoot != 1 || hit.Combo != (i < wantShots-1) ||
					hit.Damage < 1 || hit.Damage > 50 {
					t.Fatalf("shot %d should use slot %d and split damage: %+v", i+1, wantSlots[i], hit)
				}
			}
		})
	}

	t.Run("sole target cannot be drawn from the random list", func(t *testing.T) {
		b := New(rnd(34))
		attacker := &Fighter{Slot: 5, Pet: true, Level: 50, Atk: 200, Quick: 1, HP: 100, MaxHP: 100}
		target := &Fighter{Slot: 19, Level: 50, Def: 40, Quick: 1, HP: 1500, MaxHP: 1500}
		b.Add(attacker)
		b.Add(target)
		command := b.setup(attacker, Command{Kind: Attack, Target: target.Slot, Skill: skill})
		var events []Event
		b.skillAttack(attacker, command, &events)
		if len(events) != command.chestnutShots {
			t.Fatalf("a valid selected slot 19 must still be hit by the full volley: %+v", events)
		}
		for _, hit := range events {
			if hit.Target != target.Slot || hit.Shoot != 1 {
				t.Fatalf("incorrect target for a lone opponent: %+v", hit)
			}
		}
	})
}
