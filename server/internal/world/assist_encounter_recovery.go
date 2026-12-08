package world

import "sa/server/internal/proto"

type encounterRecoveryState struct {
	paused bool
	reason string
}

func (r *fieldRecovery) setEncounterThresholds(pauseBelow, resumeAt int) {
	r.pauseBelow = max(0, min(99, pauseBelow))
	if r.pauseBelow == 0 {
		r.resumeAt = 0
		return
	}
	r.resumeAt = max(r.pauseBelow+1, min(100, resumeAt))
}

func (e *entity) fieldRecoveryPolicy() (fieldRecovery, *encounterRecoveryState) {
	if actor := e.aiActor; actor != nil && actor.resident != nil {
		if run := actor.resident.script; run != nil && run.recovery != nil {
			return *run.recovery, &run.encounterRecovery
		}
	}
	return e.assist.fieldRecovery, &e.assist.encounterRecovery
}

func (w *World) belowEncounterHP(e *entity, threshold int) bool {
	maxHP, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*100 < threshold*maxHP {
		return true
	}
	for _, slot := range []int{e.pets.Battle, e.pets.Ride} {
		if pet := w.petAt(e, slot); pet != nil && !pet.Away && pet.HP*100 < threshold*w.petMaxHP(pet) {
			return true
		}
	}
	return false
}

func (w *World) reportEncounterRecovery(e *entity, state *encounterRecoveryState, recovered bool) {
	reason := ""
	if state.paused {
		switch {
		case e.busy() || e.window != nil:
			reason = "busy"
		case recovered:
			reason = "recovering"
		default:
			reason = "no_recovery"
		}
	}
	if reason == state.reason {
		return
	}
	state.reason = reason
	if e.aiActor == nil {
		e.client.Send(&proto.AssistEncounterRecovery{Paused: state.paused, Reason: reason})
	}
}
