package world

import (
	"maps"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// This identifies a reviewed step. The observation supplies how to approach it;
// the plan and the player's own quest state supply the action and permission.
type learnedAssistActivity struct {
	Plan, Task, Phase, NPC string
	Floor                  int
	At                     activities.Point
}

func learnedActivityForStep(plan activities.Plan, step activities.Step) (learnedAssistActivity, bool) {
	route := step.Target
	// These exchanges require material confirmation in the native task entry.
	if plan.ID == heroFireStonePlan || plan.ID == heroFourStonesPlan || plan.ID == "lumberjack-office" || strings.HasPrefix(plan.ID, "dream-deliver-") {
		return learnedAssistActivity{}, false
	}
	if plan.Reward.SpendPet != 0 || route.Action != "exchange" || route.NPC == "" || step.CleanEvent {
		return learnedAssistActivity{}, false
	}
	return learnedAssistActivity{plan.ID, step.Task, step.Phase, route.NPC, route.Floor, route.At}, true
}

func (ref learnedAssistActivity) source() string {
	return "quest-stage:" + ref.Plan + ":" + ref.Phase + ":" + ref.Task
}

func (w *World) learnableActivityNPC(plan activities.Plan, n *entity) bool {
	if n == nil {
		return false
	}
	for _, field := range []string{"DelStone", "DelPet"} {
		if _, found := data.ArgField(n.npc.Arg, field); found {
			return false
		}
	}
	for _, block := range strings.Split(n.npc.Arg, "EventEnd") {
		if _, paysGold := data.ArgField(block, "GetStone"); paysGold {
			kind, _ := data.ArgField(block, "TYPE")
			// The permit is issued by the merchant's REQUEST. The separate
			// timber exchanges cannot be accepted by that reviewed step.
			if plan.ID != "forestry-permit" || kind != "ACCEPT" ||
				!slices.Contains(n.npc.Args, "file:jaruga/event/20501ev5") {
				return false
			}
		}
		gift, ok := data.ArgField(block, "GetPet")
		if !ok {
			continue
		}
		if plan.PetSlots == 0 || len(plan.Reward.Pets) == 0 || w.game.Battle == nil {
			return false
		}
		for _, value := range strings.Split(gift, ",") {
			enemy := w.game.Battle.Enemies[data.Atoi(value)]
			if enemy == nil {
				return false
			}
			pet := w.game.Battle.Temps[enemy.TempNo]
			if pet == nil || !slices.Contains(plan.Reward.Pets, pet.Name) {
				return false
			}
		}
	}
	return true
}

func learnedActivityPetsMatch(plan activities.Plan, action learnedAssistActivity, before, after [PetSlots]*Pet) bool {
	if before == after {
		return true
	}
	if action.Phase != "submit" {
		return false
	}
	added := 0
	for i, pet := range after {
		if before[i] == pet {
			continue
		}
		if before[i] != nil || pet == nil || !slices.Contains(plan.Reward.Pets, pet.Name) {
			return false
		}
		added++
	}
	return added == 1
}

func (ref learnedAssistActivity) reviewedAction(guard bool) (activities.Plan, bool) {
	plan, ok := playerAssistPlan(playerQuestPrefix + ref.Plan)
	if !ok || plan.ID == "lumberjack-office" {
		return plan, false
	}
	_, found := ref.reviewedStage(plan, guard)
	return plan, found
}

func learnedStagePhase(plan activities.Plan, stage activities.Stage, phase string) string {
	if plan.ID == "genou-cave" && stage.Phase == "" {
		return phase
	}
	return stage.Phase
}

func (ref learnedAssistActivity) matchesCurrent(current learnedAssistActivity) bool {
	if ref.Plan == "genou-cave" && ref.Phase == "" {
		current.Phase = ""
	}
	return ref == current
}

func (ref learnedAssistActivity) reviewedStage(plan activities.Plan, guard bool) (activities.Stage, bool) {
	if plan.ID == "five-brothers" && !guard && ref.Phase == "submit" {
		for _, stage := range plan.Stage {
			if stage.Target.Action != fiveBrothersRewardAction || stage.Target.Floor != ref.Floor {
				continue
			}
			for i, reward := range fiveBrothersRewards {
				step := reward.apply(activities.Step{Target: stage.Target})
				legacy := i == 4 && ref.Task == "找浦鲁德用智慧晶石领取黄人龙"
				if ref.NPC == reward.file && ref.At == reward.at && (ref.Task == step.Task || legacy) {
					stage.Title, stage.Target = ref.Task, step.Target
					return stage, true
				}
			}
		}
	}
	if guard && ref.Task == approachGuardTask {
		for _, stage := range plan.Stage {
			if reviewedApproachGuard(stage, ref.Phase, ref.Floor, ref.NPC) {
				stage.Title = ref.Task
				stage.Target = activities.Route{Floor: ref.Floor, At: ref.At, Action: "battle", NPC: ref.NPC}
				return stage, true
			}
		}
		return activities.Stage{}, false
	}
	index := slices.IndexFunc(plan.Stage, func(stage activities.Stage) bool {
		step := activities.Step{Task: stage.Title, Phase: learnedStagePhase(plan, stage, ref.Phase), Target: stage.Target, CleanEvent: stage.CleanEvent}
		approved, allowed := learnedActivityForStep(plan, step)
		if guard {
			approved, allowed = learnedGuardForStep(plan, step)
		}
		return allowed && approved == ref
	})
	if index < 0 {
		if guard {
			for _, stage := range plan.Stage {
				if stage.Title != ref.Task || stage.Phase != ref.Phase {
					continue
				}
				for _, route := range append(slices.Clone(stage.Travel), plan.Travel...) {
					step := activities.Step{Task: stage.Title, Phase: stage.Phase, Target: route, CleanEvent: stage.CleanEvent}
					if action, allowed := learnedGuardForStep(plan, step); allowed && action == ref {
						stage.Target = route
						return stage, true
					}
				}
			}
		}
		return activities.Stage{}, false
	}
	return plan.Stage[index], true
}

func (w *World) validLearnedAssistActivity(trace []assistRouteMove, ref learnedAssistActivity, guard bool, observedNPC *assistRoutePoint) bool {
	plan, ok := playerAssistPlan(playerQuestPrefix + ref.Plan)
	stage, found := ref.reviewedStage(plan, guard)
	if !ok || !found || len(trace) == 0 || stage.Target.Mobile != (observedNPC != nil) {
		return false
	}
	route := stage.Target
	var npc *entity
	if guard {
		contact := trace[len(trace)-1].To
		npc = w.residentActivityGuardAtContact(route, true, &contact)
		if !learnableGuardNPC(npc) {
			return false
		}
	} else {
		npc = w.learnedExchangeNPC(route)
		if !w.learnableActivityNPC(plan, npc) {
			return false
		}
	}
	contact := assistRoutePoint{npc.floor, npc.x, npc.y}
	if observedNPC != nil {
		if observedNPC.Floor != route.Floor || !declaredMobileNPCPosition(npc, *observedNPC) {
			return false
		}
		contact = *observedNPC
	}
	last := trace[len(trace)-1].To
	if last.Floor != contact.Floor || max(abs(last.X-contact.X), abs(last.Y-contact.Y)) != 1 {
		return false
	}
	for _, move := range trace {
		if move.From.Floor != ref.Floor || move.Through != move.To {
			return false
		}
		if _, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); portal {
			return false
		}
	}
	return true
}

