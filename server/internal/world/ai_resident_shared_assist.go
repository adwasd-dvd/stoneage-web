package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// residentSharedAssistPatience bounds a recoverable pause that makes no
// progress. Past it the plan layer takes the resident back even though the
// executor would keep waiting for the resume condition.
const residentSharedAssistPatience = 3 * time.Minute

// residentSharedAssistBusyPatience bounds a pause that waits for an
// interaction (a window, a follower state) to end.
const residentSharedAssistBusyPatience = 2 * time.Minute

const residentFollowUpWindow = 30 * time.Second
const residentSharedAssistCooldown = 20 * time.Minute

// residentSharedAssist is the plan layer's hold on a task it started in the
// shared assist executor (#532). The handle belongs to one entity: a resident
// that leaves and comes back gets a new entity, and the old handle can no
// longer stop anything.
//
// A resident has one hold at a time. The planner's script bid and the care
// scripts (#530, ai_resident_care.go) both take it through holdResidentAssist;
// care marks a clinic or charm run, which the resident paces on its own step
// and settles by the care rules instead of the script-trial ones.
type residentSharedAssist struct {
	samugir sceneryTalk
	// Attribution only. The native reservation has already been released.
	trainingApproach  int // first cursor after leaving Forde; zero outside this approach
	fordeLoadout      *residentTrainingLoadout
	walkGear          walkAccessory
	wellCraft         bool
	abuTrip           bool // autonomous resupply, not a walk assigned by a player
	doctorHome        *doctorTraining
	entity            *entity
	task              *playerAssistTask
	care              careKind
	id, title         string
	dreamObjective    string
	crossingObjective string
	transferObjective string
	startedAt         time.Time
	pausedAt          time.Time
	closed            bool
	admissionPause    bool
	afterSupply       *residentActivityReturn
	lastResult        assistTaskResult
}

// residentSharedAssistHandback is what the plan layer learns when a task is
// handed back: the pause it stopped at and when.
type residentSharedAssistHandback struct {
	yamReplan  bool // same-island objective only, never a stop or payment authorization
	gate       *residentSharedAssist
	gateLedger *residentWorkLedger
	gateGold   int
	gateItems  map[int]int
	planTask   *playerAssistTask
	planEntity *entity
	id         string
	reason     assistTaskReason
	at         time.Time
}

// residentSharedAssistProgram reports whether the shared executor can run a
// resident script program: an imported program that compiles to a native
// route without a mandatory human handoff. Other scripts keep the resident interpreter.
func (w *World) residentSharedAssistProgram(program *activities.Script) bool {
	if program == nil {
		return false
	}
	d, ok := w.importedAssistRoutes[program.ID]
	return ok && d.program != nil && d.script != nil && d.craft == nil && !routeNeedsPlayer(d.script)
}

// Only a compiled standalone route can prove that every prompt is
// conditional. Recheck the equipment at selection, startup and each pause.
func (w *World) residentEquipmentRoute(e *entity, p *activities.Script) bool {
	if p == nil {
		return false
	}
	d := w.importedAssistRoutes[p.ID]
	if d.program != p || d.craft != nil || !routeNeedsPlayer(d.script) || p.Composite() || residentScriptIsTransport(p) || !residentTrialInstructions(p, true) {
		return false
	}
	if _, fieldJob := arrivalFor(p); fieldJob {
		return false
	}
	for _, step := range d.script.Steps {
		if step.Action == activities.RoutePause && !w.assistPauseSatisfied(e, step.SkipPauseIfEquipped) {
			return false
		}
	}
	return true
}

// holdResidentAssist is the one way a resident's plan layer starts a task in
// the shared executor. It refuses while another hold is open, so the planner
// script and a care script never run for one resident at the same time.
func (w *World) holdResidentAssist(e *entity, command proto.AssistTaskControl, title string) (*residentSharedAssist, assistTaskResult) {
	return w.holdResidentAssistGoal(e, command, title, nil)
}

