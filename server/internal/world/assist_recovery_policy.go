package world

import (
	"sa/server/internal/proto"
)

const (
	assistReasonRecoveryPolicy assistTaskReason = "recovery_policy"
	recoveryPolicyDetail                        = "当前恢复设置未生效，请主动重新应用，确认后再开始或继续练级"
)

func (e *entity) assistRecoveryPolicyHeld() bool {
	return e.assist.recoveryPolicy.waiting() || e.assistTask != nil && e.assistTask.recoveryPolicyHold
}

// A dropped config cannot be acknowledged as applied. Invalidate any
// already-negotiated policy before later commands on this session can run.
func (w *World) AssistRecoveryConfigDropped(charID int, client Client) {
	w.Do(func() {
		if e := w.players[charID]; e != nil && e.client == client && e.assist.recoveryPolicy.enabled {
			w.invalidateAssistRecoveryPolicy(e)
		}
	})
}

func (w *World) invalidateAssistRecoveryPolicy(e *entity) {
	e.assist.recoveryPolicy.applied = ""
	e.assist.trainingEarlyOffers = trainingEarlyOffers{}
	task := e.assistTask
	if !w.recoveryPolicyTask(task) {
		return
	}
	task.recoveryPolicyHold = true
	if task.training != nil {
		task.training.earlyFieldRecovery = false
	}
	if task.state == "running" {
		w.pausePlayerAssistTaskFor(e, assistReasonRecoveryPolicy, recoveryPolicyDetail)
	} else if task.state == "paused" {
		// Keep the original manual, payment or vitals hold internally.
		w.sendRecoveryPolicyRejection(e, task.start.ID, "paused")
	}
}

func (w *World) recoveryPolicyScript(id string) bool {
	d, ok := w.playerTrainingDestination(id)
	return ok && d.campaign
}

func (w *World) recoveryPolicyTask(task *playerAssistTask) bool {
	if task == nil {
		return false
	}
	if task.training != nil && task.training.destination.campaign {
		return true
	}
	// A confirmed fill can buy supplies before handing back to training.
	if after := task.after; after != nil {
		return after.start != nil && w.recoveryPolicyScript(after.start.ID) ||
			after.resume != nil && after.resume.training != nil && after.resume.training.destination.campaign
	}
	return false
}

func (w *World) sendRecoveryPolicyRejection(e *entity, id, state string) {
	e.client.Send(&proto.AssistTaskStatus{ID: id, State: state, PauseKind: string(assistReasonRecoveryPolicy), Detail: recoveryPolicyDetail})
}
