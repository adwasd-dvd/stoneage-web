package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	caveCampaignID    = "quest:elemental-caves"
	caveCampaignTitle = "四大精灵洞窟连做"
)

// The ASSA campaign calls the four cave scripts in this order. Each child is
// also an independent resident activity with its own prerequisites and reward.
var caveCampaignPlans = func() []activities.Plan {
	var plans []activities.Plan
	for _, id := range []string{"genou-cave", "ruri-cave", "shinku-cave", "hekisei-cave"} {
		plan, ok := playerAssistPlan(playerQuestPrefix + id)
		if !ok {
			panic("missing cave campaign activity: " + id)
		}
		plans = append(plans, plan)
	}
	return plans
}()

func (w *World) nextCaveCampaignPlan(e *entity) (activities.Plan, bool) {
	var next activities.Plan
	for _, plan := range caveCampaignPlans {
		if w.nativeActivityComplete(e, plan) {
			continue
		}
		if e.eventNow(plan.Event) || plan.RepeatTripAfter > 0 && e.eventNow(plan.RepeatTripAfter) {
			return plan, true
		}
		if next.ID == "" {
			next = plan
		}
	}
	return next, next.ID != ""
}

func (w *World) playerCaveCampaignEntry(e *entity) proto.AssistScript {
	entry := proto.AssistScript{ID: caveCampaignID, Title: caveCampaignTitle, Category: "任务", Native: true,
		Purpose: "按原生任务进度连做玄黄、琉璃、深红、碧青洞窟"}
	var tickets []string
	seen := make(map[int]bool)
	addTicket := func(floor int) {
		if floor != 0 && !seen[floor] {
			seen[floor] = true
			tickets = append(tickets, w.assistFloorName(floor))
		}
	}
	for _, plan := range caveCampaignPlans {
		label := plan.Title
		if w.nativeActivityComplete(e, plan) {
			label += "（已完成）"
		} else {
			addTicket(plan.StartFeather)
			if plan.ID == "ruri-cave" {
				addTicket(3400)
			}
			for _, floor := range plan.EntryFeathers {
				addTicket(floor)
			}
		}
		entry.Steps = append(entry.Steps, label)
	}
	plan, found := w.nextCaveCampaignPlan(e)
	if !found {
		entry.Purpose += "。" + caveGuideStart + caveGuideEnd
		entry.Reason = "这个角色已完成四座精灵洞窟"
		if slot := characterRebirthMarefiaSlot(e); slot >= 0 {
			entry.Progress = w.characterRebirthMarefiaHint(e, slot)
		} else if e.char.Trans < transMax && e.char.Level >= transMinLevel && e.eventDone(4) {
			entry.Progress = "人物转生可选「" + darkChainTitle + "」，交付守护兽前须确认。"
		}
		return entry
	}
	step := w.playerCaveCampaignStep(e, plan)
	entry.Ticket = "前往" + strings.Join(tickets, "、") + "的精灵羽毛（按任务进度使用）"
	entry.Reason = step.Blocked
	entry.Progress = "当前目标：" + plan.Title
	w.describeCaveEntryFeathers(e, plan, step, &entry)
	if e.party == nil && e.eventDone(4) && questApproachOnly(e, plan) {
		p := w.questWalkPreview(e, plan)
		entry.Reason, entry.StartAnyway = p.reason, p.ready
	}
	if step.Blocked == "" {
		entry.Purpose = plan.Title + " · " + step.Task
	}
	// The public guide covers both trips. Only show the current ticket
	// requirement in the player's campaign entry.
	var trip string
	if plan.ID == "genou-cave" && !e.eventNow(plan.Event) && !e.eventDone(plan.RepeatTripAfter) {
		trip = genouFirstTripGuide
		if e.eventNow(plan.RepeatTripAfter) {
			trip = genouSecondTripGuide
		}
	}
	entry.Purpose += "。" + caveGuideStart + trip + caveGuideEnd
	return entry
}

