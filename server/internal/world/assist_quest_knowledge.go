package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
)

// Public stage facts only. Never send a learned trace, author, NPC dialogue
// or a ledger title. A prior exchange is evidence, not current permission.
type questKnowledge struct {
	Dark          *darkKnowledge `json:"dark,omitempty"`
	Caves         *caveKnowledge `json:"caves,omitempty"`
	Quest         string         `json:"quest"`
	Phase         string         `json:"phase"`
	Next          string         `json:"next"`
	Level         int            `json:"level"`
	RequiredLevel int            `json:"requiredLevel"`
	FreeBag       int            `json:"freeBag"`
	NeedFree      int            `json:"requiredFreeBag"`
	Jade          int            `json:"ritualJade"`
	Need          int            `json:"requiredJade"`
	PastExchange  bool           `json:"observedSameStageExchange,omitempty"`
}

// 居民脚本攻略 §成人礼, flows.json and jaruga/event/event04_{1,2}.
// The messenger requires NOWEV=4 AND no jade, not merely fewer than 15.
func (w *World) questKnowledgeFor(e *entity, id string) *questKnowledge {
	if e.inv == nil {
		return nil
	}
	name := strings.TrimPrefix(id, playerQuestPrefix)
	if darkKnowledgeID(name) {
		return w.darkKnowledgeFor(e)
	}
	if name != "adult-rite" {
		if id == caveCampaignID {
			return w.caveKnowledgeFor(e, activities.Plan{})
		}
		for _, p := range caveCampaignPlans {
			if name == p.ID {
				return w.caveKnowledgeFor(e, p)
			}
		}
		return nil
	}
	p, ok := playerAssistPlan(playerQuestPrefix + "adult-rite")
	if !ok {
		return nil
	}
	k := &questKnowledge{Quest: p.Title, Level: e.char.Level, RequiredLevel: p.Level, FreeBag: w.freeBagSlots(e), Jade: w.exBagEntries(e, p.Item), Need: p.Quantity}
	switch {
	case e.eventDone(p.Event):
		k.Phase, k.Next = "done", "已完成，核对四大精灵洞窟进度"
		return k
	case k.Jade > 0 && !e.eventNow(p.Event):
		k.Phase, k.Next = "unconfirmed", "已有仪玉但缺少成人礼接取记录，保留仪玉并核对任务进度"
		return k
	case k.Jade >= p.Quantity:
		k.Phase = "submit"
	case k.Jade > 0:
		k.Phase, k.Next = "partial", "仪玉不足且使者不能重复发放，保留仪玉并交回核对"
		return k
	case !e.eventNow(p.Event):
		k.Phase = "accept"
	default:
		k.Phase = "collect"
	}
	for _, s := range p.Stage {
		if s.Phase != k.Phase {
			continue
		}
		k.Next, k.NeedFree = s.Title, s.FreeBag
		k.PastExchange = w.observedQuestExchange(p, activities.Step{Phase: s.Phase, Task: s.Title, Target: s.Target})
		return k
	}
	return nil
}

func (w *World) observedQuestExchange(p activities.Plan, step activities.Step) bool {
	ref, ok := learnedActivityForStep(p, step)
	if !ok {
		return false
	}
	for _, r := range w.learnedJourneys {
		if r.Activity != nil && !r.Guard && *r.Activity == ref {
			return true
		}
		for _, leg := range r.Workflow {
			if leg.Action == ref {
				return true
			}
		}
	}
	return false
}

// Imported multi-command scripts have no activityID. Only bind reviewed
// quest entries, never a title or destination.
// These aliases supply context only and must not select an execution plan.
func importedQuestGuide(id string) string {
	switch id {
	case "assa-2a151398db0c", "assa-16f84ffaed51":
		return caveCampaignID
	case "assa-b56fcaf57f55": // Wind harp, events 41 and 42
		return "genou-cave"
	case "assa-32f1609ed750":
		return darkChainID
	case "assa-114cadd8aeaf":
		return "ruri-cave"
	case "assa-d0e242f3bb75":
		return "shinku-cave"
	case "assa-77ca1d09d63c", "assa-3143e36e1501", "assa-935237e0480d":
		return "hekisei-cave"
	}
	return ""
}

