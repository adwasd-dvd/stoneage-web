package battle

import (
	"fmt"

	"sa/server/internal/data"
)

const (
	ProfessionFire = iota
	ProfessionThunder
	ProfessionIce
)

func (b *Battle) useProfessionAttackMagic(f, t *Fighter, c Command, ev *[]Event) {
	b.castProfessionAttackMagic(f, []int{t.Slot}, c, ev)
}

func (b *Battle) useProfessionAreaMagic(f *Fighter, c Command, mode int, ev *[]Event) {
	targets := b.magicTargets(c.Target, false)
	limit := c.ProfessionRank
	if c.ProfessionSkill.ID == 3 {
		limit = [...]int{0, 2, 2, 4, 4, 6, 6, 8, 10, 10, 10}[limit]
	}
	if mode == data.MagicTargetAllOtherSide && limit < len(targets) {
		// Draw without replacement. Both sides include their lead battle slot.
		for i := range limit {
			j := b.randi(i, len(targets)-1)
			targets[i], targets[j] = targets[j], targets[i]
		}
		targets = targets[:limit]
	}
	if len(targets) > 0 {
		b.castProfessionAttackMagic(f, targets, c, ev)
	}
}

func (b *Battle) castProfessionAttackMagic(f *Fighter, targets []int, c Command, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	element, power := ProfessionThunder, rank*10+200
	training := PracticeProfessionThunder
	effect, xCol := skill.AttackSprite, 4
	chance := 0
	firstSide := b.F[targets[0]].Side()
	switch skill.ID {
	case 1:
		element, power = ProfessionFire, rank*10+100
		training = PracticeProfessionFire
		chance = rank + 12
		effect, xCol = 101688, 9
		if firstSide == 1 {
			xCol = 11
		}
		if rank >= 10 {
			effect, chance = 101686, 25
		} else if rank >= 5 {
			effect = 101687
		}
	case 3:
		element = -1
		power = [...]int{0, 200, 200, 250, 250, 300, 300, 350, 400, 450, 550}[rank]
		if firstSide == 0 {
			effect, xCol = 101639, 9
		}
	case 7:
		element, training = ProfessionIce, PracticeProfessionIce
		power = [...]int{0, 120, 120, 120, 140, 140, 160, 160, 180, 180, 200}[rank]
		if firstSide == 0 {
			effect, xCol = 101677, 9
		}
	case 8:
		power = [...]int{0, 50, 10, 10, 10, 150, 150, 150, 200, 200, 300}[rank]
	case 9:
		element, training = ProfessionFire, PracticeProfessionFire
		power = [...]int{0, 160, 160, 180, 180, 220, 220, 260, 280, 320, 360}[rank]
	case 10:
		element, power = -1, rank*10+20
		if firstSide == 0 {
			effect, xCol = 101623, 9
		}
	case 11:
		element, power, xCol = -1, 0, 9
		if f.HP > 1 {
			power = f.HP * (rank*5 + 10) / 100
		}
		effect = [...]int{0, 101692, 101692, 101691, 101691, 101691, 101691, 101690, 101690, 101690, 101689}[rank]
	case 12:
		element, training = ProfessionIce, PracticeProfessionIce
		power = rank*10 + 130
		if rank == 10 {
			power = 250
		}
		if firstSide == 0 {
			effect, xCol = 101649, 9
		}
	case 13:
		element, training = ProfessionFire, PracticeProfessionFire
		power = [...]int{0, 100, 100, 100, 200, 200, 300, 350, 400, 450, 800}[rank]
		if firstSide == 0 {
			effect, xCol = 101642, 9
		}
	case 14:
		element, training = ProfessionIce, PracticeProfessionIce
		xCol = 11
		if firstSide == 0 {
			xCol = 9
		}
	}
	if element >= 0 && f.Player && b.OnProfessionPractice != nil {
		b.OnProfessionPractice(f, training)
	}
	if b.randi(1, 100) <= chance {
		power = power * 3 / 2
	}
	power = int(float64(power) + float64(power)*(float64(f.Suit.MagicPower)/100))
	if f.Suit.MagicPowerChance != 0 && b.Rnd.IntN(100) < 30 {
		power = int(float64(power) + float64(power)*(float64(f.Suit.MagicPowerChance)/100))
	}
	power = max(0, power) * b.randi(98, 102) / 100
	animation := fmt.Sprintf("0|0|%d|%d|%d|%d", field(skill.Options, 2), field(skill.Options, xCol),
		field(skill.Options, xCol+1), skill.ReadySprite)
	recoverHP, recoverMP := 0, 0
	for i, slot := range targets {
		t := b.F[slot]
		e := Event{Actor: f.Slot, Kind: Magic, Target: t.Slot, Guardian: -1,
			Skill: skill.Name, Result: MagicDamage, Effect: effect, ActorMP: f.MP, ActorHP: f.HP,
			HP: t.HP, Status: t.Status(), RideHP: t.rideHP(), Att: animation, Combo: i+1 < len(targets)}
		avoid := professionMagicDodge(f, t, element)
		areaCanMiss := skill.ID == 7 || skill.ID == 8
		chargedCanMiss := skill.ID == 3 || skill.ID == 13
		if t.hidden || b.randi(1, 100) <= avoid ||
			areaCanMiss && b.randi(1, 100) >= 75 || chargedCanMiss && b.randi(1, 100) >= 90 {
			e.Result = Dodge
		} else {
			hitPower := power
			if skill.ID == 14 {
				hitPower = professionIceMirrorPower(t, rank)
			}
			if t.Suit.MagicReduction > 0 {
				hitPower = int(float64(hitPower) - float64(hitPower)*(float64(t.Suit.MagicReduction)/100))
				power = hitPower
			}
			hit := professionMagicDamage(f, t, element, hitPower, skill.ID == 3)
			if element == ProfessionThunder && t.status[StWater] > 0 && b.randi(1, 100) < 75 {
				hit *= 3
			}
			if skill.ID == 7 && b.randi(1, 100) < 30 && !t.hasBattleStatus() {
				t.status[StWater] = [...]int{0, 1, 1, 1, 2, 3, 3, 4, 4, 5, 5}[rank]
			}
			switch skill.ID {
			case 10:
				if !t.hasBattleStatus() {
					t.status[StBloodWorms] = [...]int{0, 3, 3, 3, 3, 4, 4, 4, 5, 5, 6}[rank]
					t.professionWormCaster = f
				}
				rate := (rank/4)*5 + 5
				if rank == 10 {
					rate = 20
				}
				recoverHP += hit * rate / 100
			case 11:
				rate := [...]int{0, 40, 40, 45, 45, 50, 50, 55, 55, 55, 60}[rank]
				recoverMP += hit * rate / 100
			case 12:
				if !t.hasBattleStatus() {
					chance := [...]int{0, 10, 15, 15, 15, 20, 20, 20, 25, 25, 25}[rank]
					if b.randi(0, 100) <= chance {
						t.professionIceLoss = [...]int{0, 10, 10, 10, 10, 20, 20, 20, 25, 25, 25}[rank]
						t.status[StIceArrow] = [...]int{0, 2, 2, 2, 2, 2, 3, 3, 3, 3, 4}[rank]
					}
				}
			}
			b.applyProfessionMagicDamage(f, t, hit, &e)
			if skill.ID == 3 && rank == 10 && t.Alive() {
				t.status[StFear] = 4
				e.Status = t.Status()
			}
		}
		*ev = append(*ev, e)
	}
	b.restoreProfessionBlood(f, recoverHP, recoverMP, ev)
}

