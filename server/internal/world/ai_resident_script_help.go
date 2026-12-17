package world

import (
	"slices"
	"strconv"

	"sa/server/internal/activities"
)

// A script can only retry an open fixed exit confirmed by its next map
// instruction. Conditional entrances keep the normal diagnosis-only path.
func (w *World) interpreterLanding(e *entity, run *residentScriptRun, at activities.Point) (assistRoutePoint, bool) {
	warp, ok := w.game.WarpAt(e.floor, at[0], at[1])
	if !ok || warp.Free != "" || warp.Period != "" || warp.ToFloor <= 0 || warp.ToFloor == e.floor ||
		run.confirmedExitFloor() != warp.ToFloor || w.warpClosedReason(warp) != "" ||
		e.busy() || e.window != nil || e.party != nil {
		return assistRoutePoint{}, false
	}
	floor := w.game.Floors[warp.ToFloor]
	return assistRoutePoint{warp.ToFloor, warp.ToX, warp.ToY}, floor != nil && floor.In(warp.ToX, warp.ToY)
}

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
		QuestKnowledge: w.questKnowledgeFor(e, run.questGuideID()),
		Checkpoint:     assistHelpCheckpoint{Script: run.script.ID, Step: run.pc, Action: op, Floor: e.floor},
		Map:            e.floor, At: activities.Point{e.x, e.y}, Attempts: run.retries, Options: []string{"keep", "check"},
	}}
	switch op {
	case "activity":
		// A failed native stage is not necessarily an NPC or path failure.
		// Use only the guide of this exact stage, with no execution option.
		id := scriptArg(line, 1)
		if plan.QuestKnowledge == nil || plan.QuestKnowledge.Phase == "done" ||
			id != run.questGuideID() || !slices.ContainsFunc(residentActivities, func(p activities.Plan) bool { return p.ID == id }) {
			return assistHelpPlan{}, false
		}
		plan.Failure = assistReasonAction
	case "button", "talk", "w", "npc_keyword", "waitdlg":
		plan.Failure = assistReasonNPC
	case "waitmap", "wait":
		// Match expectsArrival's canonical floor spelling. Never interpret a
		// wait as permission to walk or send a branch label to the model.
		arg := 1
		if op == "wait" {
			if scriptArg(line, 1) != "地图" {
				return assistHelpPlan{}, false
			}
			arg++
		}
		raw := scriptArg(line, arg)
		target := scriptNumber(raw)
		if target <= 0 || strconv.Itoa(target) != raw || target == e.floor || w.game.Floors[target] == nil {
			return assistHelpPlan{}, false
		}
		plan.Failure = assistReasonPath
		plan.Checkpoint.Action = "waitmap"
		plan.Checkpoint.TargetFloor = target
		plan.PathRecheck = "脚本正在等待切图，目标地图存在，尚未到达。未确认入口或通行条件。"
	case "walkpos", "chmap":
		plan.Failure = assistReasonPath
		point, ok := run.walkTarget(e.floor, op, line[1:])
		if !ok || w.game.Floors[e.floor] == nil || !w.game.Floors[e.floor].In(point[0], point[1]) {
			return assistHelpPlan{}, false
		}
		plan.Checkpoint.Target = point
		goal := aiWaypoint{x: point[0], y: point[1]}
		_, warp := w.game.WarpAt(e.floor, goal.x, goal.y)
		if exit, ok := w.interpreterLanding(e, run, point); ok && !goal.reached(e.x, e.y) {
			plan.landing = exit
			plan.Checkpoint.TargetFloor = exit.Floor
			goal.exitFloor = exit.Floor
			w.offerPathRetry(e, goal, &plan)
			if plan.PathReachableNow {
				plan.PathRecheck = "已核对脚本下一层和本服开放入口，当前位置可走到原入口。重试仍按原生规则过图。"
			}
		} else if op == "walkpos" && !warp && !goal.reached(e.x, e.y) {
			plan.plainWalk = true
			if e.busy() || e.window != nil || e.party != nil {
				break
			}
			w.offerPathRetry(e, goal, &plan)
			if plan.PathReachableNow {
				plan.PathRecheck = plainWalkRecheck
			}
		}
	default:
		return assistHelpPlan{}, false
	}
	plan.noteSceneryObstacle()
	return plan, true
}

func (s *interpreterChoices) group(plan assistHelpPlan) *interpreterChoiceCounts {
	if plan.Failure == assistReasonAction {
		return &s.Activity
	}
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
			if k := q.plan.QuestKnowledge; k != nil && (heroGuidePlan(run.questGuideID()) || classicGuidePlan(run.questGuideID())) {
				detail += "。" + k.summary()
			}
		case "check":
			counts.Check++
			detail = "核对目标格、过图入口和路线条件后再试"
			if q.plan.Checkpoint.Action == "waitmap" {
				detail = "未到达地图 " + strconv.Itoa(q.plan.Checkpoint.TargetFloor) + "，核对上一步入口和通行条件"
			} else if q.plan.Failure == assistReasonAction && q.plan.QuestKnowledge != nil {
				detail = q.plan.QuestKnowledge.summary()
			} else if q.plan.plainWalk {
				detail = q.plan.walkCheckDetail()
			} else if q.plan.Failure == assistReasonNPC {
				detail = "核对 NPC 对话、窗口按钮和任务前置后再试"
			}
		case "retry":
			counts.Retry++
			q.stats.Selected++
			q.choice = "walking"
			q.stats.Executed++
			w.recordAIProfile(e.aiActor, "脚本求助回执", "重新寻路，继续原坐标")
			q.from = assistRoutePoint{e.floor, e.x, e.y}
			run.backtrack = false
			e.aiActor.resident.path = nil
			run.retry = now
			return true
		}
		if k := q.plan.QuestKnowledge; k != nil && k.SceneryLevel > 0 && !(q.choice == "check" && q.plan.Failure == assistReasonAction) {
			detail += "。" + k.summary()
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
