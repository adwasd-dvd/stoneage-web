package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const learnedWorkflowLegLimit = 12

type learnedActivityLeg struct {
	Action        learnedAssistActivity
	Trace         []assistRouteMove
	Travel        []learnedWorkflowTravel `json:",omitempty"`
	GuardArrival  *assistRoutePoint       `json:",omitempty"`
	GateArrival   *assistRoutePoint       `json:",omitempty"`
	MobileContact *assistRoutePoint       `json:",omitempty"`
	Contact       *assistRoutePoint       `json:",omitempty"`
}

func (leg learnedActivityLeg) end() assistRoutePoint {
	if leg.GuardArrival != nil {
		return *leg.GuardArrival
	}
	if leg.GateArrival != nil {
		return *leg.GateArrival
	}
	if leg.Contact != nil {
		return *leg.Contact
	}
	return leg.Trace[len(leg.Trace)-1].To
}

func (leg learnedActivityLeg) start() assistRoutePoint {
	if leg.Contact != nil {
		return *leg.Contact
	}
	return leg.Trace[0].From
}

func (leg learnedActivityLeg) canStartWorkflow() bool {
	return leg.Action.Phase == "accept" || leg.GuardArrival != nil
}

type residentAssistWorkflow struct {
	legs                        []learnedActivityLeg
	nextTask, nextPhase         string
	nextTravel                  bool
	initial, approach           []learnedWorkflowTravel
	approachPlan, approachPhase string
}

type residentAssistWorkflowCheckpoint struct {
	Legs          []learnedActivityLeg    `json:",omitempty"`
	Initial       []learnedWorkflowTravel `json:",omitempty"`
	NextTask      string                  `json:",omitempty"`
	NextPhase     string                  `json:",omitempty"`
	NextTravel    bool                    `json:",omitempty"`
	Approach      []learnedWorkflowTravel `json:",omitempty"`
	ApproachPlan  string                  `json:",omitempty"`
	ApproachPhase string                  `json:",omitempty"`
}

func (witness residentAssistWorkflow) checkpoint() *residentAssistWorkflowCheckpoint {
	if len(witness.legs) == 0 && len(witness.approach) == 0 {
		return nil
	}
	return &residentAssistWorkflowCheckpoint{
		Legs: slices.Clone(witness.legs), Initial: slices.Clone(witness.initial),
		NextTask: witness.nextTask, NextPhase: witness.nextPhase, NextTravel: witness.nextTravel,
		Approach: slices.Clone(witness.approach), ApproachPlan: witness.approachPlan, ApproachPhase: witness.approachPhase,
	}
}

func (w *World) restoreResidentAssistWorkflow(checkpoint *residentAssistWorkflowCheckpoint) residentAssistWorkflow {
	var witness residentAssistWorkflow
	if checkpoint == nil {
		return witness
	}
	if len(checkpoint.Legs) > 0 {
		if len(checkpoint.Legs) >= learnedWorkflowLegLimit || checkpoint.NextTask == "" || checkpoint.NextPhase == "" ||
			!w.validLearnedWorkflowLegs(checkpoint.Legs) {
			return witness
		}
		first := checkpoint.Legs[0]
		plan, ok := playerAssistPlan(playerQuestPrefix + first.Action.Plan)
		if !ok || !w.validWorkflowApproach(plan, first.Action, checkpoint.Initial, first.start()) {
			return witness
		}
		witness.legs, witness.initial = checkpoint.Legs, checkpoint.Initial
		witness.nextTask, witness.nextPhase, witness.nextTravel = checkpoint.NextTask, checkpoint.NextPhase, checkpoint.NextTravel
	}
	if n := len(checkpoint.Approach); n > 0 {
		plan, ok := playerAssistPlan(playerQuestPrefix + checkpoint.ApproachPlan)
		action := learnedAssistActivity{Plan: checkpoint.ApproachPlan, Phase: checkpoint.ApproachPhase}
		if ok && w.validWorkflowApproach(plan, action, checkpoint.Approach, checkpoint.Approach[n-1].Landing) {
			witness.approach, witness.approachPlan, witness.approachPhase = checkpoint.Approach, checkpoint.ApproachPlan, checkpoint.ApproachPhase
		}
	}
	return witness
}

