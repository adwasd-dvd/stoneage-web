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
	if command.swapWait {
		// Instigation may set Attack during status processing. Until
		// recall the pet can still be hit, but must not counterattack.
		f.com, f.guard = None, false
	}
	if !ok || !f.Alive() {
		return c, false
	}
	if f.Pet && !(b.Turn == 1 && b.Surprised == 1-f.Side()) {
		// A status override (e.g. confusion) can replace the command.
		c.swapWait = command.swapWait
		return b.loyalCheck(f, c, ev)
	}
	return c, true
}

// executeCombo is the BATTLE_COM_COMBO branch of BATTLE_Battling for one
// planned group (battle.c:8798-8802, 10387-10434).
//
// Only the entry that opens the group goes through BATTLE_PetLoyalCheck.
// ComboCheck2 then asks whether a later member can still act; if none can,
// the opener attacks alone. Members absorbed into the combo only run their
// status sequence and must still be able to move. When the opener cannot
// combine, the next member opens the rest of the group without a new roll.
func (b *Battle) executeCombo(group []turnAction, cmds map[int]Command, ev *[]Event) []*Fighter {
	target := cmds[group[0].slot].Target
	for len(group) > 0 {
		// BATTLE_Battling stops taking entries once one side is gone; a
		// member left after a solo strike ended the battle must not tick.
		if over, _ := b.Over(); over {
			return nil
		}
		lead := group[0]
		c, ok := b.prepareTurnAction(lead, cmds[lead.slot], ev)
		rest := group[1:]
		if !ok || !basicMelee(lead.f, c) || c.Target != target || !comboFollowerReady(rest) {
			b.soloComboMember(lead.f, c, ok, cmds, ev)
			group = rest
			continue
		}
		participants := []*Fighter{lead.f}
		for _, action := range rest {
			f := action.f
			if b.F[action.slot] != f || !f.Alive() {
				continue
			}
			if _, ok := b.statusSeq(f, cmds[action.slot], ev); !ok || !f.Alive() || !f.canMove() {
				continue
			}
			participants = append(participants, f)
		}
		return b.strikeTogether(participants, target, ev)
	}
	return nil
}

// comboFollowerReady is ComboCheck2: a later member of the group is alive
// and able to move before its own status sequence runs.
func comboFollowerReady(rest []turnAction) bool {
	for _, action := range rest {
		if action.f.Alive() && action.f.canMove() {
			return true
		}
	}
	return false
}

func (b *Battle) soloComboMember(f *Fighter, c Command, ok bool, cmds map[int]Command, ev *[]Event) {
	if over, _ := b.Over(); over || !ok || !f.Alive() {
		return
	}
	b.act(f, c, ev)
	b.afterAct(f, ev)
	f.tickProfessionBoundary(ev)
	b.withdrawPetsOfFlownPlayers(ev)
	b.syncSharedMounts(ev)
	b.reviveKnockedOutPlayers(cmds, ev)
	b.settleActionRewards(f, nil)
}

// strikeTogether is BATTLE_Combo (battle_event.c:5336). Every member strikes
// without the dodge or guardian checks and the summed damage lands on the
// last strike. The events of one combo share a Joint number so the client
// can bring the attackers in together, as the single "BY" block does.
func (b *Battle) strikeTogether(participants []*Fighter, target int, ev *[]Event) []*Fighter {
	defender := b.pickTarget(participants[0], target)
	if defender == nil {
		participants[0].tickProfessionBoundary(ev)
		return nil
	}
	b.jointSeq++
	var impact comboImpact
	for i, f := range participants {
		// BATTLE_Combo returns before a strike once the defender or the
		// striking member is down. No further entries are written and the
		// summed damage, applied only on the last listed member, is lost.
		if defender.HP <= 0 || !f.Alive() {
			break
		}
		// Capture the actual strike and any final settlement together. An
		// earlier strike may still change a ride immediately (e.g. needle).
		before := b.readRideStates()
		// attackOnce is called directly: a combo has no counter phase.
		e, _ := b.attackOnce(f, defender, attackOpts{name: "合击", combined: &impact}, false)
		// BATTLE_DamageSub2 still settles accumulated damage when the
		// final needle hit has already defeated the target.
		if i == len(participants)-1 && (impact.player > 0 || (!e.Dead && e.Result != Trapped)) {
			impact.apply(f, defender, &e)
		}
		e.RideUpdates = b.changedRides(before)
		e.Joint = b.jointSeq
		*ev = append(*ev, e)
	}
	for _, f := range participants {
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
	ev.Damage, ev.PetDamage = damage, 0
	// A nullified strike has no share. Keep the rider's minimum one
	// point for effective damage, even when the integer share is zero.
	if damage > 0 && defender.riding() {
		num, den := defender.RiderDamageShare()
		share := damage * num / den
		ev.Damage, ev.PetDamage = max(1, share), damage-share
	}
	c.player += ev.Damage
	c.pet += ev.PetDamage
}

func (c *comboImpact) apply(attacker, defender *Fighter, ev *Event) {
	var targetFell bool
	if defender.riding() && c.pet > 0 {
		defender.Ride.HP = max(0, defender.Ride.HP-c.pet)
		defender.Ride.Sync()
		defender.Ride.Fell = defender.Ride.HP == 0
		targetFell = defender.Ride.Fell
	} else if c.player > 0 {
		targetFell = defender.unseatDeadMount()
	}
	overkill := max(0, c.player-defender.HP)
	defender.HP = max(0, defender.HP-c.player)
	ev.HP = defender.HP
	targetRideHP := defender.rideHP()
	// A trap reports the attacker in the legacy ride fields. The target
	// still pays the prior sum; Joint publishes both final states by slot.
	if ev.Result != Trapped {
		ev.Fall = ev.Fall || targetFell
		ev.RideHP = targetRideHP
	}
	if defender.HP > 0 {
		return
	}
	if !ev.Dead {
		ev.Dead = true
		defender.KilledBy, defender.KilledRide = attacker.Slot, attacker.riding()
	}
	if !defender.Flown && defender.Sprite != 101813 && defender.Sprite != 101814 {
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
