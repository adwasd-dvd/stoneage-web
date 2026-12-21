package world

import "time"

// An actor tick selects the route and handles task actions. Between actor
// ticks, only a step on that same route may run.
type assistWalk struct {
	at   time.Time
	step func()
}

// Parties keep the actor cadence so followers, including AI, are never sped up.
func humanAssistWalk(e *entity, task *playerAssistTask) bool {
	return e.aiActor == nil && e.party == nil && e.assistTask == task && task.state == "running"
}

func (w *World) assistWalkGap() time.Duration {
	ms := w.clientStepMs()
	if ms < 50 || ms > 2000 {
		ms = int(baseWalkStep.Milliseconds()) // v0.2.3 field.js setStepMs bounds
	}
	return max(time.Duration(ms)*time.Millisecond, time.Duration(float64(MinStepGap)/w.walkSpeed()))
}

func (w *World) queueAssistWalk(e *entity, task *playerAssistTask, at time.Time, step func()) {
	if !humanAssistWalk(e, task) {
		return
	}
	from := assistRoutePoint{e.floor, e.x, e.y}
	if w.assistWalks == nil {
		w.assistWalks = make(map[*entity]assistWalk)
	}
	w.assistWalks[e] = assistWalk{at: at, step: func() {
		if w.players[e.id] != e || !humanAssistWalk(e, task) ||
			e.busy() || e.window != nil || w.battleScreenOpen(e) ||
			w.now().Before(task.retryAt) || from != (assistRoutePoint{e.floor, e.x, e.y}) {
			return
		}
		if !w.interruptChangedLineup(e, task) {
			step()
		}
	}}
}

func (w *World) nextAssistWalk() (next time.Time) {
	for _, walk := range w.assistWalks {
		if next.IsZero() || walk.at.Before(next) {
			next = walk.at
		}
	}
	return next
}

func (w *World) tickAssistWalks() {
	now := w.now()
	for e, walk := range w.assistWalks {
		if !now.Before(walk.at) {
			delete(w.assistWalks, e)
			w.safe(walk.step)
		}
	}
}