func workflowSource(legs []learnedActivityLeg) string {
	return "quest-workflow:" + legs[0].Action.Plan
}

func (w *World) learnedWorkflowTitle(title string, start assistRoutePoint) string {
	return fmt.Sprintf("%s · %s (%d,%d) 出发", title, w.assistFloorName(start.Floor), start.X, start.Y)
}

func (route learnedAssistRoute) walkSteps() int {
	return len(route.Trace) + route.workflowSteps() + workflowApproachSteps(route.Approach)
}

func (route learnedAssistRoute) workflowSteps() int {
	total := 0
	for _, leg := range route.Workflow {
		total += len(leg.Trace)
		for _, travel := range leg.Travel {
			total += len(travel.Trace)
		}
	}
	return total
}

func (w *World) validLearnedWorkflow(legs []learnedActivityLeg) bool {
	if len(legs) < 2 || len(legs) > learnedWorkflowLegLimit ||
		legs[len(legs)-1].Action.Phase != "submit" || legs[len(legs)-1].GuardArrival != nil || legs[len(legs)-1].GateArrival != nil {
		return false
	}
	return w.validLearnedWorkflowLegs(legs)
}

func (w *World) validLearnedWorkflowLegs(legs []learnedActivityLeg) bool {
	if !legs[0].canStartWorkflow() {
		return false
	}
	actions := make(map[learnedAssistActivity]bool, len(legs))
	for i, leg := range legs {
		guard := leg.GuardArrival != nil
		plan, ok := playerAssistPlan(playerQuestPrefix + leg.Action.Plan)
		if leg.Action.Plan != legs[0].Action.Plan || actions[leg.Action] || !ok {
			return false
		}
		switch {
		case leg.Contact != nil:
			if len(leg.Trace) != 0 || guard || leg.GateArrival != nil || leg.MobileContact != nil ||
				!w.validStationaryLearnedExchange(leg.Action, *leg.Contact) {
				return false
			}
		case !w.validAssistTrace(leg.Trace, 1, assistTraceLimit):
			return false
		case leg.GateArrival != nil:
			if guard || leg.MobileContact != nil || !w.validLearnedGateLeg(plan, leg) {
				return false
			}
		default:
			if !w.validLearnedAssistActivity(leg.Trace, leg.Action, guard, leg.MobileContact) {
				return false
			}
		}
		if guard && !w.validLearnedGuardArrival(plan, leg) {
			return false
		}
		start := leg.start()
		if len(leg.Travel) > 0 {
			if i == 0 || !w.validWorkflowApproach(plan, leg.Action, leg.Travel, start) {
				return false
			}
			start = leg.Travel[0].start()
		}
		if i > 0 && !leg.startsAt(legs[i-1].end(), start) {
			return false
		}
		actions[leg.Action] = true
	}
	return true
}

func (leg learnedActivityLeg) startsAt(point, start assistRoutePoint) bool {
	if len(leg.Travel) > 0 {
		return leg.Travel[0].startsAt(point)
	}
	return point == start
}