// holdResidentAssistGoal is holdResidentAssist that may run a training
// destination as a goal segment (#532).
func (w *World) holdResidentAssistGoal(e *entity, command proto.AssistTaskControl, title string, goal *activities.GoalCondition) (*residentSharedAssist, assistTaskResult) {
	return w.holdResidentAssistDestination(e, command, title, goal, nil)
}

func (w *World) holdResidentAssistDestination(e *entity, command proto.AssistTaskControl, title string, goal *activities.GoalCondition, planned *residentTrainingDestination) (*residentSharedAssist, assistTaskResult) {
	return w.holdResidentAssistAt(e, command, title, goal, planned, assistFreshStart)
}

func (w *World) holdResidentAssistAt(e *entity, command proto.AssistTaskControl, title string, goal *activities.GoalCondition, planned *residentTrainingDestination, mode assistStartMode) (*residentSharedAssist, assistTaskResult) {
	r := e.aiActor.resident
	if r.sharedAssist != nil {
		return nil, assistTaskResult{State: assistTaskFailed, Reason: assistReasonTaskActive, Detail: "已有脚本在执行"}
	}
	// An identical re-dispatch must not replace the paused cursor or
	// detach it from the ledger that issued the original walk.
	if w.residentWaitingForGate(e, command.ID) {
		return nil, assistTaskResult{State: assistTaskFailed, Reason: assistReasonTaskActive, Detail: "已在等待洞口开放"}
	}
	task, result := w.startAssistDestinationAt(e, command, goal, planned, mode)
	if task == nil {
		return nil, result
	}
	run := &residentSharedAssist{entity: e, task: task, id: command.ID, title: title, startedAt: w.now(), lastResult: result}
	if task.care != nil {
		run.care = task.care.kind
	}
	if r.sharedAssistHandback.gate != nil {
		r.sharedAssistHandback = residentSharedAssistHandback{}
	}
	r.sharedAssistHandback.yamReplan = false
	r.yamRoad = nil // a newly accepted task supersedes the previous stop
	r.sharedAssist = run
	// Only an accepted replacement can retire a pending supply walk. In
	// particular, a new guide must not inherit an older supply decision.
	if cp := r.scriptCheckpoint; cp != nil && (abuVisitWalk(run.id) && abuVisitWalk(cp.Program) || wellWalk(run.id) && wellWalk(cp.Program)) {
		r.scriptCheckpoint = nil
		r.abuVisit = ""
	}
	// If travel is interrupted even before a cursor can be saved, do
	// not turn arrival next to the seller into an unsolicited purchase.
	if run.id == abuToShop || run.id == abuToMarina {
		r.abuVisit = abuExit
	}
	if res := r.dispatchReceipt; res != nil {
		w.observeFreightDispatch(e, res)
	}
	return run, result
}

// startResidentSharedAssist starts a planner script through the shared
// executor's internal entry. The resident authorizes spending up to its
// discretionary gold; the executor clamps the limit again on every step.
func (w *World) startResidentSharedAssist(e *entity, id, title string) bool {
	return w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: id}, title, nil)
}

// startResidentSharedGoal starts a task, optionally as a goal segment. The
// command names the task and any items the resident authorizes.
func (w *World) startResidentSharedGoal(e *entity, command proto.AssistTaskControl, title string, goal *activities.GoalCondition) bool {
	return w.startResidentSharedGoalWithTravel(e, command, title, goal, command.ID == trioTrainingID)
}

// A restored trio is a continuation of the goal, not a fresh spending decision.
func (w *World) startResidentSharedGoalWithTravel(e *entity, command proto.AssistTaskControl, title string, goal *activities.GoalCondition, allowTrioTravel bool) bool {
	return w.startResidentSharedGoalAt(e, command, title, goal, allowTrioTravel, assistFreshStart)
}

