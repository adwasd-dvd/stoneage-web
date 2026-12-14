package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
)

func residentScriptIsTransport(p *activities.Script) bool {
	if p.Category == "练级" || p.Category == "抓宠" {
		return false
	}
	// Version folders describe the player's quest. A walking handoff by
	// itself has no quest reward and needs a separate reason to travel.
	if p.Category == "任务" && strings.HasPrefix(p.Folder, "版本任务 › ") && strings.HasPrefix(p.Purpose, "仅带路，") {
		return true
	}
	return p.Category == "交通" || p.StartFeather > 0 || strings.HasPrefix(p.Purpose, "沿旧脚本路线前往") ||
		strings.HasPrefix(p.Purpose, "从") && strings.Contains(p.Purpose, "前往")
}

// Price the trip together with a task the resident can actually continue
// after arrival. The projected position is only used to read the next step.
func (w *World) residentTransportOpportunity(e *entity, p *activities.Script, state residentDecisionState) (float64, string, string) {
	if p.StartFeather <= 0 || p.StartFeather == e.floor {
		return 0, "", ""
	}
	feather, price := w.residentScriptFeatherQuote(e, p.StartFeather)
	if feather == nil {
		return 0, "", ""
	}
	args := strings.Fields(feather.Argument)
	after := *e
	after.floor, after.x, after.y = p.StartFeather, scriptNumber(args[2]), scriptNumber(args[3])
	if w.game.Floors[after.floor] == nil {
		return 0, "", ""
	}
	best, reason, objective := 0.0, "", ""
	for _, plan := range residentActivities {
		if nearby, ok := w.residentActivityStep(e, plan); ok && nearby.Blocked == "" && !e.eventDone(plan.Event) {
			continue
		}
		step, ok := w.residentActivityStep(&after, plan)
		if !ok || step.Blocked != "" || e.eventDone(plan.Event) {
			continue
		}
		bid := w.residentQuestOpportunity(&after, plan, step, state)
		cost := .45 + float64(price)/float64(max(300, state.Spendable/4))
		if rate := bid.value - cost; rate > best {
			best, reason, objective = rate, fmt.Sprintf("到达后可推进%s，羽毛实时报价 %d 石币", plan.Title, price), plan.ID
		}
	}
	return best, reason, objective
}
