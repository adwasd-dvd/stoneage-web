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
	for i := 1; i < strikes && a.Alive(); i++ {
		options := b.professionChaosTargets(target.Side())
		if len(options) == 0 {
			break
		}
		other := options[b.randi(0, len(options)-1)]
		e, _ := b.attackOnce(a, other, opts, false)
		e.ActorMP, e.Shoot = a.MP, 0
		(*ev)[len(*ev)-1].Combo = true
		*ev = append(*ev, e)
	}
}

func (b *Battle) professionChaosTargets(side int) []*Fighter {
	var options []*Fighter
	for slot := side * SideOffset; slot < (side+1)*SideOffset; slot++ {
		f := b.F[slot]
		if !f.Alive() || f.hidden {
			continue
		}
		if f.Pet {
			// CHAR_WORKULTIMATE stores accumulated damage. Use the pet's
			// actual owner slot for both selection and revalidation.
			if slot%SideOffset < SideOffset/2 {
				continue
			}
			owner := b.F[slot-SideOffset/2]
			if owner == nil || owner.ultimate == 0 {
				continue
			}
		}
		options = append(options, f)
	}
	return options
}
