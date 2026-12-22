package world

import (
	"slices"

	"sa/server/internal/activities"
)

type sceneryBattle struct {
	floor              int
	approach, point    activities.Point
	name, prompt, wait string
	foes               []string
}

var mineBattle = &sceneryBattle{
	floor: 31204, approach: activities.Point{45, 27}, point: activities.Point{44, 27},
	name: "走失的格鲁西斯", prompt: "与走失的格鲁西斯（44，27）对话并挑战。打赢后点继续。",
	wait: "格鲁西斯仍在挡路，请检查战宠和补给后再进矿坑。", foes: []string{"1003"},
}
var katanBattle = &sceneryBattle{
	floor: 100, approach: activities.Point{472, 298}, point: activities.Point{472, 297},
	name: "坏心眼的愿藏", prompt: "面向北方与愿藏（472，297）对话，打赢后点继续。太阳神首饰不能代替挑战。",
	wait: "愿藏仍在守桥，请检查战宠和补给后再过桥。", foes: []string{"253", "254"},
}

func (t *playerAssistTraining) sceneryBattle() *sceneryBattle {
	for _, segment := range t.chain {
		if t.step < segment.endStep {
			return sceneryBattleFor(segment.id)
		}
	}
	if p := t.destination.program; p != nil {
		return sceneryBattleFor(p.ID)
	}
	return nil
}
func sceneryBattleFor(id string) *sceneryBattle {
	if kinzoCrossing(id) != 0 {
		return kinzoBattle
	}
	switch id {
	case mineSceneryID:
		return mineBattle
	case mmKatanFromCamp, katanSceneryID, sotNinthWalk, sotCSa, sotDSecond, sotDFourth:
		return katanBattle
	}
	return nil
}

func (b *sceneryBattle) guard(w *World, e *entity, point activities.Point) *entity {
	if b == nil || e.floor != b.floor || point != b.point {
		return nil
	}
	for _, n := range w.floors[b.floor] {
		if n.x == point[0] && n.y == point[1] && !n.hidden() && n.npc != nil && n.npc.Function == "NPCEnemy" && n.name == b.name {
			return n
		}
	}
	return nil
}

func (b *sceneryBattle) ready(w *World, e *entity) bool {
	if b == kinzoBattle && w.residentFreshOwnDownOnFloor(e, b.floor) {
		return false
	}
	if b == katanBattle && w.bridgeResting(e) && w.blockingBridgeGuard(100, 472, 297) != nil {
		return false
	}
	for _, id := range b.foes {
		foe := w.game.Battle.Enemies[scriptNumber(id)]
		if foe == nil || e.char.Level < foe.LvMax {
			return false
		}
	}
	return w.residentReadyForDangerRetry(e) && (b != kinzoBattle || w.kinzoFightReady(e))
}

// Never advance the walk until native victory actually clears the tile.
func (b *sceneryBattle) challenge(w *World, e, guard *entity, attempted *bool) bool {
	return b.challengeFrom(w, e, guard, attempted, b.approach)
}

// Keep the north-only scenery contract. Imported STW walks can also
// start at the opposite bank of this particular bridge.
func (b *sceneryBattle) challengeFrom(w *World, e, guard *entity, attempted *bool, approach activities.Point) bool {
	if approach != b.approach && (b != kinzoBattle || approach != (activities.Point{479, 508})) {
		return false
	}
	if e.party != nil {
		return false
	}
	return b.beginChallenge(w, e, guard, attempted, approach)
}

func (b *sceneryBattle) beginChallenge(w *World, e, guard *entity, attempted *bool, approach activities.Point) bool {
	if *attempted || guard == nil || e.floor != b.floor || (activities.Point{e.x, e.y}) != approach ||
		e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.owner != nil || e.busy() || e.window != nil ||
		!b.ready(w, e) || !slices.Equal(enemyNo(guard.npc.Arg, 64), b.foes) || !b.validVictory(guard) {
		return false
	}
	*attempted = true
	w.face(e, guard)
	w.npcEnemyTalk(e, guard)
	if win := e.window; win != nil && win.npc == guard.id && win.seq == seqNpcEnemyStart {
		e.window = nil
		// joinRoom runs synchronously. Keep the pet whose readiness we checked.
		e.aiActor.inSceneryBattle = true
		defer func() { e.aiActor.inSceneryBattle = false }()
		w.npcEnemyReply(e, guard, win, BtnYes, "")
	}
	return e.fight != nil
}

func (b *sceneryBattle) validVictory(guard *entity) bool {
	switch b {
	case sotBattle:
		return sotGuardian(guard)
	case toothBattle:
		return toothGuardian(guard)
	default:
		return npcArgNum(guard.npc.Arg, "dieact") == 0
	}
}