func (w *World) startResidentSharedGoalAt(e *entity, command proto.AssistTaskControl, title string, goal *activities.GoalCondition, allowTrioTravel bool, mode assistStartMode) bool {
	r := e.aiActor.resident
	id := command.ID
	if r.sharedAssist != nil {
		return false
	}
	r.followUpUntil = time.Time{}
	command.ConfirmGold, command.GoldLimit = true, w.residentDiscretionaryGold(e)
	run, result := w.holdResidentAssistAt(e, command, title, goal, nil, mode)
	if run == nil {
		r.lastScript, r.lastScriptUntil = id, w.now().Add(residentSharedAssistCooldown)
		w.recordAIProfile(e.aiActor, "辅助未启动", title+" · "+result.Detail)
		return false
	}
	if allowTrioTravel && id == trioTrainingID && e.aiActor.owner == nil && run.task.training != nil && run.task.training.destination.trioVillageTrip() {
		w.authoriseResidentTrioVillage(e, run.task)
	}
	if id == sotEleventhWalk && sotCHolds(e, 11) {
		run.task.sotWellJourney = true
	}
	if id == sotDSignup || id == sotCSignup {
		// Stagger new expeditions only. Ongoing walks never queue behind registration.
		w.aiActors.nextSOTSignup = w.now().Add(4 * time.Minute)
	}
	r.lastScript = id
	e.aiActor.goal = "辅助 · " + title
	return true
}

