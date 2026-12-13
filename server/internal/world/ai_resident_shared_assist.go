package world

import (
	"slices"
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

// residentSharedAssistQuickPauses pauses in a row, each within
// residentSharedAssistQuickPause of the last automatic resume, hand the
// task back: the remedy is being undone as fast as it is made.
const (
	residentSharedAssistQuickPause  = 30 * time.Second
	residentSharedAssistQuickPauses = 6
)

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
	entity    *entity
	task      *playerAssistTask
	care      careKind
	id, title string
	startedAt time.Time
	pausedAt  time.Time
	resumedAt time.Time
	// quickPauses counts pauses that came soon after the last resume; a
	// remedy that keeps being undone hands back instead of cycling.
	quickPauses int
	closed      bool
	lastResult  assistTaskResult
}

// residentSharedAssistHandback is what the plan layer learns when a task is
// handed back: the pause it stopped at and when.
type residentSharedAssistHandback struct {
	id     string
	reason assistTaskReason
	at     time.Time
	// recover is set when the pause stopped on something the plan layer's
	// own loop restores (supplies, bag space); the route may then run as a
	// goal segment again as soon as it is restored (#532).
	recover residentGoalRecovery
}

// residentGoalRecovery is what a handed-back goal segment waits for before
// the plan layer runs it again.
type residentGoalRecovery struct {
	supplies bool // field recovery is possible and the party is healthy again
	bag      int  // free bag slots; the departure check cleans the bag
}

func (g residentGoalRecovery) set() bool { return g.supplies || g.bag > 0 }

// residentSharedAssistProgram reports whether the shared executor can run a
// resident script program: an imported program that compiles to a native
// route, the same set the human assist panel starts.
func (w *World) residentSharedAssistProgram(program *activities.Script) bool {
	if program == nil {
		return false
	}
	d, ok := w.importedAssistRoutes[program.ID]
	return ok && d.program != nil && d.script != nil && d.craft == nil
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
	r := e.aiActor.resident
	if r.sharedAssist != nil {
		return nil, assistTaskResult{State: assistTaskFailed, Reason: assistReasonTaskActive, Detail: "已有脚本在执行"}
	}
	task, result := w.startAssistTaskGoal(e, command, goal)
	if task == nil {
		return nil, result
	}
	run := &residentSharedAssist{entity: e, task: task, id: command.ID, title: title, startedAt: w.now(), lastResult: result}
	if task.care != nil {
		run.care = task.care.kind
	}
	r.sharedAssist = run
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
	r := e.aiActor.resident
	id := command.ID
	if r.sharedAssist != nil {
		return false
	}
	command.ConfirmGold, command.GoldLimit = true, w.residentDiscretionaryGold(e)
	run, result := w.holdResidentAssistGoal(e, command, title, goal)
	if run == nil {
		r.lastScript, r.lastScriptUntil = id, w.now().Add(20*time.Minute)
		w.recordAIProfile(e.aiActor, "辅助未启动", title+" · "+result.Detail)
		return false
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
		return false
	}
	if run.entity != e || w.players[e.id] != e {
		w.closeResidentSharedAssist(e.aiActor, run, "居民已离场，辅助任务结束")
		return false
	}
	if run.care != 0 {
		return w.stepResidentCare(e, run)
	}
	result := run.task.result()
	run.lastResult = result
	switch result.State {
	case assistTaskRunning:
		if !run.pausedAt.IsZero() {
			run.pausedAt, run.resumedAt = time.Time{}, w.now()
		}
		return true
	case assistTaskCompleted:
		w.closeResidentSharedAssist(e.aiActor, run, "已完成")
		return false
	case assistTaskFailed:
		w.closeResidentSharedAssist(e.aiActor, run, "未完成："+result.Detail)
		return false
	}
	now := w.now()
	if run.pausedAt.IsZero() {
		run.pausedAt = now
		if !run.resumedAt.IsZero() && now.Sub(run.resumedAt) < residentSharedAssistQuickPause {
			run.quickPauses++
		} else {
			run.quickPauses = 0
		}
	}
	wait, why, recover := w.residentSharedAssistWait(e, run, now.Sub(run.pausedAt))
	if wait && run.quickPauses >= residentSharedAssistQuickPauses {
		wait, why, recover = false, "反复暂停", residentGoalRecovery{}
	}
	if wait {
		return true
	}
	r.sharedAssistHandback = residentSharedAssistHandback{id: run.id, reason: result.Reason, at: now, recover: recover}
	w.cancelResidentSharedAssist(e, run, why+"，交回计划层："+result.Detail)
	return false
}