func (w *World) validStationaryLearnedExchange(ref learnedAssistActivity, contact assistRoutePoint) bool {
	plan, ok := ref.reviewedAction(false)
	stage, found := ref.reviewedStage(plan, false)
	floor := w.game.Floors[contact.Floor]
	if !ok || !found || stage.Target.Mobile || ref.Floor != contact.Floor || floor == nil ||
		!w.game.Tiles.Walkable(floor, contact.X, contact.Y) {
		return false
	}
	if _, portal := w.game.WarpAt(contact.Floor, contact.X, contact.Y); portal {
		return false
	}
	npc := w.learnedExchangeNPC(stage.Target)
	return w.learnableActivityNPC(plan, npc) && max(abs(contact.X-npc.x), abs(contact.Y-npc.y)) == 1
}

type assistExchangeState struct {
	active, finished string
	items            map[int]int
}

func observeAssistExchange(e *entity) assistExchangeState {
	state := assistExchangeState{active: e.char.NowEvents, finished: e.char.EndEvents, items: make(map[int]int)}
	for _, item := range e.inv {
		if item != nil {
			state.items[item.ID] += item.count()
		}
	}
	return state
}

func (before assistExchangeState) progressed(e *entity) bool {
	after := observeAssistExchange(e)
	return before.active != after.active || before.finished != after.finished || !maps.Equal(before.items, after.items)
}

func (w *World) playerLearnedActivityStep(e *entity, ref learnedAssistActivity, guard bool) (activities.Plan, activities.Step, string) {
	plan, reviewed := ref.reviewedAction(guard)
	if !reviewed {
		return plan, activities.Step{}, "这个居民任务步骤已更新，请从原生任务入口继续"
	}
	step, ok := w.playerActivityStep(e, plan)
	if !ok {
		return plan, step, w.playerAssistUnavailable(e, plan)
	}
	if step.Target.Action == fiveBrothersRewardAction && !guard && isFiveBrothersRewardLeg(ref) {
		return plan, step, step.Blocked
	}
	current, learnable := learnedActivityForStep(plan, step)
	if guard {
		current, learnable = learnedGuardForStep(plan, step)
	}
	if !learnable || !ref.matchesCurrent(current) {
		return plan, step, "角色的任务进度与这个步骤不符"
	}
	if step.Blocked != "" {
		return plan, step, step.Blocked
	}
	npc := w.learnedExchangeNPC(step.Target)
	if guard && !learnableGuardNPC(npc) || !guard && !w.learnableActivityNPC(plan, npc) {
		return plan, step, "这个原生 NPC 的对话需要手动确认"
	}
	return plan, step, ""
}

func (w *World) answerPlayerLearnedActivity(e *entity, task *playerAssistTask, plan activities.Plan, step activities.Step) bool {
	npc := w.learnedExchangeNPC(step.Target)
	if npc == nil || chebyshev(e, npc) != 1 {
		w.pausePlayerAssistTask(e, "请回到这个步骤的原生 NPC 身边")
		return false
	}
	task.plan = plan
	before := observeAssistExchange(e)
	task.sendStatus(e, "running", step.Task, false)
	w.answerPlayerAssistNPC(e, task, step, npc)
	if task.state != "running" || e.fight != nil {
		return false
	}
	next, ok := w.nativeActivityStep(e, plan)
	if before.progressed(e) && (w.nativeActivityComplete(e, plan) || !ok || next.Task != step.Task || !samePlayerAssistRoute(next.Target, step.Target)) {
		return true
	}
	w.pausePlayerAssistTask(e, "NPC 对话尚未推进任务，请核对条件")
	return false
}