// stepResidentSharedAssist runs before the rest of the resident's plan. It
// reports true while the executor keeps the resident. A finished task, a
// pause that waiting cannot clear, or a resident that has left ends the hold
// and returns the resident to the plan layer on the same tick.
func (w *World) stepResidentSharedAssist(e *entity) bool {
	r := e.aiActor.resident
	run := r.sharedAssist
	if run == nil {
		return w.resumeResidentGate(e)
	}
	if run.entity != e || w.players[e.id] != e {
		w.closeResidentSharedAssist(e.aiActor, run, "居民已离场，辅助任务结束")
		return false
	}
	if run.care != 0 {
		return w.stepResidentCare(e, run)
	}
	if fill := e.assistTask; fill != nil && fill.after != nil && fill.after.resume == run.task {
		if fill.state == "running" && w.residentLedgerMode() == residentLedgerOn &&
			w.now().Sub(fill.care.started) < residentSharedAssistPatience {
			return true
		}
		w.cancelResidentAssistHelpFill(e, run.task)
	}
	result := run.task.result()
	run.lastResult = result
	switch result.State {
	case assistTaskRunning:
		run.task.help.countedWait = false
		run.pausedAt = time.Time{}
		return true
	case assistTaskCompleted:
		why := "已完成"
		if retryScenery(run.id) {
			var program *activities.Script
			if run.task.training != nil {
				program = run.task.training.destination.program
			}
			detail, raised, retry := w.trySceneryTalk(e, program, &run.samugir)
			if retry {
				return true
			}
			if !raised {
				run.lastResult = assistTaskResult{State: assistTaskFailed, Reason: assistReasonUnavailable, Detail: detail}
				why = "已到站"
			}
			why += " · " + detail
		} else if level := sceneryLevel(run.id); level != 0 && run.task.training != nil {
			if program := run.task.training.destination.program; program != nil && program.ID == run.id {
				if detail, _ := w.residentSceneryArrival(e, program, level); detail != "" {
					why += " · " + detail
				}
			}
		}
		w.closeResidentSharedAssist(e.aiActor, run, why)

		// Briefly reconsider a connecting trip after a successful arrival.
		// Each route checks lastScript and its own location, costs and inventory.
		switch run.id {
		case mmKelStock:
			// Only a completed purchase at Jaja can hand the walk back
			// before a full bag triggers the ordinary return-to-town bid.
			if e.floor == 3000 && w.jajaFeather(e) >= 0 && w.airportFeatherSlot(e) >= 0 && e.aiActor.commission.State != "accepted" && r.scriptCheckpoint == nil {
				r.followUpUntil = w.now().Add(residentFollowUpWindow)
				if m, leg := w.residentMarefiaLeg(e); m != nil && kinzoCrossing(leg) == 40 && w.takeResidentMarefiaLeg(e, residentBid{trainee: m, marefiaLeg: leg, Goal: "pet", Reason: marefiaPracticeGoal(m)}) {
					return true
				}
			}
		case janID, ranchID, dragonReturnID, mmKatanApproach:
			now := w.now()
			r.followUpUntil = now.Add(residentFollowUpWindow)
			r.intent.Until, r.nextIntent = now, now
			if run.id == ranchID || run.id == janID || run.id == dragonReturnID {
				w.saveAIActor(e)
			}
		}

		// The statue took all four gems. Retire the spent exchange decision
		// before a training recall can take us away from the summit.
		if run.id == compassPrizeID {
			r.intent.Until, r.nextIntent = w.now(), w.now()
		}

		// Keep the stone and the landing together before a new decision
		// (including an unrelated training recall) can move the actor.
		if run.task.sot || run.id == sotApproach || run.id == sotDMine || run.id == sotEleventhWalk {
			if id := residentSelectedBid(r.intent).Quest; id == run.id || sotWalkForBid(id) == run.id {
				r.intent.Until, r.nextIntent = w.now(), w.now()
			}
			w.saveAIActor(e)
			return true
		}
		if run.doctorHome != nil {
			w.finishDoctorReturn(e, run.doctorHome)
			return true
		}
		if c := run.task.capture; c != nil && c.doctor && c.caught && e.floor == 200 && w.startResidentDoctor(e) {
			return true
		}
		if sceneryLevel(run.id) != 0 {
			w.saveAIActor(e)
			if run.id == qinuiID && e.floor == 6000 {
				r.intent.Until, r.nextIntent = w.now(), w.now()
				return true
			}
			if run.id == mmKatanFromCamp || run.id == mmKelFromCamp {
				return true
			}
		}
		if run.transferObjective != "" {
			if p := w.aiActors.scripts[run.id]; p != nil && w.transportArrived(e, p) {
				for _, q := range residentActivities {
					if q.ID == run.transferObjective && e.eventNow(q.Event) {
						w.resumeTravelObjective(e, q.ID, false)
						break
					}
				}
			}
			return true
		}
		if run.crossingObjective != "" {
			if p := w.aiActors.scripts[run.id]; p != nil && w.transportArrived(e, p) {
				w.resumeTravelObjective(e, run.crossingObjective, false)
			}
			return true
		}
		if run.dreamObjective != "" {
			if p := w.aiActors.scripts[run.id]; p != nil && w.transportArrived(e, p) && w.carryingDreamLight(e) {
				w.resumeTravelObjective(e, run.dreamObjective, false)
			}
			return true
		}
		if !run.abuTrip && (run.id == abuToShop || run.id == abuToMarina) {
			// A guided walk alone never orders water at the counter.
			r.abuVisit = abuExit
			if run.id == abuToMarina {
				r.abuVisit = ""
			}
			w.saveAIActor(e)
			return true
		}
		if run.abuTrip {
			if run.id == abuToMarina {
				r.intent.Until, r.nextIntent = w.now(), w.now()
			}
			w.finishAbuWalk(e, run.id)
			return true
		}
		if run.wellCraft && run.id == wellRouteID {
			return w.finishWellShopping(e)
		}
		if run.wellCraft && run.id == wellReturnID {
			return w.finishWellCraft(e)
		}
		if run.id == wellRouteID && run.trainingApproach == 0 {
			return w.leaveWellCounter(e)
		}
		if run.id == officeWalkID && residentSelectedBid(r.intent).Script == run.id {
			if program := w.aiActors.scripts[run.id]; program != nil && w.transportArrived(e, program) {
				w.resumeTravelObjective(e, "lumberjack-office", false)
			}
		}
		return false
	case assistTaskFailed:
		w.closeResidentSharedAssist(e.aiActor, run, "未完成："+result.Detail)
		return false
	}
	if result.Reason == assistReasonWarpTime && run.transferObjective == "" && e.assistTask == run.task {
		w.aiActors.scriptHelp.Routing.SharedGatePauses++
		w.parkResidentGate(e, run)
		return false
	}
	now := w.now()
	if run.pausedAt.IsZero() {
		run.pausedAt = now
	}
	wait, why := w.residentSharedAssistWait(e, run, now.Sub(run.pausedAt))
	if wait {
		if !run.task.help.countedWait {
			run.task.help.countedWait = true
			w.aiActors.scriptHelp.Routing.SharedWaits++
		}
		return true
	}
	if w.stepResidentAssistHelp(e, run.task) {
		return true
	}
	if stats := run.task.help.unresolved; stats != nil {
		stats.Handback++
		run.task.help.unresolved = nil
	}
	r.sharedAssistHandback = residentSharedAssistHandback{id: run.id, reason: result.Reason, at: now}
	if _, planned := run.task.planReceipt(); planned && run.task.state == "paused" {
		r.sharedAssistHandback.planTask, r.sharedAssistHandback.planEntity = run.task, e
		e.assistTask = nil
		e.assist.stopStationary()
		w.closeResidentSharedAssist(e.aiActor, run, why+"，交回计划层："+result.Detail)
	} else {
		resumeStep := w.sharedApproachHandback(e, run, result.Reason)
		stop := w.expiredYamGuardStop(e, run.task)
		if !w.cancelResidentSharedAssist(e, run, why+"，交回计划层："+result.Detail) {
			return false
		}
		if stop != nil {
			r.yamRoad = stop
			r.sharedAssistHandback.yamReplan = true
		}
		if resumeStep > 0 {
			// Resume the already paid leg. Do not reissue a dispatch or fee.
			r.nativeRouteID, r.nativeRouteStep = run.id, resumeStep
			r.nativeRouteFailures, r.nativeRouteRetry = 0, time.Time{}
			r.fordeShortcutLoadout = run.fordeLoadout
		}
	}
	return false
}

