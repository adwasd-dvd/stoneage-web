package battle

import (
	"slices"
	"testing"

	"sa/server/internal/data"
)

func TestProfessionChaosNativeStrikesAndWorkingAttack(t *testing.T) {
	skill := data.ProfessionSkill{ID: 42, Name: "混乱攻击", Use: 1, MP: 28, ReadySprite: 101684}
	for _, tc := range []struct{ proficiency, hits int }{{100, 3}, {5100, 4}, {10000, 5}} {
		b := New(rnd(17))
		a := &Fighter{Slot: 0, Player: true, Level: 1, HP: 500, Atk: 1000, Weapon: data.ItemSpear, MP: 2}
		target := &Fighter{Slot: 10, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
		b.Add(a)
		b.Add(target)
		use, ok := ProfessionUse(skill, tc.proficiency)
		if !ok || use.MP != 28 || b.ValidProfessionTarget(a, a.Slot, use) {
			t.Fatalf("bad original skill entry: %+v", use)
		}
		var events []Event
		b.useProfessionSkill(a, Command{Target: 10, ProfessionSkill: &skill, ProfessionRank: use.Rank}, &events)
		if len(events) != 1+tc.hits || events[0].Kind != StatChange || events[0].StatVal != -30 ||
			events[1].Effect != 101684 || events[1].Damage <= events[2].Damage ||
			a.Atk != 490 || a.FixAtk != 1000 || !a.professionChaos {
			t.Fatalf("rank %d: wrong action sequence: %+v", use.Rank, events)
		}
		for i, e := range events[1:] {
			if e.Kind != Attack || e.Target != 10 || e.Damage <= 0 || e.ActorMP != 2 ||
				e.Combo != (i+1 < tc.hits) || i > 0 && e.Effect != 0 {
				t.Fatalf("rank %d: wrong strike %d: %+v", use.Rank, i, e)
			}
		}
		b.Resolve(map[int]Command{a.Slot: {Kind: Guard}})
		if a.Atk != 1000 || a.professionChaos {
			t.Fatalf("temporary attack and dodge were not cleared: %+v", a)
		}
	}
}

func TestProfessionChaosRetargetsEnemyWithNoCounter(t *testing.T) {
	b := New(rnd(17))
	a := &Fighter{Slot: 10, Player: true, Level: 1, HP: 500, Atk: 1000, Weapon: data.ItemSpear}
	first := &Fighter{Slot: 0, Player: true, Level: 1, HP: 100}
	next := &Fighter{Slot: 1, Player: true, Level: 1, HP: 5000, MaxHP: 5000}
	pet := &Fighter{Slot: 5, Pet: true, Level: 1, HP: 5000, MaxHP: 5000}
	for _, f := range []*Fighter{a, first, next, pet} {
		b.Add(f)
	}
	rawSkill := data.ProfessionSkill{ID: 42}
	var events []Event
	b.useProfessionSkill(a, Command{Target: first.Slot, ProfessionSkill: &rawSkill}, &events)
	if len(events) != 4 || events[1].Target != first.Slot || !events[1].Dead ||
		events[2].Target != next.Slot || events[3].Target != next.Slot || events[3].Kind != Attack {
		t.Fatalf("bad retarget after the first opponent fell: %+v", events)
	}
}

func TestProfessionChaosIncludesPetsWithTheirOwnDamagedOwner(t *testing.T) {
	for _, side := range []int{0, 1} {
		b := New(rnd(10))
		base := side * SideOffset
		for _, shift := range []int{0, 1, 5, 6, 7, 8} {
			f := &Fighter{Slot: base + shift, Player: shift < 5, Pet: shift >= 5, HP: 100}
			b.Add(f)
		}
		b.F[base+1].ultimate = 10
		b.F[base+8].hidden = true
		var got []int
		for _, target := range b.professionChaosTargets(side) {
			got = append(got, target.Slot)
		}
		if !slices.Equal(got, []int{base, base + 1, base + 6}) {
			t.Fatalf("side %d: invalid follow-up targets %v", side, got)
		}
	}
}

func TestProfessionChaosIncreasesPhysicalDodgeAfterTheCap(t *testing.T) {
	b, chaos := New(rnd(25)), New(rnd(25))
	a := &Fighter{Slot: 0, Player: true, Quick: 200}
	frenzied := *a
	frenzied.professionChaos = true
	d := &Fighter{Slot: 10, Player: true, HP: 100, Quick: 200, Luck: 20}
	normalDodges, chaosDodges := 0, 0
	for range 1000 {
		if b.duck(a, d, 0) {
			normalDodges++
		}
		if chaos.duck(&frenzied, d, 0) {
			chaosDodges++
		}
	}
	if chaosDodges*100 < normalDodges*130 || chaosDodges*100 > normalDodges*150 {
		t.Fatalf("incorrect dodge change: ordinary %d, chaos %d", normalDodges, chaosDodges)
	}
}

func TestProfessionChaosDrawsRemainingTargetsTogether(t *testing.T) {
	for _, tc := range []struct {
		name string
		seed uint64
		hp   []int
		want []int
	}{
		{"surviving targets", 17, []int{5000, 5000, 5000}, []int{10, 11, 11, 12, 11}},
		{"stale targets", 17, []int{5000, 100, 5000}, []int{10, 11, 10, 10, 10}},
		{"empty side", 17, []int{100}, []int{10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(rnd(tc.seed))
			a := &Fighter{Slot: 0, Player: true, Level: 1, HP: 500, Atk: 1000, Weapon: data.ItemSpear}
			b.Add(a)
			for i, hp := range tc.hp {
				b.Add(&Fighter{Slot: SideOffset + i, Player: true, Level: 1, HP: hp, MaxHP: hp})
			}
			skill := data.ProfessionSkill{ID: 42}
			var events []Event
			b.useProfessionSkill(a, Command{Target: SideOffset, ProfessionSkill: &skill, ProfessionRank: 10}, &events)
			var got []int
			for _, e := range events {
				if e.Kind == Attack {
					got = append(got, e.Target)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("attack targets %v, want %v", got, tc.want)
			}
		})
	}
}
