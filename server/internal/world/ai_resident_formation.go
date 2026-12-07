package world

import (
	"fmt"

	"sa/server/internal/battle"
)

// Use the same equipment and mounted stat inputs as a native battle, without
// changing the character or consuming the battle RNG.
func (w *World) residentBattleBuild(e *entity, stats workStats) battle.Fighter {
	f := battle.Fighter{Atk: stats.Atk, Def: stats.Def, Quick: stats.Quick, Weapon: -1}
	if weapon := w.weapon(e.inv); weapon != nil {
		f.Weapon = weapon.Type
	}
	if e.char.Pig <= 0 {
		f.Ride = w.mount(e)
	}
	return f
}

// The ordinary speed roll varies by up to about 10%. Allow a small extra
// margin and gradually lower confidence as the two speed bands separate.
func residentInitiativeAffinity(a, b int) int {
	if a <= 0 || b <= 0 {
		return 0
	}
	gap := abs(a-b) * 100 / max(a, b)
	return max(0, 100-6*gap)
}

func (w *World) residentMeleeSpeeds(e *entity) (player, pet int) {
	f := w.residentBattleBuild(e, w.stats(e))
	if f.NormalMelee() {
		player = f.NormalInitiative()
	}
	if active := w.petAt(e, e.pets.Battle); active != nil && !active.Away && active.HP*2 >= w.petMaxHP(active) &&
		w.petLoyalty(e, active) >= 70 {
		s, _ := w.petDerive(active)
		pet = s.Quick + 20
	}
	return player, pet
}

func (w *World) residentMeleePetAffinity(e *entity, pet *Pet, player int) int {
	if pet == nil || pet.Away || pet.HP*2 < w.petMaxHP(pet) || w.petLoyalty(e, pet) < 70 {
		return 0
	}
	s, _ := w.petDerive(pet)
	speed := s.Quick + 20
	score := residentInitiativeAffinity(player, speed)
	if e.party != nil {
		for _, teammate := range e.party.slots {
			if teammate == nil || teammate == e {
				continue
			}
			ally, allyPet := w.residentMeleeSpeeds(teammate)
			score = max(score, residentInitiativeAffinity(ally, speed), residentInitiativeAffinity(allyPet, speed))
		}
	}
	return score
}

func residentPairAffinity(a, aPet, b, bPet int) int {
	return max(residentInitiativeAffinity(a, b), residentInitiativeAffinity(aPet, b),
		residentInitiativeAffinity(a, bPet), residentInitiativeAffinity(aPet, bPet))
}

func (w *World) residentMountValue(e *entity, pet *Pet) int {
	stats := w.stats(e)
	f := w.residentBattleBuild(e, stats)
	f.Ride = nil
	if pet != nil {
		s, _ := w.petDerive(pet)
		f.Ride = &battle.Mount{HP: min(pet.HP, s.HP), Atk: s.Atk, Def: s.Def, Quick: s.Quick}
	}
	combat := f.EffectivePhysicalStats()
	value := 4*combat.Atk + 4*combat.Def + combat.Quick
	value += min(stats.MaxHP, residentMountAbsorption(&f, stats.MaxHP))
	if active := w.petAt(e, e.pets.Battle); f.NormalMelee() && active != nil && active != pet &&
		w.petLoyalty(e, active) >= 70 && active.HP*2 >= w.petMaxHP(active) {
		s, _ := w.petDerive(active)
		value += residentInitiativeAffinity(f.NormalInitiative(), s.Quick+20) / 10
	}
	return value
}

// Estimate the HP the mount can absorb before either health pool runs out.
// This ignores rounding per hit, elemental matchups and future healing.
func residentMountAbsorption(f *battle.Fighter, riderHP int) int {
	if f.Ride == nil || f.Ride.HP <= 0 || f.Ride.Fell {
		return 0
	}
	player, total := f.RiderDamageShare()
	return min(f.Ride.HP, riderHP*(total-player)/player)
}

func (w *World) recordResidentMountBuild(e *entity) {
	stats := w.stats(e)
	mounted := w.residentBattleBuild(e, stats)
	after := mounted.EffectivePhysicalStats()
	share, total := mounted.RiderDamageShare()
	pet := w.petAt(e, e.pets.Ride)
	w.recordAIProfile(e.aiActor, "骑乘", fmt.Sprintf("骑上%s · 有效攻 %d→%d、防 %d→%d、出手敏 %d→%d · 分摊时人物约承受 %d%% 伤害，骑宠现有 HP %d/%d",
		pet.displayName(), stats.Atk, after.Atk, stats.Def, after.Def, stats.Quick, after.Quick, 100*share/total,
		mounted.Ride.HP, mounted.Ride.MaxHP))
}
