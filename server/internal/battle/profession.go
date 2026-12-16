package battle

import (
	"strings"

	"sa/server/internal/data"
)

// ProfessionTargetBattlePet occupies a target mode beyond the native spirit modes.
const ProfessionTargetBattlePet = data.MagicTargetAllRows + 1

type ProfessionSkillUse struct {
	MP, Rank   int
	Self       bool
	TargetMode int
}

type ProfessionPractice uint8

const (
	PracticeProfessionDodge ProfessionPractice = iota
	PracticeProfessionWeapon
	PracticeProfessionParry
	PracticeProfessionFire
	PracticeProfessionThunder
	PracticeProfessionIce
	PracticeProfessionStatusRecovery
	PracticeProfessionDualWeapon
)

// BATTLE_ProfessionStatusSeq checks the remaining abnormal turns after
// BATTLE_StatusSeq. Recovery affects the rider only and does not clear the status.
func (b *Battle) applyProfessionStatusRecovery(f *Fighter, ev *[]Event) {
	if !f.Player || !f.Alive() || f.ProfessionRecoveryRank <= 0 {
		return
	}
	if f.status[StParalysis] <= 0 && f.status[StSleep] <= 0 &&
		f.status[StStone] <= 0 && f.dizzy <= 0 && f.status[StIceArrow] <= 0 &&
		f.status[StEntwine] <= 0 && f.status[StDragnet] <= 0 && f.status[StEncloseShock] <= 0 {
		return
	}
	heal := min(f.MaxHP-f.HP, f.MaxHP*min(10, f.ProfessionRecoveryRank)*2/100)
	heal = max(0, heal)
	f.HP += heal
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Regen, Target: -1, Guardian: -1,
		HP: f.HP, Damage: heal, ActorMP: f.MP, Status: f.Status(), RideHP: f.rideHP()})
	if b.OnProfessionPractice != nil {
		b.OnProfessionPractice(f, PracticeProfessionStatusRecovery)
	}
}

// ProfessionUse reports the targeting and MP rules for skill effects implemented here.
func ProfessionUse(skill data.ProfessionSkill, proficiency int) (ProfessionSkillUse, bool) {
	if skill.Use == 0 || proficiency < 100 {
		return ProfessionSkillUse{}, false
	}
	use := ProfessionSkillUse{MP: skill.MP, Rank: ProfessionAttackRank(proficiency)}
	switch skill.ID {
	case 1:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 10, 10, 15, 15, 20, 20, 30, 30, 30, 35}[use.Rank]
	case 3:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 50, 50, 50, 50, 100, 100, 100, 100, 150, 150}[use.Rank]
		use.TargetMode = data.MagicTargetAllOtherSide
	case 6:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 10, 10, 20, 20, 25, 25, 25, 30, 30, 30}[use.Rank]
	case 7:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 30, 30, 35, 35, 40, 40, 45, 45, 50, 50}[use.Rank]
		use.TargetMode = data.MagicTargetAllOtherSide
	case 8:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 30, 30, 40, 40, 50, 50, 60, 70, 80, 100}[use.Rank]
		use.TargetMode = data.MagicTargetAllOtherSide
	case 9:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 30, 30, 35, 35, 40, 40, 45, 45, 50, 50}[use.Rank]
		use.TargetMode = data.MagicTargetOneRow
	case 10:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 5, 5, 5, 5, 10, 10, 10, 10, 10, 15}[use.Rank]
	case 11:
		use.Rank, use.MP, use.Self = ProfessionMagicRank(proficiency), 0, true
	case 12:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 10, 10, 10, 15, 15, 15, 15, 20, 20, 20}[use.Rank]
	case 13:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 30, 30, 40, 40, 60, 60, 70, 70, 80, 80}[use.Rank]
	case 14:
		use.Rank = ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 20, 20, 25, 25, 30, 30, 35, 35, 40, 40}[use.Rank]
	case 15, 16, 17:
		rank := ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 20, 20, 20, 30, 30, 30, 40, 40, 40, 50}[rank]
		use.TargetMode = data.MagicTargetOther
	case 22, 23, 24, 38, 39, 40, 42, 46, 48, 50, 51, 54, 55:
	case 41:
		use.TargetMode = data.MagicTargetOneRow
	case 34, 35, 36, 37, 59, 60, 61:
		use.Self = true
	case 52, 56, 58:
		use.TargetMode = data.MagicTargetOther
	case 57, 62:
		use.TargetMode = ProfessionTargetBattlePet
	case 66:
		use.Self = true
		magicRank := ProfessionMagicRank(proficiency)
		use.MP = [...]int{0, 5, 5, 5, 5, 5, 10, 10, 10, 15, 20}[magicRank]
		// Nature's ward uses the original whole proficiency for its effect.
		use.Rank = min(100, proficiency/100)
	case 67:
		use.MP, use.Rank, use.TargetMode = 50, min(100, proficiency/100), data.MagicTargetAllMySide
	case 68, 69, 70, 71, 72:
		use.MP, use.TargetMode = professionBoundaryCost(skill.ID, ProfessionMagicRank(proficiency))
		use.Rank = min(100, proficiency/100)
	case 21, 47:
		use.Self = true
		use.Rank = ProfessionMagicRank(proficiency)
		if skill.ID == 47 {
			break
		}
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
	return use, use.MP > 0 || skill.ID == 11
}

