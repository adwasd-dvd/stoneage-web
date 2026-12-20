package world

import (
	"fmt"
	"strconv"
	"strings"
)

const trainingClinicLimit = 10000

// TrainingFact is shared by the directory, public guide and resident hints.
// Until is the level at which a single stage stops (exclusive).
type TrainingFact struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Level int    `json:"level"`
	Until int    `json:"until"`
}

func trainingStage(i int) TrainingFact {
	stop := trainingTransportStops[i]
	until := 140
	if i+1 < len(trainingTransportStops) {
		until = trainingTransportStops[i+1].level
	}
	text := fmt.Sprintf("从渔村练级传送员出发，地图 %d。到 %d 级停止。", stop.floor, until)
	if stop.event != 0 {
		text += "需已完成成人礼。全自动会跳过未解锁地点，无适级区时暂停。"
	}
	return TrainingFact{fmt.Sprintf("fishing-training-zone-%d", stop.encounter), fmt.Sprintf("%d–%d 级 · %s", stop.level, until-1, stop.name), text, stop.level, until}
}

func fullTraining() TrainingFact {
	return TrainingFact{trainingCampaignID, "渔村传送练级 1–140", "单人从渔村出发，按等级换区，140 级结束。用渔村记录点免费回村，留一枚羽毛备用。可授权回诊，宠物与装备由玩家决定。", 1, 140}
}

func TrainingReferences() []TrainingFact {
	out := []TrainingFact{fullTraining()}
	for i := range trainingTransportStops {
		out = append(out, trainingStage(i))
	}
	return out
}

func (d residentTrainingDestination) campaignFact() TrainingFact {
	if d.stage > 0 {
		return trainingStage(d.stage - 1)
	}
	return fullTraining()
}

func trainingHint(q string) (residentGuideExcerpt, bool) {
	if q == "练级" || q == "自动练级" || q == "练级路线" {
		r := fullTraining()
		return residentGuideExcerpt{Title: r.Title, Text: r.Text}, true
	}
	prefix, rest, ok := strings.Cut(q, "级")
	if !ok || rest != "去哪练级" && rest != "在哪里练级" && rest != "练级" && rest != "去哪练" {
		return residentGuideExcerpt{}, false
	}
	level, err := strconv.Atoi(prefix)
	if err == nil {
		for i := range trainingTransportStops {
			r := trainingStage(i)
			if level >= r.Level && level < r.Until {
				return residentGuideExcerpt{Title: r.Title, Text: r.Text}, true
			}
		}
	}
	return residentGuideExcerpt{}, false
}

// Keep old IDs resolvable for existing runs, but retire exact duplicate
// destinations from the picker when native transport is installed.
func duplicateTrainingPoint(d residentTrainingDestination) bool {
	if d.script != nil || d.program != nil || d.craft != nil {
		return false
	}
	for _, s := range trainingTransportStops {
		if d.floor == s.floor && d.anchor.x == s.x && d.anchor.y == s.y {
			return true
		}
	}
	return false
}
