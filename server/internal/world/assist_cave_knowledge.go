package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
)

// The old player glossary substitutes 漆黑 for 琉璃. Follow the actual
// campaign and transNeedEvents. A single quest never redirects to a sibling.
type caveKnowledge struct {
	CounterReference   string            `json:"counterReference,omitempty"`
	Remaining          []string          `json:"remaining"`
	Action             string            `json:"action,omitempty"`
	Blocked            bool              `json:"blocked"`
	Feathers           []caveFeatherFact `json:"feathers,omitempty"`
	DepartureFreesSlot bool              `json:"departureFreesSlot,omitempty"`
	StackedDeparture   bool              `json:"stackedDeparture,omitempty"`
}
type caveFeatherFact struct {
	Floor   int    `json:"floor"`
	Village string `json:"village"`
	Have    int    `json:"have"`
	Need    int    `json:"need"`
}

func (w *World) assistQuestKnowledge(e *entity, t *playerAssistTask) *questKnowledge {
	if k := w.southWalkKnowledge(e, t.start.ID); k != nil {
		return k
	}
	if k := w.giiruRunningKnowledge(e, t); k != nil {
		return k
	}
	if skyWalk(t.start.ID) || sealWalk(t.start.ID) || t.start.ID == sotApproach || abuVisitWalk(t.start.ID) || wellWalk(t.start.ID) {
		return w.questKnowledgeFor(e, t.start.ID)
	}
	if id := t.sceneryGuide(); id != "" {
		return w.sceneryKnowledge(e, id)
	}
	if id := t.shinzoGuide(); id != "" {
		return w.questKnowledgeFor(e, id)
	}
	if t.mine != nil {
		return w.questKnowledgeFor(e, mineID)
	}
	if t.start.ID == cedarID && e.inv != nil {
		return w.cedarKnowledge(e, t)
	}
	if t.jan != nil {
		return w.janKnowledge(e, t)
	}
	if t.ranch != nil {
		return w.ranchKnowledge(e, t)
	}
	if t.rebirth != nil {
		k := w.questKnowledgeFor(e, darkChainID)
		// The player chain stops for guardians before checking eligibility.
		// Keep the immediate stop separate from the king's prerequisites.
		if t.rebirth.chain && e.aiActor == nil && k != nil && k.Dark != nil {
			k.Dark.GuardianStop = guardianStop(e)
		}
		return k
	}
	if t.caveCampaign {
		return w.questKnowledgeFor(e, caveCampaignID)
	}
	if t.heroCampaign && heroGuidePlan(t.plan.ID) {
		plan, ok := w.nextHeroCampaignPlan(e)
		if !ok || plan.ID != t.plan.ID {
			return nil
		}
		return w.activityPlanKnowledge(e, plan)
	}
	return w.questKnowledgeFor(e, t.plan.ID)
}

