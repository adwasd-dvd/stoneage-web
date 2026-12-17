package world

import (
	"fmt"

	"sa/server/internal/activities"
)

// These entries use the native planner's public step names, not imported
// script labels. Keep new plans opt-in until their dialogue is reviewed.
func classicGuidePlan(id string) bool {
	switch id {
	case "compass-guardians", "compass-summit", "lumberjack-office", shellFlowerPlan,
		"goaya", "five-brothers", "dream-light", "dream-deliver-1", "dream-deliver-2", "dream-deliver-3",
		mousePlan, yamPlan, marjuPlan:
		return true
	}
	return false
}

func (w *World) classicGuideGap(e *entity, p activities.Plan) string {
	if e.char.Level < p.Level {
		return w.playerAssistUnavailable(e, p)
	}
	switch p.ID {
	case shellFlowerPlan:
		// Residents omit this bid entirely if the shell must be reserved.
		if gap := w.shellFlowerBlock(e); gap != "" {
			return gap
		}
		return "核对弥生的委托方向。贝壳换花会用掉贝壳，入英雄岛仍要用贝壳"
	case "goaya":
		if !e.eventNow(6) {
			return "先找哥亚山青年接任务，留一个宠位"
		}
		if !w.hasItem(e, 2414) {
			return "先核对寄存，缺不可思议的贝壳可找卡鲁它那商人"
		}
		return "回哥亚山找青年交贝壳领宠，留一个宠位"
	case "compass-guardians":
		return "从方位之祀三楼开始，三楼和六楼各交四种勾玉。每种只带一枚，核对所在楼层与守护者进度"
	case "compass-summit":
		return "从方位之祀九楼收集勾玉，上十楼后本段结束，兑奖另选"
	case "lumberjack-office":
		if w.hasItem(e, 20198) {
			return "保留悔过书，核对渔村羽毛或自行回渔村交付"
		}
		return "核对伐木命令书与林务局长挑战进度，同类材料只带一份"
	case "five-brothers":
		if e.eventNow(31) && w.hasItem(e, 2517) {
			return "保留智慧晶石，核对最终试炼和领奖进度，留一个宠位"
		}
		return "核对五兄弟各层谜题、答案和试炼进度。领宠前留一个宠位"
	case mousePlan:
		return "核对帕尔多的委托和大福进度，找老鼠要带不可思议的贝壳，不会消耗贝壳"
	case yamPlan:
		switch {
		case e.eventNow(5):
			return "核对感谢信，回卡坦村交给亚姆亚姆"
		case e.eventDone(3):
			return "找霍特尔村的马提核对感谢信"
		case e.eventNow(3):
			return "核对待送的斧头，去霍特尔村找马提"
		default:
			return "核对随身斧头和感谢信，初次从卡坦村亚姆亚姆处接任务"
		}
	case marjuPlan:
		if e.eventDone(37) {
			return "回霍特尔村向马祖领取谢礼"
		}
		if e.eventNow(37) {
			return "核对邮寄物，穿过水田迷宫交给卡伊特"
		}
		return "核对邮寄物和切绳石，初次从霍特尔村马祖处接任务"
	}
	return w.playerAssistUnavailable(e, p)
}

func (w *World) classicGuide(e *entity, p activities.Plan, k *questKnowledge) *questKnowledge {
	var step activities.Step
	var ok bool
	if isResident(e) {
		step, ok = w.residentActivityStep(e, p)
	} else {
		step, ok = w.playerActivityStep(e, p)
	}
	if !ok {
		k.Phase, k.Next = "unconfirmed", w.classicGuideGap(e, p)
		return k
	}
	k.NeedFree = step.BagNeed
	if step.Blocked != "" {
		k.Phase, k.Next = "unconfirmed", step.Blocked
		return k
	}
	k.Phase, k.Next = step.Phase, step.Task
	if k.Phase == "" {
		k.Phase = "progress"
	}
	if p.ID == shellFlowerPlan {
		k.Next += "。交出贝壳后需重新取得才能进入英雄岛"
	}
	if step.Target.Action == fiveBrothersRewardAction {
		k.Next = "请在奖励菜单选定一只宠物，确认后才交智慧晶石"
		if t := e.assistTask; t != nil && t.plan.ID == p.ID && t.fiveBrothersReward > 0 && t.fiveBrothersReward <= len(fiveBrothersRewards) {
			k.Next = fiveBrothersRewards[t.fiveBrothersReward-1].apply(step).Task
		}
	}
	if step.Target.Action == "feather" && step.Target.To > 0 {
		k.Next = fmt.Sprintf("核对前往%s的羽毛，再继续%s", w.assistFloorName(step.Target.To), k.Next)
	}
	return k
}

// All three deliveries use the same item. Its presence cannot identify
// which delivery is active. Never advise resetting an outstanding order.
func (w *World) dreamGuideGap(e *entity, p activities.Plan) string {
	if p.ID != "dream-light" && p.ID != "dream-deliver-1" && p.ID != "dream-deliver-2" && p.ID != "dream-deliver-3" {
		return ""
	}
	ev := 32
	for ev <= 34 && e.eventDone(ev) {
		ev++
	}
	for i := 32; i <= 34; i++ {
		if i > ev && e.eventDone(i) || i != ev && e.eventNow(i) {
			return "前三次送信记录不一致，请核对次序，保留现有先见之光"
		}
	}
	if ev > 34 {
		return "前三次送信已完成，后续委托请直接与村中的老人对话"
	}
	count := w.countItem(e, 2603)
	switch {
	case count > 1 || count == 1 && !e.eventNow(ev):
		return "请核对委托和先见之光，只能交一件。不要重复领取"
	case e.eventNow(ev) && count == 0:
		return fmt.Sprintf("第%d次送信已接，先见之光已不在背包。放弃重接可能扣 1 点魅力，请自行向老人核对", ev-31)
	case !e.eventDone(4):
		return "自动领取前三次委托需要完成成人礼。其他委托请直接与村中的老人对话"
	case p.ID != "dream-light" && p.Event != ev:
		if count == 1 {
			return fmt.Sprintf("已持有第%d次委托的先见之光，请保留并选择第%d次送信", ev-31, ev-31)
		}
		return fmt.Sprintf("按进度应先办理第%d次送信，请核对委托次序", ev-31)
	}
	return ""
}