// The raw spell numbers use fire, ice, thunder, while the reference
// damage formula switches the ice and thunder work fields.
var professionDamageElement = [...]int{ProfessionFire, ProfessionIce, ProfessionThunder}

// professionMagicDodge is PROFESSION_MAGIC_DODGE. element < 0 is a skill
// without an element (analysis_profession_parameter returns magic_type -1).
//
// Deliberate deviation (owner decision 12-09, #567): battle/battle_magic.c:4851-4853
// adds CHAR_WORK_F_RESIST + magic_type - 1 for every magic_type != 0. For the
// non-elemental THROUGH and CONVOLUTE (magic_type -1) that reads two fields
// before F_RESIST, CHAR_WORK_I_PROFICIENCY (include/char_base.h:1294-1297), so
// half of the defender's own ice proficiency becomes dodge. That read is outside
// the resistance fields and is not replicated. The check is meant for elemental
// spells only, the same guard Robin's fix gives the proficiency term below
// (magic_type > 0, battle_magic.c:4864-4866).
func professionMagicDodge(f, t *Fighter, element int) int {
	avoid := min(20.0, float64(t.Level)*0.15)
	if t.Player {
		avoid = float64(t.Luck)*3 + float64(t.EquippedMagic.Dodge)*0.4
	}
	if element >= 0 {
		if t.Player {
			avoid += float64(t.professionWard.resistance(element)) * 0.5
		}
		avoid -= float64(f.ProfessionMagicPractice[element]) * 0.2
	}
	return int(avoid)
}