// ValidProfessionTarget follows the native command handlers in
// battle/profession_skill.c:801-1261, which only remap out-of-range numbers
// (toNo>19, toNo!=20&&toNo!=21, toNo<21) and never compare sides. The reference
// build leaves _PREVENT_TEAMATTACK undefined, so the same-side refusals in
// battle/battle.c:8922-8930, 8968-8974 and 9040-9049 are compiled out and
// profession skills may target allies (owner decision 12-09, #567). The caster
// itself stays excluded from attack targets as before.
func (b *Battle) ValidProfessionTarget(f *Fighter, target int, use ProfessionSkillUse) bool {
	switch use.TargetMode {
	case ProfessionTargetBattlePet:
		return target >= 0 && target < Slots && b.F[target].Alive() && b.F[target].Pet && !b.F[target].hidden
	case data.MagicTargetAllMySide:
		return target == 20+f.Side() && len(b.magicTargets(target, false)) != 0
	case data.MagicTargetOther:
		return target == 20 || target == 21 || target >= 0 && target < Slots && b.F[target].Alive() && !b.F[target].hidden
	case data.MagicTargetAllOtherSide:
		// PROFESSION_current / storm / doom accept either side (toNo 20 or 21).
		return (target == 20 || target == 21) && len(b.magicTargets(target, false)) != 0
	case data.MagicTargetOneRow:
		return target >= 23 && target <= 26 && len(b.magicTargets(target, false)) != 0
	default:
		if target < 0 || target >= Slots || !b.F[target].Alive() {
			return false
		}
		if use.Self {
			return target == f.Slot
		}
		return target != f.Slot
	}
}