func (w *World) observeResidentLearnedWorkflow(e *entity, plan activities.Plan, leg learnedActivityLeg, next activities.Step) {
	witness := &e.aiActor.resident.assistWorkflow
	start := leg.start()
	pending := witness.approach
	if witness.approachPlan != plan.ID || witness.approachPhase != leg.Action.Phase || !w.validWorkflowApproach(plan, leg.Action, pending, start) {
		pending = nil
	}
	witness.approach, witness.approachPlan, witness.approachPhase = nil, "", ""
	if len(witness.legs) > 0 {
		previous := witness.legs[len(witness.legs)-1]
		continues := previous.end() == start
		if len(pending) > 0 {
			continues = pending[0].startsAt(previous.end())
		}
		if previous.Action.Plan != leg.Action.Plan || !witness.nextTravel && witness.nextTask != leg.Action.Task || witness.nextPhase != leg.Action.Phase ||
			!continues {
			*witness = residentAssistWorkflow{}
		}
	}
	if len(witness.legs) == 0 {
		if !leg.canStartWorkflow() {
			return
		}
		witness.initial = pending
	} else {
		leg.Travel = pending
	}
	witness.legs = append(witness.legs, leg)
	defer w.saveAIActor(e)
	if w.nativeActivityComplete(e, plan) {
		legs, approach := witness.legs, witness.initial
		*witness = residentAssistWorkflow{}
		if !w.validLearnedWorkflow(legs) {
			return
		}
		start := legs[0].start()
		if len(approach) > 0 {
			start = approach[0].start()
		}
		w.storeAssistJourney(e, learnedAssistRoute{Workflow: legs, Approach: approach, Source: workflowSource(legs),
			Title: w.learnedWorkflowTitle(workflowPlanTitle(plan, legs[0], approach), start)})
		return
	}
	switch next.Target.Action {
	case "walk", "gate", "feather", "encounter", "record", "exchange", "battle":
		witness.nextTask, witness.nextPhase = next.Task, next.Phase
		witness.nextTravel = next.Target.Action == "walk" || next.Target.Action == "gate" ||
			next.Target.Action == "feather" || next.Target.Action == "encounter" || next.Target.Action == "record"
	default:
		*witness = residentAssistWorkflow{}
	}
	if len(witness.legs) == learnedWorkflowLegLimit {
		*witness = residentAssistWorkflow{}
	}
}

func (w *World) currentLearnedWorkflowLeg(e *entity, plan activities.Plan, legs []learnedActivityLeg) (int, int, activities.Step, string) {
	if e.party != nil {
		return -1, -1, activities.Step{}, "请单独行动"
	}
	step, ok := w.playerActivityStep(e, plan)
	if !ok {
		return -1, -1, step, w.playerAssistUnavailable(e, plan)
	}
	if step.Blocked != "" {
		return -1, -1, step, step.Blocked
	}
	if step.Target.Action == fiveBrothersRewardAction {
		return -1, -1, step, ""
	}
	guard := step.Target.Action == "battle"
	gate := step.Target.Action == "gate"
	action, eligible := learnedActivityForStep(plan, step)
	if guard {
		action, eligible = learnedGuardForStep(plan, step)
	} else if gate {
		action, eligible = learnedGateForStep(plan, step)
	}
	if eligible {
		for i, leg := range legs {
			if !leg.Action.matchesCurrent(action) || (leg.GuardArrival != nil) != guard || (leg.GateArrival != nil) != gate {
				continue
			}
			at := -1
			if leg.Contact == nil {
				at = assistTracePosition(e, leg.Trace)
			} else if *leg.Contact == (assistRoutePoint{e.floor, e.x, e.y}) {
				at = 0
			}
			if at < 0 && (leg.MobileContact == nil || e.floor != leg.MobileContact.Floor) && w.learnedJoinDirection(e, leg.start()) < 0 {
				return i, at, step, "请回到当前任务步骤对应的路线位置"
			}
			if gate {
				if _, reason := w.learnedGateForPlayer(e, step.Target, *leg.GateArrival); reason != "" {
					return i, at, step, reason
				}
				return i, at, step, ""
			}
			npc := w.learnedExchangeNPC(step.Target)
			if guard && !learnableGuardNPC(npc) || !guard && !w.learnableActivityNPC(plan, npc) {
				return i, at, step, "这个原生 NPC 的对话需要手动确认"
			}
			return i, at, step, ""
		}
	}
	return -1, -1, step, "角色的任务进度与这条居民行程不符"
}

func workflowPlanTitle(plan activities.Plan, first learnedActivityLeg, approach []learnedWorkflowTravel) string {
	if first.GuardArrival != nil && (len(approach) == 0 || approach[0].Entrance.Action != caveDepartureFeather) {
		return plan.Title + "守关至交付"
	}
	return plan.Title
}

