package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	heroCampaignID    = "quest:hero-island-campaign"
	heroCampaignTitle = "英雄岛连做 · 四圣石与金虎"
)

var heroCampaignBlessing = activities.Plan{
	ID: "hero-campaign-blessing", Title: "龙王的守护", CompletionItem: 18544,
	Stage: []activities.Stage{{
		Title: "趁仍在龙王房间，领取炼制炎石所需的守护", DialogueType: "message", DialogueEvent: -1, FreeBag: 2,
		Require: activities.Requirement{Finished: 63},
		Target:  activities.Route{Floor: 5511, At: activities.Point{17, 12}, Action: "exchange", NPC: "poru/boy04"},
	}},
}

func heroCampaignStoneRecovery(item, event, floor int, at activities.Point, npc, title string) activities.Plan {
	water, _ := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
	handoff, _ := playerAssistPlan(playerQuestPrefix + heroFourStonesPlan)
	return activities.Plan{
		ID: fmt.Sprintf("hero-campaign-reclaim-%d", item), Title: title, CompletionItem: item, EscapeWild: true,
		Stage: []activities.Stage{{
			Title: title, DialogueType: "message", DialogueEvent: -1, FreeBag: 1,
			Require: activities.Requirement{Active: 64, Finished: event, MissingItem: item},
			Target:  activities.Route{Floor: floor, At: at, Action: "exchange", NPC: npc},
		}},
		Travel: slices.Concat(water.Travel, handoff.Travel),
	}
}

func (w *World) nextHeroCampaignPlan(e *entity) (activities.Plan, bool) {
	plan, ok := w.nextHeroCampaignStage(e)
	if !ok || plan.ID == "hero-shell" || plan.ID == "hero-island-entry" {
		return plan, ok
	}
	if _, here := w.playerActivityStep(e, plan); here {
		return plan, true
	}
	// After a disconnect the character logs in at its record point, often a
	// village house far from Hero Island (#660, owner report 12-12). The
	// quest in progress has no route from there; the island entry's native
	// way back (house door, village feather to Samugir) leads to the place
	// where the quest's own travel starts again.
	entry, _ := playerAssistPlan("quest:hero-island-entry")
	plan.Travel = slices.Concat(plan.Travel, entry.Travel)
	return plan, true
}

func (w *World) nextHeroCampaignStage(e *entity) (activities.Plan, bool) {
	switch {
	case e.eventDone(64):
		return activities.Plan{}, false
	case !e.eventDone(63) && !w.hasItem(e, 2414):
		return playerAssistPlan("quest:hero-shell")
	case !e.eventDone(63) && e.floor != 500 && (e.floor < 5500 || e.floor > 5543):
		return playerAssistPlan("quest:hero-island-entry")
	case !e.eventDone(63):
		return playerAssistPlan(playerQuestPrefix + heroIslandRescuePlan)
	case e.floor == 5511 && !w.hasItem(e, 18558) && !w.hasItem(e, 18544) && !w.hasItem(e, 18561) && !w.hasItem(e, 18562):
		return heroCampaignBlessing, true
	case !e.eventDone(56):
		return playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
	case e.eventDone(55) && !w.hasItem(e, 18556):
		return heroCampaignStoneRecovery(18556, 55, 5532, activities.Point{31, 13}, "poru/team01", "向泰坦队长补领岩之圣石"), true
	case !w.hasItem(e, 18557):
		return heroCampaignStoneRecovery(18557, 56, 5537, activities.Point{4, 5}, "poru/team02", "向米兰达补领涛之圣石"), true
	case !w.hasItem(e, 18559):
		return playerAssistPlan(playerQuestPrefix + heroWindStonePlan)
	case !w.hasItem(e, 18558):
		return playerAssistPlan(playerQuestPrefix + heroFireStonePlan)
	default:
		return playerAssistPlan(playerQuestPrefix + heroFourStonesPlan)
	}
}

func (w *World) playerHeroCampaignStep(e *entity, plan activities.Plan) activities.Step {
	if step, ok := w.playerActivityStep(e, plan); ok {
		return step
	}
	return activities.Step{Blocked: w.playerAssistUnavailable(e, plan)}
}

