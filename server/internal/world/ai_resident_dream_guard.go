package world

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func dreamGuard(n *entity) bool {
	return n != nil && (n.floor == 42 || n.floor == 41) && n.npc != nil && slices.Contains(n.npc.Args, "file:400/sb_muge2.arg")
}

// Only the actual solo loss against the dream guard counts. The memory
// belongs to the resident for this session, not to its other quests.
type dreamGuardLoss struct {
	build  residentTrainingLoadout
	losses int
}

func (w *World) noteDreamGuardOutcome(e *entity, ft *fight, result string) {
	if e.aiActor == nil || e.aiActor.resident == nil || !dreamGuard(ft.room.npc) || len(ft.room.members) != 1 {
		return
	}
	r := e.aiActor.resident
	switch result {
	case "win":
		r.dreamGuard = dreamGuardLoss{}
	case "lose":
		if ft.initialTrainingLoadout == nil {
			return
		}
		build := *ft.initialTrainingLoadout
		if r.dreamGuard.losses == 0 || build.improvesOn(r.dreamGuard.build) {
			r.dreamGuard.losses = 0
		}
		r.dreamGuard.build = build
		r.dreamGuard.losses++
	}
}

// Estimate normal attacks from a local RNG so a preview cannot reroll the
// actual encounter. Count half the opening pressure as enemies fall.
func (w *World) dreamGuardRisk(e, n *entity) string {
	loss := e.aiActor.resident.dreamGuard
	if loss.losses >= 2 && !w.residentTrainingLoadout(e).improvesOn(loss.build) {
		return "两次挑战卡卡金宝失利，先提升装备或战宠再试"
	}
	return w.guardAttackRisk(e, n, "卡卡金宝")
}

func (w *World) guardAttackRisk(e, n *entity, name string) string {
	if isKatanBridgeGuard(n) && w.bridgeResting(e) {
		return "上次挑战愿藏失利，先整备后再试"
	}
	bd := w.game.Battle
	if bd == nil {
		return ""
	}
	rnd := rand.New(rand.NewPCG(42, 33))
	arena := battle.New(rnd)
	probe := *e
	player := w.playerFighter(&probe, 0)
	incoming, turns := 0, 0
	for i, id := range enemyNo(n.npc.Arg, 64) {
		if i >= npcEnemyMaxEnemy {
			break
		}
		foe := bd.Enemies[data.Atoi(id)]
		if foe == nil || bd.Temps[foe.TempNo] == nil {
			return ""
		}
		guardian := battle.NewEnemy(battle.EnemySpec{Enemy: foe, Temp: bd.Temps[foe.TempNo], Level: foe.LvMin}, battle.EnemySlot(i), bd.Skills, rnd)
		damage := max(1, arena.EstimateNormalHit(player, guardian)+w.residentTrialPetDamage(e, e.pets.Battle, guardian, arena))
		turns += (guardian.HP + damage - 1) / damage
		incoming += arena.EstimateNormalHit(guardian, player)
	}
	if incoming*turns > 2*player.HP {
		return fmt.Sprintf("挑战%s预计需 %d 回合，当前耐久不足，先补给或提升战力", name, turns)
	}
	return ""
}

func (w *World) carryingDreamLight(e *entity) bool {
	return w.hasItem(e, 2603) && (e.eventNow(32) || e.eventNow(33) || e.eventNow(34))
}

// The light blocks recall. Try exits from the village end backwards so
// interrupted travel can resume without an extra saved route cursor.
func (w *World) walkResidentDreamRetreat(e *entity) bool {
	if (e.floor != 42 && e.floor != 41 && e.floor != 400) || e.party != nil || !w.carryingDreamLight(e) {
		return false
	}
	const reason = "保留先见之光，步行回村整备"
	if e.floor == 400 {
		return w.walkPublicResidentExitWithin(e, aiWaypoint{x: 33, y: 98, exitFloor: 6000}, reason, 90)
	}
	if e.floor == 41 {
		if e.y <= 39 && e.x >= 32 && e.x <= 35 {
			return false
		}
		for _, door := range [...]aiWaypoint{
			{x: 11, y: 8, exitFloor: 400},
			{x: 61, y: 29, exitFloor: 41},
			{x: 29, y: 59, exitFloor: 41},
			{x: 8, y: 40, exitFloor: 41},
			{x: 13, y: 25, exitFloor: 41},
			{x: 36, y: 44, exitFloor: 41},
		} {
			if w.walkPublicResidentExitWithin(e, door, reason, 20) {
				return true
			}
		}
		return false
	}
	for _, door := range [...]aiWaypoint{
		{x: 11, y: 8, exitFloor: 400},
		{x: 24, y: 55, exitFloor: 42},
		{x: 29, y: 10, exitFloor: 42},
		{x: 13, y: 59, exitFloor: 42},
		{x: 56, y: 40, exitFloor: 42},
		{x: 40, y: 55, exitFloor: 42},
		{x: 36, y: 44, exitFloor: 42},
	} {
		if w.walkPublicResidentExitWithin(e, door, reason, 20) {
			return true
		}
	}
	return false
}

func (w *World) dreamRecallBlocked(e *entity) bool {
	if e.floor != 6000 || !w.carryingDreamLight(e) {
		return false
	}
	_, block := w.checkReturnHome(e)
	return block == returnHomeProtectedItem
}
