package world

import (
	"time"

	"sa/server/internal/activities"
)

// The sun accessory suppresses wild encounters. It does not open the
// occupied bridge between the two approaches on floor 100.
func (w *World) scriptBridgeGuard(e *entity, check *activities.EquippedItemCheck, next activities.Point) *entity {
	if e.floor != 100 || e.x != 472 || check == nil || check.Name != "*太阳神*" || check.Operator != "LIKE" || check.Slots != "104-105" {
		return nil
	}
	if !(e.y == 296 && (next == (activities.Point{470, 303}) || next == (activities.Point{474, 303})) || e.y == 298 && next == (activities.Point{472, 291})) {
		return nil
	}
	return w.blockingBridgeGuard(e.floor, 472, 297)
}

const bridgePrompt = "太阳神首饰只能避开野怪。请先挑战守桥的愿藏，桥面开放后点继续。"

func (w *World) blockingBridgeGuard(floor, x, y int) *entity {
	if floor != 100 || x != 472 || y != 297 {
		return nil
	}
	for _, n := range w.floors[floor] {
		if n.x == x && n.y == y && residentBridgeGuard(n) && !n.hidden() {
			return n
		}
	}
	return nil
}

func (w *World) residentScriptBridge(e *entity, run *residentScriptRun, pc int) bool {
	if e.floor != 100 || pc < 0 || pc+3 >= len(run.script.Code) || run.script.Category != "交通" {
		return false
	}
	code := run.script.Code
	if scriptArg(code[pc], 0) != "ifitem" {
		return false
	}
	a := code[pc][1:]
	if len(a) != 4 {
		return false
	}
	lines := code[pc+1 : pc+4]
	if scriptArg(lines[0], 0) != "pause" || scriptArg(lines[1], 0) != "label" || scriptArg(lines[1], 1) != a[3] || scriptArg(lines[2], 0) != "walkpos" {
		return false
	}
	next, ok := scriptPoint(lines[2][1:])
	if !ok {
		return false
	}
	check := &activities.EquippedItemCheck{Slots: a[0], Operator: a[1], Name: a[2]}
	guard := w.scriptBridgeGuard(e, check, next)
	if guard == nil {
		return false
	}
	if run.bridgeAttempted || !w.assistPauseSatisfied(e, check) || e.party != nil || e.busy() || e.window != nil || e.aiActor.owner != nil || run.casualtyCost > 0 || !w.residentReadyForSea(e) || !w.residentSeaPetRouteReady(e, e.pets.Battle) {
		w.finishResidentScript(e, "愿藏守桥，先检查战宠和补给", false)
		return true
	}
	run.bridgeAttempted = true
	w.face(e, guard)
	w.npcEnemyTalk(e, guard)
	if win := e.window; win != nil && win.npc == guard.id && win.seq == seqNpcEnemyStart {
		e.window = nil
		w.npcEnemyReply(e, guard, win, BtnYes, "")
	}
	if e.fight == nil {
		w.finishResidentScript(e, "愿藏尚未让路，暂停过桥", false)
	} else if run.pc == pc {
		// Commit the checked ifitem/pause/label branch before a post-battle
		// checkpoint can replay the challenge. The walk itself is still pending.
		for range 3 {
			run.advance()
		}
	}
	return true
}

// One native guard serves several routes. Remember a solo loss with the
// resident's persisted route holds, independently of the last script.
// As with petCaveHoldPrefix, leave all 24 script learning slots available.
const bridgeLossKey = "quest:guard:retry:100:472:297"

func isKatanBridgeGuard(n *entity) bool {
	return n != nil && n.floor == 100 && n.x == 472 && n.y == 297 && residentBridgeGuard(n)
}

func (w *World) noteBridgeLoss(e *entity, ft *fight, result string) {
	if result != "lose" || !isResident(e) || e.aiActor.owner != nil || len(ft.room.members) != 1 || !isKatanBridgeGuard(ft.room.npc) {
		return
	}
	r := e.aiActor.resident
	if r.nativeRouteFees == nil {
		r.nativeRouteFees = make(map[string]time.Time)
	}
	if until := w.now().Add(residentSharedAssistCooldown); until.After(r.nativeRouteFees[bridgeLossKey]) {
		r.nativeRouteFees[bridgeLossKey] = until
	}
	w.recordAIProfile(e.aiActor, "挑战失利", "愿藏仍在守桥，先治疗并整备战宠，稍后再评估")
}

func (w *World) bridgeResting(e *entity) bool {
	if !isResident(e) || e.aiActor.owner != nil {
		return false
	}
	return w.now().Before(e.aiActor.resident.nativeRouteFees[bridgeLossKey])
}