func (w *World) describeCaveEntryFeathers(e *entity, plan activities.Plan, step activities.Step, entry *proto.AssistScript) {
	if step.Phase != "accept" || len(plan.EntryFeathers) == 0 || e.party != nil {
		return
	}
	if entry.Reason == "" && e.aiActor == nil && w.hekiseiStackShortfall(e, plan, step) {
		entry.Reason, entry.StartAnyway = hekiseiStackAdvice, true
	}
	// EntryFeathers covers the NPC's requirements. Include the flight to
	// that NPC only while it is the current leg. Hekisei already lists it.
	floors := plan.EntryFeathers
	flying := (step.Target.Action == caveDepartureFeather || step.Target.Action == "feather") &&
		step.Target.To == plan.StartFeather && plan.StartFeather != 0
	if flying && !slices.Contains(floors, plan.StartFeather) {
		floors = append([]int{plan.StartFeather}, floors...)
	}
	var held, missing, required []string
	for _, floor := range floors {
		village := fmt.Sprintf("%s（地图 %d）", w.assistFloorName(floor), floor)
		want := caveEntryFeather(plan, step, floor)
		have := w.contractItemCount(e, want)
		required = append(required, fmt.Sprintf("%s %d 张", village, want.Need()))
		if _, item := w.playerHeldFeather(e, floor); item != nil {
			kind := "单人"
			if strings.Fields(w.itemDef(item).Argument)[0] == "1" {
				kind = "集体"
			}
			if have > 1 {
				kind = "单人或集体"
			}
			held = append(held, fmt.Sprintf("%s%s羽毛 %d 张", village, kind, have))
		}
		if have < want.Need() {
			missing = append(missing, fmt.Sprintf("%s %d 张", village, want.Need()-have))
		}
	}
	if plan.ID == "hekisei-cave" {
		entry.Ticket = "精灵羽毛：" + strings.Join(required, "、") + "（按任务进度使用，单人或集体均可）"
	}
	if len(held) > 0 {
		if entry.Progress != "" {
			entry.Progress += " · "
		}
		entry.Progress += "已有：" + strings.Join(held, "、")
	}
	// Each missing Shinku destination takes one slot. Flying spends the
	// first matching feather but only an unstacked ticket frees its slot.
	if flying && plan.ID == "shinku-cave" && e.aiActor == nil {
		free := w.freeBagSlots(e) - len(missing)
		if _, ticket := w.playerHeldFeather(e, plan.StartFeather); ticket == nil || ticket.count() == 1 {
			free++
		}
		for _, stage := range plan.Stage {
			if stage.Phase != "accept" {
				continue
			}
			if short := stage.FreeBag - free; short > 0 {
				if entry.Progress != "" {
					entry.Progress += " · "
				}
				entry.Progress += fmt.Sprintf("深红接任务要留 %d 格背包空位，算上补票和飞行，建议出发前再腾 %d 格", stage.FreeBag, short)
			}
			break
		}
	}
	if step.Lack != nil && strings.HasPrefix(step.Lack.Name, "feather:") && len(missing) > 0 {
		entry.Reason = "还缺精灵羽毛：" + strings.Join(missing, "、") + "，单人或集体均可"
	}
}

func (w *World) caveCampaignBlock(e *entity, plan activities.Plan) string {
	if reason := w.genouDepartureBlock(e, plan); reason != "" {
		return reason
	}
	if e.party != nil {
		return "请单独行动后开始四大洞窟连做"
	}
	if !e.eventDone(4) {
		return "请先完成成人礼"
	}
	for _, child := range caveCampaignPlans {
		if !w.nativeActivityComplete(e, child) && e.char.Level < child.Level {
			return fmt.Sprintf("%s需要达到 %d 级", child.Title, child.Level)
		}
	}
	return ""
}

func (w *World) playerCaveCampaignStep(e *entity, plan activities.Plan) activities.Step {
	if reason := w.caveCampaignBlock(e, plan); reason != "" {
		return activities.Step{Blocked: reason}
	}
	if step, ok := w.playerActivityStep(e, plan); ok {
		return step
	}
	// Each native completion room stays put until the next task needs travel.
	// Returning from a room uses the same inventory and party checks as a player.
	for _, child := range caveCampaignPlans {
		if !w.nativeActivityComplete(e, child) {
			continue
		}
		for _, stage := range child.Stage {
			if stage.Phase == "submit" && stage.Target.Action == "exchange" && stage.Target.Floor == e.floor &&
				e.floor != w.elderPos(e).Floor {
				return activities.Step{Task: "回记录点，准备前往下一座洞窟", Target: activities.Route{Action: "record"}}
			}
		}
	}
	if plan.ID == "ruri-cave" && e.floor == 3400 {
		return activities.Step{Task: "从奇喀喀村北门前往东方小屋",
			Target: activities.Route{Floor: 3400, At: activities.Point{60, 40}, To: 200, Action: "walk"}}
	}
	if (plan.ID == "ruri-cave" || plan.ID == "hekisei-cave") && w.playerAtCaveDeparture(e) && e.floor != 3400 {
		target := activities.Route{Floor: e.floor, To: 3400, Action: caveDepartureFeather}
		if _, item := w.playerHeldFeather(e, 3400); item == nil {
			return activities.Step{Target: target, Blocked: "请先准备前往奇喀喀村的精灵羽毛", Lack: &activities.ContractItem{Name: "feather:3400"}}
		}
		return w.protectPlayerQuestFeather(e, activities.Step{Task: "使用背包里的羽毛前往奇喀喀村",
			Target: target})
	}
	return activities.Step{Blocked: w.playerAssistUnavailable(e, plan)}
}

// Both the catalog and a paused task use this reminder. Buying a ticket
// and spending it restores the original free space, not an extra slot.
func (w *World) ruriTravelSpaceAdvice(e *entity, id string) string {
	if id == caveCampaignID {
		if p, ok := w.nextCaveCampaignPlan(e); !ok || p.ID != "ruri-cave" {
			return ""
		}
	}
	k := w.questKnowledgeFor(e, id)
	if k == nil || k.Phase != "accept" || k.Caves == nil || k.Caves.Action != caveDepartureFeather || k.Caves.DepartureFreesSlot || k.FreeBag >= k.NeedFree {
		return ""
	}
	return fmt.Sprintf("琉璃脚本为领取项链和日记需预留 %d 格背包空位，当前 %d 格。请在到村接任务前整理背包。", k.NeedFree, k.FreeBag)
}
