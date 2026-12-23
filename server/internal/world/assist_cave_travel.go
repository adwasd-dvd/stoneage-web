package world

import (
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const caveDepartureFeather = "cave-departure-feather"

func (w *World) questFeatherWouldDiscardItems(e *entity) bool {
	return w.hasItem(e, 2609) || w.hasItem(e, 2704)
}

const automaticWarpAdvice = "本人或队员携带任务麦克风或货物，请先处理再飞行"

const freightFeatherAdvice = "携货时任务辅助不会使用羽毛，请先交货再继续。"

func (w *World) protectPlayerQuestFeather(e *entity, step activities.Step) activities.Step {
	// The route planner treats cargo as an unavailable feather. A second
	// ticket cannot resolve that restriction. Recheck on execution as well.
	if step.Target.Action == "feather" && residentHasFreight(e) && (step.Blocked == "" || step.Lack != nil && step.Lack.Name == fmt.Sprintf("feather:%d", step.Target.To)) {
		step.Blocked = freightFeatherAdvice
		step.Lack = nil
		return step
	}
	if step.Blocked == "" && (step.Target.Action == caveDepartureFeather || step.Target.Action == "feather") &&
		w.automaticWarpBlocked(e) {
		step.Blocked = automaticWarpAdvice
		if w.questFeatherWouldDiscardItems(e) {
			step.Blocked = "羽毛飞行会移除其他任务物品，请先处理这些物品或自行到达目的地后继续"
		}
	}
	return step
}

func (w *World) canResumeFiveBrothersByFeather(e *entity, plan activities.Plan) bool {
	return plan.ID == "five-brothers" && e.eventNow(31) && e.eventDone(28) && w.hasItem(e, 2517) &&
		!w.questFeatherWouldDiscardItems(e)
}

func (w *World) playerCaveCanDepart(e *entity, plan activities.Plan) bool {
	switch plan.ID {
	case "genou-cave":
		return !e.eventNow(plan.Event) && !e.eventDone(plan.Event) && !e.eventDone(plan.RepeatTripAfter)
	case "ruri-cave":
		return e.aiActor == nil && e.eventDone(4) && !e.eventNow(plan.Event) && !e.eventDone(plan.Event)
	case "hekisei-cave":
		return e.aiActor == nil && !e.eventNow(plan.Event) && !e.eventDone(plan.Event)
	case "shinku-cave":
		return !e.eventNow(plan.Event) && !e.eventDone(plan.Event)
	case "five-brothers":
		return !e.eventDone(plan.Event) && (w.canResumeFiveBrothersByFeather(e, plan) ||
			!e.eventNow(28) && !e.eventDone(28) && !e.eventNow(plan.Event))
	}
	return false
}

func (w *World) playerAtCaveDeparture(e *entity) bool {
	if atFishingHub(e.floor) {
		return true
	}
	switch e.floor {
	case 1000, 3000, 4000, 1006, 3006, 4006:
		return true
	}
	return e.floor == w.elderPos(e).Floor
}

// EntryFeathers are needed at the quest giver. A flight to that NPC
// spends an additional feather before the acceptance check runs again.
func caveEntryFeather(plan activities.Plan, step activities.Step, floor int) activities.ContractItem {
	item := activities.ContractItem{Name: fmt.Sprintf("feather:%d", floor)}
	if plan.ID == "hekisei-cave" && step.Phase == "accept" && (step.Target.Action == "feather" || step.Target.Action == caveDepartureFeather) && step.Target.To == floor && floor == plan.StartFeather {
		item.Count = 2
	}
	return item
}

const hekiseiStackAdvice = "碧青接任务需要两格背包空位。当前只剩一格，叠放的羽毛用一张不会腾出空位。请再腾一格，或确认先飞，到村后再整理。"

// The accept step permits one free slot if using the first matching feather
// releases another. useUp only releases the slot on the last unit of a pile.
func (w *World) hekiseiStackShortfall(e *entity, plan activities.Plan, step activities.Step) bool {
	if plan.ID != "hekisei-cave" || step.Phase != "accept" || step.Blocked != "" ||
		(step.Target.Action != "feather" && step.Target.Action != caveDepartureFeather) ||
		step.Target.To != plan.StartFeather || w.freeBagSlots(e) != 1 {
		return false
	}
	return w.hekiseiStackedFeather(e, plan.StartFeather)
}

func (w *World) hekiseiStackedFeather(e *entity, destination int) bool {
	_, it := w.residentScriptNamedItem(e, fmt.Sprintf("feather:%d", destination))
	return it != nil && it.count() > 1
}

// Only the first Katan trip crosses the Genou gate. Check the native
// WarpMan before offering supplies, independently of the catalogue level.
// Once Will has given the request, the next ticket is for Muhasa.
func (w *World) genouDepartureBlock(e *entity, plan activities.Plan) string {
	if plan.ID != "genou-cave" || e.eventNow(plan.RepeatTripAfter) ||
		!w.playerCaveCanDepart(e, plan) || !w.playerAtCaveDeparture(e) {
		return ""
	}
	return w.genouGateBlock(e)
}

// A temporary supply walk can end on a different map from its parent.
// Do not use the current floor to decide whether to check the gate at checkout.
func (w *World) genouGateBlock(e *entity) string {
	gate := w.residentActivityNPC(activities.Route{Floor: 100, At: activities.Point{278, 325}, Action: "gate", To: 11201})
	if gate != nil {
		free, _ := data.ArgField(gate.npc.Arg, "FREE")
		// The explanation is specific to genout/wpm_100_278_325.
		if free == "LV>69&ENDEV=4" {
			if w.passCheck(e, free) {
				return ""
			}
			return "玄黄洞窟守门人要求人物达到 70 级并完成成人礼。满足条件后再准备卡坦羽毛。"
		}
	}
	return "暂时无法核实玄黄洞窟守门人的通行条件，请先不要购买卡坦羽毛。"
}

func (w *World) playerActivityStep(e *entity, plan activities.Plan) (activities.Step, bool) {
	if reason := w.genouDepartureBlock(e, plan); reason != "" {
		return activities.Step{Blocked: reason}, true
	}
	step, ok := w.nativeActivityStep(e, plan)
	if ok && plan.ID == "hekisei-cave" && e.aiActor == nil && (step.Blocked == "" || step.Lack != nil) && !residentHasFreight(e) {
		want := caveEntryFeather(plan, step, plan.StartFeather)
		if want.Count == 2 && (step.Lack == nil || step.Lack.Name == want.Name) && w.contractItemCount(e, want) < want.Count {
			step.Lack = &want
			step.Blocked = fmt.Sprintf("请准备前往%s的精灵羽毛 %d 张，出发和后续任务各用 1 张", w.assistFloorName(plan.StartFeather), want.Count)
		}
	}
	if ok || !w.playerCaveCanDepart(e, plan) || !w.playerAtCaveDeparture(e) ||
		e.floor == plan.StartFeather || e.char.Level < plan.Level || !plan.EntryReady(e.eventDone) {
		return w.protectPlayerQuestFeather(e, step), ok
	}
	destination := w.assistFloorName(plan.StartFeather)
	step = activities.Step{Plan: plan.Title, Phase: "accept", Task: "使用背包里的羽毛前往" + destination,
		Target: activities.Route{Floor: e.floor, To: plan.StartFeather, Action: caveDepartureFeather}}
	if w.canResumeFiveBrothersByFeather(e, plan) {
		step.Task = "保留智慧晶石，使用背包里的羽毛返回" + destination + "继续试炼"
	}
	if e.party != nil {
		step.Blocked = "请单独行动后再使用任务羽毛"
		return step, true
	}
	if plan.ID == "five-brothers" && e.pets.freeCount() < plan.PetSlots {
		step.Blocked = "请先留出一个宠物栏空位领取五兄弟任务奖励"
		return step, true
	}
	if plan.ID == "hekisei-cave" && w.freeBagSlots(e) < 1 {
		step.Blocked = "请先留出一个背包空位，到达后接取碧青任务需要两格"
		return step, true
	}
	var departures int
	for _, item := range e.inv[data.EquipSlots:] {
		if playerFeatherFits(e, w.itemDef(item), plan.StartFeather) {
			departures += item.count()
		}
	}
	required := caveEntryFeather(plan, step, plan.StartFeather).Need()
	if plan.RepeatTripAfter > 0 && !e.eventNow(plan.RepeatTripAfter) {
		required = 2
	}
	if departures < required {
		step.Blocked = fmt.Sprintf("请先准备 %d 枚前往%s的精灵羽毛", required, destination)
		step.Lack = &activities.ContractItem{Name: fmt.Sprintf("feather:%d", plan.StartFeather), Count: required}
		return step, true
	}
	for _, floor := range plan.EntryFeathers {
		if _, item := w.playerHeldFeather(e, floor); item == nil {
			step.Blocked = "请先准备前往" + w.assistFloorName(floor) + "的精灵羽毛"
			step.Lack = &activities.ContractItem{Name: fmt.Sprintf("feather:%d", floor)}
			break
		}
	}
	return w.protectPlayerQuestFeather(e, step), true
}

func (w *World) usePlayerCaveDeparture(e *entity, task *playerAssistTask, destination int) {
	if !task.confirmCaveFeather {
		w.pausePlayerAssistForFeather(e, destination, "请确认使用任务羽毛，或自行到达入口后继续")
		return
	}
	slot, item := w.playerHeldFeather(e, destination)
	if item == nil {
		w.pausePlayerAssistForItem(e, activities.ContractItem{Name: fmt.Sprintf("feather:%d", destination)},
			"缺少前往"+w.assistFloorName(destination)+"的精灵羽毛")
		return
	}
	w.useAssistHelpFeather(e, task, slot, item, destination)
	if e.floor != destination {
		w.pausePlayerAssistTask(e, "原生羽毛未能到达预定地点")
	}
}