// residentSharedAssistWait decides by what the pause waits for whether the
// executor keeps the resident:
//   - a health pause (the X/Y hold or an HP condition) waits while field
//     supplies can still heal, up to the patience limit;
//   - a busy pause only waits for an interaction to end, up to its own limit;
//   - a pet condition, or a pause that needs a decision, goes back to the
//     plan layer at once so it can run its remedy.
func (w *World) residentSharedAssistWait(e *entity, run *residentSharedAssist, paused time.Duration) (bool, string) {
	task := run.task
	if task.state != "paused" {
		// The encounter recovery hold reports paused while the task runs.
		// A last dose may already have restored everyone. Let the native
		// executor verify its resume threshold before looking for another.
		if task == e.assistTask && task.state == "running" && task.recoveryHold != "" && task.encounterRecovery.reason == "recovering" && paused < residentSharedAssistPatience {
			if threshold := task.residentFieldRecovery.resumeAt; threshold > 0 && !w.belowEncounterHP(e, threshold) {
				return true, ""
			}
		}
		return w.residentHealthPauseWait(e, paused)
	}
	c := task.resume
	switch {
	case task.reason == assistReasonGuardBusy:
		if c.guard != nil && c.guard.valid(w, e) {
			return true, ""
		}
		return false, "挑战等候已结束"
	case c.lineup != nil && *c.lineup != w.selectedTrainingPair(e):
		return false, "战宠或骑宠已变化"
	case c.bag > 0:
		if paused >= residentSharedAssistBusyPatience {
			return false, "整理背包超时"
		}
		if e.busy() || e.window != nil || w.battleScreenOpen(e) {
			return true, ""
		}
		if w.freeBagSlots(e) < c.bag {
			w.stackPilesDuringTask(e, c.bag, 0, task)
		}
		if w.freeBagSlots(e) >= c.bag {
			return true, ""
		}
		return false, "背包空位不足"
	case c.petRoute != nil:
		if c.petHP > 0 && paused < residentSharedAssistPatience && w.routePetCanRecover(e, c.petRoute) {
			if w.residentRoutePetReady(e, c.petRoute, e.pets.Battle) {
				return true, "" // Last medicine used before the executor tick.
			}
			return w.residentHealthPauseWait(e, paused)
		}
		return false, "出战宠物不符合路线条件"
	case !c.helperUntil.IsZero():
		// A helper may receive medicine from another player after leaving
		// the party. Keep the cursor, but never extend the original deadline.
		if w.now().Before(c.helperUntil) && w.shinzoHelperReturning(e, run) {
			if !task.help.countedWait && !w.residentCanFieldRecover(e) {
				w.recordAIProfile(e.aiActor, "辅助暂停", run.title+" · 原地等候治疗，最多三分钟。"+task.detail)
			}
			return true, ""
		}
		return false, "返程等待治疗超时"
	case c.charHP > 0 || c.petHP > 0 || c.rideHP > 0 || c.encounterHP > 0:
		return w.residentHealthPauseWait(e, paused)
	case c.free:
		if paused < residentSharedAssistBusyPatience {
			return true, ""
		}
		return false, "交互长时间未结束"
	}
	return false, "暂停需要决定"
}

