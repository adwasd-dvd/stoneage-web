package battle

// NeedleRecoil describes the attacker side of a hit against needle skin.
// The normal Attack event describes the struck defender.
type NeedleRecoil struct {
	Damage, PetDamage int
	RideHP, Status    int
	Fall, Dead        bool
	Fly               int
}

func (f *Fighter) needleDamageSplit(damage int) (int, int) {
	player, pet := f.professionDefenceSplit(damage)
	return player + player%2, pet + pet%2
}

func (f *Fighter) applyNeedleMountDamage(damage int) bool {
	f.Ride.HP = max(0, f.Ride.HP-damage)
	f.Ride.Fell = f.Ride.HP == 0
	return f.Ride.Fell
}

func (f *Fighter) needleRecoil(source *Fighter, full int) *NeedleRecoil {
	recoil := &NeedleRecoil{Damage: full / 2, Status: f.Status()}
	if f.riding() {
		player, pet := f.needleDamageSplit(full)
		recoil.Damage, recoil.PetDamage = player/2, pet/2
		recoil.Fall = f.applyNeedleMountDamage(recoil.PetDamage)
		recoil.RideHP = f.Ride.HP
	}
	overkill := max(0, recoil.Damage-f.HP)
	f.HP = max(0, f.HP-recoil.Damage)
	recoil.Dead = f.HP == 0
	if recoil.Dead {
		f.KilledBy, f.KilledRide = source.Slot, source.riding()
		if f.Sprite != 101813 && f.Sprite != 101814 {
			f.ultimate += overkill
			threshold := int(float64(f.MaxHP)*1.2 + 20)
			switch {
			case full >= threshold:
				recoil.Fly = 2
			case overkill > 0 && f.ultimate >= threshold:
				recoil.Fly = 1
			}
			if recoil.Fly > 0 {
				f.Flown, f.ultimate = true, 0
			}
		}
	}
	return recoil
}
