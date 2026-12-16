package world

import (
	"fmt"

	"sa/server/internal/activities"
)

// D6 and C11 use the shared executor to confirm a free native gate.
// Save only the cursor and recompute every permission on resume.
func sotGateFloor(id string, floor int) bool {
	if id == sotDMine {
		return floor == 100
	}
	return id == sotEleventhWalk && (floor >= 11101 && floor <= 11104 || floor == 100 || floor == 1400 || floor == 10402)
}

func (w *World) residentSOTGateCheckpoint(e *entity) *scriptCheckpoint {
	if e.assistTask == nil || e.aiActor.owner != nil || e.aiActor.retiring {
		return nil
	}
	r := e.aiActor.resident
	run := r.sharedAssist
	if run == nil || !sotGateFloor(run.id, e.floor) || run.entity != e || run.task != e.assistTask || run.task.state != "running" || run.task.training == nil || run.task.after != nil || r.scriptCheckpoint != nil || r.script != nil {
		return nil
	}
	if run.id == sotEleventhWalk && !sotCHolds(e, 11) {
		return nil
	}
	t := run.task.training
	d := t.destination
	if d.program == nil || d.program.ID != run.id || d.script == nil || t.step < 0 || t.step >= len(d.script.Steps) {
		return nil
	}
	i := t.step
	// WarpMan saves the landing inside the dialogue, just before the
	// executor advances. On this exact landing save the next walk, never
	// a replay of the gate or the old floor's cursor.
	step := d.script.Steps[i]
	if run.task.sotWellJourney && run.task.answering && step.Action == activities.RouteGate && step.Floor == 1400 && step.To == 10402 && e.floor == 10402 && e.x == 25 && e.y == 19 {
		i++
	}
	if i >= len(d.script.Steps) || d.script.Steps[i].Floor != e.floor {
		return nil
	}
	cp := w.newScriptCheckpoint(e, run.id, run.title, i+1)
	cp.Assist = &assistTaskResume{TrainingStep: i, RouteHash: assistPlanRouteHash(d)}
	cp.countInterruption(run.task.resumed)
	return cp
}

// The Katan walk also exists outside the quest. Only a resident that
// entered with the D5 stone owes the corresponding branch check.
func sotWalkCheckpoint(cp *scriptCheckpoint) bool {
	if cp == nil {
		return false
	}
	if step := sotCWalkStep(cp.Program); step > 0 {
		return cp.Program == sotEleventhWalk && cp.Assist != nil || cp.Resident != nil && hasFlag(cp.Resident.EntryEvents, 17) && cp.Resident.EntryItems[2574+step] == 1
	}
	return (sotDWalkStep(cp.Program) > 0 || cp.Program == sotDFifth && cp.Resident != nil && cp.Resident.EntryItems[2579] == 1 && !hasFlag(cp.EndEvents, 17))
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
	return len(w.searchAIResidentPath(e, cp.X, cp.Y, aiWaypoint{x: e.x, y: e.y}, 5)) > 0
}

func (w *World) residentSOTCheckpointProblem(e *entity, cp *scriptCheckpoint) string {
	if e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.bus != nil || e.party != nil || residentHasFreight(e) || !w.sotDWalkAllowed(e, cp.Program) {
		return sotDStoneHint + "、单人状态和路线出口"
	}
	if step := sotCWalkStep(cp.Program); step > 0 && (!sotCHolds(e, step) || !w.sotCProgramReady(cp.Program)) {
		return "请核对萨岛 C 线检查石和带路脚本"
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

func (w *World) resumeResidentSOTGate(e *entity, cp *scriptCheckpoint) bool {
	r := e.aiActor.resident
	if e.busy() || e.assistTask != nil || r.sharedAssist != nil || e.window != nil {
		return false
	}
	r.scriptCheckpoint = nil
	reject := func(why string) bool {
		w.aiActors.scriptResume.Dropped++
		w.recordAIProfile(e.aiActor, "断点失效", why+"，保留检查石，回上一站重新选择带路")
		return false
	}
	if cp.expired(w.now(), residentCheckpointMaxAge) || cp.questChanged(e) || !w.residentIslandQuestReady(e) || !sotGateFloor(cp.Program, cp.Floor) {
		return reject("萨岛行程或状态已变化")
	}
	if why := w.residentSOTCheckpointProblem(e, cp); why != "" {
		return reject(why)
	}
	d := w.importedAssistRoutes[cp.Program]
	gateReady := cp.Program == sotDMine && w.sotMineReady(e) || cp.Program == sotEleventhWalk && w.sotWellGate(e) != nil
	a := cp.Assist
	if a == nil || cp.Resident != nil || d.script == nil || d.program == nil || !gateReady || w.aiActors.scripts[cp.Program] != d.program || a.RouteHash == "" || a.RouteHash != assistPlanRouteHash(d) {
		return reject("请核对路线版本和免费入口")
	}
	i := a.TrainingStep
	if i < 0 || i >= len(d.script.Steps) || i+1 != cp.Step {
		return reject("带路步数无效")
	}
	step := d.script.Steps[i]
	if step.Floor != cp.Floor || step.Action != activities.RouteWalk && step.Action != activities.RouteGate && !(cp.Program == sotEleventhWalk && step.Action == activities.RouteWarp) {
		return reject("带路步骤与位置不符")
	}
	goal := nativeRouteWaypoint(step)
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 96)) == 0 {
		return reject("无法走到下一路点")
	}
	// Never replay an old command, purchase, or flight authorization.
	if !w.startResidentSharedAssist(e, cp.Program, d.program.Title) {
		return reject("无法继续带路")
	}
	task := e.assistTask
	task.training.step = i
	task.resumed = cp
	w.aiActors.scriptResume.Resumed++
	w.recordAIProfile(e.aiActor, "脚本续走", fmt.Sprintf("%s · 从第 %d 步继续，核对免费入口", d.program.Title, cp.Step))
	return true
}

// Do not let ordinary training move a resident off a confirmed landing
// or away from a suspended walk while all interpreter slots are occupied.
func (w *World) waitingSOTSlot(e *entity) bool {
	if w.aiActors.activeScriptTrials < 6 || !w.residentIslandQuestReady(e) || e.party != nil || e.bus != nil || residentHasFreight(e) {
		return false
	}
	if cp := e.aiActor.resident.scriptCheckpoint; sotWalkCheckpoint(cp) && cp.Assist == nil {
		return !cp.expired(w.now(), residentCheckpointMaxAge) && !cp.stalled() && w.residentSOTCheckpointProblem(e, cp) == ""
	}
	if !sotVictoryLanding(e) {
		return false
	}
	p := w.importedAssistRoutes[sotDThieves].program
	return p != nil && p.Unavailable == "" && w.aiActors.scripts[sotDThieves] == p && w.sotDWalkAllowed(e, sotDThieves)
}