// residentSharedAssistWait decides by what the pause waits for whether the
// executor keeps the resident, and acts on the resident's own remedy while
// it waits, so the executor's resume condition can come true (#532):
//   - a health pause waits while field supplies can still heal, up to the
//     patience limit; a downed battle pet is swapped for a ready one;
//   - a pet condition swaps in a carried pet that meets the route, or heals
//     the battle pet to the route's HP line with field supplies;
//   - a bag pause drops a single cheap, unprotected item;
//   - a busy pause only waits for an interaction to end, up to its own limit;
//   - a pause that needs a decision goes back to the plan layer at once.
//
// recover marks a handback whose cause the plan layer's own loop restores
// (a trip to the village), after which the goal segment may run again.
func (w *World) residentSharedAssistWait(e *entity, run *residentSharedAssist, paused time.Duration) (bool, string, residentGoalRecovery) {
	task := run.task
	if task.state != "paused" {
		// The encounter recovery hold reports paused while the task runs.
		return w.residentHealthPauseWait(e, run, paused)
	}
	c := task.resume
	switch {
	case c.petRoute != nil:
		if paused < residentSharedAssistPatience && w.residentRoutePetRemedy(e, c.petRoute) {
			return true, "", residentGoalRecovery{}
		}
		return false, "出战宠物不符合路线条件", residentGoalRecovery{}
	case c.charHP > 0 || c.petHP > 0 || c.rideHP > 0 || c.encounterHP > 0:
		return w.residentHealthPauseWait(e, run, paused)
	case c.bag > 0:
		if paused < residentSharedAssistPatience && w.stepResidentBagRemedy(e, c.bag) {
			return true, "", residentGoalRecovery{}
		}
		return false, "背包空位不足", residentGoalRecovery{bag: c.bag}
	case c.free:
		if paused < residentSharedAssistBusyPatience {
			return true, "", residentGoalRecovery{}
		}
		return false, "交互长时间未结束", residentGoalRecovery{}
	}
	return false, "暂停需要决定", residentGoalRecovery{}
}

func (w *World) residentHealthPauseWait(e *entity, run *residentSharedAssist, paused time.Duration) (bool, string, residentGoalRecovery) {
	if route := residentSharedAssistRoute(run); route != nil {
		if pet := w.petAt(e, e.pets.Battle); pet != nil && !pet.Away && pet.HP <= 0 &&
			w.residentRoutePetSlot(e, route) >= 0 && w.equipResidentRoutePet(e, route) {
			// Field medicine does not revive a downed pet; a ready one
			// takes its place and the hold can clear.
			return true, "", residentGoalRecovery{}
		}
	}
	if !w.residentCanFieldRecover(e) {
		return false, "缺少补给", residentGoalRecovery{supplies: true}
	}
	if paused >= residentSharedAssistPatience {
		return false, "补给后仍未恢复", residentGoalRecovery{supplies: true}
	}
	return true, "", residentGoalRecovery{}
}

// residentSharedAssistRoute is the native route a held training task runs.
func residentSharedAssistRoute(run *residentSharedAssist) *activities.NativeRoute {
	if run == nil || run.task == nil || run.task.training == nil {
		return nil
	}
	return run.task.training.destination.script
}

// residentRoutePetRemedy is the resident's remedy for a route pet pause:
// equip a carried pet that meets the route, else heal the battle pet with
// field supplies when its HP is all it lacks. It reports whether it acted
// or the battle pet already meets the route.
func (w *World) residentRoutePetRemedy(e *entity, route *activities.NativeRoute) bool {
	if w.residentRoutePetSlot(e, route) >= 0 {
		return w.equipResidentRoutePet(e, route)
	}
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || pet.HP <= 0 || !w.residentBattlePetAvailable(e, e.pets.Battle) || !w.residentRoutePetQualified(e, route, pet) {
		return false
	}
	policy, _ := e.fieldRecoveryPolicy()
	// The route asks for three quarters of the pet's HP, above the
	// default field heal line.
	policy.petHP = max(policy.petHP, 80)
	return w.recoverWithAssist(e, policy)
}

