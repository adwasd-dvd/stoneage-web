package battle

import "sa/server/internal/data"

func (b *Battle) useProfessionChaos(a, target *Fighter, c Command, ev *[]Event) {
	rank, skill := c.ProfessionRank, c.ProfessionSkill
	strikes := 3
	switch {
	case rank >= 10:
		strikes = 5
	case rank >= 5:
		strikes = 4
	}

	opts := commandAttackOpts(a, skill.Name)
	opts.noCounter = true
	if a.Weapon == data.ItemFist {
		opts.div = float64(b.playerHits(a))
	}
	a.professionChaos = true
	a.Atk = a.Atk * 70 / 100
	first, _ := b.attackOnce(a, target, professionFirstHit(skill.Name), false)
	first.ActorMP, first.Shoot, first.Effect = a.MP, 0, skill.ReadySprite

	// The native command applies this second reduction after the first hit;
	// it remains in the working attack value until the next round.
	a.Atk = a.Atk * 70 / 100
	a.showProfessionModifier(38, -30, ev)
	*ev = append(*ev, first)
	side := target.Side()
	var followUps [4]*Fighter
	for i := range followUps[:strikes-1] {
		if !a.Alive() {
			break
		}
		// Draw the whole remaining sequence before rolling any of its attacks.
		// As in battle_event.c:8351–8402, redraw the remaining sequence
		// when a target becomes stale. See validProfessionChaosTarget
		// for the eligibility checks and the difference from GMSV.
		if !b.validProfessionChaosTarget(followUps[i]) {
			options := b.professionChaosTargets(side)
			if len(options) == 0 {
				break
			}
			for j := i; j < strikes-1; j++ {
				followUps[j] = options[b.randi(0, len(options)-1)]
			}
		}
		other := followUps[i]
		e, _ := b.attackOnce(a, other, opts, false)
		e.ActorMP, e.Shoot = a.MP, 0
		(*ev)[len(*ev)-1].Combo = true
		*ev = append(*ev, e)
	}
}

func (b *Battle) professionChaosTargets(side int) []*Fighter {
	var options []*Fighter
	for slot := side * SideOffset; slot < (side+1)*SideOffset; slot++ {
		if f := b.F[slot]; b.validProfessionChaosTarget(f) {
			options = append(options, f)
		}
	}
	return options
}

func (b *Battle) validProfessionChaosTarget(f *Fighter) bool {
	if !f.Alive() || f.hidden || b.F[f.Slot] != f {
		return false
	}
	if !f.Pet {
		return true
	}
	if f.Slot%SideOffset < SideOffset/2 {
		return false
	}
	// CHAR_WORKULTIMATE stores accumulated damage. We check the pet's owner
	// both when drawing candidates and before each strike. The strike-time
	// check intentionally differs from GMSV: its i-5 lookup does not
	// effectively recheck the owner (issue #567).
	owner := b.F[f.Slot-SideOffset/2]
	return owner != nil && owner.ultimate != 0
}