// heroCampaignProgress describes how far the campaign is, or "" before it
// starts. A campaign with progress stays on the panel while a step is
// blocked, with the reason and what is needed to continue (#660).
func heroCampaignProgress(w *World, e *entity) string {
	if !e.eventDone(63) && !e.eventNow(63) {
		return ""
	}
	stones := 0
	for _, item := range []int{18556, 18557, 18558, 18559} {
		if w.hasItem(e, item) {
			stones++
		}
	}
	if !e.eventDone(63) {
		return "已接下英雄岛前传"
	}
	return fmt.Sprintf("已完成英雄岛前传，四圣石已有 %d 颗", stones)
}

func (w *World) heroCampaignFareQuote(e *entity) int {
	handoff, _ := playerAssistPlan(playerQuestPrefix + heroFourStonesPlan)
	if w.hasItem(e, 18558) {
		return w.playerAssistQuestGoldQuote(e, handoff)
	}
	fire, _ := playerAssistPlan(playerQuestPrefix + heroFireStonePlan)
	return w.playerAssistQuestGoldQuote(e, fire) + w.activityVehicleFare(handoff, 5543)
}

func (w *World) playerHeroCampaignEntry(e *entity) proto.AssistScript {
	entry := proto.AssistScript{ID: heroCampaignID, Title: heroCampaignTitle, Category: "任务", Native: true}
	plan, ok := w.nextHeroCampaignPlan(e)
	if !ok {
		entry.Reason = "这个角色已完成四圣石委托"
		return entry
	}
	step := w.playerHeroCampaignStep(e, plan)
	entry.Reason = step.Blocked
	entry.Progress = heroCampaignProgress(w, e)
	entry.Purpose = plan.Title
	if step.Task != "" {
		entry.Purpose += " · " + step.Task
	}
	var pending []string
	if !e.eventDone(63) {
		if !w.hasItem(e, 2414) {
			pending = append(pending, "hero-shell")
		}
		if e.floor != 500 && (e.floor < 5500 || e.floor > 5543) {
			pending = append(pending, "hero-island-entry")
		}
		pending = append(pending, heroIslandRescuePlan)
	}
	if !e.eventDone(56) {
		pending = append(pending, heroWaterStonePlan)
	}
	if e.eventDone(56) && e.eventDone(55) && !w.hasItem(e, 18556) {
		entry.Steps = append(entry.Steps, "补领遗失的岩之圣石")
	}
	if e.eventDone(56) && !w.hasItem(e, 18557) {
		entry.Steps = append(entry.Steps, "补领遗失的涛之圣石")
	}
	if !w.hasItem(e, 18559) {
		pending = append(pending, heroWindStonePlan)
	}
	if !w.hasItem(e, 18558) {
		pending = append(pending, heroFireStonePlan)
	}
	pending = append(pending, heroFourStonesPlan)
	for _, id := range pending {
		child, _ := playerAssistPlan(playerQuestPrefix + id)
		entry.Steps = append(entry.Steps, child.Title)
		entry.ConfirmPet = entry.ConfirmPet || playerAssistNeedsPetConfirmation(e, child)
		for _, item := range w.playerAssistSpendItems(e, child) {
			if !slices.Contains(entry.MaterialIDs, item) {
				entry.MaterialIDs = append(entry.MaterialIDs, item)
			}
		}
		if id == heroWaterStonePlan {
			entry.GoldBudget += w.heroWaterStoneGoldQuote(e, child)
		}
	}
	fare := w.heroCampaignFareQuote(e)
	entry.GoldBudget += fare
	if !w.hasItem(e, 18558) || fare > 0 || step.Target.Action == "feather" ||
		slices.Contains(pending, heroWaterStonePlan) || slices.Contains(pending, heroWindStonePlan) {
		entry.Ticket = "任务段所需的精灵羽毛"
	}
	for _, itemID := range entry.MaterialIDs {
		if def := w.game.Items[itemID]; def != nil {
			entry.Materials = append(entry.Materials, def.Name)
		} else {
			entry.Materials = append(entry.Materials, fmt.Sprintf("道具 %d", itemID))
		}
	}
	return entry
}