func (w *World) caveKnowledgeFor(e *entity, p activities.Plan) *questKnowledge {
	c := &caveKnowledge{Remaining: []string{}}
	for _, child := range caveCampaignPlans {
		if !w.nativeActivityComplete(e, child) {
			c.Remaining = append(c.Remaining, child.Title)
		}
	}
	k := &questKnowledge{Quest: caveCampaignTitle, Level: e.char.Level, FreeBag: w.freeBagSlots(e), Caves: c}
	campaign := p.ID == ""
	if campaign {
		p, _ = w.nextCaveCampaignPlan(e)
	}
	if p.ID == "" {
		k.Phase, k.Next = "done", "四洞已完成，核对漆黑洞穴的入洞条件"
		return k
	}
	k.Quest, k.RequiredLevel = p.Title, p.Level
	if w.nativeActivityComplete(e, p) {
		k.Phase, k.Next = "done", p.Title+"已完成"
		return k
	}
	k.Phase = "prepare"
	c.Blocked = true
	if reason := w.genouDepartureBlock(e, p); reason != "" {
		k.Next = reason
		return k
	}
	switch {
	case !e.eventDone(4):
		k.Next = "先完成成人礼"
	case !e.eventNow(p.Event) && !p.EntryReady(e.eventDone) && p.ID == "hekisei-cave":
		k.Next = "碧青接取前还需完成玄黄、琉璃、深红中的任意一洞"
	case e.party != nil:
		k.Next = "先单独行动"
	case e.char.Level < p.Level:
		k.Next = fmt.Sprintf("%s脚本需要 %d 级", p.Title, p.Level)
	default:
		var step activities.Step
		if campaign {
			for _, child := range caveCampaignPlans {
				if !w.nativeActivityComplete(e, child) && e.char.Level < child.Level {
					k.Next = fmt.Sprintf("连做中的%s需要 %d 级", child.Title, child.Level)
					return k
				}
			}
			step = w.playerCaveCampaignStep(e, p)
		} else if isResident(e) {
			step, _ = w.residentActivityStep(e, p)
		} else {
			step, _ = w.playerActivityStep(e, p)
		}
		// The campaign fallback can describe only the missing ticket, with
		// the route retained for retries but no executable task title.
		if step.Task == "" && step.Lack != nil && step.Lack.Name == "feather:3400" {
			step.Task = "准备前往奇喀喀村的精灵羽毛"
			step.Phase = "travel"
		}
		if step.Task == "" {
			// The resident's first flight is priced by residentQuestTravelQuote
			// before the native route starts. Report supplies only, without
			// advertising a runnable step or authorizing a purchase.
			if !campaign && isResident(e) && p.ID == "genou-cave" && e.floor == fishingVillage &&
				w.playerCaveCanDepart(e, p) && !e.eventNow(p.RepeatTripAfter) {
				k.Next = "首程备 2 枚卡坦羽毛，出发前核对记录点和路费"
				if residentHasFreight(e) || w.automaticWarpBlocked(e) || w.questFeatherWouldDiscardItems(e) {
					k.Next = "飞行受限，先核对货物和任务物品，勿重复补票"
					return k
				}
				want := caveEntryFeather(p, step, p.StartFeather)
				have := w.residentQuestFeatherCount(e, want.Name)
				c.Feathers = []caveFeatherFact{{p.StartFeather, w.assistFloorName(p.StartFeather), have, 2}}
				if have < 2 {
					if why := w.genouPaidRetryBlock(e); why != "" {
						c.Blocked, k.Next = true, why
					}
				}
				return k
			}
			k.Next = "核对当前地图和任务入口"
			return k
		}
		k.Phase, k.Next = step.Phase, step.Task
		c.Action, c.Blocked = step.Target.Action, step.Blocked != ""
		if k.Phase == "" {
			k.Phase = "travel"
		}
		k.PastExchange = w.observedQuestExchange(p, step)
		for _, s := range p.Stage {
			if s.Title == step.Task && learnedStagePhase(p, s, step.Phase) == step.Phase {
				k.NeedFree = s.FreeBag
				break
			}
		}
		if c.Action == caveDepartureFeather && step.Phase == "accept" {
			for _, s := range p.Stage {
				if s.Phase == "accept" {
					k.NeedFree = s.FreeBag
					break
				}
			}
		}
		if step.BagNeed > 0 {
			k.NeedFree = step.BagNeed
		}
		flying := (c.Action == "feather" || c.Action == caveDepartureFeather) && step.Target.To > 0
		if flying && (residentHasFreight(e) || w.automaticWarpBlocked(e) || w.questFeatherWouldDiscardItems(e)) {
			c.Blocked = true
			k.Next = "飞行受限，先核对货物和任务物品，勿重复补票"
			return k
		}
		var floors []int
		if step.Phase == "accept" {
			floors = slices.Clone(p.EntryFeathers)
		}
		if flying && !slices.Contains(floors, step.Target.To) {
			floors = append(floors, step.Target.To)
		}
		for _, floor := range floors {
			want := caveEntryFeather(p, step, floor)
			need := want.Need()
			if flying && floor == p.StartFeather && p.RepeatTripAfter > 0 && !e.eventNow(p.RepeatTripAfter) && !e.eventDone(p.RepeatTripAfter) && !e.eventNow(p.Event) {
				need = 2
			}
			if step.Lack != nil && step.Lack.Name == want.Name {
				need = max(need, step.Lack.Need())
			}
			have := w.contractItemCount(e, want)
			c.Feathers = append(c.Feathers, caveFeatherFact{floor, w.assistFloorName(floor), have, need})
			if p.ID == "hekisei-cave" && step.Phase == "accept" && floor == 5000 && have < need {
				c.CounterReference = fordCaveReference()
			}
		}
		c.StackedDeparture = w.hekiseiStackShortfall(e, p, step)
		if flying && (p.ID == "hekisei-cave" || p.ID == "ruri-cave") && step.Phase == "accept" && step.Target.To == p.StartFeather && k.FreeBag == 1 && step.Blocked == "" {
			_, ticket := w.playerHeldFeather(e, step.Target.To)
			c.DepartureFreesSlot = ticket != nil && ticket.count() == 1
		}
	}
	return k
}

func (k questKnowledge) caveSummary() string {
	c := k.Caves
	parts := []string{k.Quest + " · " + k.Next}
	var missing []string
	for _, f := range c.Feathers {
		if f.Have < f.Need {
			missing = append(missing, fmt.Sprintf("%s（地图 %d）%d 张", f.Village, f.Floor, f.Need-f.Have))
		}
	}
	if len(missing) > 0 {
		parts = append(parts, "还缺羽毛 "+strings.Join(missing, "、")+"，单人或集体均可")
	}
	if c.CounterReference != "" {
		parts = append(parts, strings.TrimSuffix(c.CounterReference, "。"))
	}
	if c.StackedDeparture {
		parts = append(parts, hekiseiStackAdvice)
	} else if c.DepartureFreesSlot {
		parts = append(parts, "飞行会腾出一格，到村后请为脚本预留两格空位")
	} else if k.FreeBag < k.NeedFree {
		parts = append(parts, fmt.Sprintf("该步骤需 %d 格背包空位，当前 %d 格", k.NeedFree, k.FreeBag))
	}
	return strings.Join(parts, "。")
}

// Model context is richer than the state needed to resume a task.
// Ignore excess inventory and new historical evidence, never a stage,
// unmet requirement, changed route, stack hazard or live quote. Copy before
// normalizing because the model may still be reading the original snapshot.
func (k *questKnowledge) forRecheck() *questKnowledge {
	if k == nil {
		return nil
	}
	snapshot := *k
	snapshot.PastExchange = false
	snapshot.FreeBag = min(k.FreeBag, k.NeedFree)
	if k.Caves != nil {
		c := *k.Caves
		c.Feathers = slices.Clone(c.Feathers)
		for i, f := range c.Feathers {
			c.Feathers[i].Have = min(f.Have, f.Need)
		}
		snapshot.Caves = &c
	}
	return &snapshot
}