func professionMagicDamage(f, t *Fighter, element, power int, doom bool) int {
	if element < 0 && !doom {
		return power
	}
	spiritKind := [...]int{magFire, magThunder, magIce}
	spirit := 0
	component := func(damageElement, suitElement int) int {
		if t.magStatus == spiritKind[damageElement] {
			spirit = t.magN
		}
		equipped := t.EquippedMagic.ProfessionResist[damageElement] + t.EquippedMagic.ProfessionSuit[suitElement]
		ward := t.professionWard.resistance(damageElement)
		practice := f.ProfessionMagicPractice[damageElement]
		return int(float64(power) * float64(100+practice) * float64(100-ward) * float64(100-equipped) * float64(100-spirit) / 100000000)
	}
	if doom {
		// GMSV retains the last spirit modifier while evaluating all three elements.
		total := component(ProfessionFire, ProfessionFire)
		total += component(ProfessionThunder, ProfessionIce)
		total += component(ProfessionIce, ProfessionThunder)
		return max(0, total/3)
	}
	return max(0, component(professionDamageElement[element], element))
}

func professionIceMirrorPower(t *Fighter, rank int) int {
	defense := float32(t.rideDef())
	baseDefense := float32(int(t.Base[2]) / 100)
	rate := float32(rank*5 + 5)
	if rank >= 10 {
		rate = 60
	}
	power := 120 + int(defense*rate/100+(defense-baseDefense)*rate/200)
	if t.Enemy() {
		return min(800, power)
	}
	return power
}

func (b *Battle) applyProfessionMagicDamage(f, t *Fighter, damage int, e *Event) {
	if t.riding() {
		ratio := 5
		if b.fieldAttr > 0 && b.fieldAttr <= len(t.Attr) {
			ratio = b.charaRatio(t, b.fieldAttr-1)
		}
		// An overkill on the rider passes the unused damage to the mount.
		player := min(t.HP, damage*ratio/10)
		e.PetDamage, damage = damage-player, player
		t.Ride.HP = max(0, t.Ride.HP-e.PetDamage)
		t.Ride.Sync()
		e.Fall = t.Ride.HP == 0
		t.Ride.Fell = e.Fall
	}
	t.HP = max(0, t.HP-damage)
	t.status[StSleep] = 0
	if t.HP == 0 {
		e.Dead = true
		t.KilledBy, t.KilledRide = f.Slot, f.riding()
	}
	e.Damage, e.HP, e.Status, e.RideHP, e.ActorHP = damage, t.HP, t.Status(), t.rideHP(), f.HP
}

func (b *Battle) useProfessionDocile(f *Fighter, c Command, ev *[]Event) {
	target := c.Target
	if target >= Slots {
		target = 0 // PROFESSION_docile normalizes non-single targets.
	}
	skill := c.ProfessionSkill
	for _, slot := range b.magicTargets(target, false) {
		t := b.F[slot]
		if t.Player {
			b.addCaptureBonus(t, 10+c.ProfessionRank*2)
		}
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Magic, Result: MagicHit, Target: slot,
			Guardian: -1, Skill: skill.Name, Effect: skill.AttackSprite,
			Att: fmt.Sprintf("0|0|0|0|0|%d", skill.ReadySprite), HP: t.HP, Status: t.Status(),
			RideHP: t.rideHP(), ActorMP: f.MP})
	}
}

