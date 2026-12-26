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
	text := fmt.Sprintf("单人在渔村村长家设记录点，从练级传送员出发，地图 %d。到 %d 级停止。", stop.floor, until)
	if stop.event != 0 {
		text += "需已完成成人礼。"
		if i > 0 {
			text += fmt.Sprintf("未解锁时选全自动，可在%s续练，%d 级再换区。", trainingTransportStops[i-1].name, until)
		}
		text += "无适级区时暂停。"
	}
	return TrainingFact{fmt.Sprintf("fishing-training-zone-%d", stop.encounter), fmt.Sprintf("%d–%d 级 · %s", stop.level, until-1, stop.name), text, stop.level, until}
}

func fullTraining() TrainingFact {
	return TrainingFact{trainingCampaignID, "渔村自选练级", "单人可在渔村或村长家从当前等级开始。勾选练人、单宠、多宠或人宠同练，分别设目标，按未达标者的最低等级选区。所选宠物轮换出战，无须满级带队或骑乘。等级和成人礼仍限制传送。授权回诊后，单人练级战败会回诊并换到较低等级区域，保留原目标。连续三败或无可用低级区时暂停。记录点不在渔村时请自行回村。可按体腕耐敏比例分配人物升级点，默认关闭，使用已有点数须另行确认。", 1, MaxLevel}
}

func TrainingReferences() []TrainingFact {
	out := []TrainingFact{fullTraining()}
	for i := range trainingTransportStops {
		out = append(out, trainingStage(i))
	}
	return out
}

func pairTrainingRequirements(until int, trio bool) string {
	loyalty := fmt.Sprintf("骑宠忠诚度需 100，战宠至少 %d。", residentSafeBattleLoyalty)
	if trio {
		loyalty = fmt.Sprintf("上骑和重新上骑需忠诚度 100，已骑乘时两宠忠诚度均需至少 %d。", residentSafeBattleLoyalty)
	}
	return fmt.Sprintf("需开启经验共享，骑乘课程和两宠等级上限均需覆盖 %d 级。", until) + loyalty
}

func (d residentTrainingDestination) campaignFact() TrainingFact {
	r := fullTraining()
	if d.stage > 0 {
		r = trainingStage(d.stage - 1)
	}
	if d.trio {
		if d.stage == 0 {
			return TrainingFact{trioTrainingID, "人物与双宠同练 1–140", "单人可从四大村村内、村长家或当前练级点开始。渔村图腾和村长家记录均可直接回村；外村记录可确认改到渔村图腾，或保留原点、每次需要时另确认自费飞返。先骑乘，再让另一只战宠出战，按三者的最低等级选区，均到 140 级结束。可授权回诊，玩家落马后请自行恢复原阵容。" + pairTrainingRequirements(MaxLevel, true), 1, 140}
		}
		r.ID = strings.Replace(r.ID, "-zone-", "-trio-zone-", 1)
		r.Title = "人宠同练 · " + r.Title
		r.Text = "按人物、骑宠和战宠的最低等级选区。" + strings.Replace(r.Text, "到 ", "三者均到 ", 1) + pairTrainingRequirements(r.Until, true)
		return r
	}
	if !d.petPair {
		return r
	}
	if d.stage == 0 {
		return TrainingFact{petTrainingID, "双宠练级 1–140", "140 级人物单人在渔村村长家设记录点。先骑乘，再让另一只宠物出战。按两宠较低等级换区，均到 140 级结束。可授权回诊，换宠后暂停，玩家须自行恢复原阵容。" + pairTrainingRequirements(MaxLevel, false), 1, 140}
	}
	r.ID = strings.Replace(r.ID, "-zone-", "-pets-zone-", 1)
	r.Title = "双宠练级 · " + r.Title
	r.Text = "140 级人物带不同的骑宠和战宠，按较低等级选区。" + strings.Replace(r.Text, "到 ", "双宠均到 ", 1) + pairTrainingRequirements(r.Until, false)
	return r
}

