package battle

func (f *Fighter) professionDefenceSplit(damage int) (int, int) {
	if !f.riding() {
		return damage, 0
	}
	mountDef := f.Ride.Def
	totalDef := f.Def + mountDef
	if totalDef == 0 {
		// Avoid the reference division by zero if the working defences cancel.
		mountDef, totalDef = f.RiderDamageShare()
	}
	rider := damage*mountDef/totalDef + 1
	return rider, damage - rider + 1
}

// finishProfessionCavalry is BATTLE_PROFESSION_ATK_PET_DamageSub. Damage
// reactions use defensive shares before the skill's mount-biased split.
func (b *Battle) finishProfessionCavalry(a, d *Fighter, full, petPercent int, e Event) Event {
	e.HP, e.Status, e.RideHP, e.ActorHP = d.HP, d.Status(), d.rideHP(), a.HP
	if full <= 0 {
		return e
	}
	switch {
	case d.Vanish > 0:
		d.Vanish--
		e.Result = Vanished
		e.Fall = d.unseatDeadMount()
		return e
	case d.Absorb > 0:
		d.Absorb--
		player, pet := d.professionDefenceSplit(full)
		d.HP = min(d.MaxHP, d.HP+player)
		if d.riding() {
			d.Ride.HP = min(d.Ride.MaxHP, d.Ride.HP+pet)
			d.Ride.Sync()
		}
		e.Result, e.Damage, e.PetDamage, e.HP, e.RideHP = Absorbed, max(0, player), max(0, pet), d.HP, d.rideHP()
		return e
	case d.Reflect > 0 && !a.throwing():
		d.Reflect--
		player, pet := a.professionDefenceSplit(full)
		b.applyCavalryDamage(a, d, player, pet, full, &e, false)
		e.Result, e.ActorHP, e.RideHP = Reflected, a.HP, a.rideHP()
		// The reaction still reports the original target in the attack event.
		e.HP, e.Status, e.Dead = d.HP, d.Status(), false
		if b.OnHit != nil && e.Damage > 0 {
			b.OnHit(a, a, e.Damage)
		}
		return e
	case d.Reflect == 0 && d.professionTrapTurns > 0 && !a.throwing():
		springProfessionTrap(a, d, &e)
		return e
	}

	player, pet := full, 0
	unmounted := !d.riding()
	if unmounted {
		if d.Ride == nil || d.Ride.Fell {
			// C assigns the remaining HP after subtracting 70%, then truncates
			// toward zero. The old animation still reports the unscaled blow.
			player = d.HP - (d.HP*10-full*7)/10
		}
	} else {
		pet = full * petPercent / 100
		player -= pet
	}
	b.applyCavalryDamage(d, a, player, pet, full, &e, e.Result == Critical)
	if unmounted {
		e.Damage = full
	}
	e.HP, e.Status, e.RideHP = d.HP, d.Status(), d.rideHP()
	if b.OnHit != nil && e.Damage > 0 {
		b.OnHit(a, d, e.Damage)
	}
	return e
}

func (b *Battle) applyCavalryDamage(target, source *Fighter, player, pet, full int, e *Event, critical bool) {
	e.Damage, e.PetDamage = max(0, player), max(0, pet)
	if target.riding() {
		target.Ride.HP = max(0, min(target.Ride.MaxHP, target.Ride.HP-pet))
		target.Ride.Sync()
		e.Fall = target.Ride.HP == 0
		target.Ride.Fell = e.Fall
	} else if target.unseatDeadMount() {
		e.Fall = true
	}
	overkill := max(0, player-target.HP)
	target.HP = max(0, min(target.MaxHP, target.HP-player))
	target.status[StSleep] = 0
	e.Dead = target.HP == 0
	if e.Dead {
		target.KilledBy, target.KilledRide = source.Slot, source.riding()
	}
	if target.Sprite == 101813 || target.Sprite == 101814 {
		return
	}
	threshold := target.MaxHP*6 + 100
	fly := 0
	if full*5 >= threshold {
		fly = 2
	} else if overkill > 0 {
		target.ultimate += overkill
		if target.ultimate*5 >= threshold {
			fly = 1
		}
	}
	if fly > 0 {
		target.ultimate = 0
	}
	if !e.Dead {
		return
	}
	if critical && target.Enemy() && b.randi(1, 100) < 50 {
		fly = 1
	}
	e.Fly = fly
	target.Flown = fly > 0
}
