package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const mmDoorFree = "LV>79&ENDEV=4"

func (w *World) mmDoorKeeper() *entity {
	step := activities.NativeRouteStep{Floor: 300, At: activities.Point{118, 171}, Action: activities.RouteGate, To: 300}
	n, at, ok := w.script2GateNPC(step, []string{mmDoorFree})
	if !ok || n.name != "守门人" || at != (activities.Point{120, 171}) {
		return nil
	}
	free, _ := data.ArgField(n.npc.Arg, "FREE")
	money, _ := data.ArgField(n.npc.Arg, "MONEY")
	if free != mmDoorFree || money != "-1" {
		return nil
	}
	return n
}

type playerAssistRebirth struct {
	chain    bool
	approval string
	from     int
	pets     []*Pet
}

func (w *World) characterRebirthQualification(e *entity) string {
	return w.rebirthRequirements(e, false)
}

// The king checks event flags. Use the campaign only to explain how to
// close the gap, including a cave already underway out of order.
func (w *World) rebirthCaveRequirement(e *entity) string {
	var missing []string
	names := map[int]string{39: "琉璃洞窟", 40: "深红洞窟", 42: "玄黄洞窟", 46: "碧青洞窟"}
	for _, event := range transNeedEvents {
		if !e.eventDone(event) {
			missing = append(missing, names[event])
		}
	}
	if len(missing) == 0 {
		return ""
	}
	reason := "转生还缺" + strings.Join(missing, "、") + "。"
	if !e.eventDone(4) {
		return reason + "请先完成成人礼，再选「" + caveCampaignTitle + "」。"
	}
	if plan, ok := w.nextCaveCampaignPlan(e); ok {

		if e.eventNow(plan.Event) || plan.RepeatTripAfter > 0 && e.eventNow(plan.RepeatTripAfter) {
			return reason + "选「" + caveCampaignTitle + "」接续已开始的" + plan.Title + "。"
		}
		return reason + "选「" + caveCampaignTitle + "」从" + plan.Title + "开始。"
	}
	return reason
}

func (w *World) rebirthRequirements(e *entity, allowCapture bool) string {
	if e.char.Trans >= transMax {
		return "已达到原生转生上限"
	}
	if e.char.Level < transMinLevel {
		return fmt.Sprintf("人物转生需要达到 %d 级", transMinLevel)
	}
	if hint := w.rebirthCaveRequirement(e); hint != "" {
		return hint
	}
	if transVillage(e) < 0 {
		return "请先取得原生村庄记录点"
	}
	if status, detail := w.transRequirements(e); status != e.char.Trans && !(allowCapture && residentMissingRebirthGuardian(e) != 0) {
		if e.char.Trans == transMax-1 {
			if transFindPet(e, transSixPetOK) < 0 {
				return "请带上二转长老宠（乌力乌力、凯比、克克尔或威伯）"
			}
			pending := pendingSixthQuests(e)
			if len(pending) > 0 {
				return "六转还需完成" + strings.Join(pending, "、")
			}
			return detail
		}
		if detail == "" {
			detail = "请准备本次所需的守护兽和原生转生资格"
		}
		return detail
	}
	for slot, pet := range e.pets.Pets {
		// The native conversation can branch to pet rebirth or remove an
		// over-levelled Marefia. Only start the character conversation.
		if pet != nil && pet.Level >= 79 && (pet.TempNo == transPetRebel || pet.TempNo == transPetRebl2) {
			return w.marefiaStorageHint(e, slot)
		}
	}
	return ""
}

