package world

import (
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	princessTraining = "princess-training"
	princessEscort   = "princess-escort"
	princessKidd     = "princess-kidd"
	princessRing     = "princess-ring"
)

var (
	trainingPrincessScript = activities.Script{ID: "native-princess-training", Title: "顽皮公主 · 练伊蕾丝到 50 级", Category: "任务", Purpose: "只带一只本人领到的伊蕾丝。从萨伊那斯（598,567）起，经阿布洞窟到奇努伊海底通路，40 级后也可在福村练宠点续练。长程建议装备免气回复精灵并启用人宠回复。体力不足时先补给，再按等级续练。", Code: [][]string{{"activity", princessTraining}}}
	escortScript           = activities.Script{ID: "native-princess-escort", Title: "顽皮公主 · 领伊蕾丝", Category: "任务", Purpose: "90 级起，完成任务 4、81、112 后单人从尼克斯城出发。留一个宠位，领到伊蕾丝后停下，需练到 50 级。", Code: [][]string{{"activity", princessEscort}}}
	kiddScript             = activities.Script{ID: "native-princess-kidd", Title: "顽皮公主 · 找吉德交付", Category: "任务", Purpose: "带本人领取的伊蕾丝练到 50 级，从风城（96,51）或吉德所在房间启动。只带一只伊蕾丝，休息并卸下宠装，核对窗口后自行确认。", Code: [][]string{{"activity", princessKidd}}}
	ringScript             = activities.Script{ID: "native-princess-ring", Title: "顽皮公主 · 领取水魔法戒指", Category: "任务", Purpose: "向吉德交付后回尼克斯城，留一格道具栏，去找阿葵丽雅领取水魔法戒指。", Code: [][]string{{"activity", princessRing}}}
)

func princessScript(id string) *activities.Script {
	switch id {
	case princessTraining:
		return &trainingPrincessScript
	case princessEscort:
		return &escortScript
	case princessKidd:
		return &kiddScript
	case princessRing:
		return &ringScript
	}
	return nil
}

// Record the grant only at the original nurse's 124 exchange. A matching
// creature from a trade, an older save or another NPC is not proof.
func bindPrincess(e, n *entity, p *Pet, block string) {
	if n == nil || n.npc == nil || n.floor != 7215 || n.x != 24 || n.y != 5 || p.EnemyID != 1893 || p.TempNo != 946 || p.Level != 1 || !slices.Contains(n.npc.Args, "file:eden3/princess/tori") {
		return
	}
	if ev, _ := data.ArgField(block, "EventNo"); ev == "124" && e.eventNow(124) && e.eventNow(116) {
		p.PrincessRecipient = e.char.ID
	}
}

func princessCandidate(e *entity) *Pet {
	if !e.eventDone(124) || !e.eventNow(116) || e.eventDone(116) {
		return nil
	}
	var found *Pet
	for i, p := range e.pets.Pets {
		if p == nil || p.TempNo != 946 {
			continue
		}
		if found != nil || p.PrincessRecipient == 0 || p.PrincessRecipient != e.char.ID || p.Owner != 0 && p.Owner != e.char.ID ||
			p.EnemyID != 1893 || p.Level < 50 || p.EventPet || p.FreeName != "" || p.HP <= 0 || p.Away || p.Guard || p.CommissionID != 0 ||
			p.MailItem != nil || len(p.Items) != 0 || p.AutoSwap || p.Trans != 0 || p.Fused != 0 || p.incubating() ||
			e.pets.Battle == i || e.pets.Ride == i || e.pets.Standby&(1<<i) != 0 {
			return nil
		}
		found = p
	}
	return found
}