func (w *World) residentHealthPauseWait(e *entity, paused time.Duration) (bool, string) {
	if !w.residentCanFieldRecover(e) {
		return false, "缺少补给"
	}
	if paused >= residentSharedAssistPatience {
		return false, "补给后仍未恢复"
	}
	return true, ""
}

// cancelResidentSharedAssist is the plan layer's cancel. It acts once on the
// hold it was given: a stale hold, one already closed or one whose resident
// has left, is dropped without touching the resident's current task and is
// not retried.
func (w *World) cancelResidentSharedAssist(e *entity, run *residentSharedAssist, why string) bool {
	if e == nil || e.aiActor == nil || e.aiActor.resident == nil || run == nil || run.closed ||
		e.aiActor.resident.sharedAssist != run {
		return false
	}
	if run.entity == e {
		w.cancelResidentAssistHelpFill(e, run.task)
	}
	if run.entity != e || !w.cancelAssistTask(e, run.task) {
		w.closeResidentSharedAssist(e.aiActor, run, "居民已离场，辅助任务结束")
		return false
	}
	w.closeResidentSharedAssist(e.aiActor, run, why)
	return true
}

// closeResidentSharedAssist writes the task's one history entry and returns
// the resident to the plan layer.
func (w *World) closeResidentSharedAssist(p *aiActorProfile, run *residentSharedAssist, why string) {
	r := p.resident
	if run.closed {
		return
	}
	run.closed = true
	if run.abuTrip && run.lastResult.State != assistTaskCompleted && run.entity.floor == 10007 {
		switch run.id {
		case abuToShop, abuToMarina:
			r.abuVisit = abuExit
		case abuFromSixth, abuFromMarina:
			r.abuVisit = abuLeaving
		}
	}
	if run.walkGear.item != nil {
		w.restoreWalkGear(run.entity, &residentScriptRun{walkGear: run.walkGear})
		run.walkGear = walkAccessory{}
	}
	if r.sharedAssist == run {
		r.sharedAssist = nil
	}
	if run.admissionPause {
		// Keep only the saved goal. The next admission must score a new
		// route and check its budget, never revive the stopped task handle.
		if l := r.workLedger; l != nil && l.planner.assist == run {
			l.planner.assist = nil
		}
		if r.lastScript == run.id {
			r.lastScriptUntil = time.Time{}
		}
		// The running quest may have been a fallback, not the top bid.
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordAIProfile(p, "辅助暂停", run.title+" · 等待居民名额")
		return
	}
	if run.care != 0 {
		// A care run cut off by leaving was not a visit: no history, no
		// script-trial delay, and the planner may start it again.
		return
	}
	kind := "辅助结束"
	switch run.lastResult.State {
	case assistTaskCompleted:
		kind = "辅助完成"
	case assistTaskPaused:
		kind = "辅助交回"
	}
	w.recordAIProfile(p, kind, run.title+" · "+why)
	if run.wellCraft {
		// Do not delay unrelated work or signal two separate script completions.
		if l := r.workLedger; l != nil && l.planner.assist == run {
			l.planner.assist = nil
		}
		r.lastScriptUntil = time.Time{}
		return
	}
	now := w.now()
	if l := r.workLedger; w.residentLedgerPlannerEnabled() && l != nil && p.entity == run.entity && !l.fromPreviousLife(run.entity) {
		completed := run.lastResult.State == assistTaskCompleted
		// A transfer may stop for a closed gate or a human taking over.
		// Keep the model's failure context consistent with the quest ledger.
		waiting := run.lastResult.State == assistTaskPaused && run.lastResult.Reason == assistReasonGuardBusy
		failed := !completed && !waiting && (run.transferObjective == "" || run.lastResult.Reason == assistReasonBattleLost)
		if completed {
			l.planner.queue(ledgerPlanCompleted, now)
		} else if failed {
			l.planner.recentFailure = residentLedgerShort(why)
		}
		if l.planner.assist == run {
			l.planner.assist = nil
			if completed {
				w.aiActors.workLedgerStats.Model.AssistCompleted++
			} else if failed {
				w.aiActors.workLedgerStats.Model.AssistFailed++
			}
		}
	}
	r.nextScriptTrial = now.Add(4 * time.Minute)
	last := run.id
	if run.transferObjective != "" && p.entity == run.entity {
		// The transport hold has ended. A subsequent return-to-town tick
		// must not push this retired frame over the recorded battle outcome.
		if l := r.workLedger; l != nil && w.residentLedgerMode() != residentLedgerOff && !l.fromPreviousLife(run.entity) {
			key := "quest:" + run.transferObjective
			if l.current.Key == key {
				l.current = residentWorkItem{}
			}
			if x := l.find(residentTierShort, key); x != nil && x.Status == residentWorkActive {
				x.Status, x.Pause, x.Touched = residentWorkPaused, residentLedgerShort(why), now
				if run.lastResult.State == assistTaskCompleted {
					x.Pause = "已到站，等待接续任务"
				}
			}
		}
	}
	if run.transferObjective != "" && p.entity == run.entity && run.lastResult.State != assistTaskCompleted {
		if receipt, ok := run.task.planReceipt(); ok && receipt.ScriptID != "" {
			last = receipt.ScriptID
		}
		if run.lastResult.Reason == assistReasonBattleLost {
			// The fight happened on the current leg, in service of the original
			// quest. Passive handbacks and unmet prerequisites are not defeats.
			w.noteResidentWorkScriptEnd(run.entity, &residentScriptRun{entryID: last, travelQuest: run.transferObjective, deaths: 1}, "战斗倒下", false, false)
		}
	}
	r.lastScript, r.lastScriptUntil = last, now.Add(residentSharedAssistCooldown)
	if p.entity == run.entity && p.goal == "辅助 · "+run.title {
		p.goal = ""
	}
}

