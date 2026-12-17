package world

import (
	"slices"
	"strings"

	"sa/server/internal/activities"
)

// Only native plans have reviewed task labels. A campaign can also insert
// recovery and return travel that the standalone plan doesn't have.
func heroGuidePlan(id string) bool {
	switch id {
	case "hero-shell", "hero-island-entry", heroIslandRescuePlan, heroWaterStonePlan, heroKameiPolePlan, heroWindStonePlan, heroFireStonePlan, heroFourStonesPlan,
		"hero-campaign-blessing", "hero-campaign-reclaim-18556", "hero-campaign-reclaim-18557":
		return true
	}
	return false
}

const poleGuide = "白天带曼模竿和超级姆依找渔村钓竿专家（77,109）制作仙人钓竿。材料都有堆叠时另留一格。"
const windGuide = "接四圣石委托并完成泰坦队长的岩之圣石任务后，向爱丽儿部队队长接训练任务，留一个宠位向玛丽娜丝部队训练师领加美。把任务加美练到33级，和仙人钓竿一起交给爱丽儿部队队长。只带一根仙人钓竿。已完成训练但丢了岚之圣石，先查寄存，再向队长补领。"
const fireGuide = "完成英雄岛前传并接四圣石委托后，留两格向龙王领龙王的守护，交给泰坦队员换钥匙，再找考古家换炎之圣石。已有钥匙就从换石继续，同类钥匙只带一把。"
const fourGuide = "接四圣石委托后，带岩、涛、炎、岚之圣石各一颗，留一个宠位，去玛丽娜丝房间找萨姆吉尔交付，领取金格萨贝鲁。岩、涛、岚同类会全部收走。"
const shellGuide = "80级起，按登记的记录点核对弥生和日美子的委托。若需要花，先找日美子领花，再交弥生换不可思议的贝壳。"
const entryGuide = "80级起，带不可思议的贝壳找黑乌力免费进入英雄岛。"

func heroStageGuides(text string) []residentGuideExcerpt {
	var hits []residentGuideExcerpt
	for _, g := range []residentGuideExcerpt{
		{Title: "涛之圣石", Text: waterStoneGuide},
		{Title: "岚之圣石", Text: windGuide + poleGuide},
		{Title: "炎之圣石", Text: fireGuide},
		{Title: "仙人钓竿", Text: poleGuide},
		{Title: "英雄岛入岛", Text: entryGuide},
		{Title: "不可思议的贝壳", Text: shellGuide + entryGuide},
		{Title: "四圣石交付", Text: fourGuide},
	} {
		if strings.Contains(text, g.Title) {
			hits = append(hits, g)
		}
	}
	// Later mentions usually state the requested destination after prior progress.
	slices.SortFunc(hits, func(a, b residentGuideExcerpt) int {
		return strings.LastIndex(text, b.Title) - strings.LastIndex(text, a.Title)
	})
	return hits
}

func (w *World) heroGuideGap(e *entity, plan activities.Plan) string {
	if e.char.Level < plan.Level {
		return w.playerAssistUnavailable(e, plan)
	}
	switch plan.ID {
	case heroFourStonesPlan:
		if e.eventNow(64) {
			var missing []string
			for i, stone := range []string{"岩", "涛", "炎", "岚"} {
				if !w.hasItem(e, 18556+i) {
					missing = append(missing, stone+"之圣石")
				}
			}
			if len(missing) > 0 {
				return "还缺" + strings.Join(missing, "、") + "，先核对寄存和领取进度"
			}
		}
	case heroKameiPolePlan:
		return poleGuide
	case heroWindStonePlan:
		if e.eventNow(64) && e.eventDone(57) {
			return "未携带岚之圣石，核对寄存后向爱丽儿部队队长补领"
		}
		return windGuide
	case "hero-shell":
		return shellGuide
	case "hero-island-entry":
		return entryGuide
	case heroIslandRescuePlan:
		return heroGuideBranches
	}
	return w.playerAssistUnavailable(e, plan)
}
