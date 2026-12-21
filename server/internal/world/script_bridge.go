package world

import (
	"slices"
	"time"

	"sa/server/internal/activities"
)

// The sun accessory suppresses wild encounters. It does not open the
// occupied bridges on floors 100 and 200.
func (w *World) scriptBridgeGuard(e *entity, check *activities.EquippedItemCheck, next activities.Point) *entity {
	if check == nil || check.Name != "*太阳神*" || check.Operator != "LIKE" || check.Slots != "104-105" {
		return nil
	}
	if e.floor == 200 && e.x == 479 {
		if e.y == 506 && (next == (activities.Point{479, 508}) || next == (activities.Point{481, 513})) ||
			e.y == 508 && (next == (activities.Point{479, 501}) || next == (activities.Point{479, 502})) {
			return kinzoBattle.guard(w, e, kinzoBattle.point)
		}
		return nil
	}
	if e.floor != 100 || e.x != 472 || !(e.y == 296 && (next == (activities.Point{470, 303}) || next == (activities.Point{474, 303})) || e.y == 298 && next == (activities.Point{472, 291})) {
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
	if e.floor == 200 {
		return w.residentKinzoBridge(e, run, pc)
	}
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

const kinzoBridgePrompt = "太阳神首饰只能避开野怪。请先挑战守桥的近藏（479，507），桥面开放后点继续。"

func (w *World) pauseAtScriptBridge(e *entity, task *playerAssistTask, pause int) bool {
	script := task.training.destination.script
	if script == nil || pause < 0 || pause+1 >= len(script.Steps) {
		return false
	}
	step := script.Steps[pause]
	if step.Action != activities.RoutePause || step.Floor != e.floor || step.SkipPauseIfEquipped == nil {
		return false
	}
	next := script.Steps[pause+1]
	// One material route repeats its current bank before crossing.
	if e.floor == 200 && e.x == 479 && e.y == 506 && next.Action == activities.RouteWalk && next.Floor == 200 && next.At == (activities.Point{479, 506}) && pause+2 < len(script.Steps) {
		next = script.Steps[pause+2]
	}
	if next.Action != activities.RouteWalk || next.Floor != e.floor {
		return false
	}
	guard := w.scriptBridgeGuard(e, step.SkipPauseIfEquipped, next.At)
	if guard == nil {
		return false
	}
	prompt, b := bridgePrompt, katanBattle
	if e.floor == 200 {
		prompt, b = kinzoBridgePrompt, kinzoBattle
	}
	// Only the verified resident transfer can act on an equipped
	// accessory pause. Keep both the cursor and the guard checks.
	if b == kinzoBattle && isResident(e) && task.training.step == pause && w.assistPauseSatisfied(e, step.SkipPauseIfEquipped) {
		run := e.aiActor.resident.sharedAssist
		if run != nil && run.task == task && run.transferObjective != "" {
			if b.challengeFrom(w, e, guard, &task.training.guardAttempted, activities.Point{e.x, e.y}) {
				return true
			}
		}
	}
	w.offerBridge(e, task, b, step.SkipPauseIfEquipped)
	w.pausePlayerAssistTaskFor(e, assistReasonUser, prompt)
	return true
}

// These STW branches only skip an equipment pause. Do not turn arbitrary
// walkpos instructions into challenges. Match the bank, branch destination
// and real guard, including the material walk's repeated bank coordinate.
func (w *World) residentKinzoBridge(e *entity, run *residentScriptRun, pc int) bool {
	p := run.script
	code := p.Code
	if pc < 1 || pc+3 >= len(code) || e.x != 479 || (e.y != 506 && e.y != 508) || (p.Category != "交通" && !(p.Category == "素材" && p.ID == "s2-9b86703149ba")) {
		return false
	}
	check, err := scriptEquipmentPrompt(code, pc)
	if err != nil {
		return false
	}
	if target, ok := p.Jump(pc, code[pc][4]); !ok || target != pc+2 {
		return false
	}
	walk := func(i int) activities.Point {
		if i < len(code) && len(code[i]) == 3 && code[i][0] == "walkpos" {
			if pt, ok := scriptPoint(code[i][1:]); ok {
				return pt
			}
		}
		return activities.Point{}
	}
	bank := walk(pc - 1)
	if bank != (activities.Point{e.x, e.y}) {
		return false
	}
	next := walk(pc + 3)
	if p.Category == "素材" && next == bank {
		next = walk(pc + 4)
	}
	guard := w.scriptBridgeGuard(e, check, next)
	if guard == nil {
		return false
	}
	// A restored walk may follow an already completed challenge. Do not
	// spend another attempt or pay for a casualty again after a restart.
	if run.pc != pc || run.casualtyCost > 0 || !w.assistPauseSatisfied(e, check) || !kinzoBattle.challengeFrom(w, e, guard, &run.bridgeAttempted, bank) {
		w.finishResidentScript(e, kinzoBattle.wait, false)
		return true
	}
	// Commit only ifitem/pause/label. The walk must still clear the bridge.
	for range 3 {
		run.advance()
	}
	return true
}

// This capture script walks from the north bank to the south bank
// without the equipment branch used by transport scripts. Only challenge
// the real guard on this reviewed crossing and leave the walk pending.
func (w *World) jiajiaMountBridge(e *entity, run *residentScriptRun) bool {
	p, pc := run.script, run.pc
	if p.ID != jiajiaMountHunt || p.Category != "抓宠" || run.entryID != p.ID ||
		e.floor != kinzoBattle.floor || (activities.Point{e.x, e.y}) != kinzoBattle.approach ||
		pc < 3 || pc >= len(p.Code) || !slices.Equal(p.Code[pc], []string{"walkpos", "479", "508"}) ||
		!slices.Equal(p.Code[pc-1], []string{"walkpos", "479", "506"}) ||
		!slices.Equal(p.Code[pc-2], []string{"delay", "500"}) ||
		!slices.Equal(p.Code[pc-3], []string{"walkpos", "479", "506"}) {
		return false
	}
	guard := kinzoBattle.guard(w, e, kinzoBattle.point)
	if guard == nil {
		return false
	}
	if run.casualtyCost > 0 || !kinzoBattle.challenge(w, e, guard, &run.bridgeAttempted) {
		w.finishResidentScript(e, kinzoBattle.wait, false)
	}
	return true
}
