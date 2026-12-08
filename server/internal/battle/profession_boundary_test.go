package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionBoundaryNativeRanks(t *testing.T) {
	for _, tc := range []struct{ percent, castMP, breakMP, turns, chance int }{
		{10, 10, 5, 2, 50}, {20, 10, 5, 2, 50}, {21, 10, 10, 2, 60}, {40, 10, 10, 2, 60},
		{41, 10, 15, 2, 70}, {50, 10, 15, 2, 70}, {51, 10, 15, 3, 70}, {61, 15, 15, 3, 70},
		{80, 15, 15, 3, 70}, {81, 15, 20, 3, 80}, {91, 20, 20, 4, 80}, {100, 20, 20, 6, 100},
	} {
		cast, _ := ProfessionUse(data.ProfessionSkill{ID: 68, Use: 1, MP: 14}, tc.percent*100)
		breakWard, _ := ProfessionUse(data.ProfessionSkill{ID: 72, Use: 1, MP: 10}, tc.percent*100)
		if cast.MP != tc.castMP || cast.Rank != tc.percent || cast.TargetMode != data.MagicTargetAllMySide ||
			breakWard.MP != tc.breakMP || breakWard.Rank != tc.percent || breakWard.TargetMode != data.MagicTargetOther ||
			professionBoundaryDuration(tc.percent) != tc.turns || professionBoundaryBreakChance(tc.percent) != tc.chance {
			t.Errorf("wrong rules at %d%%: cast %+v, break %+v", tc.percent, cast, breakWard)
		}
	}
}

func TestProfessionBoundaryReplacesElementAndScalesPhysicalDamage(t *testing.T) {
	b := New(rnd(21))
	caster, ally, enemy := player(0), player(1), player(10)
	dead := &Fighter{Slot: 2, MaxHP: 400}
	for _, f := range []*Fighter{caster, ally, enemy, dead} {
		b.Add(f)
	}
	enemy.Attr = [4]int{40, 10, 50, 0}
	ally.Attr = enemy.Attr
	base := b.scalePhysicalDamage(enemy, ally, 1000, 0, 0)
	var ev []Event
	for i, element := range []int{1, 2, 3, 4} {
		skill := &data.ProfessionSkill{ID: 67 + element}
		ev = nil
		b.useProfessionSkill(caster, Command{Kind: Profession, Target: 20, ProfessionRank: 51, ProfessionSkill: skill}, &ev)
		ratio := []int{160, 190, 150, 200}[i]
		got := b.scalePhysicalDamage(enemy, ally, 1000, 0, 0)
		if caster.ProfessionBoundary() != element || ally.ProfessionBoundary() != element ||
			enemy.ProfessionBoundary() != 0 || dead.ProfessionBoundary() != 0 ||
			got != base*ratio/200 || len(ev) != 4 || !ev[0].Combo || ev[1].Combo ||
			ev[2].Kind != professionBoundaryEvent || ev[2].StatVal != element {
			t.Fatalf("wrong boundary %d, damage %d, baseline %d, events %+v", element, got, base, ev)
		}
	}

	caster.professionBoundaryTurns = 1
	caster.status[StSleep] = 2
	turn := b.Resolve(map[int]Command{0: {Kind: None}, 1: {Kind: None}, 10: {Kind: None}})
	for _, event := range turn {
		if event.Actor == caster.Slot && event.Kind == professionBoundaryEvent && event.StatVal == 0 {
			if caster.ProfessionBoundary() != 0 || ally.ProfessionBoundary() != 4 || ally.professionBoundaryTurns != 2 {
				t.Fatal("boundaries should expire after the respective fighter's action")
			}
			return
		}
	}
	t.Fatalf("sleep prevented the native boundary countdown: %+v", turn)
}

func TestProfessionBoundaryBreakUsesNativeGroupRewrite(t *testing.T) {
	b := New(rnd(7))
	left, right := player(0), player(10)
	b.Add(left)
	b.Add(right)
	skill := &data.ProfessionSkill{ID: 72}
	var ev []Event
	var seed uint64
	for New(rnd(seed)).randi(1, 100) <= 50 {
		seed++
	}
	b.Rnd = rnd(seed)
	left.setProfessionBoundary(3, 5, &ev)
	right.setProfessionBoundary(1, 5, &ev)
	cmd := Command{Kind: Profession, Target: 10, ProfessionRank: 10, ProfessionSkill: skill}
	b.useProfessionSkill(left, cmd, &ev)
	if left.ProfessionBoundary() != 3 || right.ProfessionBoundary() != 1 || ev[len(ev)-1].Result != MagicFail {
		t.Fatalf("failed dispel changed the battle: %+v", ev)
	}
	cmd.ProfessionRank = 100
	b.useProfessionSkill(left, cmd, &ev)
	if left.ProfessionBoundary() != 0 || right.ProfessionBoundary() != 1 {
		t.Fatal("normal single-target input must follow the original reset to group 20")
	}
	cmd.Target = 20
	b.useProfessionSkill(left, cmd, &ev)
	if right.ProfessionBoundary() != 0 {
		t.Fatal("native group input must be remapped to group 21")
	}
}
