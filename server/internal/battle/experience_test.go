package battle

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/data"
)

func TestSharedExperienceExcludesProfessionChargingUntilRelease(t *testing.T) {
	for _, spell := range []struct {
		name                string
		id, target, release int
	}{
		{"fire_spear", 13, EnemySlot(4), 2},
		{"doom", 3, 21, 3},
	} {
		t.Run(spell.name, func(t *testing.T) {
			b := New(rand.New(rand.NewPCG(48, 13)))
			b.ShareExp = true
			killer := player(0)
			killer.Level, killer.Quick, killer.Atk = 20, 500, 180
			killer.AttackMin, killer.AttackMax = 1, 1
			caster := player(1)
			caster.Level, caster.Quick = 20, 35
			caster.Ride = &Mount{Level: 20, HP: 1000}
			slow := player(2)
			slow.Level, slow.Quick, slow.Atk = 20, 1, 20000
			slow.AttackMin, slow.AttackMax = 1, 1
			b.Add(killer)
			b.Add(caster)
			b.Add(slow)
			// The deployed pet has its own eligibility. Only the mount's
			// share depends on the charging rider.
			pet := &Fighter{Slot: 6, Pet: true, Level: 20, HP: 1000, MaxHP: 1000, Loyalty: 100}
			b.Add(pet)
			b.Add(&Fighter{Slot: EnemySlot(4), Level: 20, HP: 10000, MaxHP: 10000, Exp: 100, Tactics: "gu:1"})
			cmd := Command{Kind: Profession, Target: spell.target, ProfessionRank: 1,
				ProfessionSkill: &data.ProfessionSkill{ID: spell.id, Name: spell.name}}
			total := 0
			for round := 1; round <= spell.release+1; round++ {
				slot := EnemySlot(round - 1)
				b.Add(&Fighter{Slot: slot, Level: 20, HP: 1, MaxHP: 100, Exp: 100, Tactics: "gu:1"})
				cmds := map[int]Command{0: {Kind: Attack, Target: slot}}
				if round == 1 {
					cmds[1] = cmd
				}
				if round == spell.release {
					afterRelease := EnemySlot(6)
					b.Add(&Fighter{Slot: afterRelease, Level: 20, HP: 500, MaxHP: 500, Exp: 100, Tactics: "gu:1"})
					cmds[2] = Command{Kind: Attack, Target: afterRelease}
					total += 100
				}
				events := b.Resolve(cmds)
				total += 100
				want, wantMount := 0, 0
				if round == spell.release {
					want, wantMount = 100, 60
				} else if round > spell.release {
					want, wantMount = 200, 120
				}
				if killer.SharedExp != total || pet.SharedExp != total || caster.SharedExp != want || caster.Ride.SharedExp != wantMount {
					t.Fatalf("round %d: killer=%d pet=%d caster=%d mount=%d; want %d/%d/%d/%d events=%+v", round,
						killer.SharedExp, pet.SharedExp, caster.SharedExp, caster.Ride.SharedExp, total, total, want, wantMount, events)
				}
			}
		})
	}
}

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
