package battle

import "fmt"

func (b *Battle) useProfessionEnragePet(caster, pet *Fighter, c Command, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	hit, _ := b.attackOnce(caster, pet, attackOpts{name: skill.Name, professionEnragePet: true, professionFirstHit: true, noStatus: true}, false)
	hit.ActorMP = caster.MP
	switch hit.Result {
	case Reflected, Trapped:
		// Preserve the ordinary presentation of damage redirected to the caster.
		*ev = append(*ev, hit)
	default:
		// BCF_NO_DAMAGE hides the ordinary damage number. The pet's resulting
		// HP still has to reach the client along with the two skill sprites.
		hit.Kind, hit.Result, hit.Effect = Magic, MagicHit, skill.AttackSprite
		hit.Att = fmt.Sprintf("0|0|0|0|0|%d", skill.ReadySprite)
		*ev = append(*ev, hit)
	}

	turns := 3
	switch {
	case rank >= 10:
		turns = 5
	case rank >= 5:
		turns = 4
	}
	bonus := 10 + 2*rank
	pet.professionModifiers[professionAttackMod] = professionModifier{bonus, turns}
	pet.showProfessionModifier(38, bonus, ev)
}
