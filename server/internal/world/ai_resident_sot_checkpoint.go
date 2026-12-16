package world

import (
	"fmt"

	"sa/server/internal/activities"
)

// D6 uses a compiled native route for the miner's dialogue, not the
// interpreter. Keep only its outdoor cursor. The village and the mine
// each have their own scored departure based on the current stone.
func (w *World) residentMineCheckpoint(e *entity) *scriptCheckpoint {
	if e.floor != 100 || e.assistTask == nil || e.aiActor.owner != nil || e.aiActor.retiring {
		return nil
	}
	r := e.aiActor.resident
	run := r.sharedAssist
	if run == nil || run.id != sotDMine || run.entity != e || run.task != e.assistTask || run.task.state != "running" || run.task.training == nil || run.task.after != nil || r.scriptCheckpoint != nil || r.script != nil {
		return nil
	}
	t := run.task.training
	d := t.destination
	if d.program == nil || d.program.ID != sotDMine || d.script == nil || t.step < 0 || t.step >= len(d.script.Steps) || d.script.Steps[t.step].Floor != 100 {
		return nil
	}
	cp := w.newScriptCheckpoint(e, sotDMine, run.title, t.step+1)
	cp.Assist = &assistTaskResume{TrainingStep: t.step, RouteHash: assistPlanRouteHash(d)}
	cp.countInterruption(run.task.resumed)
	return cp
}

// The Katan walk also exists outside the quest. Only a resident that
// entered with the D5 stone owes the corresponding branch check.
func sotWalkCheckpoint(cp *scriptCheckpoint) bool {
	return cp != nil && (sotDWalkStep(cp.Program) > 0 || cp.Program == sotDFifth && cp.Resident != nil && cp.Resident.EntryItems[2579] == 1 && !hasFlag(cp.EndEvents, 17))
}

// A roster can place an actor beside a newly occupied tile. Permit
// only a short connected adjustment, never a jump through a blocked gate.
func (w *World) residentSOTPosition(e *entity, cp *scriptCheckpoint) bool {
	if e.floor != cp.Floor || max(abs(e.x-cp.X), abs(e.y-cp.Y)) > 3 {
		return false
	}
	if e.x == cp.X && e.y == cp.Y {
		return true
	}
	return len(w.findAIResidentPath(e, cp.X, cp.Y, aiWaypoint{x: e.x, y: e.y}, 5, false)) > 0
}

func (w *World) residentSOTCheckpointProblem(e *entity, cp *scriptCheckpoint) string {
	if e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.bus != nil || e.party != nil || residentHasFreight(e) || !w.sotDWalkAllowed(e, cp.Program) {
		return sotDStoneHint + "、单人状态和路线出口"
	}
	if cp.Floor == 100 && cp.Program == sotDFifth {
		if b, n := sotProgress(e); b != 1 || n != 5 || !w.sotFifthReady() {
			return "请核对卡坦出村入口和第五站检查石"
		}
	}
	if !w.residentSOTPosition(e, cp) {
		return "已离开萨岛断点，请核对检查石并返回上一站"
	}
	return ""
}

func (w *World) resumeResidentMine(e *entity, cp *scriptCheckpoint) bool {
	r := e.aiActor.resident
	if e.busy() || e.assistTask != nil || r.sharedAssist != nil || e.window != nil {
		return false
	}
	r.scriptCheckpoint = nil
	reject := func(why string) bool {
		w.aiActors.scriptResume.Dropped++
		w.recordAIProfile(e.aiActor, "断点失效", why+"，保留检查石，回萨村重新选择坑道带路")
		return false
	}
	if cp.expired(w.now(), residentCheckpointMaxAge) || cp.questChanged(e) || !w.residentIslandQuestReady(e) || cp.Floor != 100 {
		return reject("萨岛行程或状态已变化")
	}
	if why := w.residentSOTCheckpointProblem(e, cp); why != "" {
		return reject(why)
	}
	d := w.importedAssistRoutes[sotDMine]
	a := cp.Assist
	if a == nil || cp.Resident != nil || d.script == nil || !w.sotMineReady(e) || w.aiActors.scripts[sotDMine] != d.program || a.RouteHash == "" || a.RouteHash != assistPlanRouteHash(d) {
		return reject("请核对路线版本和矿工免费入口")
	}
	i := a.TrainingStep
	if i < 0 || i >= len(d.script.Steps) || i+1 != cp.Step {
		return reject("坑道步数无效")
	}
	step := d.script.Steps[i]
	if step.Floor != 100 || step.Action != activities.RouteWalk && step.Action != activities.RouteGate {
		return reject("坑道步骤不在萨伊那斯")
	}
	goal := nativeRouteWaypoint(step)
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 96)) == 0 {
		return reject("无法走到坑道下一路点")
	}
	// Never replay an old command, purchase, or flight authorization.
	if !w.startResidentSharedAssist(e, sotDMine, d.program.Title) {
		return reject("无法继续坑道带路")
	}
	task := e.assistTask
	task.training.step = i
	task.resumed = cp
	w.aiActors.scriptResume.Resumed++
	w.recordAIProfile(e.aiActor, "脚本续走", fmt.Sprintf("萨村到坑道 · 从第 %d 步继续，向矿工核对免费入口", cp.Step))
	return true
}

// Do not let ordinary training move a resident off a confirmed landing
// or away from a suspended walk while all interpreter slots are occupied.
func (w *World) waitingSOTSlot(e *entity) bool {
	if w.aiActors.activeScriptTrials < 6 || !w.residentIslandQuestReady(e) || e.party != nil || e.bus != nil || residentHasFreight(e) {
		return false
	}
	if cp := e.aiActor.resident.scriptCheckpoint; sotWalkCheckpoint(cp) && cp.Program != sotDMine {
		return !cp.expired(w.now(), residentCheckpointMaxAge) && !cp.stalled() && w.residentSOTCheckpointProblem(e, cp) == ""
	}
	if !sotVictoryLanding(e) {
		return false
	}
	p := w.importedAssistRoutes[sotDThieves].program
	return p != nil && p.Unavailable == "" && w.aiActors.scripts[sotDThieves] == p && w.sotDWalkAllowed(e, sotDThieves)
}
