package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	abuSupplyWalk = "abu-supply-v1"
	abuGuideWalk  = "abu-guide-v1"
)

func (w *World) residentSharedWalkCheckpoint(e *entity) *scriptCheckpoint {
	r := e.aiActor.resident
	run := r.sharedAssist
	if run == nil || !abuVisitWalk(run.id) && !(run.wellCraft && wellWalk(run.id)) {
		return w.residentSOTGateCheckpoint(e)
	}
	// Completion clears e.assistTask one tick before the planner consumes
	// the result. Save the arrival during that handoff too.
	if run.task == nil {
		return nil
	}
	arrived := run.task.state == "done" && e.assistTask == nil
	if e.aiActor.owner != nil || e.aiActor.retiring || run.entity != e || (!arrived && (run.task != e.assistTask || run.task.state != "running")) || run.task.training == nil || run.task.after != nil || r.scriptCheckpoint != nil || r.script != nil {
		return nil
	}
	t := run.task.training
	d := t.destination
	i := t.step
	if d.program == nil || d.program.ID != run.id || d.script == nil || len(d.script.Steps) == 0 {
		return nil
	}
	// A newly dispatched route has not selected its first step yet.
	if i == -1 && e.floor == d.program.Floor && (!wellWalk(run.id) && w.abuDepartureReason(e, d.program) == "" || wellWalk(run.id)) {
		i = 0
	}
	// Recheck the last free waypoint, never replay an NPC interaction.
	// Same-floor walks can go straight to the destination with a synthetic
	// cursor (-1, then 0 on arrival). Never walk back to the starting point.
	if arrived || i == len(d.script.Steps) || e.floor == d.floor && (i == -1 || d.anchor.reached(e.x, e.y)) {
		if e.floor != d.floor || i != -1 && !d.anchor.reached(e.x, e.y) {
			return nil
		}
		i = len(d.script.Steps) - 1
		if d.script.Steps[i].Action != activities.RouteWalk {
			return nil
		}
	}
	if i < 0 || i >= len(d.script.Steps) {
		return nil
	}
	// A map change can save the landing before the executor advances.
	s := d.script.Steps[i]
	if run.wellCraft && run.task.answering && s.Action == activities.RouteGate && s.Floor == 1400 && s.To == 10402 && e.floor == 10402 && e.x == 25 && e.y == 19 {
		i++
	}
	if s.Action == activities.RouteWarp && s.To == e.floor && s.Floor != e.floor {
		warp, ok := w.game.WarpAt(s.Floor, s.At[0], s.At[1])
		if !ok || warp.ToFloor != e.floor || warp.ToX != e.x || warp.ToY != e.y {
			return nil
		}
		i++
	}
	if i >= len(d.script.Steps) || d.script.Steps[i].Floor != e.floor {
		return nil
	}
	cp := w.newScriptCheckpoint(e, run.id, run.title, i+1)
	cp.WalkPurpose = abuGuideWalk
	if run.abuTrip {
		cp.WalkPurpose = abuSupplyWalk
	}
	if run.wellCraft {
		cp.WalkPurpose = wellAxeWalk
		if run.id == wellReturnID {
			cp.WalkPurpose = wellAxeReturn
		}
	}
	cp.Assist = &assistTaskResume{TrainingStep: i, RouteHash: assistPlanRouteHash(d)}
	cp.countInterruption(run.task.resumed)
	return cp
}

func (w *World) resumeResidentSupplyWalk(e *entity, cp *scriptCheckpoint) bool {
	r := e.aiActor.resident
	if e.busy() || e.assistTask != nil || e.window != nil || r.sharedAssist != nil {
		return false
	}
	r.scriptCheckpoint = nil
	well := wellWalk(cp.Program)
	label := "阿布之泉"
	if well {
		label = "迷幻洞窟"
	} else {
		r.abuVisit = ""
	}
	reject := func(why string) bool {
		if !well && e.floor == 10007 {
			r.abuVisit = abuExit
			if e.y >= 40 {
				r.abuVisit = abuLeaving
			}
		}
		w.aiActors.scriptResume.Dropped++
		w.recordAIProfile(e.aiActor, "断点失效", label+" · "+why)
		// An invalid order can never buy or craft. At the verified counter
		// an idle resident can still choose the reviewed free exit afresh.
		if well && w.wellCraftSelected(e) {
			r.intent.Until, r.nextIntent = w.now(), w.now()
		}
		if well && w.wellReturnReady() && w.residentSupplyWalkReady(e) && w.leaveWellCounter(e) {
			r.sharedAssist.wellCraft = true
			return true
		}
		return false
	}
	auto := cp.WalkPurpose == abuSupplyWalk
	valid := abuVisitWalk(cp.Program) && (auto || cp.WalkPurpose == abuGuideWalk)
	if well {
		valid = cp.Program == wellRouteID && cp.WalkPurpose == wellAxeWalk || cp.Program == wellReturnID && cp.WalkPurpose == wellAxeReturn
	}
	if !valid || cp.stalled() || cp.expired(w.now(), residentCheckpointMaxAge) || cp.questChanged(e) || !w.residentSupplyWalkReady(e) || residentHasFreight(e) || !w.residentSOTPosition(e, cp) {
		return reject("行程或状态已变化")
	}
	a := cp.Assist
	d := w.importedAssistRoutes[cp.Program]
	var ready bool
	switch cp.Program {
	case wellRouteID:
		ready = w.wellCraftRoutesReady()
	case wellReturnID:
		ready = w.wellReturnReady()
	default:
		ready = w.abuRoutesReady()
	}
	if a == nil || cp.Resident != nil || !ready || d.script == nil || d.program == nil || a.RouteHash == "" || a.RouteHash != assistPlanRouteHash(d) {
		return reject("路线已变化")
	}
	i := a.TrainingStep
	if i < 0 || i >= len(d.script.Steps) || cp.Step != i+1 {
		return reject("步骤已变化")
	}
	step := d.script.Steps[i]
	wellGate := cp.Program == wellRouteID && step.Action == activities.RouteGate && step.Floor == 1400 && step.To == 10402 && w.sotWellGate(e) != nil
	if step.Floor != e.floor || !wellGate && step.Action != activities.RouteWalk && step.Action != activities.RouteWarp {
		return reject("地图或路点已变化")
	}
	goal := nativeRouteWaypoint(step)
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 96)) == 0 {
		return reject("无法抵达下一路点")
	}
	// Restore walking only. Fresh checks at the guard and counter decide all subsequent actions.
	run, res := w.holdResidentAssistAt(e, proto.AssistTaskControl{ID: cp.Program}, d.program.Title, nil, nil, assistResidentWalkResume)
	if run == nil {
		return reject(res.Detail)
	}
	run.abuTrip = auto
	run.wellCraft = well
	run.task.training.step = i
	run.task.resumed = cp
	r.lastScript = cp.Program
	e.aiActor.goal = "辅助 · " + run.title
	w.aiActors.scriptResume.Resumed++
	w.recordAIProfile(e.aiActor, "脚本续走", run.title)
	return true
}