// A drop takes one item. Only singletons can free a slot without
// partially consuming a stack. In town keep everything a shop buys.
func (w *World) residentGoalJunk(e *entity) []int {
	if residentHasFreight(e) || e.busy() {
		return nil
	}
	slots := w.residentFieldJunk(e, residentInTown(e))
	return slices.DeleteFunc(slots, func(slot int) bool { return e.inv[slot].count() != 1 })
}

func (w *World) dropResidentBagJunk(e *entity) bool {
	slots := w.residentGoalJunk(e)
	return len(slots) > 0 && w.recordResidentJunkDrop(e, slots[:1], "丢弃%s，腾出背包空位继续练级")
}

type residentDropReturn struct {
	floor, x, y, dir, need int
	until                  time.Time
}

// An immediate pickup cannot wait for normal travel. Use ordinary
// movement and keep the task paused until back at its interaction tile.
func (w *World) stepResidentBagRemedy(e *entity, need int) bool {
	if back := e.dropReturn; back != nil {
		if e.floor != back.floor || e.x+MOVE[back.dir][0] != back.x || e.y+MOVE[back.dir][1] != back.y || !w.now().Before(back.until) {
			e.dropReturn = nil
			return false
		}
		if w.freeBagSlots(e) < back.need && w.dropResidentBagJunk(e) {
			return true
		}
		w.movePlayer(e, e.x, e.y, back.dir)
		if e.x == back.x && e.y == back.y {
			e.dropReturn = nil
		}
		return true
	}
	if w.freeBagSlots(e) >= need || w.dropResidentBagJunk(e) {
		return true
	}
	if len(w.residentGoalJunk(e)) == 0 || e.party != nil {
		return false
	}
	if _, warp := w.game.WarpAt(e.floor, e.x, e.y); warp {
		return false
	}
	for dir := 1; dir < 8; dir += 2 {
		x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
		if !w.residentWalkable(e, x, y) {
			continue
		}
		for _, m := range MOVE {
			if w.tileFree(e.floor, x+m[0], y+m[1], "item", "gold") {
				back := &residentDropReturn{floor: e.floor, x: e.x, y: e.y, dir: (dir + 4) % 8, need: need, until: w.now().Add(residentSharedAssistPatience)}
				w.movePlayer(e, e.x, e.y, dir)
				if e.floor == back.floor && e.x == x && e.y == y {
					e.dropReturn = back
					w.recordAIProfile(e.aiActor, "整理背包", "地上满了，挪一步丢弃后返回")
				}
				return true
			}
		}
	}
	return false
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
	if run.entity != nil {
		run.entity.goalDrops = nil
		run.entity.dropReturn = nil
	}
	if r.sharedAssist == run {
		r.sharedAssist = nil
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
	now := w.now()
	r.nextScriptTrial = now.Add(4 * time.Minute)
	r.lastScript, r.lastScriptUntil = run.id, now.Add(20*time.Minute)
	if p.entity == run.entity && p.goal == "辅助 · "+run.title {
		p.goal = ""
	}
}

// releaseResidentSharedAssist runs when the resident's entity leaves the
// world: the task stops with it and its history is written then.
func (w *World) releaseResidentSharedAssist(p *aiActorProfile) {
	run := p.resident.sharedAssist
	if run == nil {
		return
	}
	if e := run.entity; e != nil && e.assistTask == run.task {
		w.cancelAssistTask(e, run.task)
	}
	run.lastResult = run.task.result()
	w.closeResidentSharedAssist(p, run, "居民下线，辅助任务结束")
}

// residentCanFieldRecover reports whether the field recovery the task runs
// with can still heal anyone: a usable medicine or a healing spirit within
// the MP reserve.
func (w *World) residentCanFieldRecover(e *entity) bool {
	policy, _ := e.fieldRecoveryPolicy()
	return w.residentCanFieldRecoverWith(e, policy)
}

// residentGoalFieldRecovery is the field recovery a resident's goal segment
// runs with (startAssistTask): the assist defaults with the 40/80 hold.
func residentGoalFieldRecovery() fieldRecovery {
	policy := basicResidentFieldRecovery()
	policy.setEncounterThresholds(40, 80)
	return policy
}

func (w *World) residentCanFieldRecoverWith(e *entity, policy fieldRecovery) bool {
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
