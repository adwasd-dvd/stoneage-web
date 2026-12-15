package battle

import "fmt"

func (b *Battle) useProfessionEnclose(caster *Fighter, c Command, ev *[]Event) {
	slot := c.Target
	if slot < 0 {
		return
	}
	if slot >= Slots {
		slot = 0
	}
	target := b.F[slot]
	if !target.Alive() || target.hidden {
		candidates := b.targetable(slot / SideOffset)
		if len(candidates) == 0 {
			return
		}
		target = b.F[candidates[b.randi(0, len(candidates)-1)]]
	}
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	index := skill.ID - 15
	status := [...]int{StFireEnclose, StThunderEnclose, StIceEnclose}[index]
	practice := [...]ProfessionPractice{PracticeProfessionFire, PracticeProfessionThunder, PracticeProfessionIce}[index]
	turns := max(1, magicNum(skill.Options, "回%", 1))
	event := Event{Actor: caster.Slot, Target: target.Slot, Guardian: -1, Kind: Magic, Result: MagicFail,
		Skill: skill.Name, Effect: skill.AttackSprite, ActorMP: caster.MP, HP: target.HP, Status: target.Status(),
		RideHP: target.rideHP(), Att: fmt.Sprintf("0|0|0|0|0|%d", skill.ReadySprite)}
	if b.randi(1, 100) < magicNum(skill.Options, "成%", 100)+5*rank && !target.hasBattleStatus() {
		target.status[status], target.encloseRank = turns+1, rank
		event.Result, event.Status = MagicHit, status
		if caster.Player && b.OnProfessionPractice != nil {
			b.OnProfessionPractice(caster, practice)
		}
	}
	*ev = append(*ev, event)
}

func (b *Battle) applyEncloseHit(attacker, defender *Fighter) {
	for coat := StFireEnclose; coat <= StThunderEnclose; coat++ {
		if attacker.status[coat] <= 0 {
			continue
		}
		rank := attacker.encloseRank
		if b.randi(1, 100) < 20+2*rank && !defender.hasBattleStatus() {
			turns := 1
			if coat != StThunderEnclose {
				switch {
				case rank >= 10:
					turns = 3
				case rank >= 5:
					turns = 2
				}
			}
			defender.status[StEncloseBurn+coat-StFireEnclose] = turns + 1
		}
		return
	}
}

func (b *Battle) tickEncloseBurn(f *Fighter, ev *[]Event) {
	// BATTLE_StatusSeq uses the afflicted fighter as both sides of the fire
	// calculation. It subtracts character HP directly, even when mounted.
	damage := professionMagicDamage(f, f, ProfessionFire, f.status[StEncloseBurn]*50, false)
	f.HP = max(0, f.HP-damage)
	if !f.Alive() {
		f.charge, f.KilledBy = -1, -1
	}
	*ev = append(*ev, Event{Actor: f.Slot, Target: f.Slot, Kind: Magic, Result: MagicDamage, Guardian: -1,
		Skill: "火附体", Damage: damage, HP: f.HP, ActorHP: f.HP, ActorMP: f.MP, Status: f.Status(),
		RideHP: f.rideHP(), Dead: f.HP == 0, Effect: 101699, Att: "0|0|0|0|0|101699"})
}

func (f *Fighter) tickEncloseFrost(ev *[]Event) {
	// GMSV writes 90% of raw DEX into FIXDEX after initiative has been chosen.
	rawDex := f.Base[3]
	reduced := int(rawDex*0.9) - f.appliedModifiers[professionQuickMod]
	f.encloseQuickRestore += f.FixQuick - reduced
	f.FixQuick = reduced
	*ev = append(*ev, Event{Actor: f.Slot, Target: f.Slot, Kind: Magic, Result: MagicHit, Guardian: -1,
		Skill: "冰附体", HP: f.HP, ActorHP: f.HP, ActorMP: f.MP, Status: f.Status(), RideHP: f.rideHP(),
		Effect: 101700, Att: "0|0|0|0|0|27692"})
	f.showProfessionModifier(40, -int(rawDex*0.1/100), ev)
}
