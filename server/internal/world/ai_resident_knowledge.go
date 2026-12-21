package world

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"
)

type residentScriptEvidence struct {
	Signature, Author string
	Until             time.Time
	Confirmed         bool
}

func (w *World) readResidentScriptEvidence(key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	roster := w.aiActors
	raw, err := w.db.GetKV(ctx, key)
	if err != nil {
		return err
	}
	entries := make(map[string]residentScriptEvidence)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return err
		}
	}
	roster.evidenceKey, roster.scriptEvidence = key, entries
	return nil
}

func (w *World) shareResidentScriptFailure(e *entity, run *residentScriptRun, reason string) {
	roster, now := w.aiActors, w.now()
	if roster.evidenceKey == "" || run.entryID == "" {
		return
	}
	key := fmt.Sprintf("%s:%d", run.entryID, run.entryFloor)
	location := fmt.Sprintf("%d:%d:%d", e.floor, e.x, e.y)
	switch {
	case strings.HasPrefix(reason, "等待 waitdlg"), reason == "指定位置没有原生地图入口",
		reason == "NPC 回应与脚本预期不符":
	case reason == "等待条件或地图没有原生对应项", reason == "尚未映射的辅助工具设置",
		reason == "该条件缺少已核对的本服含义", reason == "目标坐标不在当前地图上",
		strings.HasSuffix(reason, "需要原生动作映射"):
		location = fmt.Sprint(e.floor)
	default:
		return
	}
	signature := fmt.Sprintf("%s:%d:%s:%s", run.script.ID, run.script.Line(run.pc), location, reason)
	old := roster.scriptEvidence[key]
	if now.Before(old.Until) {
		if old.Confirmed || old.Signature != signature || old.Author == e.aiActor.key {
			return
		}
		old.Confirmed, old.Until = true, now.Add(30*time.Minute)
		w.recordAIProfile(e.aiActor, "公开复测", "另一位居民在相同脚本步骤遇到同样问题，暂缓自动试跑")
	} else {
		old = residentScriptEvidence{Signature: signature, Author: e.aiActor.key, Until: now.Add(20 * time.Minute)}
	}
	for entry, ev := range roster.scriptEvidence {
		if !now.Before(ev.Until) {
			delete(roster.scriptEvidence, entry)
		}
	}
	roster.scriptEvidence[key] = old
	if old.Confirmed {
		w.awardResidentKnowledge(e, "卡点:"+key+":"+signature, "复现了已分享的脚本卡点", 4)
	}
	snapshot, storeKey := maps.Clone(roster.scriptEvidence), roster.evidenceKey
	w.enqueue(storeKey, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		data, err := json.Marshal(snapshot)
		if err == nil {
			err = w.db.PutKV(ctx, storeKey, string(data))
		}
		if err != nil {
			w.log.Warn("保存居民脚本经验失败", "error", err)
		}
	})
}

func (w *World) residentScriptOnHold(id string, floor int) bool {
	if len(w.aiActors.scriptEvidence) == 0 {
		return false
	}
	ev := w.aiActors.scriptEvidence[fmt.Sprintf("%s:%d", id, floor)]
	return ev.Confirmed && w.now().Before(ev.Until)
}

type residentPracticeReport struct {
	Author string
	Sample residentTrainingSample
}

func (s residentTrainingSample) shareablePractice() bool {
	return s.Shared && s.Spot != nil && s.Base != nil && s.Base.Pace > 0 && s.Base.XPPerMinute > 0 && s.Base.Score > 0
}

func comparableResidentPractice(a, b residentTrainingSample) bool {
	if a.Base == nil || !b.shareablePractice() || a.Base.Pace != b.Base.Pace {
		return false
	}
	if a.Spot != nil && b.Spot != nil && (a.Spot.Fast != b.Spot.Fast || a.Spot.PartySize != b.Spot.PartySize) {
		return false
	}
	return abs(a.Level-b.Level) < 3 && a.Team == b.Team && a.MaxHP > 0 && b.MaxHP > 0 &&
		max(a.MaxHP, b.MaxHP)*2 <= min(a.MaxHP, b.MaxHP)*3
}