func ProfessionMagicRank(proficiency int) int {
	return min(10, max(1, (proficiency/100-1)/10+1))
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
	if c.ProfessionSkill == nil {
		return
	}
	skill := c.ProfessionSkill
	if skill.ID >= 15 && skill.ID <= 17 {
		b.useProfessionEnclose(f, c, ev)
		return
	}
	if skill.ID == 56 {
		b.useProfessionDocile(f, c, ev)
		return
	}
	if skill.ID == 67 {
		b.useProfessionCallNature(f, c, ev)
		return
	}
	if skill.ID == 58 {
		// The catalog's selected slot does not change whom ENRAGE buffs.
		b.useProfessionAssist(f, c, ev)
		return
	}
	if skill.ID >= 68 && skill.ID <= 72 {
		b.useProfessionBoundary(f, c, ev)
		return
	}
	if skill.ID == 3 || skill.ID == 13 {
		if !f.validProfessionCharge(c) {
			return
		}
		f.professionCharge, f.professionChargeTurns = c, 1
		if skill.ID == 3 {
			f.professionChargeTurns = 2
		}
		if b.professionChargers == nil {
			b.professionChargers = make(map[*Fighter]struct{})
		}
		b.professionChargers[f] = struct{}{}
		f.showProfessionCharge(ev)
		return
	}
	if skill.ID >= 7 && skill.ID <= 9 {
		mode := data.MagicTargetAllOtherSide
		if skill.ID == 9 {
			mode = data.MagicTargetOneRow
		}
		if b.ValidProfessionTarget(f, c.Target, ProfessionSkillUse{TargetMode: mode}) {
			b.useProfessionAreaMagic(f, c, mode, ev)
		}
		return
	}
	if skill.ID == 41 {
		b.useProfessionConvolute(f, c, ev)
		return
	}
	if skill.ID == 52 && c.Target >= Slots {
		c.Target = 0
	}
	if c.Target < 0 || c.Target >= Slots {
		return
	}
	target := b.F[c.Target]
	if skill.ID == 11 {
		if target == f {
			b.useProfessionAttackMagic(f, target, c, ev)
		}
		return
	}
	if skill.ID == 1 || skill.ID == 6 || skill.ID == 10 || skill.ID == 12 || skill.ID == 14 {
		if !target.Alive() || skill.ID == 14 && target.hidden {
			target = b.professionMagicRetarget(f, c.Target)
		}
		if target.Alive() {
			b.useProfessionAttackMagic(f, target, c, ev)
		}
		return
	}
	if skill.ID == 39 {
		b.useProfessionThroughAttack(f, c, ev)
		return
	}
	if skill.ID == 50 {
		if target != nil && !target.hidden {
			b.useProfessionToxinWeapon(f, c, ev)
		}
		return
	}
	if !target.Alive() || target.hidden {
		return
	}
	if professionWardSkill(skill.ID) {
		if target == f {
			b.useProfessionWard(f, c, ev)
		}
		return
	}
	if skill.ID == 34 {
		if target == f {
			b.useProfessionScapegoat(f, c.ProfessionRank, ev)
		}
		return
	}
	if skill.ID == 21 || skill.ID == 35 || skill.ID == 36 || skill.ID == 37 || skill.ID == 47 {
		if target == f {
			b.useProfessionAssist(f, c, ev)
		}
		return
	}
	if skill.ID == 57 {
		if target.Pet {
			b.useProfessionEnragePet(f, target, c, ev)
		}
		return
	}
	if skill.ID == 62 {
		if target.Pet {
			b.useProfessionOblivion(f, target, c, ev)
		}
		return
	}
	if skill.ID == 52 {
		b.useProfessionInstigate(f, target, c, ev)
		return
	}
	// No same-side refusal: _PREVENT_TEAMATTACK is off in the reference build
	// (battle/battle.c:8922-8930, 9040-9049).
	switch skill.ID {
	case 42:
		b.useProfessionChaos(f, target, c, ev)
	case 46, 48:
		b.useProfessionControl(f, target, c, ev)
	case 22: // PROFESSION_BRUST
		// The original modifies WORKFIXSTR, while this strike uses WORKATTACKPOWER.
		// Restore the base here because Resolve uses FixAtk to rebuild the next turn.
		base := f.FixAtk
		f.FixAtk = base * (100 + c.ProfessionRank*3) / 100
		e, _ := b.attackOnce(f, target, professionFirstHit(skill.Name), false)
		f.FixAtk = base
		e.ActorMP = f.MP
		*ev = append(*ev, e)
	case 23, 55: // PROFESSION_CHAIN_ATK
		rank := c.ProfessionRank
		if rank%10 != 0 {
			rank++
		}
		divisor := 0.0
		if f.Weapon == data.ItemFist {
			divisor = float64(b.playerHits(f))
		}
		followUp := b.randi(1, 100) <= rank*5+15
		e, _ := b.attackOnce(f, target, professionFirstHit(skill.Name), false)
		e.ActorMP, e.Shoot, e.Effect = f.MP, 0, skill.ReadySprite
		e.Combo = followUp && f.Alive() && target.Alive()
		*ev = append(*ev, e)
		if e.Combo {
			// The B+ stream calls BATTLE_Attack once on the selected slot.
			opts := commandAttackOpts(f, skill.Name)
			opts.div = divisor
			follow, _ := b.attackOnce(f, target, opts, false)
			follow.ActorMP, follow.Shoot = f.MP, 0
			*ev = append(*ev, follow)
		}
	case 24: // PROFESSION_CHAIN_ATK_2
		target.Absorb = max(0, target.Absorb-1)
		target.Vanish = max(0, target.Vanish-1)
		target.professionTrapTurns = 0
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Attack, Target: target.Slot, Guardian: -1,
			Result: Feint, Combo: true, Skill: skill.Name, HP: target.HP, RideHP: target.rideHP(),
			Status: target.Status(), ActorHP: f.HP, ActorMP: f.MP})
		f.Atk = f.modifiedAttack() * (100 + c.ProfessionRank*2) / 100
		opts := commandAttackOpts(f, "")
		if f.Weapon == data.ItemFist {
			opts.div = float64(b.playerHits(f)) // gDamageDiv from BATTLE_CommandExec
		}
		// CHAIN_ATK_2 strikes defNo once (battle_event.c:8062-8095); no bow list.
		opts.singleTarget = true
		b.attackSeq(f, c.Target, opts, ev)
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
			if roll < chance && target.Alive() && !target.hasBattleStatus() {
				target.dizzy = max(1, magicNum(skill.Options, "回%", 1))
			}
		}
	case 40: // PROFESSION_DEAD_ATTACK
		if f.HP <= 10 {
			*ev = append(*ev, Event{Actor: f.Slot, Kind: Magic, Target: f.Slot, Guardian: -1,
				Result: MagicFail, Skill: skill.Name, HP: f.HP, Status: f.Status(), ActorMP: f.MP, RideHP: f.rideHP()})
			return
		}
		before := f.HP
		f.HP = before * (10 + 2*c.ProfessionRank) / 100
		f.professionAimTurns, f.professionAimAmount = 1, 80+2*c.ProfessionRank
		f.professionHit += f.professionAimAmount
		f.showProfessionModifier(1, f.HP-before, ev)
		e, _ := b.attackOnce(f, target, professionFirstHit(skill.Name), false)
		e.ActorMP = f.MP
		*ev = append(*ev, e)
	case 51: // PROFESSION_ATTACK_WEAK
		if target.Pet || target.Enemy() {
			f.Atk = f.Atk * (110 + c.ProfessionRank*2) / 100
		}
		loss := c.ProfessionRank + 10
		f.Quick = f.modifiedQuick() * (100 - loss) / 100
		*ev = append(*ev, Event{Actor: f.Slot, Kind: StatChange, Target: f.Slot, Guardian: -1,
			HP: f.HP, Status: f.Status(), Stat: 40, StatVal: -loss})
		e, _ := b.attackOnce(f, target, professionFirstHit(skill.Name), false)
		e.ActorMP = f.MP
		*ev = append(*ev, e)
	case 54: // PROFESSION_CAVALRY
		opts := professionFirstHit(skill.Name)
		opts.cavalryPetPercent = 60 + 2*c.ProfessionRank
		e, _ := b.attackOnce(f, target, opts, false)
		e.ActorMP = f.MP
		*ev = append(*ev, e)
	}
}

