package battle

import (
	"fmt"

	"sa/server/internal/data"
)

func (b *Battle) useProfessionThroughAttack(f *Fighter, c Command, ev *[]Event) {
	// _PREVENT_TEAMATTACK is off, so battle/battle.c:8968-8974 does not refuse allies.
	if c.Target < 0 || c.Target >= Slots || c.Target == f.Slot {
		return
	}
	selected := b.magicTargets(c.Target, false)
	if len(selected) == 0 {
		return
	}

	// PROFESSION_MAGIC_TOLIST_SORT places the front fighter first when both
	// spots are occupied. A lone back fighter receives the first damage rate.
	slot := selected[0]
	targets := []int{slot}
	paired := slot + SideOffset/2
	if slot%SideOffset >= SideOffset/2 {
		paired = slot - SideOffset/2
	}
	if other := b.F[paired]; other.Alive() && !other.hidden {
		targets = []int{max(slot, paired), min(slot, paired)}
	}

	effect, animation := professionThroughAnimation(*c.ProfessionSkill, slot)
	b.castProfessionPhysicalMagic(f, c, targets, effect, animation, ev)
}

func (b *Battle) useProfessionConvolute(f *Fighter, c Command, ev *[]Event) {
	if !b.ValidProfessionTarget(f, c.Target, ProfessionSkillUse{TargetMode: data.MagicTargetOneRow}) {
		return
	}
	targets := b.magicTargets(c.Target, false)
	// BATTLE_MultiList can select the other row of the same side. The
	// animation follows the resolved row, including when only one slot lives.
	row := [...]int{26, 25, 23, 24}[targets[0]/(SideOffset/2)]
	skill := c.ProfessionSkill
	column := [...]int{13, 15, 9, 11}[row-23]
	animation := fmt.Sprintf("3|0|%d|%d|%d|%d", field(skill.Options, 2),
		field(skill.Options, column), field(skill.Options, column+1), skill.ReadySprite)
	b.castProfessionPhysicalMagic(f, c, targets, 101656, animation, ev)
}

func (b *Battle) castProfessionPhysicalMagic(f *Fighter, c Command, targets []int, effect int, animation string, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	hitBonus := f.professionHit
	for i, target := range targets {
		t := b.F[target]
		e := Event{Actor: f.Slot, Target: target, Guardian: -1, Kind: Magic,
			Skill: skill.Name, Effect: effect, Att: animation, Combo: i+1 < len(targets),
			Result: Dodge, ActorHP: f.HP, ActorMP: f.MP, HP: t.HP, Status: t.Status(), RideHP: t.rideHP()}
		if b.randi(1, 100) > professionMagicDodge(f, t, -1) {
			// The native magic dispatcher invokes the physical formula after its
			// own avoidance roll. Guard suppresses physical dodge, but this
			// damage is applied directly to each fighter and its mount.
			if skill.ID == 41 {
				// CONVOLUTE reduces the working attack before each physical
				// roll, even on a physical dodge. Resolve rebuilds it next turn.
				f.Atk = f.Atk * (50 + rank) / 100
			} else if rank < 10 {
				f.professionHit -= 50
			}
			damage := 0
			switch {
			case b.randi(1, 10000) < b.criticalPer(f, t):
				damage = b.criDamage(f, t)
			case !b.duck(f, t, 0):
				damage = b.damage(f, t)
			}
			if damage > 0 && t.Suit.MagicReduction > 0 {
				// _SUIT_ADDPART4 applies anti-wizard gear to this physical
				// damage too, before THROUGH's row rate (battle_magic.c:3433).
				damage = int(float64(damage) - float64(damage)*(float64(t.Suit.MagicReduction)/100))
			}
			if skill.ID == 39 {
				damage = damage * (70 - 20*i + 2*rank) / 100
			}
			e.Result = MagicDamage
			b.applyProfessionMagicDamage(f, t, max(0, damage), &e)
		}
		*ev = append(*ev, e)
	}
	f.professionHit = hitBonus
}

func professionThroughAnimation(skill data.ProfessionSkill, slot int) (int, string) {
	// GMSV's five visible columns follow the staggered battle placement.
	column := [...]int{2, 1, 3, 0, 4}[slot%5]
	effect, ready := 101665-column, skill.ReadySprite
	x, y := field(skill.Options, 9+column*2), field(skill.Options, 10+column*2)
	if slot >= SideOffset {
		effect, ready = 101676-column, 101671
		x = [...]int{50, 120, 140, 160, 180}[column]
		y = [...]int{240, 200, 160, 120, 80}[column]
	}
	return effect, fmt.Sprintf("0|0|%d|%d|%d|%d", field(skill.Options, 2), x, y, ready)
}
