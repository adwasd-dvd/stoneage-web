package battle

func (b *Battle) dragnetChance(side, chance int) int {
	eligible := 0
	for _, f := range b.F[side*SideOffset : (side+1)*SideOffset] {
		// A defeated entry still occupies its original battle slot.
		if f != nil && !f.Escaped && !f.Flown && f.status[StDragnet] <= 0 {
			eligible++
		}
	}
	return chance * eligible / SideOffset
}

func (b *Battle) useProfessionControl(a, target *Fighter, c Command, ev *[]Event) {
	skill := c.ProfessionSkill
	status, chance, turns := StEntwine, 40, 5
	if skill.ID == 48 {
		status, chance, turns = StDragnet, 30, 2
	}
	chance = magicNum(skill.Options, "成%", chance) + 5*c.ProfessionRank
	turns = max(1, magicNum(skill.Options, "回%", turns))
	if status == StDragnet {
		chance = b.dragnetChance(target.Side(), chance)
	}
	e := Event{Actor: a.Slot, Kind: Magic, Result: MagicFail, Target: target.Slot, Guardian: -1,
		Skill: skill.Name, Effect: skill.AttackSprite, HP: target.HP, Status: target.Status(),
		ActorMP: a.MP, RideHP: target.rideHP()}
	if b.randi(1, 100) >= chance || target.hasBattleStatus() {
		*ev = append(*ev, e)
		return
	}
	target.status[status] = turns + 1
	e.Status, e.Result = status, MagicHit
	*ev = append(*ev, e)
	if status == StDragnet {
		target.professionCharge, target.professionChargeTurns = Command{}, 0
		target.chargeQueued = false
		delete(b.professionChargers, target)
		return
	}
	// The reference changes WORKFIXDEX until BATTLE_PreCommandSeq rebuilds
	// it, and clears only the command pending at the time of the hit.
	loss := magicNum(skill.Options, "敏%", 30) + 4*c.ProfessionRank
	target.entwineRound, target.entwineBaseQuick = b.Turn+1, target.FixQuick
	target.FixQuick -= fixedStatLoss(target.modifiedQuick(), loss)
	target.showProfessionModifier(40, -loss, ev)
}