func trainingDestinations() []residentTrainingDestination {
	out := make([]residentTrainingDestination, 0, 3*(len(trainingTransportStops)+1))
	for mode := 0; mode < 3; mode++ {
		for stage := 0; stage <= len(trainingTransportStops); stage++ {
			d := residentTrainingDestination{campaign: true, petPair: mode > 0, trio: mode == 2, stage: stage}
			d.name = d.campaignFact().Title
			out = append(out, d)
		}
	}
	return out
}

func PetTrainingReferences() []TrainingFact {
	var out []TrainingFact
	for i := 0; i <= len(trainingTransportStops); i++ {
		out = append(out, residentTrainingDestination{petPair: true, stage: i}.campaignFact())
	}
	return out
}

func TrioTrainingReferences() []TrainingFact {
	out := make([]TrainingFact, 0, len(trainingTransportStops)+1)
	for i := 0; i <= len(trainingTransportStops); i++ {
		out = append(out, residentTrainingDestination{campaign: true, petPair: true, trio: true, stage: i}.campaignFact())
	}
	return out
}

func trainingHint(q string) (residentGuideExcerpt, bool) {
	switch strings.ToUpper(q) {
	case "MM专训", "MM·专训", "玛蕾菲雅专训", "MM自动培养", "一键培养MM":
		return residentGuideExcerpt{Title: "MM · 专训", Text: "辅助里选「MM · 专训」。单人选普通或满石培养，满石目标会在 70 级停练补成长。自动看风景和自动镶嵌与智能喂养可单选。可暂停或停止接管。"}, true
	case "MM自动看风景", "自动看风景", "自动带MM看风景", "玛蕾菲雅自动看风景":
		return residentGuideExcerpt{Title: "MM · 自动看风景", Text: "带一只本人已练到上限的 MM，选「MM · 专训」中的「自动看风景」。" + mmSceneryHint}, true
	case "MM自动镶嵌", "MM智能喂养", "自动镶嵌与智能喂养", "MM自动镶嵌与智能喂养", "MM自动喂养", "玛蕾菲雅智能喂养":
		return residentGuideExcerpt{Title: "MM · 自动镶嵌与智能喂养", Text: "选「MM · 专训」中的「自动镶嵌与智能喂养」。" + mmFeedHint}, true
	case "人物练级", "练人", "练宠", "单宠", "单宠练级", "多宠", "多宠练级", "自动练宠", "人宠同练", "自动人宠同练", "自动加点", "自选练级":
		r := fullTraining()
		return residentGuideExcerpt{Title: r.Title, Text: r.Text}, true
	}
	if q == "三者同练" {
		r := residentTrainingDestination{trio: true}.campaignFact()
		return residentGuideExcerpt{Title: r.Title, Text: r.Text}, true
	}
	if q == "双宠练级" {
		r := residentTrainingDestination{petPair: true}.campaignFact()
		return residentGuideExcerpt{Title: r.Title, Text: r.Text}, true
	}
	if q == "练级" || q == "自动练级" || q == "练级路线" {
		r := fullTraining()
		return residentGuideExcerpt{Title: r.Title, Text: r.Text}, true
	}
	prefix, rest, ok := strings.Cut(q, "级")
	pair := rest == "去哪练宠" || rest == "练宠" || rest == "在哪里练宠"
	trio := rest == "人宠同练" || rest == "去哪人宠同练" || rest == "三者同练"
	if !ok || !pair && !trio && rest != "去哪练级" && rest != "在哪里练级" && rest != "练级" && rest != "去哪练" {
		return residentGuideExcerpt{}, false
	}
	level, err := strconv.Atoi(prefix)
	if err == nil {
		for i := range trainingTransportStops {
			r := residentTrainingDestination{petPair: pair || trio, trio: trio, stage: i + 1}.campaignFact()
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
