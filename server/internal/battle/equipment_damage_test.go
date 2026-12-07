package battle

import "testing"

func TestEquipmentDamageNativeOrder(t *testing.T) {
	a := &Fighter{Player: true, HP: 100, Atk: 100, Level: 20}
	d := &Fighter{Player: true, HP: 100, Def: 100, Level: 10}
	const seed = 41
	r := rnd(seed)
	baseRoll, attackRoll, defenseRoll := r.Float64(), r.Float64(), r.Float64()
	a.PhysicalEquipment = PhysicalEquipment{OtherDamage: 40, NeglectGuard: 50}
	d.OtherDefense = 20
	// 70 defense becomes 35 before the base roll. No elemental effects.
	raw := int(130 + float64(int(13.5*baseRoll)) - 6.25)
	extra := 12 + int(29*attackRoll) - (6 + int(15*defenseRoll))
	want := (raw + extra) * 70 / 100
	if got := New(rnd(seed)).damage(a, d); got != want {
		t.Fatalf("physical damage = %d, want %d", got, want)
	}
	if got := New(rnd(seed)).criDamage(a, d); got != want+100 {
		t.Fatalf("critical damage = %d, want %d", got, want+100)
	}
	a.PhysicalEquipment = PhysicalEquipment{NeglectGuard: 1}
	d.OtherDefense = 0
	one := New(rnd(seed)).damage(a, d)
	a.NeglectGuard = 0
	if got := New(rnd(seed)).damage(a, d); got != one {
		t.Fatalf("one point of ignore defense changed damage from %d to %d", got, one)
	}
	a.OtherDamage, d.OtherDefense, a.Atk = -100, 100, 1
	if got := New(rnd(seed)).damage(a, d); got != 0 {
		t.Fatalf("negative equipment damage was not clamped: %d", got)
	}
	if got := rollPhysicalEquipment(-10, 0.5); got != -6 {
		t.Fatalf("reversed RAND interval = %v, want -6", got)
	}
}

func TestEquipmentDamageAppliesPerMountedComboHit(t *testing.T) {
	b := New(rnd(41))
	a := &Fighter{Slot: 0, Player: true, HP: 100, Atk: 120, Level: 20,
		Ride:              &Mount{HP: 100, MaxHP: 100, Atk: 30},
		PhysicalEquipment: PhysicalEquipment{OtherDamage: 100}}
	pet := &Fighter{Slot: 5, Pet: true, HP: 100, Atk: 120, Level: 20, Loyalty: 100}
	d := &Fighter{Slot: 10, Player: true, HP: 1000, MaxHP: 1000, Def: 200, Level: 20}
	for _, f := range []*Fighter{a, pet, d} {
		b.Add(f)
	}
	group := []turnAction{{slot: a.Slot, f: a}, {slot: pet.Slot, f: pet}}
	commands := map[int]Command{a.Slot: {Kind: Attack, Target: d.Slot}, pet.Slot: {Kind: Attack, Target: d.Slot}}
	var events []Event
	b.executeCombo(group, commands, &events)
	if len(events) != 2 || events[0].Damage < 21 || events[1].Damage != 1 ||
		d.HP != 1000-events[0].Damage-events[1].Damage {
		t.Fatalf("mounted player's bonus should affect only its own combo hit: %+v, target HP %d", events, d.HP)
	}
}