func (w *World) princessGap(e *entity, step activities.Step) string {
	if step.PlanID == princessTraining {
		_, p := activityPracticePet(e, 1893)
		if p == nil || p.PrincessRecipient == 0 || p.PrincessRecipient != e.char.ID || p.TempNo != 946 || p.Owner != 0 && p.Owner != e.char.ID || p.Trans != 0 || p.Fused != 0 || p.EventPet || p.CommissionID != 0 || p.incubating() || exPetCheck(e, "PET>0-946*2", "", false) {
			return "请只带一只本人从多莉处领到的伊蕾丝"
		}
		return ""
	}
	if step.PlanID == princessEscort && exPetCheck(e, "PET>0-946", "", false) {
		return "已有伊蕾丝，请先核对宠物来源和任务进度"
	}
	if step.PlanID == princessKidd && princessCandidate(e) == nil {
		return "请核对是否只有一只本人领到的 50 级以上伊蕾丝。宠物需休息、未改名且无装备和邮件，旧宠请手动核对。"
	}
	if step.Target.Action == "walk" {
		if step.Target.Floor == 7217 || step.Target.Floor == 7352 {
			wp, ok := w.game.WarpAt(step.Target.Floor, step.Target.At[0], step.Target.At[1])
			if _, allowed := w.princessDoor(e, wp, step.Target.To); !ok || !allowed {
				if step.Target.Floor == 7352 {
					return "吉德入口已变化，请核对任务 112 的完成状态"
				}
				return "当前入口不通往阿葵丽雅，请核对雷尔任务和水之力量"
			}
		}
		return ""
	}
	n := w.residentActivityNPC(step.Target)
	if n == nil {
		return "未找到对应的公主任务人物"
	}
	_, b, event, _, ok := w.exSelect(e, n, 0)
	field := func(key string) string { v, _ := data.ArgField(b, key); return v }
	kind, grant, cost, item := "ACCEPT", "", "", ""
	switch step.PlanID {
	case princessEscort:
		if step.DialogueType == "request" {
			kind = "REQUEST"
		} else {
			grant = "1893"
		}
	case princessKidd:
		cost = "PET>49-946"
	case princessRing:
		item = "20180"
	}
	if !ok || event != step.DialogueEvent || field("TYPE") != kind || field("GetPet") != grant || field("DelPet") != cost || field("GetItem") != item || field("DelItem") != "" || field("DelStone") != "" {
		return "当前对话不是预期的公主任务步骤，请先手动核对"
	}
	return ""
}

// 175 and 176 together can redirect the palace entrance to 8515.
func (w *World) princessDoor(e *entity, wp data.Warp, dest int) (data.Warp, bool) {
	if e.party != nil {
		return wp, false
	}
	for _, seg := range strings.Split(wp.Free, "OVER") {
		cond, ok := data.ArgField(seg, "FREE")
		if !ok || !w.passCheck(e, cond) {
			continue
		}
		to, _ := data.ArgField(seg, "TO")
		switch {
		case wp.Floor == 7217 && wp.X == 15 && wp.Y == 13 && dest == 60215 && to == "60215,29,29":
			wp.ToFloor, wp.ToX, wp.ToY = 60215, 29, 29
		case wp.Floor == 7352 && wp.X == 86 && wp.Y == 36 && dest == 60343 && to == "60343,0,18" && cond == "LV>89&ENDEV=4&ENDEV=81&ENDEV=112":
			wp.ToFloor, wp.ToX, wp.ToY = 60343, 0, 18
		default:
			return wp, false
		}
		return wp, true
	}
	return wp, false
}

func (w *World) validPrincessOffer(p, n *entity, o *exchangeOffer) bool {
	pet := princessCandidate(p)
	if pet == nil || pet != p.residentNPC.handIn || o.preview == "" || n == nil || n.floor != p.floor || n.floor != 60306 && n.floor != 60312 && n.floor != 60343 {
		return false
	}
	step := activities.Step{PlanID: princessKidd, DialogueEvent: 116, Target: activities.Route{Action: "exchange", NPC: "eden3/karo/kidd", Floor: p.floor, At: activities.Point{23, 23}}}
	if w.residentActivityNPC(step.Target) != n || w.princessGap(p, step) != "" {
		return false
	}
	count := 0
	for _, selected := range o.pets {
		if selected != nil {
			if selected != pet {
				return false
			}
			count++
		}
	}
	return count == 1
}
