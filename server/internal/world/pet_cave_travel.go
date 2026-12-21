package world

import (
	"strings"

	"sa/server/internal/activities"
)

const residentDarkApproachMinutes = 45

// The pet route borrows only travel, never the character campaign's capture
// or rebirth dialogue. Direct entrance steps always take precedence on 300.
func (w *World) petCaveTravel(e *entity) (activities.Step, bool) {
	if e.pets == nil || e.inv == nil || !hasMatureMarefia(e) || kingGateIncomplete(e) || w.petBlessingAdvice(e) != "" {
		return activities.Step{}, false
	}
	step, ok := w.playerRebirthTravel(e)
	if !ok {
		return step, false
	}
	step.PlanID, step.Plan, step.Phase = "dark-cave-entry", "漆黑洞窟入洞", "accept"
	if e.party != nil {
		step.Blocked, step.Lack = "请单独行动后继续转宠行程", nil
	} else if residentHasFreight(e) {
		step.Blocked, step.Lack = "携货时请先交货再出发转宠", nil
	} else if step.Target.Action == "feather" && w.questFeatherWouldDiscardItems(e) {
		step.Blocked, step.Lack = "羽毛飞行会移除其他任务物品，请先手动处理后再继续转宠", nil
	}
	return step, true
}

func (w *World) petCaveDepartureHint(e *entity) string {
	if e.floor == 300 && w.canReachPetCaveEntrance(e) {
		return "选「漆黑洞窟入洞」，单人经西侧两道守卫（103,228）、（108,225）。"
	}
	step, ok := w.petCaveTravel(e)
	if !ok {
		return "请先单独到吉鲁岛西侧，靠近守卫（103,228）再核对入洞路线。"
	}
	if step.Blocked != "" {
		return strings.TrimRight(step.Blocked, "。") + "。"
	}
	if step.Target.Action == "feather" {
		return "选「漆黑洞窟入洞」，确认消耗 1 张福尔德村羽毛，再步行到吉鲁岛西侧。"
	}
	return "选「漆黑洞窟入洞」，沿陆路前往吉鲁岛西侧。"
}
