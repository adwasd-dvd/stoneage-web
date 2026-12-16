package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// These classic quest walks stop before manual NPC actions.
// Match both endpoints so a revised import cannot inherit stale directions.
var classicWalks = map[string]struct {
	from        int
	start       activities.Point
	to          int
	end         activities.Point
	title, help string
}{
	"s2-4166679c078f-p1388": {
		1302, activities.Point{15, 20}, 1300, activities.Point{69, 51},
		"⑥水田家 · 霍特尔找马祖接信或领奖",
		"从霍特尔道具店（1302）出发。到站后找东边（70,51）的马祖，与村庄青年同格。手动领取邮寄物，交给卡伊特后再回来找马祖领奖。",
	},
	"s2-4166679c078f": {
		1000, activities.Point{90, 99}, 120, activities.Point{17, 15},
		"⑥水田家 · 萨村到迷宫入口",
		"带邮寄物从萨村出发。50 级起单人找房子主人（19,15）进迷宫。手动走过 122、118，到 119（97,88）找卡伊特交信，再回霍特尔找马祖。",
	},
	"s2-72bc7913ac23": {
		3200, activities.Point{47, 58}, 3209, activities.Point{16, 15},
		"④逃走的呼拔拔 · 1/3 多多村到巫女",
		"从多多村出发。建议留 11 个道具空位。按需手动买羽毛，再从店内选第 2 段。",
	},
	"s2-72bc7913ac23-p174": {
		3209, activities.Point{13, 18}, 3200, activities.Point{85, 54},
		"④逃走的呼拔拔 · 2/3 找吉萨拉奇领竖琴",
		"从巫女店内出发。向吉萨拉奇说「果实鸡尾酒」领竖琴。竖琴放在背包或装备栏都能生效。去野外 200（668,652）收集 10 根逃走呼拔拔的骨，再去乌鲁力村。",
	},
	"s2-72bc7913ac23-p345": {
		3300, activities.Point{65, 49}, 3305, activities.Point{12, 15},
		"④逃走的呼拔拔 · 3/3 找乌鲁力的药剂师",
		"从乌鲁力村出发。手动交至少 10 根逃走呼拔拔的骨换麻痹解药，药剂师会收走全部同种骨头。",
	},
	"s2-b4f2b0f77452": {
		201, activities.Point{11, 23}, 200, activities.Point{336, 652},
		"②卡鲁它那牧场 · 1/3 牧场到洞口",
		"蓝手环路线需 30 级。建议留两个道具空位、一个宠物空位，先寄存要保留的克克洛斯。在牧场（201）找牧场主人领打工介绍信，从（11,23）出发。到洞口后单人找长男进洞，再选第 2 段。",
	},
	"s2-b4f2b0f77452-p94": {
		20901, activities.Point{2, 8}, 20901, activities.Point{12, 8},
		"②卡鲁它那牧场 · 2/3 洞口到管理者",
		"从洞内 20901（2,8）出发。到站后凭打工介绍信找洞窟管理者领蓝手环（30 级起），再到（16,17）单人上楼。自行捕捉克克洛斯，回到 20901 后选第 3 段。",
	},
	"s2-b4f2b0f77452-p154": {
		20901, activities.Point{16, 13}, 201, activities.Point{17, 15},
		"②卡鲁它那牧场 · 3/3 回牧场换证处",
		"从洞内 20901（16,13）回牧场。换证会交出克克洛斯，请先寄存要保留的同种宠物。带蓝手环找「证明发行(蓝)」手动换证，再找牧场主人领工钱。",
	},
}

func describeClassicWalk(d residentTrainingDestination, entry *proto.AssistScript) {
	p, r := d.program, d.script
	if p == nil || r == nil || p.Category != "任务" || r.TravelBudget != 0 || r.Destination.Encounter != 0 {
		return
	}
	leg, ok := classicWalks[p.ID]
	if !ok || p.Floor != leg.from || p.Anchor != leg.start || r.Destination.Floor != leg.to || r.Destination.At != leg.end {
		return
	}
	entry.Title = leg.title
	entry.Purpose = "仅带路。" + leg.help
}