func (f *Fighter) validProfessionCharge(c Command) bool {
	if c.ProfessionSkill == nil {
		return false
	}
	switch c.ProfessionSkill.ID {
	case 3:
		return c.Target == 20 || c.Target == 21 // PROFESSION_doom
	case 13:
		return c.Target >= 0 && c.Target < Slots && c.Target != f.Slot // PROFESSION_fire_spear
	}
	return false
}

func (f *Fighter) ProfessionCharging() bool {
	return f.Alive() && f.professionChargeTurns > 0
}

func (f *Fighter) showProfessionCharge(ev *[]Event) {
	*ev = append(*ev, Event{Actor: f.Slot, Target: -1, Guardian: -1, Kind: Charge,
		HP: f.HP, Status: f.Status(), Skill: f.professionCharge.ProfessionSkill.Name, ActorMP: f.MP})
}

func (b *Battle) advanceProfessionCharge(f *Fighter, ev *[]Event) {
	f.professionChargeTurns--
	if f.professionChargeTurns > 0 {
		f.showProfessionCharge(ev)
		return
	}
	c := f.professionCharge
	f.professionCharge = Command{}
	delete(b.professionChargers, f)
	if c.ProfessionSkill.ID == 3 {
		b.useProfessionAreaMagic(f, c, data.MagicTargetAllOtherSide, ev)
		return
	}
	target := b.F[c.Target]
	if !target.Alive() {
		target = b.professionMagicRetarget(f, c.Target)
	}
	if target.Alive() {
		b.useProfessionAttackMagic(f, target, c, ev)
	}
}

