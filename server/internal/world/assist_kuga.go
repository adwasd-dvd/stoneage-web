package world

import (
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const kugaPlan = "kuga-journey"

var residentKugaScript = activities.Script{
	ID: "native-kuga-journey", Title: "小小战士大大志向 · 古瓜到伊吉欧", Category: "任务",
	Purpose: "101 级起，完成精灵王、金飞和神秘老人任务 后单人从地城出发。五种食材各带一份，留一个宠位。交料后找汉斯领古瓜，带到伊吉欧处接取委托即停，不交宠。",
	Code:    [][]string{{"activity", kugaPlan}},
}

func (w *World) kugaGap(e *entity, plan activities.Plan) string {
	for _, id := range []int{100, 101, 102, 104, 105} {
		if e.eventNow(id) || e.eventDone(id) {
			return "请先核对古瓜后续委托进度"
		}
	}
	if !e.eventDone(98) {
		for _, id := range plan.Reward.SpendItems {
			if w.game.Items[id] == nil {
				return "缺少古瓜食材资料"
			}
			if isResident(e) && (residentHasFreight(e) || w.checkPersonalMaterial(e, w.game.Items[id], nil, kugaPlan)) {
				return "居民其他工作已预留食材"
			}
			if !w.singleHeroMaterial(e, id) {
				return "古瓜会收走同类材料，请在背包只带一份" + w.game.Items[id].Name
			}
		}
	}
	if e.eventDone(103) {
		if exPetCheck(e, "PET>0-913", "", false) {
			return ""
		}
		return "请带上汉斯给的普通古瓜再去找伊吉欧"
	}
	if w.game.Battle == nil {
		return "缺少古瓜资料"
	}
	en := w.game.Battle.Enemies[1816]
	if en == nil || en.TempNo != 913 || en.LvMin != 1 || en.LvMax != 1 || w.game.Battle.Temps[913] == nil {
		return "请核对汉斯的古瓜奖励资料"
	}
	return ""
}

func activityWalkGoal(id string, r activities.Route) aiWaypoint {
	return aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To, princess: id == princessRing && r.Floor == 7217 || id == princessKidd && r.Floor == 7352, love: lovePlan(id) && r.Floor == 7200, kuga: id == kugaPlan && r.Floor == 7129 && r.To == 7130}
}

// Preview the first applicable FREEMORE branch without rolling a destination
// or changing the party. Only the actual move may execute freeWarpDest.
func (w *World) kugaExit(e *entity, wp data.Warp) (data.Warp, bool) {
	if e.party != nil || wp.Floor != 7129 || wp.X != 32 || wp.Y != 29 || e.eventDone(98) || e.eventDone(102) || !e.eventDone(81) || e.char.Level <= 100 {
		return wp, false
	}
	for _, seg := range strings.Split(wp.Free, "OVER") {
		cond, ok := data.ArgField(seg, "FREE")
		if !ok || !w.passCheck(e, cond) {
			continue
		}
		to, _ := data.ArgField(seg, "TO")
		if cond != "ENDEV=81&LV>90" || to != "7130,10,3" {
			return wp, false
		}
		wp.ToFloor, wp.ToX, wp.ToY = 7130, 10, 3
		return wp, true
	}
	return wp, false
}

// Keep manual hand-ins separate from the automated trip to Eigior.
func (w *World) kugaAfterEigior(e *entity) string {
	switch {
	case e.eventDone(105):
		return "小小战士大大志向已完成，战士枪与战士铠只能领取一件。"
	case e.eventDone(104):
		return "留一格背包，二选一。找汉斯领战士铠，或找卡尔夫领战士枪。"
	case e.eventDone(102):
		return "留一格背包，回英嘉处领取地魔法戒指。"
	case e.eventDone(101):
		if !w.hasItem(e, 20168) {
			return "先回英嘉处核对千年枪铠。"
		}
		return "向汉斯或卡尔夫交千年枪铠和任务古瓜。会收走符合条件的任务宠和同类材料，请自行核对每个宠位后确认。"
	case e.eventNow(101):
		return "带任务古瓜去找英嘉，留一格背包领取千年枪铠。"
	case e.eventDone(100):
		if !w.hasItem(e, 20167) {
			return "先带任务古瓜回雅修处核对尼斯特产，补买需 10 万石币。"
		}
		return "带任务古瓜和尼斯特产回伊吉欧处。"
	case e.eventNow(100):
		return "带 100 级任务古瓜去找雅修（2009，18，45），留一格背包并准备 10 万石币购买尼斯特产。"
	case e.eventDone(99):
		return "留一个宠位，去猜谜道场找姆罗伊（810 或 850 的 23，14）领任务古瓜。"
	default:
		return "已接取伊吉欧的委托。欧司马（3008，24，13）会收走一只普通古瓜，请自行核对宠位、装备和邮件后确认。"
	}
}
