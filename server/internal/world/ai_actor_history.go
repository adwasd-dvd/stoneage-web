package world

import (
	"fmt"
	"strings"

	"sa/server/internal/store"
)

const aiHistoryLimit = 80
const aiHistoryOpening = 4

type aiActorMilestone struct {
	Seq         int    `json:"seq,omitempty"`
	At          int64  `json:"at,omitempty"`
	Kind        string `json:"kind"`
	Text        string `json:"text"`
	Peer        string `json:"peer,omitempty"`
	Points      int    `json:"points,omitempty"`
	GoldDelta   int    `json:"goldDelta,omitempty"`
	GoldBalance *int   `json:"goldBalance,omitempty"`
	// Wait marks a wait-cap escalation for the dashboard and forum (#523).
	Wait *residentWaitMarker `json:"wait,omitempty"`
	// Decision marks a training decision or its measured outcome (#523, #530).
	Decision *residentDecisionMarker `json:"decision,omitempty"`
}

func (e *entity) noteResidentGold(reason string) {
	if e.aiActor != nil && e.aiActor.resident != nil {
		e.residentGoldReason = reason
	}
}

func (w *World) observeResidentGold(e *entity, before, after int) {
	if !w.RecordAIHistory || e.aiActor.resident == nil || before == after {
		return
	}
	reason := e.residentGoldReason
	if reason == "" {
		reason = "未标注的游戏收支"
	}
	p := e.aiActor
	p.history = appendAIMilestone(p.history, aiActorMilestone{
		At: w.now().Unix(), Kind: "石币流水", Text: reason, GoldDelta: after - before, GoldBalance: &after,
	})
}

func appendAIMilestone(history []aiActorMilestone, event aiActorMilestone) []aiActorMilestone {
	event.Seq = 1
	if len(history) > 0 {
		event.Seq = history[len(history)-1].Seq + 1
	}
	if len(history) >= aiHistoryLimit {
		// Keep the beginning of the record, including documented pet origins.
		history = append(history[:aiHistoryOpening], history[len(history)-aiHistoryLimit+aiHistoryOpening+1:]...)
	}
	return append(history, event)
}

// Keep the most recent state notification even if trading fills the
// history ring. Ordinary records, including identical sales, bypass this.
const aiHistoryRepeatWindow = 10 * 60 // seconds

type aiStateLine struct {
	at         int64
	kind, text string
}

func (s aiStateLine) repeats(at int64, kind, text string) bool {
	return s.kind == kind && s.text == text && at >= s.at && at-s.at <= aiHistoryRepeatWindow
}

func (w *World) recordAIProfile(p *aiActorProfile, kind, text string) {
	if p != nil && w.RecordAIHistory {
		p.history = appendAIMilestone(p.history, aiActorMilestone{At: w.now().Unix(), Kind: kind, Text: text})
	}
}

// recordAIProfileState records a repeated state line, such as the gate
// layover's return to the village, once per aiHistoryRepeatWindow (#647).
func (w *World) recordAIProfileState(p *aiActorProfile, kind, text string) {
	if p == nil || !w.RecordAIHistory {
		return
	}
	now := w.now().Unix()
	if p.lastStateLine.repeats(now, kind, text) {
		return
	}
	// On reload the saved history may still contain the previous notice.
	for i := len(p.history) - 1; i >= 0; i-- {
		h := &p.history[i]
		if now-h.At > aiHistoryRepeatWindow {
			break
		}
		if h.Kind == kind && h.Text == text && h.At <= now && h.Peer == "" && h.Points == 0 && h.Wait == nil && h.Decision == nil {
			p.lastStateLine = aiStateLine{h.At, kind, text}
			return
		}
	}
	p.lastStateLine = aiStateLine{now, kind, text}
	w.recordAIProfile(p, kind, text)
}

func (w *World) backfillAIProfile(p *aiActorProfile, bag *petBag) {
	// Migration for a verified legacy preset. An unknown acquisition date stays absent.
	if strings.HasSuffix(p.key, ":samugir-maple") && p.petCareInitialized {
		for _, pet := range bag.Pets {
			if pet != nil && pet.Owner == p.char.ID && pet.EnemyID == 310 && pet.Name == "金格萨贝鲁" {
				p.history = appendAIMilestone(p.history, aiActorMilestone{Kind: "旧版初始配置",
					Text: "金格萨贝鲁（金虎）由旧版居民初始化发放，作为测试骑宠。"})
				break
			}
		}
	}
	var pets []string
	for _, pet := range bag.Pets {
		if pet != nil {
			pets = append(pets, pet.displayName())
		}
	}
	text := fmt.Sprintf("开始记录履历 · Lv.%d · %d 转", p.char.Level, p.char.Trans)
	if len(pets) > 0 {
		text += " · 原存档宠物：" + strings.Join(pets, "、")
	}
	w.recordAIProfile(p, "存档基线", text)
}

func (w *World) observeAIProgress(e *entity, before, after store.Character) {
	if after.Trans > before.Trans {
		w.recordAIProfile(e.aiActor, "转生", fmt.Sprintf("Lv.%d 完成第 %d 次转生 · 回到 Lv.%d，等六转满级核算用时与点数",
			before.Level, after.Trans, after.Level))
	} else if after.Level > before.Level {
		w.recordAIProfile(e.aiActor, "升级", fmt.Sprintf("Lv.%d → Lv.%d", before.Level, after.Level))
	}
	if after.EndEvents != before.EndEvents && before.Trans == after.Trans {
		old := *e
		old.char = before
		seen := make(map[int]bool)
		for _, quest := range w.game.Quests {
			if quest.State == "已完成" && !seen[quest.ID] && w.passCheck(e, quest.Rule) && !w.passCheck(&old, quest.Rule) {
				text := "完成 " + quest.Name
				points := residentQuestMilestonePoints(quest.ID)
				if w.awardResidentMilestone(e, fmt.Sprintf("quest:%d", quest.ID), points) {
					text += fmt.Sprintf(" · 首次完成 +%d 分", points)
				}
				w.recordAIProfile(e.aiActor, "任务", text)
				seen[quest.ID] = true
			}
		}
	}
}

func residentQuestMilestonePoints(id int) int {
	if id == 4 || id == 17 {
		return 25
	}
	return 15
}