func (run *residentScriptRun) questGuideID() string {
	if run.activityID != "" {
		return run.activityID
	}
	if darkKnowledgeID(run.entryID) {
		return run.entryID
	}
	id := importedQuestGuide(run.entryID)
	if id != caveCampaignID {
		return id
	}
	// A legacy campaign can enter a different cave than the native planner
	// would pick. Keep its innermost reviewed stage across transport calls.
	if guide := campaignFrameGuide(run.script); guide != "" {
		return guide
	}
	for i := len(run.stack) - 1; i >= 0; i-- {
		if guide := campaignFrameGuide(run.stack[i].script); guide != "" {
			return guide
		}
	}
	return id
}

func campaignFrameGuide(p *activities.Script) string {
	if p == nil {
		return ""
	}
	switch p.ID {
	case "assa-1c76024fa10f":
		return "genou-cave"
	case "assa-07330a6304a9":
		return "ruri-cave"
	case "assa-fb7fb4b839f0":
		return "shinku-cave"
	}
	switch id := importedQuestGuide(p.ID); id {
	case "genou-cave", "ruri-cave", "shinku-cave", "hekisei-cave":
		return id
	}
	return ""
}

func (w *World) currentQuestKnowledge(e *entity) *questKnowledge {
	if t := e.assistTask; t != nil && (t.rebirth != nil || t.caveCampaign || t.plan.ID != "") {
		return w.assistQuestKnowledge(e, t)
	}
	r := e.aiActor.resident
	if run := r.script; run != nil {
		if id := run.questGuideID(); id != "" {
			return w.questKnowledgeFor(e, id)
		}
	}
	if l := r.workLedger; w.residentLedgerMode() == residentLedgerOn && l != nil && l.Life == e.char.ID && l.Ended == nil {
		if l.current.Bid.Script == caveCampaignID || darkKnowledgeID(l.current.Bid.Script) {
			return w.questKnowledgeFor(e, l.current.Bid.Script)
		}
		if id := importedQuestGuide(l.current.Bid.Script); id != "" {
			// A finished interpreter can request a new decision before the
			// ledger settles at the end of the tick. Ignore that old bid.
			if current := w.residentCurrentWork(e); current.Key == l.current.Key && current.Bid.Script == l.current.Bid.Script {
				return w.questKnowledgeFor(e, id)
			}
		} else if l.current.Bid.Quest != "" {
			return w.questKnowledgeFor(e, l.current.Bid.Quest)
		}
	}
	if r.script == nil && r.sharedAssist == nil && e.assistTask == nil && e.floor >= 32001 && e.floor <= spiritKingFloor && e.char.Level >= transMinLevel && e.char.Trans < transMax {
		return w.questKnowledgeFor(e, darkChainID)
	}
	if e.floor == adultRiteHall && e.eventNow(4) && !e.eventDone(4) {
		return w.questKnowledgeFor(e, "adult-rite")
	}
	return nil
}

func (k questKnowledge) summary() string {
	if k.Dark != nil {
		return k.Next
	}
	if k.Caves != nil {
		return k.caveSummary()
	}
	if k.Phase == "done" || k.Phase == "partial" || k.Phase == "unconfirmed" {
		return k.Next
	}
	if k.Level < k.RequiredLevel {
		return fmt.Sprintf("%s脚本要求 %d 级，当前 %d 级。", k.Quest, k.RequiredLevel, k.Level)
	}
	if k.FreeBag < k.NeedFree {
		return fmt.Sprintf("%s前需 %d 格背包空位，当前 %d 格，还差 %d 格。", k.Next, k.NeedFree, k.FreeBag, k.NeedFree-k.FreeBag)
	}
	return k.Next + "。"
}
