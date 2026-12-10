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
	f.Ride.Sync()
	f.Ride.Fell = f.Ride.HP == 0
	return f.Ride.Fell
}

// ultimateThreshold is the unrounded flight limit maxhp * 1.2 + 20 that
// BATTLE_DamageSub compares in double precision (battle/battle_event.c:2062-2068,
// 2357-2363). Truncating it let a MaxHP that is not a multiple of 5 fly one
// point early (#567).
func ultimateThreshold(maxHP int) float64 { return float64(maxHP)*1.2 + 20 }

func (f *Fighter) needleRecoil(source *Fighter, full int) *NeedleRecoil {
	recoil := &NeedleRecoil{Damage: full / 2, Status: f.Status()}
	if f.riding() {
		player, pet := f.needleDamageSplit(full)
		recoil.Damage, recoil.PetDamage = player/2, pet/2
		recoil.Fall = f.applyNeedleMountDamage(recoil.PetDamage)
		recoil.RideHP = f.Ride.HP
	} else if f.unseatDeadMount() {
		recoil.Fall = true
	}
	overkill := max(0, recoil.Damage-f.HP)
	f.HP = max(0, f.HP-recoil.Damage)
	recoil.Dead = f.HP == 0
	if recoil.Dead {
		f.KilledBy, f.KilledRide = source.Slot, source.riding()
		if f.Sprite != 101813 && f.Sprite != 101814 {
			f.ultimate += overkill
			threshold := ultimateThreshold(f.MaxHP)
			switch {
			case float64(full) >= threshold:
				recoil.Fly = 2
			case overkill > 0 && float64(f.ultimate) >= threshold:
				recoil.Fly = 1
			}
			if recoil.Fly > 0 {
				f.Flown, f.ultimate = true, 0
			}
		}
	}
	return recoil
}
