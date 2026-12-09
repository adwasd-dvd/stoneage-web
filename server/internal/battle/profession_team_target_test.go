package battle

import (
	"testing"

	"sa/server/internal/data"
)

// The reference build leaves _PREVENT_TEAMATTACK undefined (battle/battle.c:8922-8930,
// 8968-8974, 9040-9049) and the command handlers in battle/profession_skill.c never
// compare sides, so profession skills may pick allies (#567, owner decision 12-09).
func TestProfessionSkillsAcceptAllyTargets(t *testing.T) {
	b := New(rnd(3))
	caster := player(0)
	ally := player(1)
	allyPet := &Fighter{Slot: 6, Pet: true, HP: 100, MaxHP: 100, Level: 1}
	enemy := &Fighter{Slot: 10, HP: 100, MaxHP: 100, Level: 1}
	for _, f := range []*Fighter{caster, ally, allyPet, enemy} {
		b.Add(f)
	}
	for _, id := range []int{1, 6, 10, 12, 13, 14, 22, 23, 24, 38, 39, 40, 42, 46, 48, 50, 51, 54, 55} {
		use, ok := ProfessionUse(data.ProfessionSkill{ID: id, Use: 1, MP: 10}, 10000)
		if !ok {
			t.Fatalf("skill %d is not usable", id)
		}
		if !b.ValidProfessionTarget(caster, ally.Slot, use) || !b.ValidProfessionTarget(caster, allyPet.Slot, use) ||
			!b.ValidProfessionTarget(caster, enemy.Slot, use) {
			t.Errorf("skill %d should accept allies and enemies", id)
		}
		if b.ValidProfessionTarget(caster, caster.Slot, use) {
			t.Errorf("skill %d should still refuse the caster", id)
		}
	}
	for _, id := range []int{3, 7, 8} {
		use, _ := ProfessionUse(data.ProfessionSkill{ID: id, Use: 1}, 10000)
		if !b.ValidProfessionTarget(caster, 20, use) || !b.ValidProfessionTarget(caster, 21, use) || b.ValidProfessionTarget(caster, 22, use) {
			t.Errorf("area skill %d should accept either whole side (PROFESSION_current / storm / doom)", id)
		}
	}
	for _, id := range []int{9, 41} {
		use, _ := ProfessionUse(data.ProfessionSkill{ID: id, Use: 1, MP: 10}, 10000)
		// 26 = slots 0-4, 25 = 5-9, 23 = 10-14; 24 (15-19) is empty.
		if !b.ValidProfessionTarget(caster, 26, use) || !b.ValidProfessionTarget(caster, 25, use) ||
			!b.ValidProfessionTarget(caster, 23, use) {
			t.Errorf("row skill %d should accept a row on either side", id)
		}
	}
	for _, c := range []Command{
		{ProfessionSkill: &data.ProfessionSkill{ID: 13}, Target: ally.Slot},
		{ProfessionSkill: &data.ProfessionSkill{ID: 3}, Target: 20},
	} {
		if !caster.validProfessionCharge(c) {
			t.Errorf("charge skill %d should accept an ally target %d", c.ProfessionSkill.ID, c.Target)
		}
	}
}

func TestProfessionAttackSkillsHitAllies(t *testing.T) {
	for _, id := range []int{22, 40, 51, 54} {
		b := New(rnd(9))
		caster := player(0)
		caster.Atk, caster.FixAtk, caster.Luck = 300, 300, 5
		ally := player(1)
		ally.HP, ally.MaxHP = 5000, 5000
		b.Add(caster)
		b.Add(ally)
		b.Add(&Fighter{Slot: 10, HP: 100, MaxHP: 100, Level: 1})
		var ev []Event
		skill := data.ProfessionSkill{ID: id, Use: 1, MP: 10, Name: "skill"}
		b.useProfessionSkill(caster, Command{Kind: Profession, Target: ally.Slot, ProfessionSkill: &skill, ProfessionRank: 10}, &ev)
		hit := false
		for _, e := range ev {
			if e.Actor == caster.Slot && e.Target == ally.Slot && e.Kind == Attack {
				hit = true
			}
		}
		if !hit {
			t.Errorf("skill %d should strike the selected ally: %+v", id, ev)
		}
	}
}

