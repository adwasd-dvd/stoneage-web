package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func villageControl(s *data.Skill) bool {
	if s == nil || s.Field != 1 {
		return false
	}
	switch s.ID {
	case 506:
		return s.Func == "PETSKILL_MpDamage" && s.Option == "50|50" && s.Target == data.MagicTargetOtherWithoutMyself
	case 606:
		return s.Func == "PETSKILL_BattleTimid" && s.Option == "" && s.Target == data.MagicTargetOtherWithoutMyself
	case 580:
		return s.Func == "PETSKILL_Nocast" && s.Option == "默 turn 3 成 50" && s.Target == data.MagicTargetAllOtherSide
	case 631:
		return s.Func == "PETSKILL_BecomePig" && s.Option == "30 180" && s.Target == data.MagicTargetWithoutMyselfAndPet
	}
	return false
}

// Use only the ordinary target of a duel already in progress. Never initiate
// a challenge or spend an attack forcing a quest monster to flee.
func residentDuelControl(e *entity, ft *fight, pet *battle.Fighter, target int) *data.Skill {
	if !ft.room.pvp || !ft.b.PvP || e.aiActor.owner != nil || e.aiActor.resident == nil || e.aiActor.resident.script != nil || e.assistTask != nil || ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != target || target < 0 || target >= len(ft.b.F) || pet.Loyalty < 70 || pet.HP*2 <= pet.MaxHP {
		return nil
	}
	foe := ft.b.F[target]
	if !foe.Alive() || foe.Side() == pet.Side() || (!foe.Player && !foe.Pet) || foe.HP <= ft.b.EstimateNormalHit(pet, foe)+ft.b.EstimateNormalHit(ft.b.F[ft.slot], foe) {
		return nil
	}
	for i, s := range pet.Skills {
		if !villageControl(s) || pet.ForgottenSkillMask()&(1<<i) != 0 {
			continue
		}
		if s.ID == 580 {
			if ft.b.SilenceThreat(pet, foe) {
				return s
			}
			continue
		}
		if foe.Vanish > 0 || foe.Reflect > 0 || foe.Absorb > 0 {
			continue
		}
		switch s.ID {
		case 506:
			if foe.Player && foe.MP >= 2 {
				return s
			}
		case 631:
			if foe.Player && foe.Pig <= 0 && foe.Ride != nil && !foe.Ride.Fell && foe.Ride.HP > 0 {
				return s
			}
		case 606:
			if foe.Pet && pet.HP*4 >= pet.MaxHP*3 {
				stance := *pet
				stance.Atk, stance.Def = pet.FixAtk*7/10, pet.FixDef*4/10
				if ft.b.EstimateNormalHit(&stance, foe) > 1 && ft.b.EstimateNormalHit(foe, &stance)*5 < pet.HP {
					return s
				}
			}
		}
	}
	return nil
}
