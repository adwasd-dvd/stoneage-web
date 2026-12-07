package battle

import (
	"math/rand/v2"
	"testing"
)

func TestSharedExperienceUsesEligibilityAtEachDefeat(t *testing.T) {
	b := New(rand.New(rand.NewPCG(1, 2)))
	b.ShareExp = true
	killer := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 180, Quick: 500}
	mounted := &Fighter{Slot: 1, Player: true, Level: 30, HP: 100, MaxHP: 100, Ride: &Mount{Level: 36, HP: 100}}
	late := &Fighter{Slot: 2, Player: true, Level: 20, HP: 100, MaxHP: 100}
	pet := &Fighter{Slot: 5, Pet: true, Level: 26, HP: 100, MaxHP: 100, Loyalty: 100}
	pet.status[StStone] = 6
	first := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 1, MaxHP: 100, Exp: 150, Tactics: "gu:1"}
	second := &Fighter{Slot: EnemySlot(1), Level: 20, HP: 1, MaxHP: 100, Exp: 150, Tactics: "gu:1"}
	for _, f := range []*Fighter{killer, mounted, late, pet, first, second} {
		b.Add(f)
	}
	killer.AttackMin, killer.AttackMax = 1, 1
	b.Resolve(map[int]Command{0: {Kind: Attack, Target: first.Slot}}, late.Slot)
	if killer.SharedExp != 150 || mounted.SharedExp != 100 || mounted.Ride.SharedExp != 24 ||
		late.SharedExp != 0 || pet.SharedExp != 0 {
		t.Fatalf("first kill: character=%d teammate=%d mount=%d pending=%d petrified=%d",
			killer.SharedExp, mounted.SharedExp, mounted.Ride.SharedExp, late.SharedExp, pet.SharedExp)
	}

	pet.status[StStone] = 0
	mounted.Ride.Fell = true
	b.Resolve(map[int]Command{0: {Kind: Attack, Target: second.Slot}})
	if killer.SharedExp != 300 || mounted.SharedExp != 200 || mounted.Ride.SharedExp != 24 ||
		late.SharedExp != 150 || pet.SharedExp != 140 {
		t.Fatalf("second kill: character=%d teammate=%d mount=%d arrived=%d pet=%d",
			killer.SharedExp, mounted.SharedExp, mounted.Ride.SharedExp, late.SharedExp, pet.SharedExp)
	}
}