func (w *World) characterRebirthReadiness(e *entity) (*entity, string) {
	if reason := w.characterRebirthQualification(e); reason != "" {
		return nil, reason
	}
	if e.floor != spiritKingFloor {
		return nil, "请先进入精灵王所在房间"
	}
	// The native boss victory lands south of the final gate. Its dialogue
	// moves the character to the other side on the same floor.
	if e.y > 51 {
		if e.party != nil {
			return nil, "精灵王房间守门人要求先离开队伍"
		}
		for _, npc := range w.floors[e.floor] {
			if npc.x == 31 && npc.y == 51 && npc.npc != nil && npc.npc.Function == "WarpMan" && !npc.hidden() {
				return npc, ""
			}
		}
		return nil, "找不到精灵王房间的原生守门人"
	}
	for _, npc := range w.floors[e.floor] {
		if npc.npc != nil && npc.npc.Function == "Transmigration" && !npc.hidden() {
			return npc, ""
		}
	}
	return nil, "找不到本服原生精灵王"
}

func (w *World) passRebirthGate(e, gate *entity) bool {
	w.talkNPC(e, gate)
	win := e.window
	if win == nil || win.npc != gate.id || win.seq != seqWarpMan || win.buttons&BtnYes == 0 || win.cost != -1 {
		return false
	}
	w.npcWindowReply(e.id, gate.id, win.seq, BtnYes, "")
	return e.floor == spiritKingFloor && e.x == 32 && e.y == 47
}

func characterRebirthPets(e *entity) []*Pet {
	var pets []*Pet
	for _, slot := range transPetSlots(e, e.char.Trans) {
		if slot >= 0 {
			pets = append(pets, e.pets.Pets[slot])
		}
	}
	return pets
}

// The overland training route crosses the same mountain passages used
// to reach the west side of Giiru. Pick the last exit reachable on this
// side of the floor, since several floors recur on the route.
func (w *World) playerRebirthTravel(e *entity) (activities.Step, bool) {
	return w.rebirthTravel(e, false)
}

// Pet-cave travel borrows the original route. Only the character
// approach adds the same-floor gate to the west entrance.
func (w *World) rebirthTravel(e *entity, character bool) (activities.Step, bool) {
	step := activities.Step{Task: "前往吉鲁岛西侧"}
	if e.floor != 5000 && w.playerAtCaveDeparture(e) && !noWarpFloors[e.floor] {
		step.Target = activities.Route{Floor: e.floor, To: 5000, Action: "feather"}
		if residentHasFreight(e) {
			step.Blocked = freightFeatherAdvice
		} else if w.questFeatherWouldDiscardItems(e) {
			step.Blocked = "羽毛飞行会移除其他任务物品，请先手动处理后再继续人物转生"
		} else if w.automaticWarpBlocked(e) {
			step.Blocked = automaticWarpAdvice
		} else if _, item := w.playerHeldFeather(e, 5000); item == nil {
			step.Blocked = "请先准备前往福尔德村的精灵羽毛"
			step.Lack = &activities.ContractItem{Name: fordeFeather}
		}
		return step, true
	}
	if e.floor == 5000 {
		step.Target = activities.Route{Floor: e.floor, At: activities.Point{57, 23}, To: 300, Action: "walk"}
		return step, true
	}
	if leg, ok := w.darkDannaLeg(e); ok {
		step.Target = leg
		return step, true
	}
	route := residentNativeRouteByID("giiru-forde-training")
	if route == nil || !route.IncludesFloor(e.floor) {
		return step, false
	}
	for i := len(route.Steps) - 1; i >= 0; i-- {
		leg := route.Steps[i]
		if leg.Floor != e.floor || leg.Action != activities.RouteWarp && leg.Action != activities.RouteGate {
			continue
		}
		goal := nativeRouteWaypoint(leg)
		var checkpoints []activities.Point
		// The deployed map can route around this keeper. Approach the
		// free gate first unless already on its landing or exit tiles.
		westGate := character && e.floor == 300 && leg.To == 30701 &&
			!(e.x >= 119 && e.x <= 122 && e.y >= 170 && e.y <= 171)
		if !goal.reached(e.x, e.y) && (westGate || len(w.aiResidentPath(e, goal)) == 0) {
			// The west entrance is behind a same-floor WarpMan, not a
			// walkable continuation of the two approach checkpoints.
			if character && e.floor == 300 && leg.To == 30701 {
				gate := aiWaypoint{x: 117, y: 171}
				if gate.reached(e.x, e.y) || len(w.aiResidentPath(e, gate)) > 0 {
					step.Target = activities.Route{Floor: 300, At: activities.Point{118, 171}, To: 300, Action: "gate"}
					if w.mmDoorKeeper() == nil || !w.passCheck(e, mmDoorFree) || e.party != nil {
						step.Blocked = "人物转生前往漆黑洞窟，请单人满 80 级并完成成人礼，核对西吉鲁（118,171）守门人可免费通行。"
					}
					return step, true
				}
			}
			for j := i - 1; j >= 0 && route.Steps[j].Floor == e.floor && route.Steps[j].Action == activities.RouteWalk; j-- {
				checkpoints = append(checkpoints, route.Steps[j].At)
			}
			slices.Reverse(checkpoints)
			if !slices.ContainsFunc(checkpoints, func(at activities.Point) bool {
				next := aiWaypoint{x: at[0], y: at[1], radius: 2}
				return next.reached(e.x, e.y) || len(w.aiResidentPath(e, next)) > 0
			}) {
				continue
			}
		}
		action := "walk"
		if leg.Action == activities.RouteGate {
			action = "gate"
			if !e.eventDone(route.RequiredEvent) {
				step.Blocked = "前往吉鲁岛西侧需要先完成成人礼"
			}
		}
		step.Target = activities.Route{Floor: leg.Floor, At: leg.At, To: leg.To, Action: action, Checkpoints: checkpoints}
		return step, true
	}
	return step, false
}

