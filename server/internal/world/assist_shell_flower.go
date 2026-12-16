package world

import "sa/server/internal/activities"

const shellFlowerPlan = "shell-flower"

var residentShellFlowerScript = activities.Script{
	ID: "native-shell-flower", Title: "弥生的委托 · 贝壳换花", Category: "任务",
	Purpose: "在玛丽娜丝村找弥生，单人带一张萨姆吉尔羽毛去找日美子。交出一枚不可思议的贝壳领取仙尼亚的花，会完成送花事件。入英雄岛等任务仍要用贝壳，请按需选择。",
	Code:    [][]string{{"activity", shellFlowerPlan}},
}

// Event 2 also covers the reverse journey. The item alone is not evidence
// of a request from Yayoi: several other NPCs give the same shell.
func (w *World) shellFlowerBlock(e *entity) string {
	if _, next := jotProgress(e); next != 0 {
		return "请先完成南岛环岛，途中交贝壳会改变答题路线"
	}
	if w.hasItem(e, 2415) {
		return "已有仙尼亚的花，请保留现有花并核对委托方向"
	}
	if w.hasItem(e, 2414) && !e.eventNow(2) {
		return "现有贝壳未关联弥生的委托，请先核对其他任务用途"
	}
	if e.eventNow(2) && !w.hasItem(e, 2414) {
		return "委托已接但贝壳不在背包。请先取回贝壳，或手动向委托人确认是否放弃后再重接。"
	}
	if !w.hasItem(e, 2414) && !savePointFlag(e, 1) && !savePointFlag(e, 2) {
		return "请先在玛丽娜丝或加加登记记录点，再向弥生领取贝壳"
	}
	if e.aiActor != nil {
		// Preserve travel and other hand-ins even when this offer wins a new bid.
		island := e.char.Level >= 80 && !e.eventDone(63)
		goaya := e.eventNow(6) || e.eventNow(7)
		ore := e.eventNow(23) || e.eventNow(24) || e.eventNow(25) || e.eventNow(26) || w.hasItem(e, 2503) || w.hasItem(e, 2504)
		if island || goaya || ore || e.eventNow(140) || w.hasItem(e, 19715) {
			return "保留贝壳供入岛或其他委托使用"
		}
		if !w.hasItem(e, 2414) && !w.hasItem(e, 13061) {
			return "备好单人萨姆吉尔羽毛后再接送花委托"
		}
	}
	return ""
}