func (w *World) awardResidentKnowledge(e *entity, key, detail string, points int) {
	w.awardResidentKnowledgeWithPeer(e, key, detail, "", points)
}

func (w *World) awardResidentKnowledgeWithPeer(e *entity, key, detail, peer string, points int) {
	if w.awardResidentMilestone(e, "knowledge:"+key, points) {
		event := "知识贡献"
		if peer != "" {
			event = "练级复测"
		}
		if w.RecordAIHistory {
			p := e.aiActor
			p.history = appendAIMilestone(p.history, aiActorMilestone{At: w.now().Unix(), Kind: event,
				Text: fmt.Sprintf("%s · +%d 分", detail, points), Peer: peer, Points: points})
		}
		w.saveAIActor(e)
	}
}

func (w *World) shareResidentPractice(e *entity, area int, sample residentTrainingSample) {
	if !sample.shareablePractice() {
		return
	}
	// Key by the floor the sample was measured on: a window can settle
	// after the resident has left it (#525).
	floor := sample.Floor
	if floor == 0 {
		floor = e.floor
	}
	key := [2]int{floor, area}
	reports := w.aiActors.practiceReports[key]
	now := w.now()
	text := w.residentPracticeMessage(sample)
	r := e.aiActor.resident
	if text != "" && !now.Before(r.nextPracticeShare) {
		r.nextPracticeShare = now.Add(12 * time.Minute)
		w.recordResidentMessage(e, nil, "练级分享", text)
		if !now.Before(w.aiActors.nextPublicResidentChat) && !now.Before(e.muteUntil) {
			w.aiActors.nextPublicResidentChat = now.Add(75 * time.Second)
			w.chatLocked(e.id, "near", text, 0, 4)
		}
	}
	for _, report := range reports {
		if report.Author == e.aiActor.key || report.Sample.Spot == nil || sample.Spot == nil ||
			!now.Before(report.Sample.Until) || !comparableResidentPractice(sample, report.Sample) ||
			min(sample.Base.Score, report.Sample.Base.Score)*2 < max(sample.Base.Score, report.Sample.Base.Score) {
			continue
		}
		receipt := fmt.Sprintf("练级:%d:%d:%t", floor, area, sample.Team)
		if !w.aiActors.verifiedPractice[receipt] {
			for _, author := range w.aiActors.profiles {
				if author.key == report.Author && author.entity != nil {
					w.aiActors.verifiedPractice[receipt] = true
					w.awardResidentKnowledgeWithPeer(author.entity, receipt, "练级分享获复测｜"+text, e.name, 8)
					w.awardResidentKnowledgeWithPeer(e, receipt, "复测了"+author.entity.name+"的练级分享｜"+text, author.entity.name, 3)
					break
				}
			}
		}
		break
	}
	w.aiActors.rememberPracticeReport(key, residentPracticeReport{e.aiActor.key, sample})
}

func (roster *aiActorRoster) rememberPracticeReport(key [2]int, sample residentPracticeReport) {
	reports := roster.practiceReports[key]
	for i, report := range reports {
		if report.Author == sample.Author {
			reports[i] = sample
			return
		}
	}
	if len(reports) >= 8 {
		reports = reports[1:]
	}
	roster.practiceReports[key] = append(reports, sample)
}

func (w *World) residentPracticeAdvice(e *entity, area int) (float64, bool) {
	var total float64
	count, now := 0, w.now()
	current := w.residentPracticeConditions(e)
	for _, report := range w.aiActors.practiceReports[[2]int{e.floor, area}] {
		if report.Author != e.aiActor.key && now.Before(report.Sample.Until) && comparableResidentPractice(current, report.Sample) {
			total += report.Sample.Base.Score
			count++
		}
	}
	return total / float64(max(1, count)), count > 0
}

func (w *World) residentPracticeConditions(e *entity) residentTrainingSample {
	hp, _ := w.maxHPMP(e)
	size := 1
	if e.isLeader() {
		size = len(w.battleMembers(e))
	}
	pace := w.residentIdleSpeed(w.now())
	return residentTrainingSample{Level: e.char.Level, Team: size > 1, MaxHP: hp, Base: &residentPracticeBase{Pace: pace},
		Spot: &residentPracticeSpot{PartySize: size, Fast: pace > 1}}
}