// Select the next shared activity from the actual map after a restart,
// a boss reward, or a manual move.
func (w *World) playerRebirthApproach(e *entity) (activities.Plan, activities.Step, string) {
	var id string
	switch {
	case e.floor == 300:
		id = "dark-cave-entry"
	case e.floor >= 32001 && e.floor <= 32010:
		id = "dark-cave-maze"
	case e.floor >= 32011 && e.floor <= 32020:
		id = "dark-cave-upper"
	}
	if id != "" {
		plan, _ := playerAssistPlan(playerQuestPrefix + id)
		if step, ok := w.playerActivityStep(e, plan); ok {
			return plan, step, step.Blocked
		}
	}
	if step, ok := w.rebirthTravel(e, true); ok {
		if e.party != nil {
			step.Lack = nil
			step.Blocked = "请单独行动后继续人物转生"
		}
		return activities.Plan{ID: "rebirth-travel"}, step, step.Blocked
	}
	return activities.Plan{}, activities.Step{}, "当前位置无法接上漆黑洞窟路线，请先到渔村或吉鲁岛西侧"
}

func (w *World) playerAssistRebirthEntry(e *entity) proto.AssistScript {
	reason := w.characterRebirthQualification(e)
	var approach activities.Step
	if reason == "" {
		if e.floor == spiritKingFloor {
			_, reason = w.characterRebirthReadiness(e)
		} else {
			_, approach, reason = w.playerRebirthApproach(e)
		}
	}
	if reason == "" && e.char.Points > 0 {
		reason = "请先分配剩余的属性点"
	}
	entry := proto.AssistScript{ID: residentRebirthScript.ID, Title: residentRebirthScript.Title, Category: "转生", Native: true, Reason: reason,
		Purpose: "核对四大洞和本次转生资格，与精灵王完成原生转生，返回出生村",
		Steps:   []string{"核对四大洞、守护兽和剩余属性点", "通过漆黑洞窟，两场首领战可组队，守门人处需单独通行", "走到精灵王身边完成原生转生对话", "回到出生村"}}
	if approach.Target.Action == "feather" {
		entry.Ticket = "前往" + w.assistFloorName(approach.Target.To) + "的精灵羽毛（消耗 1 张）"
	}
	if reason == "" {
		var names []string
		for _, slot := range transPetSlots(e, e.char.Trans) {
			pet := e.pets.Pets[slot]
			names = append(names, fmt.Sprintf("%s Lv.%d（宠物栏第 %d 格）", pet.displayName(), pet.Level, slot+1))
		}
		entry.Rebirth = fmt.Sprintf("进行人物第 %d 转会交出「%s」，角色回到 1 级。", e.char.Trans+1, strings.Join(names, "、"))
		if w.countItem(e, transShard) > 0 { // 每一转都收（npc/npc_transmigration.c:844-858，#83）
			entry.Rebirth += "原生流程还会收走背包中的全部魔界之门碎片。"
		}
		entry.Rebirth += "确认本次人物转生？"
	}
	return entry
}

