package battle

import (
	"fmt"

	"sa/server/internal/data"
)

const professionBoundaryEvent Kind = "profession_boundary"

func professionBoundaryCost(id, rank int) (mp, targetMode int) {
	if id != 72 {
		switch {
		case rank >= 10:
			return 20, data.MagicTargetAllMySide
		case rank >= 7:
			return 15, data.MagicTargetAllMySide
		default:
			return 10, data.MagicTargetAllMySide
		}
	}
	switch {
	case rank >= 9:
		return 20, data.MagicTargetOther
	case rank >= 5:
		return 15, data.MagicTargetOther
	case rank >= 3:
		return 10, data.MagicTargetOther
	default:
		return 5, data.MagicTargetOther
	}
}

// ProfessionBoundary returns the elemental ward active in this battle.
func (f *Fighter) ProfessionBoundary() int { return f.professionBoundary }

func (f *Fighter) setProfessionBoundary(element, turns int, ev *[]Event) {
	if f.professionBoundary != element {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: professionBoundaryEvent, Target: f.Slot,
			Guardian: -1, StatVal: element})
	}
	f.professionBoundary, f.professionBoundaryTurns = element, turns
}

func (f *Fighter) tickProfessionBoundary(ev *[]Event) {
	if f.professionBoundaryTurns > 0 {
		if f.professionBoundaryTurns--; f.professionBoundaryTurns == 0 {
			f.setProfessionBoundary(0, 0, ev)
		}
	}
}

func (b *Battle) useProfessionBoundary(f *Fighter, c Command, ev *[]Event) {
	skill := c.ProfessionSkill
	group := c.Target
	element := skill.ID - 67
	if skill.ID == 72 {
		if group < 0 || group > 21 {
			return
		}
		// PROFESSION_boundary turns a single-target choice into slot 0.
		// BATTLE_COM_S_BOUNDARY then converts it (or an explicit group) again.
		group = 20 + group/20
		element = 0
	} else if group != 20+f.Side() {
		return
	}
	targets := b.magicTargets(group, false)
	if len(targets) == 0 {
		return
	}
	roll := b.randi(1, 100)
	applied := element != 0 || roll <= professionBoundaryBreakChance(c.ProfessionRank)
	result := MagicHit
	if !applied {
		result = MagicFail
	}
	effect := skill.AttackSprite
	if group == 20 {
		effect = [...]int{101770, 101786, 101774, 101780, 101792}[element]
	}
	animation := fmt.Sprintf("0|0|1|320|240|%d", skill.ReadySprite)
	for i, slot := range targets {
		t := b.F[slot]
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Magic, Result: result, Target: slot, Guardian: -1,
			Skill: skill.Name, Effect: effect, Att: animation, HP: t.HP, Status: t.Status(),
			RideHP: t.rideHP(), ActorMP: f.MP, Combo: i+1 < len(targets)})
	}
	if applied {
		turns := 0
		if element != 0 {
			turns = professionBoundaryDuration(c.ProfessionRank)
		}
		for _, slot := range targets {
			b.F[slot].setProfessionBoundary(element, turns, ev)
		}
	}
}

// The native counter keeps the ward active at zero and clears it on the next
// action. Use one extra count so zero here can mean that no ward remains.
func professionBoundaryDuration(percent int) int {
	switch rank := ProfessionAttackRank(percent * 100); {
	case rank >= 10:
		return 6
	case rank >= 9:
		return 4
	case rank >= 5:
		return 3
	default:
		return 2
	}
}

func professionBoundaryBreakChance(percent int) int {
	switch {
	case percent >= 100:
		return 100
	case percent > 80:
		return 80
	case percent > 40:
		return 70
	case percent > 20:
		return 60
	default:
		return 50
	}
}
