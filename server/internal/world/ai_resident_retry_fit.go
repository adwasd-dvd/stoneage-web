package world

import (
	"math/rand/v2"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Only a stale danger report can reach this check. Probe five reproducible
// encounters without consuming the world's RNG or attaching a live fight.
// A majority must be survivable, matching the pet fit rule for odd samples.
// This is a screening estimate, not a measured win rate.
func (w *World) residentRetryPairFits(e *entity, area *data.EncountArea) bool {
	slot := e.pets.Battle
	if !w.residentBattlePetAvailable(e, slot) {
		return false
	}
	probe, bag, owned := *e, *e.pets, *e.pets.Pets[slot]
	probe.pets, bag.Pets[slot] = &bag, &owned
	player, pet := w.playerFighter(&probe, 0), w.petFighter(&probe, slot, 5)
	// Use the same reliability threshold as residentCombatTarget.
	if pet.Loyalty < 70 || !player.Alive() || !pet.Alive() {
		return false
	}
	wins := 0
	for i := range 5 {
		rng := rand.New(rand.NewPCG(uint64(area.Index), uint64(i+1)))
		enemies := battle.PickEnemies(w.game.Battle, area, rng, w.encounterCharacter(&probe))
		if len(enemies) == 0 || len(enemies) > battle.SideOffset {
			continue
		}
		b := battle.New(rng)
		p, q := *player, *pet
		b.Add(&p)
		b.Add(&q)
		for j, spec := range enemies {
			b.Add(battle.NewEnemy(spec, battle.EnemySlot(j), w.game.Battle.Skills, rng))
		}
		if w.residentRetrySurvives(&probe, b, len(enemies)) {
			wins++
		}
	}
	return wins >= 3
}

// Charge both partners for their own exposure to focused hits. Never rely
// on a last-turn speed tie, a dodge, healing or a hypothetical learned skill.
// The supplied battle contains disposable fighters only.
func (w *World) residentRetrySurvives(e *entity, b *battle.Battle, enemies int) bool {
	p, q := b.F[0], b.F[5]
	ft := &fight{b: b, room: &battleRoom{b: b, members: []*entity{e}}, pet: e.pets.Battle}
	for left := enemies; left > 0; left-- {
		target := b.AutoAttackTarget(0)
		if target < 0 {
			return false
		}
		foe := b.F[target]
		hpHit, petHit := residentConcentratedPressure(ft, p, -1), residentConcentratedPressure(ft, q, -1)
		normal := b.EstimateNormalHit(p, foe) + b.EstimateNormalHit(q, foe)
		if normal <= 0 || petHit >= q.HP || hpHit >= p.HP {
			return false
		}
		first, firstRisk := normal, petHit
		if enemies == 1 && w.aiActors.adaptiveTraining {
			ft.cmd = &battle.Command{Kind: battle.Attack, Target: target}
			if normal < foe.HP && (hpHit/2)*5 < p.HP {
				first, firstRisk = residentRetryOpening(e, ft, foe, normal, petHit)
			}
		}
		more := (max(0, foe.HP-first) + normal - 1) / normal
		// On the final normal swing use the combat AI's speed and
		// damage margins. A slow partner still takes the counter.
		if ft.cmd != nil && more > 0 {
			foe.HP -= first + (more-1)*normal
			if p.HP-more*hpHit > 0 && q.HP-firstRisk-(more-1)*petHit >= max(1, q.MaxHP/3) && residentPetCanAttackToRemoveThreat(ft, p, q, target) {
				more--
			}
		}
		p.HP -= (1 + more) * hpHit
		q.HP -= firstRisk + more*petHit
		if p.HP <= 0 || q.HP <= 0 {
			return false
		}
		foe.HP = 0
	}
	return true
}

// Only the opening skill is credited. Later swings use ordinary attacks.
func residentRetryOpening(e *entity, ft *fight, foe *battle.Fighter, normal, risk int) (int, int) {
	b := ft.b
	player, pet := b.F[0], b.F[5]
	ownerHit := b.EstimateNormalHit(player, foe)
	if residentDonationSkill(e, ft, pet, foe.Slot) != nil {
		return ownerHit, risk
	}
	s := residentFieldAttack(e, ft, pet, foe.Slot)
	if s == nil {
		return normal, risk
	}
	if !villagePhysicalSkill(s) {
		return ownerHit, risk
	}
	stance := pet.EstimatePhysicalStance(s)
	if s.ID == 541 {
		// Match worthwhilePhysicalTurn's allowance for the dodge penalty.
		normal = ownerHit + (b.EstimateNormalHit(&stance, foe)/10)*7
	}
	return normal, b.EstimateNormalHit(foe, &stance)
}
