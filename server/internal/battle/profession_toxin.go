package battle

import "sa/server/internal/data"

// BATTLE_TargetListSet uses the selected column and one of the two native
// traversal orders, alternating the selected row with its opposite row.
var toxinBowOrder = [5][2][5]int{
	{{0, 2, 1, 4, 3}, {0, 1, 2, 3, 4}},
	{{1, 0, 3, 2, 4}, {1, 3, 0, 2, 4}},
	{{2, 4, 0, 1, 3}, {2, 0, 4, 1, 3}},
	{{3, 1, 0, 2, 4}, {3, 1, 0, 2, 4}},
	{{4, 2, 0, 1, 3}, {4, 2, 0, 1, 3}},
}

func (b *Battle) professionToxinTargets(a *Fighter, slot int) []int {
	row := slot - slot%5
	switch a.Weapon {
	case data.ItemBow:
		other := row
		if row%SideOffset == 0 {
			other += 5
		} else {
			other -= 5
		}
		targets := make([]int, 0, SideOffset)
		for _, col := range toxinBowOrder[slot%5][b.randi(0, 1)] {
			targets = append(targets, row+col, other+col)
		}
		return targets
	case data.ItemBoomerang:
		targets := make([]int, 0, len(boomerangOrder))
		for _, col := range boomerangOrder {
			targets = append(targets, row+col)
		}
		return targets
	default:
		if target := b.pickTarget(a, slot); target != nil {
			return []int{target.Slot}
		}
		return nil
	}
}

// The reference rolls toxin after each physical contact. A reaction can
// redirect or remove its HP damage without undoing that contact.
func (b *Battle) useProfessionToxinWeapon(a *Fighter, c Command, ev *[]Event) {
	skill := c.ProfessionSkill
	chance := magicNum(skill.Options, "成%", 20) + c.ProfessionRank*2
	turns := max(1, magicNum(skill.Options, "回%", 5))
	// The toxin loop calls BATTLE_AttackSeq and BATTLE_DamageSub itself
	// (battle_event.c:9410-9430); only its own poison roll follows, never the
	// stone thrower's paralysis or the suit's poison.
	opts := attackOpts{name: skill.Name, noCounter: true, noStatus: true}
	switch a.Weapon {
	case data.ItemBoomerang:
		opts.dmgMod = 0.3
	case data.ItemFist:
		opts.div = float64(b.playerHits(a))
	}
	first := len(*ev)
	for _, slot := range b.professionToxinTargets(a, c.Target) {
		d := b.F[slot]
		if !d.Alive() || d.hidden {
			continue
		}
		e, _ := b.attackOnce(a, d, opts, false)
		if e.Guardian >= 0 {
			d = b.F[e.Guardian]
		}
		if e.Damage > 0 || e.Result == Vanished {
			if b.randi(1, 100) < chance && d.Alive() && !d.hasBattleStatus() {
				d.status[StPoison] = turns + 1
			}
			e.Status = d.Status()
		}
		e.ActorMP = a.MP
		*ev = append(*ev, e)
	}
	for i := first; i < len(*ev)-1; i++ {
		(*ev)[i].Combo = true
	}
}
