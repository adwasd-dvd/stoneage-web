package world

import (
	"time"

	"sa/server/internal/proto"
)

// The resident planner decides when a clinic visit or a charm treatment is
// worth it; the visit itself runs the shared care scripts (care_scripts.go)
// through the assist executor's internal entry, as a player's would.

// residentCharmPurpose is why more charm is worth buying now, or "".
// Charm makes replacement captures and weaker reserve pets practical, or
// lifts the loyalty a training route requires. Once the roster has a
// reliable pet, stop spending on charm.
func (w *World) residentCharmPurpose(e *entity) string {
	if e.char.Charm < 25 && w.residentNeedsReplacementPet(e) && w.residentUsefulCharmTreatment(e) {
		return "恢复魅力准备捕宠"
	}
	if route := w.residentCharmTrainingRoute(e); route != "" {
		return "恢复魅力准备走" + route
	}
	return ""
}

func (w *World) startResidentCharmScript(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	c := r.circuit
	if e.char.Charm >= 100 || e.party != nil || e.busy() ||
		r.returning || r.script != nil || r.nativeRouteID != "" || now.Before(r.nextCharmCare) ||
		residentHasFreight(e) || r.credit.FreightStake > 0 {
		return false
	}
	purpose := w.residentCharmPurpose(e)
	if purpose == "" {
		r.nextCharmCare = now.Add(30 * time.Second)
		return false
	}
	if w.careStylist(c) == nil {
		r.nextCharmCare = now.Add(10 * time.Minute)
		return false
	}
	if e.floor != c.clinicFloor {
		if _, reason := careApproach(e, c, r.doorOffset); reason != "" {
			return false
		}
	}
	task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: e.char.Gold})
	if task == nil {
		r.nextCharmCare = now.Add(3 * time.Minute)
		return false
	}
	task.care.purpose = purpose
	r.careTask = task
	e.aiActor.goal = "找美容师" + purpose
	return true
}

// startResidentClinicScript runs the clinic visit of a resident returning
// to town. A resident with nothing to treat skips the visit.
func (w *World) startResidentClinicScript(e *entity) bool {
	r := e.aiActor.resident
	if !w.residentNeedsClinic(e) {
		r.clinicVisited = true
		return false
	}
	task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: clinicCareScript.ID})
	if task == nil {
		// One attempt per return trip, as at the nurse's counter.
		r.clinicVisited = true
		w.recordAIProfile(e.aiActor, "脚本未完成", clinicCareScript.Title+" · "+result.Detail)
		w.saveAIActor(e)
		return false
	}
	r.careTask = task
	e.aiActor.goal = "回医院治疗"
	return true
}

// superviseResidentCare runs on the resident's own step. A care script
// that waits for a decision, or runs too long, is ended and its outcome
// handed back to the planner. It reports whether the resident is still
// inside a care script.
func (w *World) superviseResidentCare(e *entity) bool {
	r := e.aiActor.resident
	task := r.careTask
	if task == nil {
		return false
	}
	if e.assistTask != task && (task.state == "running" || task.state == "paused") {
		// The resident left the world mid-run (admission pacing or a
		// restart) and came back as a new entity without the task. The
		// visit never happened: let the planner start it again rather
		// than count the trip as visited.
		r.careTask = nil
		return false
	}
	if e.assistTask == task {
		stuck := task.state == "paused" && !task.resume.auto()
		if !stuck && w.now().Sub(task.care.started) < careMaxRun {
			// The resident's paced step drives the shared executor.
			w.advanceAssistTask(e, task)
			if e.assistTask != task {
				w.superviseResidentCare(e) // settle; the step is used
			}
			return true
		}
		if e.fight != nil || task.answering {
			return true
		}
		if !stuck {
			task.reason = assistReasonFailed
			task.detail = "超过十分钟仍未完成"
		}
		w.finishPlayerAssistTask(e, "stopped", task.detail)
	}
	r.careTask = nil
	result := task.result()
	script := careScriptFor(task.care.kind)
	switch task.care.kind {
	case careClinic:
		// As before, one attempt per return trip: the resident then goes
		// home whether or not the fee could be paid.
		r.clinicVisited = true
	case careCharm:
		if result.State != assistTaskCompleted {
			r.nextCharmCare = w.now().Add(3 * time.Minute)
		}
	}
	if result.State != assistTaskCompleted {
		w.recordAIProfile(e.aiActor, "脚本未完成", script.Title+" · "+result.Detail)
	}
	w.saveAIActor(e)
	return false
}
