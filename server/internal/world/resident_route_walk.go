package world

import "time"

// Without accelerated batches an empty line can leave a resident waiting
// residentStepGap between adjacent tiles. Use the existing movement timer for
// cached, ordinary tiles only. The actor still owns warps and all script lines.
func (w *World) queueResidentRouteWalk(e *entity, run *residentScriptRun, goal aiWaypoint) {
	p := e.aiActor
	r := p.resident
	if w.residentPace == nil || run.script.Category != "交通" || e.party != nil || p.owner != nil ||
		len(r.path) == 0 || r.destination != goal || goal.reached(e.x, e.y) || !p.nextStep.Equal(p.pacedStep) ||
		w.sharedResidentPace() || w.residentIdleSpeed(w.now()) > 1 {
		return
	}
	gap := max(baseWalkStep, w.assistWalkGap())
	at := e.lastStep.Add(gap)
	// Reserve a full step before the normal scheduler can act again.
	if at.Add(gap).After(p.nextStep) || !at.Before(run.expires) {
		return
	}
	from := assistRoutePoint{e.floor, e.x, e.y}
	script, pc, dir := run.script, run.pc, r.path[0]
	decision := p.nextStep
	if _, warp := w.game.WarpAt(e.floor, e.x+MOVE[dir][0], e.y+MOVE[dir][1]); warp {
		return
	}
	if w.assistWalks == nil {
		w.assistWalks = make(map[*entity]assistWalk)
	}
	w.assistWalks[e] = assistWalk{at: at, step: func() {
		now := w.now()
		if w.players[e.id] != e || e.aiActor != p || p.entity != e || p.resident != r || p.suspended || p.owner != nil ||
			e.party != nil || e.busy() || e.window != nil || e.assistTask != nil || r.returning ||
			w.sharedResidentPace() || w.residentIdleSpeed(now) > 1 ||
			r.script != run || run.pc != pc || run.script != script || run.deaths != 0 || now.Before(run.retry) ||
			!now.Before(run.expires) || !p.nextStep.Equal(decision) || !p.pacedStep.Equal(decision) || now.Add(gap).After(decision) ||
			now.Before(e.lastStep.Add(gap)) || from != (assistRoutePoint{e.floor, e.x, e.y}) ||
			r.destination != goal || len(r.path) == 0 || r.path[0] != dir || r.pathFloor != e.floor || r.pathX != e.x || r.pathY != e.y {
			return
		}
		if _, recovery := e.fieldRecoveryPolicy(); recovery.paused {
			return
		}
		w.walkAIResident(e, goal)
		if e.floor == from.Floor && (e.x != from.X || e.y != from.Y) && !e.busy() {
			w.queueResidentRouteWalk(e, run, goal)
		}
	}}
}
