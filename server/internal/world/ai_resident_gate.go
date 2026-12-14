package world

import "time"

const assistReasonWarpTime assistTaskReason = "warp_time"

// Only the two standalone guides are pure walks with a known landing.
// Player prompts and chains requiring fresh authorization stay manual.
func (w *World) pauseAssistForWarpTime(e *entity, detail string) {
	reason := assistReasonUser
	if e.aiActor != nil && e.aiActor.resident != nil {
		if run := e.aiActor.resident.sharedAssist; run != nil && run.task == e.assistTask && run.task.training != nil && len(run.task.training.chain) == 0 {
			if isDreamGuide(run.id) {
				reason = assistReasonWarpTime
			}
		}
	}
	w.pausePlayerAssistTaskFor(e, reason, detail)
}

func (w *World) residentWaitingForGate(e *entity, id string) bool {
	h := &e.aiActor.resident.sharedAssistHandback
	return h.gate != nil && h.gate.entity == e && h.id == id && w.now().Sub(h.at) < saDay*time.Second
}

// Return control to the planner without settling an unfinished walk.
func (w *World) parkResidentGate(e *entity, run *residentSharedAssist) {
	p := e.aiActor
	r := p.resident
	h := residentSharedAssistHandback{id: run.id, reason: assistReasonWarpTime, at: w.now(), gate: run, gateGold: e.char.Gold, gateItems: residentScriptItemCounts(e)}
	if l := r.workLedger; l != nil && l.planner.assist == run {
		h.gateLedger = l
		l.planner.assist = nil
	}
	r.sharedAssistHandback = h
	r.sharedAssist, e.assistTask = nil, nil
	e.assist.stopStationary()
	if p.goal == "辅助 · "+run.title {
		p.goal = ""
	}
	w.recordAIProfile(p, "辅助交回", run.title+" · "+run.task.detail)
}

func (w *World) resumeResidentGate(e *entity) bool {
	r := e.aiActor.resident
	h := &r.sharedAssistHandback
	run := h.gate
	if run == nil {
		return false
	}
	l := h.gateLedger
	if run.entity != e || w.players[e.id] != e || run.closed || e.floor != 400 ||
		w.now().Sub(h.at) >= saDay*time.Second || r.script != nil || e.assistTask != nil ||
		r.returning || r.supportRoute != "" || run.task.state != "paused" || run.task.reason != assistReasonWarpTime ||
		w.aiActors.scripts[run.id] != run.task.training.destination.program ||
		l != nil && (l != r.workLedger || l.fromPreviousLife(e) || l.planner.assist != nil) {
		*h = residentSharedAssistHandback{}
		return false
	}
	if e.busy() || e.party != nil || e.window != nil || e.aiActor.owner != nil || e.aiActor.sparring ||
		r.clinicVisited || r.afterSupply != nil || r.prepTrip != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	if !w.dreamGateOpen(run.id) || (run.dreamObjective != "" && !w.dreamWalkReady(e, run.task.training.destination, run.dreamObjective)) {
		return false
	}
	// Exclude independent work while parked, preserving changes made on
	// either leg of the actual walk (including repeated handbacks).
	if t := run.task.training; t.entryItems != nil {
		t.entryGold += e.char.Gold - h.gateGold
		t.entryAt = t.entryAt.Add(w.now().Sub(h.at))
		for id, n := range h.gateItems {
			t.entryItems[id] -= n
		}
		for id, n := range residentScriptItemCounts(e) {
			t.entryItems[id] += n
		}
	}
	*h = residentSharedAssistHandback{}
	if l != nil {
		l.planner.assist = run
	}
	r.sharedAssist, e.assistTask = run, run.task
	e.assist.stopStationary()
	w.resumePlayerAssistTask(e, run.task, "洞口已开放，继续带路")
	run.pausedAt = time.Time{}
	run.lastResult = run.task.result()
	e.aiActor.goal = "辅助 · " + run.title
	w.recordAIProfile(e.aiActor, "辅助接续", run.title+" · 洞口已开放")
	return true
}

func isDreamGuide(id string) bool {
	return id == "s2-a92af8604141-maze874" || id == "s2-dde9cbd97260-day874"
}

func (w *World) dreamGateOpen(id string) bool {
	x, y, to := 87, 101, 42
	if id == "s2-dde9cbd97260-day874" {
		x, y, to = 97, 120, 41
		if s := lsSection(w.saHour()); s == 2 || s == 3 {
			y = 119
		}
	}
	warp, ok := w.game.WarpAt(400, x, y)
	if !ok || warp.Free != "" || warp.ToFloor != to || warp.ToX != 11 || warp.ToY != 8 || w.warpClosedReason(warp) != "" {
		return false
	}
	return true
}
