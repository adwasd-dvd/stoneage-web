package battle

import "testing"

func TestOwnerFlightWithdrawsPetBeforeItsAction(t *testing.T) {
	for _, tc := range []struct {
		name       string
		hp, maxHP  int
		wantFlight bool
	}{
		{"defeated", 1, 1000, false},
		{"flown", 1, 10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(3))
			b.EndWithoutPlayers = true
			owner, ally, companion, enemy := player(0), player(1), pet(5, 100), foe(15)
			owner.HP, owner.MaxHP, owner.Def = tc.hp, tc.maxHP, 0
			ally.HP, ally.MaxHP = 300, 300
			companion.Quick = 100
			enemy.HP, enemy.MaxHP, enemy.Atk, enemy.Quick = 900, 900, 350, 300
			enemy.Tactics = "at:1;2;3"
			for _, f := range []*Fighter{owner, ally, companion, enemy} {
				b.Add(f)
			}
			events := b.Resolve(map[int]Command{0: {Kind: None}, 1: {Kind: Guard}, 5: {Kind: Attack, Target: 15}})
			if owner.HP != 0 || owner.Flown != tc.wantFlight {
				t.Fatalf("unexpected outcome for owner: HP=%d flown=%t events=%+v", owner.HP, owner.Flown, events)
			}
			var attacked bool
			withdrawals := 0
			for _, event := range events {
				if event.Actor != companion.Slot {
					continue
				}
				attacked = attacked || event.Kind == Attack
				if event.Kind == Flee && event.Result == WithdrawnForFlight {
					withdrawals++
				}
			}
			if attacked == tc.wantFlight || companion.Escaped != tc.wantFlight ||
				companion.OwnerFlown != tc.wantFlight || (withdrawals == 1) != tc.wantFlight {
				t.Errorf("owner flown=%t, pet attacked=%t escaped=%t, withdrawals=%d",
					tc.wantFlight, attacked, companion.Escaped, withdrawals)
			}
		})
	}
}
