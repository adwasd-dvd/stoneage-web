package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func villageBoost(s *data.Skill) bool {
	if s == nil || s.Field != 1 {
		return false
	}
	if s.ID == 595 {
		return s.Func == "PETSKILL_SetDuck" && s.Target == data.MagicTargetMyself && s.Option == "3|60"
	}
	if s.Func != "PETSKILL_SetMagicPet" || s.Target != data.MagicTargetAllMySide {
		return false
	}
	switch s.ID {
	case 601:
		return s.Option == "3|15|TGH"
	case 603:
		return s.Option == "3|10|STR"
	case 604:
		return s.Option == "3|15|DEX"
	}
	return false
}

// Only called for an ordinary solo fight against one unprotected enemy.
// Compare three follow-up turns with the hit forgone this turn.
func worthwhileVillageBoost(ft *fight, pet, foe *battle.Fighter, s *data.Skill) bool {
	owner := ft.b.F[ft.slot]
	if !owner.Alive() || pet.HP*2 <= pet.MaxHP {
		return false
	}
	hit := ft.b.EstimateNormalHit
	cost := hit(pet, foe)
	if foe.HP <= 3*(cost+hit(owner, foe)) {
		return false
	}
	if s.ID == 595 {
		return !pet.DodgeActive() && hit(foe, pet)*10 >= pet.HP
	}
	gain := 0
	for _, ally := range []*battle.Fighter{owner, pet} {
		if !ally.CanReceivePetModifier() {
			continue
		}
		next := *ally
		// The reference uses fixed defense as the basis for all three modifiers.
		switch s.ID {
		case 601:
			next.Def += ally.FixDef * 15 / 100
			gain += hit(foe, ally) - hit(foe, &next)
		case 603:
			next.Atk += ally.FixDef * 10 / 100
			gain += hit(&next, foe) - hit(ally, foe)
		case 604:
			speed := ally.NormalInitiative() + ally.Sequence
			enemy := foe.NormalInitiative() + foe.Sequence
			next.Quick += ally.FixDef * 15 / 100
			if speed <= enemy && (next.NormalInitiative()*9/10)+next.Sequence > enemy {
				return true
			}
		}
	}
	// Only one ally is normally struck per turn.
	if s.ID == 601 {
		return 3*gain > 2*cost
	}
	return 3*gain > cost
}
