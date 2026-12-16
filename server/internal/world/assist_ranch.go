package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// The three walks in 脚本2 ②卡鲁它那牧场 stop before manual NPC actions.
// Match both endpoints so a revised import cannot inherit stale directions.
var ranchWalks = map[string]struct {
	from        int
	start       activities.Point
	to          int
	end         activities.Point
	title, help string
}{
	"s2-b4f2b0f77452": {
		201, activities.Point{11, 23}, 200, activities.Point{336, 652},
		"1/3 牧场到洞口",
		"蓝手环路线需 30 级。建议留两个道具空位、一个宠物空位，先寄存要保留的克克洛斯。在牧场（201）找牧场主人领打工介绍信，从（11,23）出发。到洞口后单人找长男进洞，再选第 2 段。",
	},
	"s2-b4f2b0f77452-p94": {
		20901, activities.Point{2, 8}, 20901, activities.Point{12, 8},
		"2/3 洞口到管理者",
		"从洞内 20901（2,8）出发。到站后凭打工介绍信找洞窟管理者领蓝手环（30 级起），再到（16,17）单人上楼。自行捕捉克克洛斯，回到 20901 后选第 3 段。",
	},
	"s2-b4f2b0f77452-p154": {
		20901, activities.Point{16, 13}, 201, activities.Point{17, 15},
		"3/3 回牧场换证处",
		"从洞内 20901（16,13）回牧场。换证会交出克克洛斯，请先寄存要保留的同种宠物。带蓝手环找「证明发行(蓝)」手动换证，再找牧场主人领工钱。",
	},
}

func describeRanchWalk(d residentTrainingDestination, entry *proto.AssistScript) {
	p, r := d.program, d.script
	if p == nil || r == nil || p.Category != "任务" || r.TravelBudget != 0 || r.Destination.Encounter != 0 {
		return
	}
	leg, ok := ranchWalks[p.ID]
	if !ok || p.Floor != leg.from || p.Anchor != leg.start || r.Destination.Floor != leg.to || r.Destination.At != leg.end {
		return
	}
	entry.Title = "②卡鲁它那牧场 · " + leg.title
	entry.Purpose = "仅带路。" + leg.help
}