// professionMagicRetarget replaces a fallen single target. An enemy target
// keeps the existing pickTarget rule. For an ally target, BATTLE_MultiList
// (battle/battle.c:270-299) draws another living fighter from that side. Its
// candidates come only from BATTLE_TargetCheck (battle.c:6740-6757), which
// takes no attacker and does not skip it, so the caster can be drawn, also
// when it is the only fighter left on its side. Only the direct command
// refuses the caster (ValidProfessionTarget).
func (b *Battle) professionMagicRetarget(f *Fighter, slot int) *Fighter {
	if slot/SideOffset != f.Side() {
		return b.pickTarget(f, slot)
	}
	if list := b.magicTargets(slot, false); len(list) > 0 {
		return b.F[list[0]]
	}
	return nil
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
		Status: f.Status(), Guardian: -1, Skill: skill.Name, Effect: skill.AttackSprite, ActorMP: f.MP, RideHP: f.rideHP()}
	if skill.ID == 21 && f.skillDuck > 0 {
		e.Result = MagicFail
		*ev = append(*ev, e)
		return
	}
	*ev = append(*ev, e)
	if skill.ID == 47 {
		turns := 1
		if rank >= 10 {
			turns = 3
		} else if rank >= 5 {
			turns = 2
		}
		f.professionTrapTurns, f.professionTrapDamage = turns, 100+rank*30
		return
	}
	if skill.ID == 37 {
		// GMSV sets the removal amount and timer, but leaves WORKHITRIGHT alone here.
		f.professionAimTurns, f.professionAimAmount = 2, 100
		return
	}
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
		f.appliedModifiers[i] = 0
		if mod := f.professionModifiers[i]; mod.turns > 0 {
			f.appliedModifiers[i] = f.FixDef * mod.percent / 100
			*stat += f.appliedModifiers[i]
		}
	}
}

func (f *Fighter) tickProfessionModifiers(ev *[]Event) {
	if f.professionTrapTurns > 0 {
		f.professionTrapTurns--
	}
	if f.professionAimTurns > 0 {
		f.professionAimTurns--
		if f.professionAimTurns == 0 {
			f.professionHit -= f.professionAimAmount
		}
	}
	for i, mod := range f.professionModifiers {
		if mod.turns > 0 {
			f.professionModifiers[i].turns--
			if mod.turns == 1 {
				f.showProfessionModifier(38+i, -mod.percent, ev)
			}
		}
	}
}

// springProfessionTrap redirects the hit to the attacker. The outgoing damage
// only determines whether it activates; damage and mounting use the trap owner's skill.
func springProfessionTrap(attacker, defender *Fighter, ev *Event) {
	defender.professionTrapTurns = 0
	full := defender.professionTrapDamage
	damage := full
	if attacker.riding() {
		var pet int
		damage, pet = attacker.professionDefenceSplit(full)
		attacker.Ride.HP = max(0, min(attacker.Ride.MaxHP, attacker.Ride.HP-pet))
		attacker.Ride.Sync()
		ev.PetDamage = max(0, pet)
		ev.Fall = attacker.Ride.HP == 0
		attacker.Ride.Fell = ev.Fall
	} else if attacker.unseatDeadMount() {
		ev.Fall = true
	}
	overkill := max(0, damage-attacker.HP)
	attacker.HP = max(0, min(attacker.MaxHP, attacker.HP-damage))
	ev.recordAttackerWake(attacker)
	if attacker.HP == 0 {
		attacker.KilledBy, attacker.KilledRide = defender.Slot, defender.riding()
		if attacker.Sprite != 101813 && attacker.Sprite != 101814 {
			threshold := ultimateThreshold(attacker.MaxHP)
			attacker.ultimate += overkill
			switch {
			case float64(full) >= threshold:
				ev.Fly = 2
			case overkill > 0 && float64(attacker.ultimate) >= threshold:
				ev.Fly = 1
			}
			if ev.Fly > 0 {
				attacker.Flown, attacker.ultimate = true, 0
			}
		}
	}
	ev.Result, ev.Damage, ev.ActorHP = Trapped, max(0, damage), attacker.HP
	ev.HP, ev.Status, ev.RideHP = defender.HP, defender.Status(), attacker.rideHP()
}

// The attack event still carries the original target's status. A redirected
// hit reports the attacker's change separately, as the native BM packet does.
func (ev *Event) recordAttackerWake(attacker *Fighter) {
	if attacker.status[StSleep] > 0 {
		attacker.status[StSleep] = 0
		status := attacker.Status()
		ev.ActorWakeStatus = &status
	}
}

// professionFirstHit is the strike battle_profession_attack_fun resolves
// itself for BRUST, CHAIN_ATK, DEAD_ATTACK, ATTACK_WEAK, CAVALRY and CHAOS.
func professionFirstHit(name string) attackOpts {
	return attackOpts{name: name, professionFirstHit: true, noStatus: true}
}

// commandAttackOpts are the options of a BATTLE_Attack call made inside a
// profession command. BATTLE_CommandExec sets the stone thrower's paralysis
// for the whole command (battle.c:8729-8731), so it reaches these strikes.
func commandAttackOpts(f *Fighter, name string) attackOpts {
	o := attackOpts{name: name}
	if f.Weapon == data.ItemBreakThrow {
		o.status, o.turns = StParalysis, 0
	}
	return o
}
