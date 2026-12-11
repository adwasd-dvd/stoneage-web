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
// lifts the loyalty a training route requires, or brings a pet that would
// turn on its owner back to the safe line (#633). Once the roster has a
// reliable pet, stop spending on charm.
func (w *World) residentCharmPurpose(e *entity) string {
	if e.char.Charm < 25 && w.residentNeedsReplacementPet(e) && w.residentUsefulCharmTreatment(e) {
		return "恢复魅力准备捕宠"
	}
	if route := w.residentCharmTrainingRoute(e); route != "" {
		return "恢复魅力准备走" + route
	}
	if pet := w.residentLoyaltyCharmPet(e); pet != nil {
		return residentLoyaltyCharmPurpose(pet)
	}
	return ""
}

func (w *World) startResidentCharmScript(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	c := r.circuit
	if r.sharedAssist != nil || e.char.Charm >= 100 || e.party != nil || e.busy() ||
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
	run, _ := w.holdResidentAssist(e, proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: e.char.Gold}, charmCareScript.Title)
	if run == nil {
		r.nextCharmCare = now.Add(3 * time.Minute)
		return false
	}
	run.task.care.purpose = purpose
	e.aiActor.goal = "找美容师" + purpose
	return true
}

// startResidentClinicScript runs the clinic visit of a resident returning
// to town. A resident with nothing to treat skips the visit.
func (w *World) startResidentClinicScript(e *entity) bool {
	r := e.aiActor.resident
	if r.sharedAssist != nil {
		// Another task holds the resident; the trip is not used up.
		return false
	}
	if !w.residentNeedsClinic(e) {
		r.clinicVisited = true
		return false
	}
	run, result := w.holdResidentAssist(e, proto.AssistTaskControl{ID: clinicCareScript.ID}, clinicCareScript.Title)
	if run == nil {
		// One attempt per return trip, as at the nurse's counter.
		r.clinicVisited = true
		w.recordAIProfile(e.aiActor, "脚本未完成", clinicCareScript.Title+" · "+result.Detail)
		w.saveAIActor(e)
		return false
	}
	e.aiActor.goal = "回医院治疗"
	return true
}

// stepResidentCare is the care branch of stepResidentSharedAssist, on the
// resident's own step. It drives the executor at the resident's pace. A care
// script that waits for a decision, or has run for careMaxRun, is ended and
// its outcome handed back to the planner. It reports whether the step was
// used by the care script.
func (w *World) stepResidentCare(e *entity, run *residentSharedAssist) bool {
	r := e.aiActor.resident
	task, used := run.task, false
	if e.assistTask != task && (task.state == "running" || task.state == "paused") {
		// The entity lost the task without it ending (a restart or a
		// respawn that kept the hold). The visit never happened: let the
		// planner start it again rather than count the trip as visited.
		w.closeResidentSharedAssist(e.aiActor, run, "")
		return false
	}
	if e.assistTask == task {
		stuck := task.state == "paused" && !task.resume.auto()
		if !stuck && w.now().Sub(task.care.started) < careMaxRun {
			// The resident's paced step drives the shared executor.
			w.advanceAssistTask(e, task)
			if e.assistTask == task {
				return true
			}
			used = true // it ended on this step: settle below
		} else {
			if e.fight != nil || task.answering {
				return true
			}
			if !stuck {
				task.reason = assistReasonFailed
				task.detail = "十分钟仍未完成"
			}
			w.finishPlayerAssistTask(e, "stopped", task.detail)
		}
	}
	run.lastResult = task.result()
	w.closeResidentSharedAssist(e.aiActor, run, "")
	result := run.lastResult
	script := careScriptFor(run.care)
	switch run.care {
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
	return used
}
