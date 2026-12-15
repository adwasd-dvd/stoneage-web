package world

import "strings"

// Reconcile 玩家资料库 and 居民脚本攻略 with flows.json, guardianStop and
// transRequirements. Encounter group 754 also exists on 6F. Only 8F/12F are scripted stops.
// These notes are for readers only. They never grant eligibility or consent.
const (
	sixthPrep    = "六转另需完成英雄岛前传「寻找失踪的孙女」（任务日志称萨姆吉尔任务）、泪之石和雷尔任务（含两段），带至少 15 个魔界之门碎片和一只二转长老宠（乌力乌力、凯比、克克尔或威伯）。"
	shardWarning = "每次转生都会收走背包里全部魔界之门碎片，确认前核对交付宠物。"
)

func rebirthDeliveryNote(e *entity) string {
	if e.char.Trans == transMax-1 {
		return sixthPrep + shardWarning
	}
	return shardWarning
}

var rebirthGuide = []residentGuideExcerpt{
	{Title: "01 成人仪式", Text: "30 级起，可从渔村出发找仪式审判官。领 15 个仪玉前留 15 格背包，交回后接「四大精灵洞窟连做」。"},
	{Title: "02 四大精灵洞窟", Text: "先完成成人礼，单独行动。按玄黄、琉璃、深红、碧青的进度补做，出发前核对当前洞窟所需的羽毛。四洞完成后接「漆黑洞穴连做」。"},
	{Title: "03 漆黑洞穴连做", Text: "人物转生需 80 级并完成四洞。可从吉鲁岛西侧入洞。一至五转可在漆黑 6 楼手动遇敌。缺守护兽时连做在 8 楼暂停，错过可去 12 楼补抓。一至四转依次交地、水、火、风守护兽，五转各一只。留足宠物空位。连做已含精灵王对话。"},
	{Title: "人物转生 · 交付前", Text: "已备齐交付宠物可选「精灵王人物转生」。先分配属性点，最终守门人前离队。" + sixthPrep + shardWarning},
}

func rebirthGuideFor(o actorObservation) []residentGuideExcerpt {
	if o.Message != "" {
		return rebirthTopic(o.Message)
	}
	if o.ActiveScript != nil {
		return rebirthTopic(o.ActiveScript.Title)
	}
	if o.Career != nil && o.Career.Name == "六转后的冒险" {
		return nil
	}
	if notes := rebirthTopic(o.Goal + " " + o.Reason); len(notes) > 0 {
		return notes
	}
	for _, s := range o.NearbyScripts {
		if notes := rebirthTopic(s.Title); len(notes) > 0 {
			return notes
		}
	}
	if o.Career != nil {
		return rebirthTopic(o.Career.Name)
	}
	return nil
}

func rebirthTopic(text string) []residentGuideExcerpt {
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(text, word) {
				return true
			}
		}
		return false
	}
	switch {
	case has("六转后", "六转以后", "6转后"):
		return nil
	case has("六转", "第六转", "6转", "6 转"):
		return []residentGuideExcerpt{{Title: "人物六转", Text: "80 级并完成四洞后，从吉鲁岛西侧或漆黑洞内前往精灵王。六转不用补抓守护兽。"}, rebirthGuide[3]}
	case has("宠物转生", "宠转") && strings.Contains(strings.NewReplacer("宠物转生", "", "宠转", "").Replace(text), "转生"):
		return []residentGuideExcerpt{{Title: "人物和宠物转生", Text: "人物一至五转需要对应守护兽，无需先做宠物转生。六转才要求一只指定的二转长老宠。"}, rebirthGuide[2], rebirthGuide[3]}
	case has("宠物转生", "宠转", "伊甸精灵王"):
		return nil
	case has("漆黑洞穴", "漆黑洞窟", "漆黑的洞窟", "转生守护兽", "人物转生", "转生用宠", "漆黑守护兽") || has("守护兽") && has("转生", "漆黑", "一转", "二转", "三转", "四转", "五转"):
		return rebirthGuide[2:]
	case has("四大精灵洞", "四大洞", "转生四洞", "碧青洞", "玄黄洞", "琉璃洞", "深红洞"):
		return rebirthGuide[1:3]
	case has("成人礼", "成人仪式", "成年礼"):
		return rebirthGuide[:2]
	case has("转生"):
		return rebirthGuide[1:]
	}
	return nil
}