// Use the same ordering in the picker and on the first tick. Missing
// guardians are allowed before the scripted capture floors.
func (w *World) rebirthPauseReason(e *entity, chain bool) string {
	if chain {
		if hint := guardianStop(e); hint != "" {
			return hint
		}
	}
	if reason := w.rebirthRequirements(e, chain); reason != "" {
		return reason
	}
	if e.char.Points > 0 {
		return "请先分配剩余的属性点"
	}
	return ""
}

func (w *World) darkDepartureReason(e *entity) string {
	if reason := w.rebirthPauseReason(e, true); reason != "" {
		return reason
	}
	if e.floor == spiritKingFloor {
		_, reason := w.characterRebirthReadiness(e)
		return reason
	}
	_, step, reason := w.playerRebirthApproach(e)
	if reason != "" {
		return reason
	}
	return w.protectPlayerQuestFeather(e, step).Blocked
}

func (w *World) stepPlayerAssistRebirth(e *entity, task *playerAssistTask) {
	rebirth := task.rebirth
	defer func() { rebirth.approval = "" }()
	if e.char.Trans != rebirth.from || (!rebirth.chain && !slices.Equal(characterRebirthPets(e), rebirth.pets)) {
		w.finishPlayerAssistTask(e, "stopped", "本次转生的等级或交付宠物已变更，请重新确认")
		return
	}
	if reason := w.rebirthPauseReason(e, rebirth.chain); reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	if e.floor != spiritKingFloor {
		plan, step, reason := w.playerRebirthApproach(e)
		if reason != "" && !(plan.ID == "rebirth-travel" && step.Lack != nil) {
			w.pausePlayerAssistTask(e, reason)
			return
		}
		if task.plan.ID != plan.ID {
			task.plan = plan
			task.hasRoute, task.path = false, nil
		}
		w.stepPlayerNativeActivity(e, task, step)
		if step.Target.Action == "feather" && e.floor == step.Target.To {
			task.confirmTravelTicket = false
		}
		return
	}
	npc, reason := w.characterRebirthReadiness(e)
	if reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		task.sendStatus(e, "running", "前往"+npc.name+"身边", false)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{npc.x, npc.y}, Action: "rebirth"}, goal)
		return
	}
	task.answering = true
	defer func() { task.answering = false }()
	if npc.npc.Function == "WarpMan" {
		if !w.passRebirthGate(e, npc) {
			w.pausePlayerAssistTask(e, "守门人未放行，请核对组队状态和通行条件")
		}
		return
	}
	if rebirth.chain && !w.confirmDarkRebirth(e, task) {
		return
	}
	if !w.runCharacterRebirthDialogue(e, npc) {
		w.finishPlayerAssistTask(e, "stopped", "精灵王未完成本次人物转生，请重新核对资格")
		return
	}
	w.finishPlayerAssistTask(e, "done", fmt.Sprintf("已完成人物第 %d 转 · 等级 %d", e.char.Trans, e.char.Level))
}

// A player or a delayed help reply may accept a quote after departure conditions changed.
func (w *World) rebirthFillAllowed(e *entity, task *playerAssistTask) bool {
	if task == nil || task.rebirth == nil || task.plan.ID != "rebirth-travel" {
		return true
	}
	if e.floor != task.help.target.Floor || e.char.Trans != task.rebirth.from || w.rebirthPauseReason(e, task.rebirth.chain) != "" {
		return false
	}
	_, step, _ := w.playerRebirthApproach(e)
	return step.Lack != nil && step.Lack.Name == fordeFeather
}
