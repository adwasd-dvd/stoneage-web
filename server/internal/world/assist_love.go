package world

import (
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	lovePower   = "love-power"
	loveHeart   = "love-heart"
	lovePurpose = "100 级起，完成金飞。单人从尼克斯城喀尔斯出发，千年花、草的蔓、柔软的黏土、圣兽之鳞各带一份，留两格空位。还花圈后向莉娜说卡蜜儿走力线，向麦特说卡蜜儿走心线。"
)

var (
	residentLovePower = activities.Script{ID: "native-love-power", Title: "力之手环 · 尼克斯城", Category: "任务", Purpose: lovePurpose, Code: [][]string{{"activity", lovePower}}}
	residentLoveHeart = activities.Script{ID: "native-love-heart", Title: "心之手环 · 尼克斯城", Category: "任务", Purpose: lovePurpose, Code: [][]string{{"activity", loveHeart}}}
)

func lovePlan(id string) bool { return id == lovePower || id == loveHeart }

func (w *World) loveCrafted(e *entity, id string) bool {
	if id == loveHeart {
		return e.eventDone(95)
	}
	return (e.eventNow(93) && w.hasItem(e, 20136)) || e.eventNow(90) || e.eventDone(90) || e.eventDone(93)
}

func (w *World) loveGap(e *entity, p activities.Plan) string {
	other := []int{94, 95, 96, 97}
	if p.ID == loveHeart {
		other = []int{90, 91, 93, 107}
	}
	for _, id := range other {
		if e.eventNow(id) || e.eventDone(id) {
			return "已走另一条手环路线，请按原分支继续"
		}
	}
	if w.hasItem(e, 20142) || w.hasItem(e, 20145) {
		return "已有手环，请先核对完成记录"
	}
	// Unnumbered DelItem entries remove all copies, including equipped ones.
	for _, id := range []int{20134, 20135, 20136, 20137, 20138, 20139, 20140, 20141, 20143, 20144, 20146} {
		if w.hasItem(e, id) && !w.singleHeroMaterial(e, id) {
			return "请把重复或已装备的手环任务物品整理好，每种只在背包留一件"
		}
	}
	if w.loveCrafted(e, p.ID) {
		return ""
	}
	if w.hasItem(e, 20136) {
		return "已有花贝项链，请先核对制作进度"
	}
	for _, id := range p.Reward.SpendItems {
		d := w.game.Items[id]
		if d == nil {
			return "缺少手环材料资料"
		}
		if !w.singleHeroMaterial(e, id) {
			return "请在背包只带一份" + d.Name
		}
		if isResident(e) && (residentHasFreight(e) || w.checkPersonalMaterial(e, d, nil, p.ID)) {
			return "居民其他工作已预留手环材料"
		}
	}
	return ""
}

// Both houses have conditional doors. Preview only the reviewed, single
// destination clauses and never record them as unconditional travel.
func (w *World) loveExit(e *entity, wp data.Warp, dest int) (data.Warp, bool) {
	if wp.Floor != 7200 || e.party != nil {
		return wp, false
	}
	for _, seg := range strings.Split(wp.Free, "OVER") {
		cond, ok := data.ArgField(seg, "FREE")
		if !ok || !w.passCheck(e, cond) {
			continue
		}
		to, _ := data.ArgField(seg, "TO")
		switch {
		case wp.X == 60 && wp.Y == 85 && dest == 7207 && cond == "LV>0" && to == "7207,0,5":
		case wp.X == 60 && wp.Y == 85 && dest == 7213 && cond == "ITEM=20136&ENDEV=95&LV>0" && to == "7213,0,5":
		case wp.X == 16 && wp.Y == 104 && dest == 7210 && to == "7210,0,5" && (cond == "ITEM=20136&ITEM=20137&NOWEV=90" || cond == "ENDEV=90" || cond == "ITEM=20136&NOWEV=96" || cond == "ENDEV=96"):
		default:
			return wp, false
		}
		wp.ToFloor, wp.ToX, wp.ToY = dest, 0, 5
		return wp, true
	}
	return wp, false
}
