package battle

type professionWard struct {
	turns   int
	percent [3]int
}

func (w professionWard) resistance(element int) int {
	// GMSV removes the stat modifier one action before clearing the status.
	if w.turns <= 1 {
		return 0
	}
	return w.percent[element]
}

func professionWardSkill(id int) bool {
	return id >= 59 && id <= 61 || id == 66
}

func (f *Fighter) hasBattleStatus() bool {
	return f.Status() != StNone || f.dizzy > 0 || f.professionWard.turns > 0
}

func (b *Battle) useProfessionWard(f *Fighter, c Command, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	e := Event{Actor: f.Slot, Target: f.Slot, Kind: Magic, Result: MagicFail, HP: f.HP,
		Status: f.Status(), Guardian: -1, Skill: skill.Name, Effect: skill.AttackSprite, ActorMP: f.MP, RideHP: f.rideHP()}
	turns := 3
	var percent [3]int
	if skill.ID == 66 {
		// Nature's ward can be used with an existing non-ward status.
		if f.professionWard.turns == 0 {
			if rank >= 100 {
				turns = 5
			} else if rank > 80 {
				turns = 4
			}
			boost := min(10, max(1, rank)) * 2
			percent = [3]int{boost, boost, boost}
		}
	} else if !f.hasBattleStatus() {
		if rank >= 10 {
			turns = 5
		} else if rank >= 5 {
			turns = 4
		}
		element := [...]int{ProfessionThunder, ProfessionFire, ProfessionIce}[skill.ID-59]
		percent[element] = rank + 10
	}
	if percent != [3]int{} {
		f.professionWard = professionWard{turns: turns + 1, percent: percent}
		e.Result = MagicHit
	}
	*ev = append(*ev, e)
}
