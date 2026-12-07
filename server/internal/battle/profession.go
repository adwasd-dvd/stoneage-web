package battle

import (
	"strings"

	"sa/server/internal/data"
)

type ProfessionSkillUse struct {
	MP, Rank int
	Self     bool
}

// ProfessionUse reports the targeting and MP rules for skill effects implemented here.
func ProfessionUse(skill data.ProfessionSkill, proficiency int) (ProfessionSkillUse, bool) {
	if skill.Use == 0 || proficiency < 100 {
		return ProfessionSkillUse{}, false
	}
	use := ProfessionSkillUse{MP: skill.MP, Rank: ProfessionAttackRank(proficiency)}
	switch skill.ID {
	case 22, 23, 38, 51:
	case 35, 36:
		use.Self = true
	case 21:
		use.Self = true
		use.Rank = min(10, max(1, (proficiency/100-1)/10+1))
		switch {
		case use.Rank >= 10:
			use.MP = 50
		case use.Rank >= 9:
			use.MP = 40
		case use.Rank >= 7:
			use.MP = 30
		case use.Rank >= 4:
			use.MP = 20
		default:
			use.MP = 10
		}
	default:
		return ProfessionSkillUse{}, false
	}
	return use, use.MP > 0
}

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
	if !target.Alive() || target.hidden {
		return
	}
	skill := c.ProfessionSkill
	if skill.ID == 21 || skill.ID == 35 || skill.ID == 36 {
		if target == f {
			b.useProfessionAssist(f, c, ev)
		}
		return
	}
	if target.Side() == f.Side() {
		return
	}
	switch skill.ID {
	case 22: // PROFESSION_BRUST
		// The original modifies WORKFIXSTR, while this strike uses WORKATTACKPOWER.
		// Restore the base here because Resolve uses FixAtk to rebuild the next turn.
		base := f.FixAtk
		f.FixAtk = base * (100 + c.ProfessionRank*3) / 100
		e, _ := b.attackOnce(f, target, attackOpts{name: skill.Name}, false)
		f.FixAtk = base
		e.ActorMP = f.MP
		*ev = append(*ev, e)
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
	case 38: // PROFESSION_SHIELD_ATTACK
		if c.ProfessionRank != 10 {
			f.Atk /= 2
		}
		e, _ := b.attackOnce(f, target, attackOpts{name: skill.Name}, false)
		e.ActorMP = f.MP
		*ev = append(*ev, e)
		if (e.Result == Normal || e.Result == Critical) && skill.AttackSprite != 0 && strings.Contains(skill.Options, "晕") {
			roll := b.randi(1, 100)
			chance := magicNum(skill.Options, "成%", -1) + c.ProfessionRank*4
			if roll < chance && target.Alive() && target.Status() == StNone && target.dizzy == 0 {
				target.dizzy = max(1, magicNum(skill.Options, "回%", 1))
			}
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

type professionModifier struct {
	percent, turns int
}

const (
	professionAttackMod = iota
	professionDefenseMod
	professionQuickMod
)

func (b *Battle) useProfessionAssist(f *Fighter, c Command, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	e := Event{Actor: f.Slot, Target: f.Slot, Kind: Magic, Result: MagicHit, HP: f.HP,
		Status: f.Status(), Guardian: -1, Skill: skill.Name, Effect: skill.AttackSprite, ActorMP: f.MP}
	if skill.ID == 21 && f.skillDuck > 0 {
		e.Result = MagicFail
		*ev = append(*ev, e)
		return
	}
	*ev = append(*ev, e)
	if skill.ID == 21 {
		avoid := [...]int{0, 10, 10, 25, 25, 30, 45, 45, 50, 60, 70}[rank]
		turns := 3
		if rank >= 10 {
			turns = 5
		} else if rank >= 6 {
			turns = 4
		}
		f.skillDuck, f.duckP, f.professionDuck = turns+1, avoid, true
		f.showProfessionModifier(37, avoid, ev)
		return
	}
	turns := 3
	if rank >= 10 {
		turns = 5
	} else if rank >= 5 {
		turns = 4
	}
	first, second := professionDefenseMod, professionAttackMod
	a, d := -(rank*2 + 10), rank*2+20
	displayA, displayD := a, d
	if skill.ID == 36 {
		first, second = professionQuickMod, professionDefenseMod
		a, d = rank*2+10, rank*2+20
		// GMSV stores a positive agility modifier and sends a negative popup.
		displayA, displayD = -a, d
	}
	f.professionModifiers[first] = professionModifier{a, turns}
	f.professionModifiers[second] = professionModifier{d, turns}
	f.showProfessionModifier(38+first, displayA, ev)
	f.showProfessionModifier(38+second, displayD, ev)
}

func (f *Fighter) showProfessionModifier(stat, value int, ev *[]Event) {
	*ev = append(*ev, Event{Actor: f.Slot, Target: f.Slot, Kind: StatChange, HP: f.HP,
		Status: f.Status(), Guardian: -1, Stat: stat, StatVal: value})
}

func (f *Fighter) applyProfessionModifiers() {
	// ITEM_equipEffect derives each temporary bonus from unmodified defense.
	for i, stat := range [...]*int{&f.Atk, &f.Def, &f.Quick} {
		if mod := f.professionModifiers[i]; mod.turns > 0 {
			*stat += f.FixDef * mod.percent / 100
		}
	}
}

func (f *Fighter) tickProfessionModifiers(ev *[]Event) {
	for i, mod := range f.professionModifiers {
		if mod.turns > 0 {
			f.professionModifiers[i].turns--
			if mod.turns == 1 {
				f.showProfessionModifier(38+i, -mod.percent, ev)
			}
		}
	}
}
