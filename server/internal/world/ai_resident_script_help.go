package world

import (
	"slices"

	"sa/server/internal/activities"
)

// The standalone interpreter does not own a playerAssistTask. Ask only
// after the normal retries and the ledger's item-filler path are exhausted.
// Never send the raw failure (it may include dialogue), command arguments,
// variables or inventory. A diagnosis cannot authorize an NPC reply.
func (w *World) interpreterPlan(e *entity, run *residentScriptRun) (assistHelpPlan, bool) {
	if run.pc < 0 || run.pc >= len(run.script.Code) {
		return assistHelpPlan{}, false
	}
	line := run.script.Code[run.pc]
	op := scriptArg(line, 0)
	plan := assistHelpPlan{assistHelpFacts: assistHelpFacts{
		Checkpoint: assistHelpCheckpoint{Script: run.script.ID, Step: run.pc, Action: op, Floor: e.floor},
		Map:        e.floor, At: activities.Point{e.x, e.y}, Attempts: run.retries, Options: []string{"keep", "check"},
	}}
	switch op {
	case "button", "talk", "w", "npc_keyword", "waitdlg":
		plan.Failure = assistReasonNPC
	case "walkpos", "chmap":
		plan.Failure = assistReasonPath
		point, ok := run.walkTarget(e.floor, op, line[1:])
		if !ok || w.game.Floors[e.floor] == nil || !w.game.Floors[e.floor].In(point[0], point[1]) {
			return assistHelpPlan{}, false
		}
		plan.Checkpoint.Target = point
		goal := aiWaypoint{x: point[0], y: point[1]}
		_, warp := w.game.WarpAt(e.floor, goal.x, goal.y)
		if op == "walkpos" && !warp && !e.busy() && e.window == nil && e.party == nil &&
			!goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 60)) > 0 {
			plan.Options = append(plan.Options, "retry")
		}
	default:
		return assistHelpPlan{}, false
	}
	return plan, true
}

func (s *interpreterChoices) group(plan assistHelpPlan) *interpreterChoiceCounts {
	if plan.Failure == assistReasonNPC {
		return &s.NPC
	}
	if slices.Contains(plan.Options, "retry") {
		return &s.Retryable
	}
	return &s.Path
}

func (w *World) askInterpreterHelp(e *entity, run *residentScriptRun) bool {
	r := e.aiActor.resident
	skips := &w.aiActors.scriptHelp.Skips
	switch {
	case run.helpUsed:
		skips.Used++
		return false
	case !w.residentLedgerPlannerEnabled():
		skips.Disabled++
		return false
	case r.workLedger == nil || r.workLedger.fromPreviousLife(e):
		skips.Ledger++
		return false
	case w.now().Before(r.nextScriptHelp):
		skips.Cooldown++
		return false
	case !w.now().Before(run.expires):
		skips.Expired++
		return false
	}
	plan, ok := w.interpreterPlan(e, run)
	if !ok {
		skips.Unsupported++
		return false
	}
	q := &assistHelpRequest{plan: plan, skips: skips}
	if !w.requestScriptHelp(e, q, func(choice string, timeout bool) {
		if w.players[e.id] != e || r.script != run || run.help != q || q.choice != "" {
			return
		}
		q.choice = "unavailable"
		if timeout || !w.now().Before(q.deadline) {
			q.stats.Timeout++
			return
		}
		if slices.Contains(plan.Options, choice) {
			q.choice = choice
		}
	}) {
		return false
	}
	w.aiActors.scriptHelp.Choices.group(plan).Requested++
	run.help, run.helpUsed = q, true
	return true
}

// A late reply, changed frame, budget expiry or missing decision goes through
// the original terminal failure path. No model result can skip an instruction.
func (w *World) stepInterpreterHelp(e *entity, run *residentScriptRun) bool {
	q := run.help
	now := w.now()
	if q.choice == "" && now.Before(q.deadline) && now.Before(run.expires) {
		return true
	}
	if q.choice == "" && !now.Before(q.deadline) {
		q.stats.Timeout++
	}
	detail := "保留原步骤故障，交回台账"
	if fresh, ok := w.interpreterPlan(e, run); ok && slices.Contains(q.plan.Options, q.choice) && q.plan.matches(fresh) &&
		w.residentLedgerPlannerEnabled() && q.ledger == e.aiActor.resident.workLedger && !q.ledger.fromPreviousLife(e) &&
		now.Before(run.expires) && now.Before(q.deadline) && run.residentScriptFrame == run.retryFrame {
		q.stats.Valid++
		counts := w.aiActors.scriptHelp.Choices.group(q.plan)
		switch q.choice {
		case "keep":
			counts.Keep++
		case "check":
			counts.Check++
			detail = "核对目标格、过图入口和路线条件后再试"
			if q.plan.Failure == assistReasonNPC {
				detail = "核对 NPC 对话、窗口按钮和任务前置后再试"
			}
		case "retry":
			counts.Retry++
			q.stats.Selected++
			q.choice = "walking"
			q.stats.Executed++
			w.recordAIProfile(e.aiActor, "脚本求助回执", "重新寻路，继续原坐标")
			w.walkResidentScript(e, run, "walkpos", run.script.Code[run.pc][1:])
			return e.aiActor.resident.script == run
		}
	}
	w.recordAIProfile(e.aiActor, "脚本求助回执", detail)
	w.blockResidentScript(e, run, run.retryReason)
	return false
}

func (r *residentScriptRun) handBackInterpreterHelp() {
	if r.help != nil {
		r.help.stats.Handback++
		r.help = nil
	}
}
