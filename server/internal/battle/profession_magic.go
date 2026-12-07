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
	if mode == data.MagicTargetAllOtherSide && c.ProfessionRank < len(targets) {
		// Draw without replacement. Both sides include their lead battle slot.
		for i := range c.ProfessionRank {
			j := b.randi(i, len(targets)-1)
			targets[i], targets[j] = targets[j], targets[i]
		}
		targets = targets[:c.ProfessionRank]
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
	}
	if f.Player && b.OnProfessionPractice != nil {
		b.OnProfessionPractice(f, training)
	}
	if b.randi(1, 100) <= chance {
		power = power * 3 / 2
	}
	power = power * b.randi(98, 102) / 100
	practice := f.ProfessionMagicPractice[element]
	damagePractice := practice
	// The reference uses different element orders for dodge and damage.
	switch element {
	case ProfessionThunder:
		damagePractice = f.ProfessionMagicPractice[ProfessionIce]
	case ProfessionIce:
		damagePractice = f.ProfessionMagicPractice[ProfessionThunder]
	}
	damage := power * (100 + damagePractice) / 100
	animation := fmt.Sprintf("0|0|%d|%d|%d|%d", field(skill.Options, 2), field(skill.Options, xCol),
		field(skill.Options, xCol+1), skill.ReadySprite)
	for i, slot := range targets {
		t := b.F[slot]
		e := Event{Actor: f.Slot, Kind: Magic, Target: t.Slot, Guardian: -1,
			Skill: skill.Name, Result: MagicDamage, Effect: effect, ActorMP: f.MP, ActorHP: f.HP,
			HP: t.HP, Status: t.Status(), RideHP: t.rideHP(), Att: animation, Combo: i+1 < len(targets)}
		avoid := min(20.0, float64(t.Level)*0.15)
		if t.Player {
			avoid = float64(t.Luck * 3)
		}
		areaCanMiss := skill.ID == 7 || skill.ID == 8
		if t.hidden || b.randi(1, 100) <= int(avoid-float64(practice)*0.2) ||
			areaCanMiss && b.randi(1, 100) >= 75 {
			e.Result = Dodge
		} else {
			hit := damage
			if element == ProfessionThunder && t.status[StWater] > 0 && b.randi(1, 100) < 75 {
				hit *= 3
			}
			if skill.ID == 7 && b.randi(1, 100) < 30 && t.Status() == StNone && t.dizzy == 0 {
				t.status[StWater] = [...]int{0, 1, 1, 1, 2, 3, 3, 4, 4, 5, 5}[rank]
			}
			b.applyProfessionMagicDamage(f, t, hit, &e)
		}
		*ev = append(*ev, e)
	}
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
		e.Fall = t.Ride.HP == 0
		t.Ride.Fell = e.Fall
	}
	t.HP = max(0, t.HP-damage)
	t.status[StSleep] = 0
	if t.HP == 0 {
		e.Dead = true
		t.KilledBy, t.KilledRide = f.Slot, f.riding()
	}
	e.Damage, e.HP, e.Status, e.RideHP = damage, t.HP, t.Status(), t.rideHP()
}
