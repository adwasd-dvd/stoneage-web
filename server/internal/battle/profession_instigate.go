package battle

import "fmt"

func (b *Battle) useProfessionInstigate(a, target *Fighter, c Command, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	event := Event{Actor: a.Slot, Target: target.Slot, Guardian: -1, Kind: Magic,
		Skill: skill.Name, Effect: skill.AttackSprite, ActorMP: a.MP, HP: target.HP,
		Status: target.Status(), RideHP: target.rideHP(),
		Att: fmt.Sprintf("0|0|0|0|0|%d", skill.ReadySprite)}
	if target.Player {
		if b.Notice != nil {
			b.Notice(a.Slot, "不可施於人物身上")
		}
		*ev = append(*ev, event)
		return
	}
	if b.randi(1, 100) >= magicNum(skill.Options, "成%", 20)+5*rank || target.hasBattleStatus() {
		event.Result = MagicFail
		*ev = append(*ev, event)
		return
	}
	turns := max(1, magicNum(skill.Options, "回%", 2))
	if rank == 10 {
		turns = 4
	}
	target.status[StInstigate], target.instigateLoss = turns+1, rank+10
	event.Result, event.Status = MagicHit, StInstigate
	*ev = append(*ev, event)
	for stat := 38; stat <= 40; stat++ {
		target.showProfessionModifier(stat, -target.instigateLoss, ev)
	}
}

// Both effects scan forward from a random position, skipping the actor.
// Confusion chooses a random side, while instigation always chooses its own.
func (b *Battle) disorientedAttack(f *Fighter, side int) Command {
	pos := b.randi(0, SideOffset-1)
	for range SideOffset {
		pos = (pos + 1) % SideOffset
		target := side*SideOffset + pos
		if target != f.Slot && b.F[target].Alive() && !b.F[target].hidden {
			return Command{Kind: Attack, Target: target}
		}
	}
	return Command{Kind: Attack, Target: -1}
}

func (f *Fighter) applyInstigateLoss() {
	// BATTLE_StatusSeq changes FIX values after the turn order was decided.
	// Its ordinary attack continues to use this turn's working attack power.
	for i, value := range [...]*int{&f.FixAtk, &f.FixDef, &f.FixQuick} {
		delta := fixedStatLoss(*value+f.appliedModifiers[i], f.instigateLoss)
		f.instigateRestore[i] += delta
		*value -= delta
	}
}
