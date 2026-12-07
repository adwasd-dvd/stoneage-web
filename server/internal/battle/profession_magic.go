package battle

import "fmt"

const (
	ProfessionFire = iota
	ProfessionThunder
	ProfessionIce
)

func (b *Battle) useProfessionAttackMagic(f, t *Fighter, c Command, ev *[]Event) {
	skill, rank := c.ProfessionSkill, c.ProfessionRank
	element, power := ProfessionThunder, rank*10+200
	training := PracticeProfessionThunder
	effect, xCol := skill.AttackSprite, 4
	chance := 0
	if skill.ID == 1 {
		element, power = ProfessionFire, rank*10+100
		training = PracticeProfessionFire
		chance = rank + 12
		effect, xCol = 101688, 9
		if t.Side() == 1 {
			xCol = 11
		}
		if rank >= 10 {
			effect, chance = 101686, 25
		} else if rank >= 5 {
			effect = 101687
		}
	}
	if f.Player && b.OnProfessionPractice != nil {
		b.OnProfessionPractice(f, training)
	}
	if b.randi(1, 100) <= chance {
		power = power * 3 / 2
	}
	power = power * b.randi(98, 102) / 100
	practice := f.ProfessionMagicPractice[element]
	e := Event{Actor: f.Slot, Kind: Magic, Target: t.Slot, Guardian: -1,
		Skill: skill.Name, Result: MagicDamage, Effect: effect, ActorMP: f.MP, ActorHP: f.HP,
		HP: t.HP, Status: t.Status(), RideHP: t.rideHP(),
		Att: fmt.Sprintf("0|0|%d|%d|%d|%d", field(skill.Options, 2), field(skill.Options, xCol),
			field(skill.Options, xCol+1), skill.ReadySprite)}
	avoid := min(20.0, float64(t.Level)*0.15)
	if t.Player {
		avoid = float64(t.Luck * 3)
	}
	if t.hidden || b.randi(1, 100) <= int(avoid-float64(practice)*0.2) {
		e.Result = Dodge
		*ev = append(*ev, e)
		return
	}
	damagePractice := practice
	if element == ProfessionThunder {
		// analysis_profession_parameter maps thunder to 3 (F/I/T).
		// The reference damage switch reads ice practice for that number.
		damagePractice = f.ProfessionMagicPractice[ProfessionIce]
	}
	damage := power * (100 + damagePractice) / 100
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
	*ev = append(*ev, e)
}