func (w *World) playerLearnedWorkflowEntry(e *entity, route learnedAssistRoute) proto.AssistScript {
	entry := proto.AssistScript{ID: route.ID, Title: route.Title, Category: "居民任务", Native: true,
		Purpose: "沿居民实际走通的行程，从角色当前任务进度继续"}
	first := route.Workflow[0]
	plan, _ := first.Action.reviewedAction(first.GuardArrival != nil)
	trip, _, _, reason := w.playerLearnedApproach(e, plan, &route)
	approach := route.workflowApproachFor(trip)
	if len(approach) != 0 {
		entry.Title = w.learnedWorkflowTitle(workflowPlanTitle(plan, first, approach), approach[0].start())
	}
	var tickets []string
	ticketCounts := make(map[string]int)
	addTravel := func(travel []learnedWorkflowTravel) {
		for _, leg := range travel {
			from, to := w.assistFloorName(leg.Entrance.Floor), w.assistFloorName(leg.Entrance.To)
			if leg.Feather != 0 {
				entry.Steps = append(entry.Steps, fmt.Sprintf("使用精灵羽毛从%s前往%s", from, to))
				ticket := "飞往" + to + "的精灵羽毛"
				if ticketCounts[ticket] == 0 {
					tickets = append(tickets, ticket)
				}
				ticketCounts[ticket]++
			} else if leg.GateApproach {
				entry.Steps = append(entry.Steps, "步行穿过"+from+"的通道")
			} else if leg.EncounterItem != 0 {
				entry.Steps = append(entry.Steps, "在"+from+"战斗取得"+w.itemDefName(leg.EncounterItem))
			} else if leg.Entrance.Action == "record" {
				entry.Steps = append(entry.Steps, "返回记录点 · "+w.assistFloorName(leg.Landing.Floor))
			} else if leg.Entrance.Floor == leg.Entrance.To {
				entry.Steps = append(entry.Steps, "通过"+from+"内的原生入口")
			} else {
				entry.Steps = append(entry.Steps, fmt.Sprintf("从%s前往%s", from, to))
			}
		}
	}
	addTravel(approach)
	for _, leg := range route.Workflow {
		addTravel(leg.Travel)
		if isFiveBrothersRewardLeg(leg.Action) {
			entry.Steps = append(entry.Steps, "选择五兄弟任务奖励")
		} else {
			entry.Steps = append(entry.Steps, leg.Action.Task)
		}
	}
	for i, ticket := range tickets {
		if count := ticketCounts[ticket]; count > 1 {
			tickets[i] = fmt.Sprintf("%d 枚%s", count, ticket)
		}
	}
	entry.Ticket = strings.Join(tickets, "、")
	if w.nativeActivityComplete(e, plan) {
		entry.Reason = "这个角色已经完成任务"
		return entry
	}
	if trip != nil {
		entry.Reason = reason
		return entry
	}
	_, _, _, entry.Reason = w.currentLearnedWorkflowLeg(e, plan, route.Workflow)
	return entry
}

func (w *World) stepPlayerLearnedSubplanWalk(e *entity, task *playerAssistTask, step activities.Step) bool {
	if e.party != nil || step.Target.Action != "walk" && step.Target.Action != "exchange" {
		return false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + step.PlanID)
	if !ok {
		return false
	}
	bestID := ""
	var bestWalk []assistRouteMove
	for id, route := range w.learnedJourneys {
		if len(route.Workflow) == 0 || route.Workflow[0].Action.Plan != plan.ID {
			continue
		}
		var remaining []assistRouteMove
		if step.Target.Action == "walk" {
			travel, _, at, reason := w.playerLearnedApproach(e, plan, &route)
			if reason == "" && travel != nil && at >= 0 && at < len(travel.Trace) {
				remaining = travel.Trace[at:]
			}
		} else {
			i, at, _, reason := w.currentLearnedWorkflowLeg(e, plan, route.Workflow)
			if reason == "" && i >= 0 && at >= 0 && at < len(route.Workflow[i].Trace) {
				remaining = route.Workflow[i].Trace[at:]
			}
		}
		if len(remaining) > 0 && (bestID == "" || len(remaining) < len(bestWalk) || len(remaining) == len(bestWalk) && id < bestID) {
			bestID, bestWalk = id, remaining
		}
	}
	if len(bestWalk) == 0 {
		return false
	}
	move := bestWalk[0]
	if move.Through == move.To && !w.aiWalkable(e.floor, move.Through.X, move.Through.Y) {
		return false
	}
	w.stepPlayerLearnedTrace(e, task, bestWalk, "沿居民路线 · "+step.Task)
	return true
}