// A roster rotation is not a failed training walk. Only a standalone,
// cost-free walk can be re-evaluated at its normal entrance on readmission.
// Never carry a task handle, purchase permission or cursor across actors.
func (w *World) trainingWalkAdmissionPause(run *residentSharedAssist) bool {
	task := run.task
	if task.training == nil || task.after != nil || task.resumed != nil || run.transferObjective != "" || run.care != 0 || run.wellCraft || run.abuTrip || run.afterSupply != nil {
		return false
	}
	t := task.training
	if t.goal != nil || t.hub != nil || len(t.chain) > 0 || t.boughtFeather || t.confirmTicket || t.guardAttempted {
		return false
	}
	d := t.destination
	p := d.program
	if p == nil || p.ID != run.id || p.Category != "练级" || p.Composite() || p.Goal != nil || p.StartFeather != 0 || w.aiActors.scripts[run.id] != p || d.script == nil || d.script.TravelBudget != 0 || len(d.script.Steps) == 0 || d.craft != nil {
		return false
	}
	for _, s := range d.script.Steps {
		if s.Action != activities.RouteWalk && s.Action != activities.RouteWarp && s.Action != activities.RouteEscapeWild {
			return false
		}
	}
	return true
}

// releaseResidentSharedAssist runs when the resident's entity leaves the
// world: the task stops with it and its history is written then.
func (w *World) releaseResidentSharedAssist(p *aiActorProfile) {
	p.resident.sharedAssistHandback.yamReplan = false
	p.resident.doctorFirst = nil
	p.resident.doctorTraining = nil
	p.resident.doctorOut = nil
	p.resident.doctorPet = nil
	p.resident.afterSupply = nil
	p.resident.prepTrip = nil
	p.resident.sharedAssistHandback.planTask, p.resident.sharedAssistHandback.planEntity = nil, nil
	if p.resident.sharedAssistHandback.gate != nil {
		p.resident.sharedAssistHandback = residentSharedAssistHandback{}
	}
	run := p.resident.sharedAssist
	if run == nil {
		return
	}
	before := run.task.result()
	if e := run.entity; e != nil && p.suspended && !p.retiring && p.entity == e && e.assistTask == run.task && (before.State == assistTaskRunning || run.id == yamTripID && yamRoadWait(run.task)) {
		switch run.id {
		case antelopeID:
			run.admissionPause = antelopeFirstApproach(e)
		case yamTripID:
			p.resident.yamRoad = residentYamRoad(e)
			run.admissionPause = true
		case marjuApproachID:
			p.resident.marjuRoad = residentMarjuRoad(e)
			run.admissionPause = true
		default:
			run.admissionPause = before.State == assistTaskRunning && w.trainingWalkAdmissionPause(run)
		}
	}
	if run.entity != nil {
		if cp := w.residentSharedWalkCheckpoint(run.entity); cp != nil {
			p.resident.scriptCheckpoint = cp
			w.aiActors.scriptResume.Suspended++
		}
	}
	if e := run.entity; e != nil {
		// Leaving bypasses the normal supply failure callback. Release only
		// this order's unpaid trial. A paid ticket still awaits native use.
		if care := run.task.care; run.care == careSupply && care != nil && care.supply != nil {
			for _, line := range care.supply.lines {
				if q := line.ledgerOrder; q != nil && q.attempt != nil && !q.attempt.bought {
					w.abandonResidentSupplyExperience(e, q.attempt, "supply_incomplete")
				}
			}
		}
		w.cancelResidentAssistHelpFill(e, run.task)
		if e.assistTask == run.task {
			w.cancelAssistTask(e, run.task)
		}
	}
	run.lastResult = run.task.result()
	if retryScenery(run.id) && run.lastResult.State == assistTaskCompleted {
		run.lastResult.State = assistTaskFailed
	}
	if run.transferObjective != "" && before.Reason == assistReasonBattleLost {
		run.lastResult = before
	}
	w.closeResidentSharedAssist(p, run, "居民下线，辅助任务结束")
}

