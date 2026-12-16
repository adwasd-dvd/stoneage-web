package world

import (
	"math/rand/v2"

	"sa/server/internal/battle"
)

const residentBackupCaptureMinCharm = 15

func (w *World) residentBackupCaptureTarget(e *entity, player *battle.Fighter) int {
	ft, r := e.fight, e.aiActor.resident
	if !w.aiActors.adaptiveTraining || e.floor != 10006 || !w.residentCanRecruitBackup(e) ||
		r.script != nil || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 ||
		player.HP*5 < player.MaxHP*3 || ft.backupCaptureAttempts >= 3 {
		return -1
	}
	threshold, _ := w.residentBackupRecruitmentThreshold(e)
	slot, best := -1, 0.0
	for _, foe := range ft.b.F {
		if !foe.Alive() || !foe.Enemy() || foe.Seed == nil || !foe.Seed.Capture ||
			foe.Level < residentBackupMinLevel(e.char.Level, threshold == 0) || foe.Level > e.char.Level || !w.canCapture(e, foe) {
			continue
		}
		prospect := petFromFighter(foe, e.char.ID)
		if !w.residentBackupProspectFits(e, prospect, threshold) {
			continue
		}
		chance := battle.CaptureRate(player, foe)
		if chance < 8 {
			// A normal hit can make this enemy catchable. Avoid protecting a
			// monster that is still too healthy and would die to that hit.
			damage := ft.b.EstimateNormalHit(player, foe)
			if damage*4 >= foe.HP*3 {
				continue
			}
			weakened := *foe
			weakened.HP = max(1, foe.HP-damage)
			chance = battle.CaptureRate(player, &weakened) - 4
		}
		value := chance
		if threshold > 0 {
			// At a comparable capture chance, keep the pet that will do
			// more for the roster after it has recovered.
			value *= float64(w.scoreResidentPetRole(e, prospect, true)) / float64(threshold)
		}
		if value > best {
			slot, best = foe.Slot, value
		}
	}
	return slot
}

func (w *World) residentBackupRecruitmentThreshold(e *entity) (int, bool) {
	if w.residentNeedsReplacementPet(e) {
		return 0, true
	}
	if w.residentTrainingSupportNeed(e) == nil {
		return 0, false
	}
	best := 0
	for slot, pet := range e.pets.Pets {
		if w.residentBattlePetAvailable(e, slot) && w.petLoyalty(e, pet) >= residentReliableBackupLoyalty {
			best = max(best, w.scoreResidentPetRole(e, pet, true))
		}
	}
	return residentPetImprovementThreshold(best), true
}

func residentPetImprovementThreshold(value int) int {
	return value + max(25, value*15/100)
}

// A replacement has to clear the same half-level check after recruitment.
// When a backup already exists, a strength upgrade keeps the old lower bound.
func residentBackupMinLevel(owner int, replacing bool) int {
	if replacing {
		return max(15, (owner+1)/2)
	}
	return max(15, owner/2)
}

func (w *World) residentBackupProspectFits(e *entity, pet *Pet, threshold int) bool {
	minimum := residentSafeBattleLoyalty
	if threshold == 0 && w.residentHasBackup(e, residentSafeBattleLoyalty) {
		minimum = residentReliableBackupLoyalty
	}
	return w.petLoyalty(e, pet) >= minimum &&
		(threshold == 0 || w.scoreResidentPetRole(e, pet, true) >= threshold)
}

// Compare the usual levels from the real Abu encounter, not an unusually
// lucky draw. The actual catch is still scored again before combat commits.
func (w *World) residentAbuOffersUpgrade(e *entity, threshold int) bool {
	bd := w.game.Battle
	if bd == nil {
		return false
	}
	area := bd.AreaAt(10006, residentAbuSixthHunt.x, residentAbuSixthHunt.y)
	if area == nil || area.Index != 78 || area.ProbMax <= 0 {
		return false
	}
	rnd := rand.New(rand.NewPCG(78, 10006))
	for i, id := range area.Groups {
		group := bd.Groups[id]
		if group == nil || area.GroupProbs[i] <= 0 ||
			group.AppearItem != -1 && !w.hasItem(e, group.AppearItem) ||
			group.HideItem != -1 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, id := range group.Enemies {
			def := bd.Enemies[id]
			if def == nil || group.Probs[j] <= 0 {
				continue
			}
			level := (def.LvMin + def.LvMax) / 2
			if threshold == 0 {
				// With an interim backup, only a reliable recruit helps.
				// Loyalty is highest at the lowest qualifying native level.
				level = max(def.LvMin, residentBackupMinLevel(e.char.Level, true))
				if level > def.LvMax {
					continue
				}
			}
			temp := bd.Temps[def.TempNo]
			if temp == nil || level < residentBackupMinLevel(e.char.Level, threshold == 0) || level > e.char.Level {
				continue
			}
			foe := battle.NewEnemy(battle.EnemySpec{Enemy: def, Temp: temp, Level: level}, battle.EnemySlot(0), bd.Skills, rnd)
			if foe.Seed != nil && foe.Seed.Capture && w.canCapture(e, foe) &&
				w.residentBackupProspectFits(e, petFromFighter(foe, e.char.ID), threshold) {
				return true
			}
		}
	}
	return false
}
