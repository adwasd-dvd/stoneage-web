package battle

// ProfessionAttackRank is the physical-skill table from PROFESSION_CHANGE_SKILL_LEVEL_A.
// Proficiency is kept in hundredths and the original comparisons use whole percentages.
func ProfessionAttackRank(proficiency int) int {
	percent := proficiency / 100
	if percent >= 100 {
		return 10
	}
	return max(0, (percent-1)/10)
}

func (b *Battle) useProfessionSkill(f *Fighter, c Command, ev *[]Event) {
	if c.ProfessionSkill == nil || c.Target < 0 || c.Target >= Slots {
		return
	}
	target := b.F[c.Target]
	if !target.Alive() || target.hidden || target.Side() == f.Side() {
		return
	}
	skill := c.ProfessionSkill
	switch skill.ID {
	case 23: // PROFESSION_CHAIN_ATK
		rank := c.ProfessionRank
		if rank%10 != 0 {
			rank++
		}
		followUp := b.randi(1, 100) <= rank*5+15
		e, _ := b.attackOnce(f, target, attackOpts{name: skill.Name}, false)
		e.ActorMP = f.MP
		e.Combo = followUp && f.Alive() && target.Alive()
		*ev = append(*ev, e)
		if e.Combo {
			b.attackSeq(f, c.Target, attackOpts{}, ev)
		}
	case 51: // PROFESSION_ATTACK_WEAK
		if target.Pet || target.Enemy() {
			f.Atk = f.Atk * (110 + c.ProfessionRank*2) / 100
		}
		loss := c.ProfessionRank + 10
		f.Quick = f.FixQuick * (100 - loss) / 100
		*ev = append(*ev, Event{Actor: f.Slot, Kind: StatChange, Target: f.Slot, Guardian: -1,
			HP: f.HP, Status: f.Status(), Stat: 40, StatVal: -loss})
		e, _ := b.attackOnce(f, target, attackOpts{name: skill.Name}, false)
		e.ActorMP = f.MP
		*ev = append(*ev, e)
	}
}
