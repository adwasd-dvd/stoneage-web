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
		if w.aiActors.adaptiveTraining {
			ft.cmd = &battle.Command{Kind: battle.Attack, Target: target}
			if enemies == 1 && normal < foe.HP && (hpHit/2)*5 < p.HP {
				first, firstRisk = residentRetryOpening(e, ft, foe, normal, petHit)
			}
		}
		more := (max(0, foe.HP-first) + normal - 1) / normal
		// The first volley of the battle tests concentrated fire against
		// either partner. For sustained fire share pressure as in
		// residentCombatTarget, only while both partners are reliable.
		for turn := 0; turn <= more; turn++ {
			if turn == more && more > 0 {
				foe.HP -= first + (more-1)*normal
			}
			human, pet := hpHit, petHit
			if turn == 0 {
				pet = firstRisk
			}

			if ft.cmd != nil && q.HP*3 >= q.MaxHP {
				if turn == more && residentPetCanAttackToRemoveThreat(ft, p, q, target) {
					human = residentConcentratedPressure(ft, p, target)
					pet = residentConcentratedPressure(ft, q, target)
				}
				if left > 1 && (left < enemies || turn > 0) {
					if human >= p.HP || pet >= q.HP {
						return false
					}
					human = (human + 1) / 2
					pet = (pet + 1) / 2
				}
			}
			p.HP -= human
			q.HP -= pet
			if !p.Alive() || !q.Alive() {
				return false
			}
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

// Compare a legal new opening with the old normal opening against the actual
// NPC data. Unlike a random-training probe, this accepts only the exact single
// guard and does not mutate the resident, world RNG or live battle.
func (w *World) genouImprovedSkillRetry(e *entity, floor, failedSkill int) bool {
	if failedSkill == 541 || w.aiActors == nil || !w.aiActors.adaptiveTraining || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + genouQuestID)
	if !ok {
		return false
	}
	var guard *entity
	for _, step := range plan.Stage {
		if step.Target.Floor == floor && step.Target.Action == "battle" {
			guard = w.residentActivityGuard(step.Target, true)
			break
		}
	}
	if genouRetryGuard(guard) != floor {
		return false
	}
	slot := e.pets.Battle
	probe, bag, owned := *e, *e.pets, *e.pets.Pets[slot]
	probe.pets, bag.Pets[slot] = &bag, &owned
	player, pet := w.playerFighter(&probe, 0), w.petFighter(&probe, slot, 5)
	if player == nil || pet == nil || !player.Alive() || !pet.Alive() {
		return false
	}
	for i := range 3 {
		rng := rand.New(rand.NewPCG(uint64(floor), uint64(i+1)))
		view := &World{game: w.game, rnd: rng, Rules: w.Rules}
		b := battle.New(rng)
		p, q := *player, *pet
		b.Add(&p)
		b.Add(&q)
		foes := view.npcEnemies(guard.npc.Arg)
		if len(foes) != 1 {
			return false
		}
		for _, foe := range foes {
			b.Add(foe)
		}
		target := b.AutoAttackTarget(0)
		if target < 0 {
			return false
		}
		foe := b.F[target]
		ft := &fight{b: b, room: &battleRoom{b: b, npc: guard, members: []*entity{&probe}}, pet: slot,
			cmd: &battle.Command{Kind: battle.Attack, Target: target}}
		s := genouRetryPhysicalSkill(ft, &q, foe)
		if s == nil {
			return false
		}
		ownerHit, petHit := b.EstimateNormalHit(&p, foe), b.EstimateNormalHit(&q, foe)
		exposed := q.EstimatePhysicalStance(s)
		first := ownerHit + (b.EstimateNormalHit(&exposed, foe)/10)*7
		normal := ownerHit + petHit
		if normal <= 0 || first <= normal {
			return false
		}
		turns := 1 + (max(0, foe.HP-first)+normal-1)/normal
		oldTurns := (foe.HP + normal - 1) / normal
		// Account for the defense penalty on turn one and normal pressure
		// afterwards; no credit for speed/dodge or an unproven last hit.
		if turns >= oldTurns || residentConcentratedPressure(ft, &p, -1)*turns >= p.HP ||
			residentConcentratedPressure(ft, &exposed, -1)+residentConcentratedPressure(ft, &q, -1)*(turns-1) >= q.HP {
			return false
		}
	}
	return true
}