func (w *World) stepPlayerLearnedWorkflow(e *entity, task *playerAssistTask) {
	legs := task.journey.Workflow
	first := legs[0]
	plan, _ := first.Action.reviewedAction(first.GuardArrival != nil)
	if w.nativeActivityComplete(e, plan) {
		w.finishPlayerAssistTask(e, "done", "居民行程的原生任务已完成")
		return
	}
	if travel, step, at, reason := w.playerLearnedApproach(e, plan, task.journey); travel != nil {
		if len(task.journey.OtherApproaches) != 0 && reason == "" {
			// Stay on the entrance shown when the task began, even if its
			// later steps overlap a different approach with different costs.
			selected := *task.journey
			selected.Approach = selected.workflowApproachFor(travel)
			selected.OtherApproaches = nil
			task.journey = &selected
		}
		if reason != "" {
			w.pausePlayerAssistTask(e, reason)
		} else if travel.Feather != 0 {
			if !task.confirmCaveFeather {
				w.pausePlayerAssistForFeather(e, travel.Entrance.To, "请确认使用任务羽毛，或自行到达落点后继续")
				return
			}
			slot, item := w.heldWorkflowFeather(e, *travel)
			w.useWarp(e, slot, w.itemDef(item))
			if (assistRoutePoint{e.floor, e.x, e.y}) != travel.Landing {
				w.pausePlayerAssistTask(e, "原生羽毛未能到达记录的落点")
			}
		} else if at < 0 {
			point := travel.start()
			w.walkPlayerAssistRoute(e, task, activities.Route{Floor: point.Floor, At: activities.Point{point.X, point.Y}, Action: "walk"},
				aiWaypoint{x: point.X, y: point.Y})
		} else if at < len(travel.Trace) {
			detail := step.Task
			if travel.Entrance.To > 0 && travel.Entrance.To != travel.Entrance.Floor {
				detail = "沿居民的入口路线前往" + w.assistFloorName(travel.Entrance.To)
			}
			w.stepPlayerLearnedTrace(e, task, travel.Trace[at:], detail)
		} else if travel.EncounterItem != 0 {
			task.plan = plan
			task.sendStatus(e, "running", step.Task, false)
			w.assistStationary(e, &task.nextEncounter)
		} else if travel.Entrance.Action == "record" {
			if !w.returnHome(e) || (assistRoutePoint{e.floor, e.x, e.y}) != travel.Landing {
				w.pausePlayerAssistTask(e, "无法按原生规则返回记录点")
			}
		} else if travel.GateApproach {
			w.pausePlayerAssistTask(e, "原生通道条件已变化，请核对当前路线")
		} else if travel.Entrance.Action == "gate" {
			n, _ := w.workflowGate(travel.Entrance)
			task.plan = plan
			w.answerPlayerAssistNPC(e, task, step, n)
			if (assistRoutePoint{e.floor, e.x, e.y}) != travel.Landing {
				w.pausePlayerAssistTask(e, "未能通过原生入口，请核对通行条件")
			}
		}
		return
	}
	i, at, step, reason := w.currentLearnedWorkflowLeg(e, plan, legs)
	if reason != "" {
		if w.stepPlayerLearnedApproachGuard(e, task, step, legs) {
			return
		}
		if i > 0 && at < 0 && w.stepPlayerRejoinLearnedExchange(e, task, plan, step) {
			return
		}
		if !w.stepPlayerChangedMobileBranch(e, task, plan, step, legs) {
			w.pausePlayerAssistTask(e, reason)
		}
		return
	}
	if step.Target.Action == fiveBrothersRewardAction {
		task.plan = plan
		w.stepPlayerNativeActivity(e, task, step)
		return
	}
	leg := legs[i]
	if leg.MobileContact != nil && w.stepPlayerLearnedMobile(e, task, plan, step, *leg.MobileContact, at >= 0, true) {
		return
	}
	if at < 0 {
		w.stepPlayerLearnedJoin(e, task, leg.start())
		return
	}
	if at < len(leg.Trace) {
		move := leg.Trace[at]
		if i > 0 && move.Through == move.To && !w.aiWalkable(e.floor, move.Through.X, move.Through.Y) &&
			w.stepPlayerRejoinLearnedExchange(e, task, plan, step) {
			return
		}
		detail := fmt.Sprintf("%s · 第 %d / %d 步", step.Task, i+1, len(legs))
		w.stepPlayerLearnedTrace(e, task, leg.Trace[at:], detail)
		return
	}
	if leg.GuardArrival != nil {
		w.startPlayerLearnedGuard(e, task, plan, step, leg.GuardArrival)
	} else if leg.GateArrival != nil {
		n, reason := w.learnedGateForPlayer(e, step.Target, *leg.GateArrival)
		if reason != "" {
			w.pausePlayerAssistTask(e, reason)
			return
		}
		task.plan = plan
		w.answerPlayerAssistNPC(e, task, step, n)
		if (assistRoutePoint{e.floor, e.x, e.y}) != *leg.GateArrival {
			w.pausePlayerAssistTask(e, "原生放行没有到达记录的落点")
		}
	} else if w.answerPlayerLearnedActivity(e, task, plan, step) && w.nativeActivityComplete(e, plan) {
		w.finishPlayerAssistTask(e, "done", "居民行程的原生任务已完成")
	}
}

