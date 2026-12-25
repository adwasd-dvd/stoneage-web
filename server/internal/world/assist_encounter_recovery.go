package world

import "sa/server/internal/proto"

type encounterRecoveryState struct {
	paused        bool
	pauseTrigger  assistTaskReason
	reason        string
	cycle         residentRecoveryCycle
	lastCompleted *residentRecoveryCycle
}

type wildEncounterMode string

const (
	wildEncounterWalking    wildEncounterMode = "walking"
	wildEncounterGem        wildEncounterMode = "gem"
	wildEncounterStationary wildEncounterMode = "stationary"
)

type residentRecoveryBattle struct {
	ID   int               `json:"id"`
	AtMS int64             `json:"atMs"`
	Mode wildEncounterMode `json:"mode"`
}

type residentRecoveryCycle struct {
	PausedAtMS             int64                   `json:"pausedAtMs,omitempty"`
	ResumedAtMS            int64                   `json:"resumedAtMs,omitempty"`
	BlockedAttempts        int                     `json:"blockedAttempts,omitempty"`
	NoRecoveryAttempts     int                     `json:"noRecoveryAttempts,omitempty"`
	LastBlockedMode        wildEncounterMode       `json:"lastBlockedMode,omitempty"`
	FirstBattleAfterResume *residentRecoveryBattle `json:"firstBattleAfterResume,omitempty"`
}

type residentEncounterRecoveryStatus struct {
	Source        string                 `json:"source"`
	PauseBelow    int                    `json:"pauseBelow"`
	ResumeAt      int                    `json:"resumeAt"`
	Paused        bool                   `json:"paused"`
	Reason        string                 `json:"reason,omitempty"`
	LastCompleted *residentRecoveryCycle `json:"lastCompleted,omitempty"`
	residentRecoveryCycle
}

func (e *entity) residentEncounterRecoveryStatus() *residentEncounterRecoveryStatus {
	policy, state := e.fieldRecoveryPolicy()
	if policy.pauseBelow == 0 {
		return nil
	}
	source := "assist"
	if task := e.assistTask; task != nil && state == &task.encounterRecovery {
		source = "task"
	} else if state != &e.assist.encounterRecovery {
		source = "script"
	}
	return &residentEncounterRecoveryStatus{
		Source: source, PauseBelow: policy.pauseBelow, ResumeAt: policy.resumeAt,
		Paused: state.paused, Reason: state.reason, residentRecoveryCycle: state.cycle, LastCompleted: state.lastCompleted,
	}
}

func (r *fieldRecovery) setEncounterThresholds(pauseBelow, resumeAt int) {
	r.pauseBelow = max(0, min(99, pauseBelow))
	if r.pauseBelow == 0 {
		r.resumeAt = 0
		return
	}
	r.resumeAt = max(r.pauseBelow+1, min(100, resumeAt))
}

// A campaign's automatic recovery may extend an enabled role to the
// explicit resume line, but must not enable a disabled role. Preserve
// the old behavior for other callers, including resident policies.
func encounterCareGoals(policy fieldRecovery, enabledRolesOnly bool) fieldRecovery {
	if !enabledRolesOnly {
		policy.healHP = max(policy.healHP, policy.resumeAt)
		policy.petHP = max(policy.petHP, policy.resumeAt)
		policy.rideHP = max(policy.rideHP, policy.resumeAt)
		return policy
	}
	if policy.healHP > 0 {
		policy.healHP = max(policy.healHP, policy.resumeAt)
	}
	if policy.petHP > 0 {
		policy.petHP = max(policy.petHP, policy.resumeAt)
	}
	if policy.separateRideHP && policy.rideHP > 0 {
		policy.rideHP = max(policy.rideHP, policy.resumeAt)
	}
	return policy
}

func (e *entity) fieldRecoveryPolicy() (fieldRecovery, *encounterRecoveryState) {
	if actor := e.aiActor; actor != nil && actor.resident != nil {
		if run := actor.resident.script; run != nil && run.recovery != nil {
			return *run.recovery, &run.encounterRecovery
		}
		if task := e.assistTask; task != nil && task.residentFieldRecovery.pauseBelow > 0 {
			return task.residentFieldRecovery, &task.encounterRecovery
		}
	}
	return e.assist.fieldRecovery, &e.assist.encounterRecovery
}

func (w *World) belowEncounterHP(e *entity, threshold int) bool {
	return w.encounterHPReason(e, threshold) != ""
}

func (w *World) encounterHPReason(e *entity, threshold int) assistTaskReason {
	maxHP, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*100 < threshold*maxHP {
		return assistReasonPlayerHP
	}
	for _, slot := range []int{e.pets.Battle, e.pets.Ride} {
		if pet := w.petAt(e, slot); pet != nil && !pet.Away && pet.HP*100 < threshold*w.petMaxHP(pet) {
			return assistReasonPetHP
		}
	}
	return ""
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
	if e.aiActor != nil && e.aiActor.resident != nil {
		switch {
		case state.reason == "" && state.paused:
			state.cycle = residentRecoveryCycle{PausedAtMS: w.now().UnixMilli()}
		case !state.paused:
			state.cycle.ResumedAtMS = w.now().UnixMilli()
		}
	}
	state.reason = reason
	if e.aiActor == nil {
		e.client.Send(&proto.AssistEncounterRecovery{Paused: state.paused, Reason: reason})
	}
}
