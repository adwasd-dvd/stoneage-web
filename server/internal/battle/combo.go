package battle

type turnAction struct {
	slot, dex int
	f         *Fighter
}

func basicMelee(f *Fighter, c Command) bool {
	return f.Alive() && f.canMove() && !f.throwing() && !f.hidden && f.charge < 0 &&
		c.Kind == Attack && (c.Skill == nil || c.Skill.Func == "PETSKILL_NormalAttack")
}

// planCombos is the original ComboCheck over the sorted action list.
func (b *Battle) planCombos(order []turnAction, cmds map[int]Command) [Slots]int {
	var ends [Slots]int
	for start := 0; start+1 < len(order); start++ {
		first := order[start]
		command := cmds[first.slot]
		if !basicMelee(first.f, command) {
			continue
		}
		end := start + 1
		for end < len(order) {
			next := order[end]
			nextCommand := cmds[next.slot]
			if !basicMelee(next.f, nextCommand) || next.f.Side() != first.f.Side() || nextCommand.Target != command.Target {
				break
			}
			end++
		}
		if end == start+1 {
			continue
		}
		chance := 50
		if first.f.Enemy() {
			chance = 20
		}
		if b.randi(1, 100) <= chance {
			ends[start] = end
			start = end - 1
		}
	}
	return ends
}

func (b *Battle) prepareTurnAction(action turnAction, command Command, ev *[]Event) (Command, bool) {
	f := action.f
	if b.F[action.slot] != f || !f.Alive() {
		return Command{}, false
	}
	c, ok := b.statusSeq(f, command, ev)
	if !ok || !f.Alive() {
		return c, false
	}
	if f.Pet && !(b.Turn == 1 && b.Surprised == 1-f.Side()) {
		return b.loyalCheck(f, c, ev)
	}
	return c, true
}

func (b *Battle) executeCombo(group []turnAction, cmds map[int]Command, ev *[]Event) []*Fighter {
	var participants []*Fighter
	var commands []Command
	canCombine := true
	target := cmds[group[0].slot].Target
	for _, action := range group {
		c, ok := b.prepareTurnAction(action, cmds[action.slot], ev)
		if ok {
			participants = append(participants, action.f)
			commands = append(commands, c)
			canCombine = canCombine && basicMelee(action.f, c) && c.Target == target
		}
	}
	if len(participants) < 2 || !canCombine {
		for i, f := range participants {
			if over, _ := b.Over(); over {
				break
			}
			if !f.Alive() {
				continue
			}
			b.act(f, commands[i], ev)
			b.afterAct(f, ev)
			f.tickProfessionBoundary(ev)
			b.withdrawPetsOfFlownPlayers(ev)
			b.reviveKnockedOutPlayers(cmds, ev)
			b.settleActionRewards(f, nil)
		}
		return nil
	}

	defender := b.pickTarget(participants[0], target)
	if defender == nil {
		participants[0].tickProfessionBoundary(ev)
		return nil
	}
	var impact comboImpact
	for i, f := range participants {
		e, _ := b.attackOnce(f, defender, attackOpts{name: "合击", combined: &impact}, false)
		if i == len(participants)-1 && (e.Result != Trapped || impact.player > 0) {
			impact.apply(f, defender, &e)
		}
		*ev = append(*ev, e)
		b.afterAct(f, ev)
	}
	// GMSV resolves an actual combo as the lead entry's command.
	participants[0].tickProfessionBoundary(ev)
	return participants
}

// comboImpact keeps the target's hit points intact until every participant
// has struck. The normal hit animation keeps each attacker's own damage.
type comboImpact struct {
	player, pet int
}

func (c *comboImpact) add(defender *Fighter, damage int, ev *Event) {
	ev.Damage = damage
	if defender.riding() {
		num, den := defender.RiderDamageShare()
		share := damage * num / den
		ev.Damage, ev.PetDamage = max(1, share), damage-share
	}
	c.player += ev.Damage
	c.pet += ev.PetDamage
}

func (c *comboImpact) apply(attacker, defender *Fighter, ev *Event) {
	if defender.riding() && c.pet > 0 {
		defender.Ride.HP = max(0, defender.Ride.HP-c.pet)
		ev.Fall = defender.Ride.HP == 0
		defender.Ride.Fell = ev.Fall
	}
	overkill := max(0, c.player-defender.HP)
	defender.HP = max(0, defender.HP-c.player)
	ev.HP, ev.RideHP = defender.HP, defender.rideHP()
	if defender.HP > 0 {
		return
	}
	ev.Dead = true
	defender.KilledBy, defender.KilledRide = attacker.Slot, attacker.riding()
	if defender.Sprite != 101813 && defender.Sprite != 101814 {
		threshold := ultimateThreshold(defender.MaxHP)
		defender.ultimate += overkill
		switch {
		case float64(c.player) >= threshold:
			ev.Fly = 2
		case overkill > 0 && float64(defender.ultimate) >= threshold:
			ev.Fly = 1
		}
		if ev.Fly > 0 {
			defender.Flown, defender.ultimate = true, 0
		}
	}
}
