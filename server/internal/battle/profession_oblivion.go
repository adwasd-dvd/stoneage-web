package battle

import (
	"fmt"

	"sa/server/internal/data"
)

func (f *Fighter) ForgottenSkillMask() uint8 {
	if f.Alive() && f.status[StOblivion] > 0 {
		return f.forgottenSkills
	}
	return 0
}

func (f *Fighter) forgottenSkill(skill *data.Skill) bool {
	hasSkill := false
	for slot, known := range f.Skills {
		if known != nil && known.ID == skill.ID {
			hasSkill = true
			if f.forgottenSkills&(1<<slot) == 0 {
				return false
			}
		}
	}
	return hasSkill
}

func (b *Battle) useProfessionOblivion(caster, pet *Fighter, c Command, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	event := Event{Actor: caster.Slot, Target: pet.Slot, Guardian: -1, Kind: Magic, Result: MagicFail,
		Skill: skill.Name, Effect: skill.AttackSprite, ActorMP: caster.MP, HP: pet.HP,
		Status: pet.Status(), Att: fmt.Sprintf("0|0|0|0|0|%d", skill.ReadySprite)}
	if b.randi(1, 100) < magicNum(skill.Options, "成%", 100)+5*rank && !pet.hasBattleStatus() {
		turns := 2
		switch {
		case rank >= 10:
			turns = 4
		case rank >= 5:
			turns = 3
		}
		pet.status[StOblivion], pet.forgottenSkills = turns+1, 0
		// The original W pet skill packet walks slots in order, always
		// reveals ordinary attack, and decrements the budget on a hit.
		left := max(1, rank/2) + 1
		for slot, known := range pet.Skills {
			if known == nil {
				continue
			}
			roll := b.randi(0, 100)
			if roll <= 60 && known.ID != 1 && left > 0 {
				pet.forgottenSkills |= 1 << slot
				left--
			}
		}
		event.Result, event.Status = MagicHit, StOblivion
	}
	*ev = append(*ev, event)
}