// residentCanFieldRecover reports whether the field recovery the task runs
// with can still heal anyone: a usable medicine or a healing spirit within
// the MP reserve.
func (w *World) residentCanFieldRecover(e *entity) bool {
	policy, _ := e.fieldRecoveryPolicy()
	if policy.medicine && w.residentRecoverySlotFor(e, true, false, 1) >= 0 {
		return true
	}
	if !policy.spirits {
		return false
	}
	_, maxMP := w.maxHPMP(e)
	mp := max(0, e.char.MP-policy.mp*maxMP/100)
	for _, other := range []bool{false, true} {
		if slot, _, _ := w.healingSpirit(e, 1, mp, false, other, false); slot >= 0 {
			return true
		}
	}
	return false
}

// Save only the short invitation to reconsider the next leg. The ordinary
// planner still checks funds, tickets, party status and capture eligibility.
type southFollowUp struct {
	From  string
	Until time.Time
}

func (f *southFollowUp) valid(floor, x, y int, now time.Time) bool {
	return f != nil && now.Before(f.Until) && f.Until.Sub(now) <= residentFollowUpWindow &&
		(f.From == ranchID && floor == 201 || f.From == janID && floor == 3406 ||
			f.From == dragonReturnID && dragonReturnLanding(floor, x, y))
}

func (w *World) southFollowUp(e *entity, cp *scriptCheckpoint) *southFollowUp {
	r := e.aiActor.resident
	f := southFollowUp{From: r.lastScript, Until: r.followUpUntil}
	if !f.valid(e.floor, e.x, e.y, w.now()) || cp != nil || r.sharedAssist != nil || r.marlon != nil || r.script != nil || e.assistTask != nil || e.aiActor.owner != nil {
		return nil
	}
	return &f
}
