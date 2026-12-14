package world

import "sa/server/internal/activities"

// The sun accessory suppresses wild encounters. It does not open the
// occupied bridge between the two approaches on floor 100.
func (w *World) scriptBridgeGuard(e *entity, check *activities.EquippedItemCheck, next activities.Point) *entity {
	if e.floor != 100 || e.x != 472 || check == nil || check.Name != "*太阳神*" || check.Operator != "LIKE" || check.Slots != "104-105" {
		return nil
	}
	if !(e.y == 296 && (next == (activities.Point{470, 303}) || next == (activities.Point{474, 303})) || e.y == 298 && next == (activities.Point{472, 291})) {
		return nil
	}
	for _, n := range w.floors[e.floor] {
		if n.x == 472 && n.y == 297 && residentBridgeGuard(n) && !n.hidden() {
			return n
		}
	}
	return nil
}

func (w *World) residentScriptBridge(e *entity, run *residentScriptRun, a []string) bool {
	if e.floor != 100 || len(a) != 4 || run.pc+3 >= len(run.script.Code) || run.script.Category != "交通" {
		return false
	}
	lines := run.script.Code[run.pc+1 : run.pc+4]
	if scriptArg(lines[0], 0) != "pause" || scriptArg(lines[1], 0) != "label" || scriptArg(lines[1], 1) != a[3] || scriptArg(lines[2], 0) != "walkpos" {
		return false
	}
	next, ok := scriptPoint(lines[2][1:])
	if !ok {
		return false
	}
	guard := w.scriptBridgeGuard(e, &activities.EquippedItemCheck{Slots: a[0], Operator: a[1], Name: a[2]}, next)
	if guard == nil {
		return false
	}
	if run.bridgeAttempted || e.party != nil || e.busy() || e.window != nil || e.aiActor.owner != nil || run.casualtyCost > 0 || !w.residentReadyForSea(e) || !w.residentSeaPetRouteReady(e, e.pets.Battle) {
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
	}
	return true
}