func (b *Battle) useProfessionCallNature(f *Fighter, c Command, ev *[]Event) {
	if c.Target != 20+f.Side() {
		return
	}
	targets := b.magicTargets(c.Target, false)
	shares := len(targets)
	for _, slot := range targets {
		if b.F[slot].riding() {
			shares++
		}
	}
	if shares == 0 {
		return
	}

	// BATTLE_COM_S_CALL_NATURE uses whole proficiency to set the pool and
	// counts a mounted fighter twice, whether either half is already full.
	pool := 500
	for _, tier := range [...]struct{ minimum, pool int }{
		{100, 5000}, {96, 4500}, {91, 4000}, {86, 3500}, {81, 3000},
		{61, 2500}, {41, 2000}, {21, 1000},
	} {
		if c.ProfessionRank >= tier.minimum {
			pool = tier.pool
			break
		}
	}
	perTarget := pool / shares
	effect := sprHeal3
	if perTarget <= 100 {
		effect = sprHeal1
	} else if perTarget <= 300 {
		effect = sprHeal2
	}
	ready := c.ProfessionSkill.ReadySprite
	if c.Target == 20 {
		ready = 101772
	}
	animation := fmt.Sprintf("0|0|0|0|0|%d", ready)
	for i, slot := range targets {
		target := b.F[slot]
		healed := max(0, min(perTarget, target.MaxHP-target.HP))
		target.HP += healed
		mountHealed := 0
		if target.riding() {
			mountHealed = max(0, min(perTarget, target.Ride.MaxHP-target.Ride.HP))
			target.Ride.HP += mountHealed
			target.Ride.Sync()
		}
		if !b.NoRisk && target.Pet && !target.recovered {
			target.recovered = true
			target.AIDelta += aiFixPetRecovery
		}
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Magic, Result: MagicHeal, Target: slot,
			Guardian: -1, Skill: c.ProfessionSkill.Name, Effect: effect, Att: animation,
			HP: target.HP, Damage: healed, PetDamage: mountHealed, RideHP: target.rideHP(),
			Status: target.Status(), ActorMP: f.MP, Combo: i+1 < len(targets)})
	}
}

func (b *Battle) restoreProfessionBlood(f *Fighter, hp, mp int, ev *[]Event) {
	hp, mp = max(0, min(hp, f.MaxHP-f.HP)), max(0, min(mp, f.MaxMP-f.MP))
	if hp == 0 && mp == 0 || !f.Alive() {
		return
	}
	f.HP += hp
	f.MP += mp
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Regen, Target: -1, Guardian: -1,
		Damage: hp, MPDamage: mp, HP: f.HP, Status: f.Status(), ActorMP: f.MP})
}

func (b *Battle) tickProfessionWorms(f *Fighter, ev *[]Event) {
	// The reference stores a 1–10 magic rank, then converts it a second time
	// when ticking. The second conversion always yields rank one.
	damage, petDamage := 40, 0
	fall := false
	if f.riding() {
		damage, petDamage = 20, 20
		f.Ride.HP = max(0, f.Ride.HP-petDamage)
		f.Ride.Sync()
		fall = f.Ride.HP == 0
		f.Ride.Fell = fall
	} else if f.mounted() {
		// A mount that already went down as the battle pet (#623): the tick
		// is still halved for the owner and reported for the ride pet, and
		// it does not throw the owner off.
		damage, petDamage = 20, 20
	}
	f.HP = max(0, f.HP-damage)
	caster := f.professionWormCaster
	validCaster := caster.Alive() && b.F[caster.Slot] == caster
	if f.HP == 0 && validCaster {
		f.KilledBy, f.KilledRide = caster.Slot, caster.riding()
	}
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Poison, Target: -1, Guardian: -1,
		Skill: "嗜血蛊", Damage: damage, PetDamage: petDamage, HP: f.HP, Status: f.Status(),
		RideHP: f.rideHP(), Fall: fall, Dead: f.HP == 0})
	if validCaster {
		b.restoreProfessionBlood(caster, 2, 0, ev)
	}
}