func (w *World) stepPlayerRejoinLearnedExchange(e *entity, task *playerAssistTask, plan activities.Plan, step activities.Step) bool {
	if e.party != nil || step.Blocked != "" || step.Target.Action != "exchange" || step.Target.Floor != e.floor {
		return false
	}
	npc := w.learnedExchangeNPC(step.Target)
	if !w.learnableActivityNPC(plan, npc) {
		return false
	}
	goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
	if goal.reached(e.x, e.y) {
		if w.answerPlayerLearnedActivity(e, task, plan, step) && w.nativeActivityComplete(e, plan) {
			w.finishPlayerAssistTask(e, "done", "居民行程的原生任务已完成")
		}
		return true
	}
	if len(w.aiResidentPath(e, goal)) == 0 {
		return false
	}
	route := step.Target
	route.Checkpoints = nil
	w.walkPlayerAssistRoute(e, task, route, goal)
	return true
}

func (w *World) stepPlayerChangedMobileBranch(e *entity, task *playerAssistTask, plan activities.Plan, step activities.Step, legs []learnedActivityLeg) bool {
	if e.party != nil || step.Phase != "collect" || step.Target.Floor != e.floor {
		return false
	}
	switch step.Target.Action {
	case "walk", "gate", "battle", "exchange":
	default:
		return false
	}
	for _, leg := range legs {
		if leg.MobileContact == nil || leg.Action.Phase != step.Phase {
			continue
		}
		stage, ok := leg.Action.reviewedStage(plan, false)
		if !ok || stage.Require.NPCPosition == nil {
			continue
		}
		npc := w.learnedExchangeNPC(stage.Target)
		if npc == nil {
			continue
		}
		location := assistRoutePoint{npc.floor, npc.x, npc.y}
		if location != *leg.MobileContact && declaredMobileNPCPosition(npc, location) {
			// A different authored NPC position can change the dungeon branch.
			// Follow the native step until the route and task progress meet again.
			task.plan = plan
			w.stepPlayerNativeActivity(e, task, step)
			return true
		}
	}
	return false
}
