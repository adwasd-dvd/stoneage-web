package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionWardRanksAndExpiry(t *testing.T) {
	for _, tc := range []struct {
		id, raw, mp, turns int
		boost              [3]int
	}{
		{59, 100, 14, 3, [3]int{0, 10, 0}},
		{60, 5100, 14, 4, [3]int{15, 0, 0}},
		{61, 10000, 14, 5, [3]int{0, 0, 20}},
		{66, 800, 5, 3, [3]int{16, 16, 16}},
		{66, 8000, 10, 3, [3]int{20, 20, 20}},
		{66, 8100, 15, 4, [3]int{20, 20, 20}},
		{66, 9100, 20, 4, [3]int{20, 20, 20}},
		{66, 10000, 20, 5, [3]int{20, 20, 20}},
	} {
		skill := data.ProfessionSkill{ID: tc.id, Use: 1, MP: 14}
		use, ok := ProfessionUse(skill, tc.raw)
		if !ok || !use.Self || use.MP != tc.mp {
			t.Fatalf("skill %d at %d: invalid use %+v", tc.id, tc.raw, use)
		}
		f, b := player(0), New(rnd(99))
		b.F[f.Slot] = f
		c := Command{Kind: Profession, Target: f.Slot, ProfessionSkill: &skill, ProfessionRank: use.Rank}
		var ev []Event
		b.useProfessionSkill(f, c, &ev)
		if len(ev) != 1 || ev[0].Result != MagicHit || f.professionWard.turns != tc.turns+1 || f.professionWard.percent != tc.boost {
			t.Fatalf("skill %d at %d: bad ward %+v, events %+v", tc.id, tc.raw, f.professionWard, ev)
		}
		for turn := 1; turn <= tc.turns+1; turn++ {
			b.statusSeq(f, Command{Kind: Guard}, &ev)
			for i, boost := range tc.boost {
				if turn >= tc.turns {
					boost = 0
				}
				if got := f.professionWard.resistance(i); got != boost {
					t.Fatalf("skill %d turn %d element %d: got %d, want %d", tc.id, turn, i, got, boost)
				}
			}
		}
		if f.hasBattleStatus() {
			t.Fatal("expired ward is still blocking status applications")
		}
	}
}

func TestProfessionWardExclusivity(t *testing.T) {
	f, b := player(0), New(rnd(99))
	b.F[0] = f
	ward := func(id int) Event {
		var ev []Event
		b.useProfessionSkill(f, Command{Target: 0, ProfessionSkill: &data.ProfessionSkill{ID: id}, ProfessionRank: 10}, &ev)
		return ev[0]
	}
	f.status[StWeaken] = 2
	if ward(59).Result != MagicFail || ward(66).Result != MagicHit {
		t.Fatal("only Nature's ward can be cast with an existing non-ward status")
	}
	if ward(66).Result != MagicFail || ward(61).Result != MagicFail {
		t.Fatal("active wards cannot be stacked or refreshed")
	}
	var ev []Event
	b.statusSeq(f, Command{Kind: Guard}, &ev)
	if f.professionWard.turns != 4 {
		t.Fatal("weakness should freeze the ward countdown")
	}
	if b.statusChance(player(10), f, StPoison, 100, 30, 1) {
		t.Fatal("ordinary status attack ignored the ward")
	}
}

func TestProfessionWardDamageAndDodge(t *testing.T) {
	caster, target := player(0), player(10)
	target.Luck = 0
	caster.ProfessionMagicPractice[ProfessionThunder] = 10
	target.EquippedMagic.Dodge = 10
	target.EquippedMagic.ProfessionResist[ProfessionIce] = 25
	target.professionWard = professionWard{turns: 4, percent: [3]int{0, 20, 12}}
	if got := professionMagicDodge(caster, target, ProfessionThunder); got != 12 {
		t.Fatalf("thunder dodge should read the raw thunder ward and proficiency, got %d", got)
	}
	if got := professionMagicDamage(caster, target, ProfessionThunder, 200, false); got != 132 {
		t.Fatalf("thunder damage should read the mapped ice ward, separately from equipment, got %d", got)
	}
	if got := professionMagicDamage(caster, target, -1, 200, false); got != 200 {
		t.Fatalf("neutral profession magic should ignore elemental wards, got %d", got)
	}
}
