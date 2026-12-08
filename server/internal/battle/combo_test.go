package battle

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/data"
)

func TestAutoAttackTargetPrefersLivingVisibleFrontRow(t *testing.T) {
	b := New(rand.New(rand.NewPCG(1, 2)))
	back := &Fighter{Slot: 10, HP: 1, MaxHP: 100}
	front := &Fighter{Slot: 15, HP: 25, MaxHP: 100}
	hidden := &Fighter{Slot: 16, HP: 2, MaxHP: 60, hidden: true}
	for _, f := range []*Fighter{back, front, hidden} {
		b.Add(f)
	}
	if got := b.AutoAttackTarget(0); got != front.Slot {
		t.Fatalf("front row target = %d, want %d", got, front.Slot)
	}
	front.HP = 0
	if got := b.AutoAttackTarget(0); got != back.Slot {
		t.Fatalf("after knockout target = %d, want %d", got, back.Slot)
	}
	back.HP = 0
	if got := b.AutoAttackTarget(0); got != -1 {
		t.Fatalf("an unseen foe was selected: %d", got)
	}
}

func TestCombinedKnockoutAwardsOnlyActualParticipantsBonus(t *testing.T) {
	for seed := uint64(1); seed <= 32; seed++ {
		b := New(rand.New(rand.NewPCG(seed, 42)))
		b.ShareExp = true
		first := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 125, Quick: 500}
		second := &Fighter{Slot: 1, Player: true, Level: 30, HP: 100, MaxHP: 100, Atk: 125, Quick: 200}
		pet := &Fighter{Slot: 5, Pet: true, Level: 20, HP: 100, MaxHP: 100, Loyalty: 100}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5, MaxHP: 300, Exp: 150, Tactics: "gu:1"}
		for _, f := range []*Fighter{first, second, pet, foe} {
			b.Add(f)
		}
		events := b.Resolve(map[int]Command{
			0: {Kind: Attack, Target: foe.Slot},
			1: {Kind: Attack, Target: foe.Slot},
			5: {Kind: Guard},
		})
		if len(events) == 0 || events[0].Skill != "合击" {
			continue
		}
		if len(events) != 2 || events[0].Actor != 0 || events[0].Dead ||
			events[1].Actor != 1 || !events[1].Dead || events[1].Skill != "合击" {
			t.Fatalf("both strikes must land before the knockout: %+v", events)
		}
		if first.SharedExp != 300 || second.SharedExp != 200 || pet.SharedExp != 150 {
			t.Fatalf("experience: first %d, second %d, non-participant pet %d",
				first.SharedExp, second.SharedExp, pet.SharedExp)
		}
		return
	}
	t.Fatal("none of the seeded rounds formed a combo")
}

func TestCombinedKnockoutWithoutSharingRewardsOnlyParticipants(t *testing.T) {
	for seed := uint64(1); seed <= 32; seed++ {
		b := New(rand.New(rand.NewPCG(seed, 42)))
		first := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Atk: 125, Quick: 500,
			Ride: &Mount{HP: 100, MaxHP: 100, Level: 30}}
		second := &Fighter{Slot: 1, Player: true, Level: 20, HP: 100, MaxHP: 100, Quick: 100}
		pet := &Fighter{Slot: 6, Pet: true, Level: 25, HP: 100, MaxHP: 100, Atk: 125, Quick: 300, Loyalty: 100}
		foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 5, MaxHP: 300, Exp: 150, Tactics: "gu:1"}
		for _, f := range []*Fighter{first, second, pet, foe} {
			b.Add(f)
		}
		events := b.Resolve(map[int]Command{
			0: {Kind: Attack, Target: foe.Slot},
			1: {Kind: Guard},
			6: {Kind: Attack, Target: foe.Slot},
		})
		if len(events) == 0 || events[0].Skill != "合击" {
			continue
		}
		b.settleActionRewards(nil, []*Fighter{first, pet}) // a repeated settlement must not add a second award
		if foe.HP > 0 || first.SharedExp != 150 || first.Ride.SharedExp != 60 || second.SharedExp != 0 ||
			pet.SharedExp != 150 || pet.AIDelta != AIFixPetWin {
			t.Fatalf("player=%d mount=%d bystander=%d pet=%d pet loyalty=%d: %+v",
				first.SharedExp, first.Ride.SharedExp, second.SharedExp, pet.SharedExp, pet.AIDelta, events)
		}
		return
	}
	t.Fatal("none of the seeded rounds formed a combo")
}

func TestSingleAttackerMultiHitIsNotGroupCombo(t *testing.T) {
	b := New(rand.New(rand.NewPCG(2, 42)))
	b.ShareExp = true
	player := &Fighter{Slot: 0, Player: true, Level: 20, HP: 100, MaxHP: 100, Quick: 100}
	pet := &Fighter{Slot: 5, Pet: true, Level: 20, HP: 100, MaxHP: 100, Loyalty: 100, Atk: 40, Quick: 500}
	foe := &Fighter{Slot: EnemySlot(0), Level: 20, HP: 6, MaxHP: 100, Exp: 100, Tactics: "gu:1"}
	for _, f := range []*Fighter{player, pet, foe} {
		b.Add(f)
	}
	skill := &data.Skill{Name: "三段", Func: "PETSKILL_ContinuationAttack", Option: "3"}
	events := b.Resolve(map[int]Command{0: {Kind: Guard}, 5: {Kind: Attack, Target: foe.Slot, Skill: skill}})
	if foe.HP != 0 || player.SharedExp != 100 || pet.SharedExp != 100 {
		t.Fatalf("ordinary multi-hit XP: character=%d pet=%d events=%+v", player.SharedExp, pet.SharedExp, events)
	}
	attempts := 0
	for _, e := range events {
		if e.Actor == pet.Slot && e.Kind == Attack {
			attempts++
			if e.Skill == "合击" {
				t.Fatal("one attacker's multi-hit animation is not a group combo")
			}
		}
	}
	if attempts < 2 {
		t.Fatalf("expected multiple attacks from one fighter, got %d", attempts)
	}
}
