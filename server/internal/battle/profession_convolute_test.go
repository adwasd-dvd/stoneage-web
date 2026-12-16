package battle

import (
	"slices"
	"testing"

	"sa/server/internal/data"
)

func TestProfessionConvoluteUsesNativeRowsAndWorkingAttack(t *testing.T) {
	skill := data.ProfessionSkill{ID: 41, Name: "回旋攻击", Use: 1, MP: 28, ReadySprite: 101655,
		Options: "无|1|1|150|150|0|0|0|350|280|500|320|100|150|180|230"}
	for _, tc := range []struct {
		caster, row int
		slots       []int
		animation   string
	}{
		{0, 23, []int{10, 12, 14}, "3|0|1|100|150|101655"},
		{0, 24, []int{15, 16, 19}, "3|0|1|180|230|101655"},
		{10, 25, []int{5, 6, 8}, "3|0|1|350|280|101655"},
		{10, 26, []int{0, 2, 3}, "3|0|1|500|320|101655"},
		{10, 26, []int{5, 6, 8}, "3|0|1|350|280|101655"},
	} {
		b := New(rnd(51))
		caster := &Fighter{Slot: tc.caster, Player: true, Level: 1, HP: 500, Atk: 1000, Luck: 101}
		b.Add(caster)
		for _, slot := range tc.slots {
			b.Add(&Fighter{Slot: slot, Player: true, HP: 5000, Level: 1, guard: true})
		}
		if tc.row != 26 || tc.slots[0] == 0 {
			paired := []int{5, 0, 15, 10}[tc.slots[0]/5]
			b.Add(&Fighter{Slot: paired, Player: true, HP: 5000, Level: 1})
		}
		use, ok := ProfessionUse(skill, 10000)
		if !ok || use.MP != 28 || use.Rank != 10 || use.TargetMode != data.MagicTargetOneRow ||
			!b.ValidProfessionTarget(caster, tc.row, use) || b.ValidProfessionTarget(caster, 22, use) {
			t.Fatalf("incorrect native selection: %+v", use)
		}

		// Unlike single attacks, a row can include the caster (#567).
		own, other := 26, 25
		if tc.caster == 10 {
			own, other = 23, 24
		}
		b.Add(&Fighter{Slot: tc.caster + 5, Pet: true, HP: 500})
		if !b.ValidProfessionTarget(caster, own, use) || !b.ValidProfessionTarget(caster, other, use) ||
			b.ValidProfessionTarget(caster, caster.Slot, use) {
			t.Fatalf("caster %d: expected own rows %d and %d, not a direct slot", tc.caster, own, other)
		}

		var events []Event
		b.useProfessionSkill(caster, Command{Target: tc.row, ProfessionSkill: &skill, ProfessionRank: use.Rank}, &events)
		got := make([]int, 0, len(events))
		for i, e := range events {
			got = append(got, e.Target)
			if e.Kind != Magic || e.Result != MagicDamage || e.Att != tc.animation || e.Effect != 101656 ||
				e.Combo != (i+1 < len(tc.slots)) || i > 0 && e.Damage >= events[i-1].Damage {
				t.Fatalf("row %d: wrong impact sequence: %+v", tc.row, events)
			}
		}
		if !slices.Equal(got, tc.slots) || caster.Atk != 216 || caster.FixAtk != 1000 {
			t.Fatalf("row %d: got targets %v and attack %d", tc.row, got, caster.Atk)
		}
		b.Resolve(map[int]Command{caster.Slot: {Kind: Guard}})
		if caster.Atk != 1000 {
			t.Fatalf("the next turn kept the temporary working attack: %d", caster.Atk)
		}
	}
}

func TestProfessionConvoluteMagicAvoidanceDoesNotAdvancePhysicalDecay(t *testing.T) {
	b := New(rnd(8))
	caster := &Fighter{Slot: 0, Level: 1, Player: true, HP: 500, Atk: 1000}
	magicDodge := &Fighter{Slot: 10, Level: 1, Player: true, HP: 500, Luck: 100}
	physicalDodge := &Fighter{Slot: 11, Level: 1, Player: true, HP: 500, skillDuck: 1, duckP: 100}
	hit := &Fighter{Slot: 12, Level: 1, Player: true, HP: 500, guard: true}
	for _, f := range []*Fighter{caster, magicDodge, physicalDodge, hit} {
		b.Add(f)
	}
	var events []Event
	b.useProfessionSkill(caster, Command{Target: 23, ProfessionSkill: &data.ProfessionSkill{ID: 41}}, &events)
	if len(events) != 3 || events[0].Result != Dodge || events[1].Result != MagicDamage || events[1].Damage != 0 ||
		events[2].Result != MagicDamage || events[2].Damage <= 0 || caster.Atk != 250 {
		t.Fatalf("wrong avoidance, damage or decay: %+v, working attack %d", events, caster.Atk)
	}
}

func TestProfessionConvoluteAntiMagicPerTarget(t *testing.T) {
	cast := func(gear [5]int) []Event {
		b := New(rnd(8))
		a := &Fighter{Slot: 0, Level: 1, Player: true, HP: 500, Atk: 1000}
		b.Add(a)
		for i, reduction := range gear {
			d := &Fighter{Slot: 10 + i, Level: 1, Player: true, HP: 5000, guard: i != 2}
			d.Suit.MagicReduction = reduction
			if i == 2 {
				d.skillDuck, d.duckP = 1, 100
			}
			b.Add(d)
		}
		var events []Event
		b.useProfessionSkill(a, Command{Target: 23, ProfessionSkill: &data.ProfessionSkill{ID: 41}, ProfessionRank: 10}, &events)
		if len(events) != len(gear) {
			t.Fatalf("gear %v: got %d impacts", gear, len(events))
		}
		for i, e := range events {
			if e.Target != 10+i || e.Result != MagicDamage || (e.Damage == 0) != (i == 2) || b.F[10+i].HP != 5000-e.Damage {
				t.Fatalf("gear %v index %d: unexpected impact %+v", gear, i, e)
			}
		}
		return events
	}
	gear := [5]int{25, 50, 40, 0, 75}
	plain, reduced := cast([5]int{}), cast(gear)
	for i, e := range reduced {
		if want := plain[i].Damage * (100 - gear[i]) / 100; e.Damage != want {
			t.Errorf("slot %d: got %d, want %d from %d", e.Target, e.Damage, want, plain[i].Damage)
		}
	}
}