func TestProfessionThroughAttackAcceptsAllyColumn(t *testing.T) {
	b := New(rnd(11))
	caster := player(0)
	caster.Atk, caster.FixAtk = 300, 300
	ally := player(1)
	ally.HP, ally.MaxHP = 5000, 5000
	b.Add(caster)
	b.Add(ally)
	b.Add(&Fighter{Slot: 10, HP: 100, MaxHP: 100, Level: 1})
	skill := data.ProfessionSkill{ID: 39, Use: 1, MP: 10, Name: "through",
		Options: "无|1|1|320|240|0|0|0|320|380|360|340|380|270|490|230|550|200|"}
	var ev []Event
	b.useProfessionSkill(caster, Command{Kind: Profession, Target: ally.Slot, ProfessionSkill: &skill, ProfessionRank: 10}, &ev)
	if len(ev) == 0 || ev[0].Target != ally.Slot || ev[0].Kind != Magic {
		t.Fatalf("THROUGH_ATTACK should resolve against the ally column: %+v", ev)
	}
}

func TestProfessionSingleMagicRetargetsWithinAllySide(t *testing.T) {
	b := New(rnd(13))
	caster := player(0)
	fallen := player(1)
	fallen.HP = 0
	ally := player(2)
	ally.HP, ally.MaxHP = 5000, 5000
	b.Add(caster)
	b.Add(fallen)
	b.Add(ally)
	b.Add(&Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Level: 1})
	b.Add(&Fighter{Slot: 11, HP: 5000, MaxHP: 5000, Level: 1})
	skill := data.ProfessionSkill{ID: 6, Use: 1, MP: 10, Name: "thunder", AttackSprite: 1}
	for range 20 {
		var ev []Event
		b.useProfessionSkill(caster, Command{Kind: Profession, Target: fallen.Slot, ProfessionSkill: &skill, ProfessionRank: 1}, &ev)
		for _, e := range ev {
			if e.Kind == Magic && e.Target >= SideOffset {
				// BATTLE_MultiList (battle/battle.c:265-300) stays on the selected side.
				t.Fatalf("a fallen ally target should be replaced from the same side: %+v", ev)
			}
		}
	}
}

// PROFESSION_MAGIC_DODGE reads CHAR_WORK_F_RESIST + magic_type - 1 for the
// non-elemental THROUGH and CONVOLUTE (magic_type -1), which lands on the
// defender's CHAR_WORK_I_PROFICIENCY (battle/battle_magic.c:4851-4853,
// include/char_base.h:1294-1297). Owner decision 12-09: keep the intended
// elemental-only resistance and do not add the defender's proficiency.
func TestProfessionNonElementalDodgeIgnoresDefenderProficiency(t *testing.T) {
	attacker := player(0)
	plain := player(10)
	plain.Luck = 2
	trained := player(11)
	trained.Luck = 2
	trained.ProfessionMagicPractice = [3]int{100, 100, 100}
	if got, want := professionMagicDodge(attacker, trained, -1), professionMagicDodge(attacker, plain, -1); got != want || want != 6 {
		t.Fatalf("defender proficiency changed the non-elemental dodge: %d, want %d", got, want)
	}
}

// BATTLE_DamageSub compares damage with the unrounded maxhp * 1.2 + 20
// (battle/battle_event.c:2062-2068). With MaxHP 101 the limit is 141.2, so a
// 141-point needle recoil must not knock the attacker away.
func TestNeedleRecoilUsesUnroundedFlightThreshold(t *testing.T) {
	source := &Fighter{Slot: 10}
	for _, tc := range []struct{ full, fly int }{{141, 0}, {142, 2}} {
		f := &Fighter{Slot: 0, Player: true, HP: 10, MaxHP: 101}
		if r := f.needleRecoil(source, tc.full); !r.Dead || r.Fly != tc.fly {
			t.Errorf("recoil %d on MaxHP 101: dead %v fly %d, want fly %d", tc.full, r.Dead, r.Fly, tc.fly)
		}
	}
}

// BATTLE_MultiList (battle/battle.c:270-299) does not exclude the attacker
// when it redraws a fallen single target, so with the chosen ally down and no
// one else standing on that side, the spell lands on the caster.
func TestProfessionSingleMagicRetargetMayDrawLoneCaster(t *testing.T) {
	b := New(rnd(17))
	caster := player(0)
	caster.HP, caster.MaxHP = 5000, 5000
	fallen := player(1)
	fallen.HP = 0
	b.Add(caster)
	b.Add(fallen)
	b.Add(&Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Level: 1})
	skill := data.ProfessionSkill{ID: 6, Use: 1, MP: 10, Name: "thunder", AttackSprite: 1}
	var ev []Event
	b.useProfessionSkill(caster, Command{Kind: Profession, Target: fallen.Slot, ProfessionSkill: &skill, ProfessionRank: 1}, &ev)
	hit := false
	for _, e := range ev {
		if e.Kind == Magic && e.Target >= SideOffset {
			t.Fatalf("the redraw must stay on the selected side: %+v", ev)
		}
		hit = hit || e.Kind == Magic && e.Target == caster.Slot
	}
	if !hit {
		t.Fatalf("the lone caster should be drawn as the new target: %+v", ev)
	}
}
