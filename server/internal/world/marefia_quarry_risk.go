package world

import (
	"fmt"
	"math/rand/v2"

	"sa/server/internal/battle"
)

const quarrySafetyAdvice = "洞内成群的野怪可能先出手，逃跑也会受伤。先提高防御或敏捷，补满人宠体力。"

// Test the equipped build at full HP. A temporary wound is recoverable and
// must not veto field care. Sample actual encounter groups, never the live RNG.
// Consider only faster foes and their ordinary hits, without assuming crits.
func (w *World) quarryRisk(e *entity) int {
	d := w.importedAssistRoutes[mmQuarryFull]
	if d.script == nil || w.game.Battle == nil || e.inv == nil || e.pets == nil {
		return 0
	}
	// Only count protections that persist across the whole walk. A timed
	// repellent can expire before reaching the last room. randEnemyPass
	// compares a draw in [0,100] strictly against the active threshold.
	if w.Rules.EncounterRate <= 0 || e.hasAngelEncounterProtection() || e.eqRand >= 100 || w.eqNoenemy(e) >= 200 {
		return 0
	}
	at := *e
	player := w.playerFighter(&at, 0)
	player.HP = player.MaxHP
	budget := player.MaxHP + residentMountAbsorption(player, player.MaxHP)
	seen := map[int]bool{}
	for _, step := range d.script.Steps {
		if step.Floor < 30301 || step.Floor > 30307 {
			continue
		}
		a := w.game.Battle.AreaAt(step.Floor, step.At[0], step.At[1])
		if a == nil || a.ProbMax <= 0 || seen[a.Index] {
			continue
		}
		seen[a.Index] = true
		// Require repeated evidence of a potentially lethal opening volley.
		risky := 0
		for trial := range 8 {
			rng := rand.New(rand.NewPCG(uint64(a.Index), uint64(trial+1)))
			b := battle.New(rng)
			hits := 0
			for i, s := range battle.PickEnemies(w.game.Battle, a, rng, w.encounterCharacter(e)) {
				enemy := battle.NewEnemy(s, battle.EnemySlot(i), w.game.Battle.Skills, rng)
				if enemy.NormalInitiative()+enemy.Sequence > player.NormalInitiative()+player.Sequence {
					hits += b.EstimateNormalHit(enemy, player)
				}
			}
			if hits >= budget {
				risky++
				if risky >= 2 {
					return a.Floor
				}
			}
		}
	}
	return 0
}

func (w *World) quarryWarning(e *entity) string {
	if fl := w.quarryRisk(e); fl != 0 {
		return fmt.Sprintf("按当前装备，地图 %d 有满血倒下的风险。", fl) + quarrySafetyAdvice
	}
	return ""
}

// Map 300 occurs both before the guard and after leaving the cave.
// Use the same route cursor as a fresh dispatch, including after relog.
func (w *World) beforeQuarry(e *entity) bool {
	if e.floor != 300 {
		return e.floor == 5000
	}
	d := w.importedAssistRoutes[mmQuarryFull]
	if d.script == nil || len(d.script.Steps) == 0 {
		return false
	}
	_, i, ok := w.nativeTrainingRouteStep(e, d, -1)
	if !ok {
		return false
	}
	for _, s := range d.script.Steps[i:] {
		if s.Floor == 30301 {
			return true
		}
	}
	return false
}
