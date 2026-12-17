package world

import (
	"strings"

	"sa/server/internal/activities"
)

const marlonVillage = "s2-e047ddc2b05b"

// Keep the imported walk across the village. The return path uses the
// ordinary gate instead of assuming the player has another feather.
func (w *World) withMarlonWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil {
		return programs
	}
	for _, p := range programs {
		if p.ID != marlonVillage || p.Unavailable != "" || p.Contract == nil ||
			p.Floor != 3400 || p.Anchor != (activities.Point{59, 72}) {
			continue
		}
		end := p.Contract.Produces.At
		if end == nil || end.Floor != 3400 || end.Anchor != (activities.Point{58, 49}) {
			continue
		}
		add := w.classicWalkBuilder(&programs, "马伦的红虎 · ", "脚本2 红虎任务智能版，奇喀喀北门往返")
		house := []classicWalkPoint{{52, 57, 0}, {51, 60, 0}, {51, 68, 0}, {53, 69, 0}, {56, 69, 0}, {59, 71, 0}, {59, 73, 0}, {59, 75, 3412}, {12, 15, 0}, {14, 15, 0}}
		add("marlon-jan", "吉德家出门步行到村内起点", 3406, []classicWalkPoint{{25, 14, 0}, {17, 15, 0}, {12, 15, 0}, {10, 15, 3400}, {60, 50, 0}})
		add("marlon-house", "① 奇喀喀找马伦领食物", 3400, append([]classicWalkPoint{{60, 50, 0}, {59, 50, 0}}, house...))
		add("marlon-exit", "② 领食物后出屋", 3412, []classicWalkPoint{{14, 15, 0}, {12, 15, 0}, {10, 15, 3400}, {59, 72, 0}})
		trail := []classicWalkPoint{
			{142, 1000, 0}, {146, 994, 0}, {151, 990, 0}, {157, 987, 0}, {163, 983, 0}, {171, 981, 0},
			{177, 983, 0}, {183, 981, 0}, {189, 978, 0}, {194, 974, 0}, {199, 969, 0}, {204, 964, 0},
			{208, 959, 0}, {213, 955, 0}, {219, 952, 0}, {222, 951, 0}, {226, 948, 0}, {231, 946, 0}, {238, 944, 0},
			{245, 941, 0}, {251, 938, 0}, {257, 936, 0}, {262, 933, 0}, {268, 931, 0},
			{273, 927, 0}, {281, 927, 0}, {285, 928, 0}, {292, 929, 0}, {298, 928, 0}}
		add("marlon-field", "④ 出北门到卡特利奴抓捕点", 3400, append([]classicWalkPoint{{58, 49, 0}, {60, 47, 0}, {60, 43, 0}, {60, 40, 200}}, trail...))
		back := make([]classicWalkPoint, 0, len(trail)+len(house)+5)
		for i := len(trail) - 1; i >= 0; i-- {
			back = append(back, trail[i])
		}
		back = append(back, classicWalkPoint{139, 1008, 3400}, classicWalkPoint{60, 43, 0}, classicWalkPoint{60, 47, 0}, classicWalkPoint{58, 49, 0})
		add("marlon-return", "⑤ 从抓捕点步行回马伦身边", 200, append(back, house...))
		break
	}
	return programs
}

// Player travel stops in the village. The existing guided walk, capture
// and named hand-in remain separate actions. Residents use marlonPreparation.
const marlonFlightID = "marlon-flight"

var marlonFlight = activities.Plan{
	ID: marlonFlightID, Title: "马伦的红虎 · 乌鲁力飞奇喀喀", Level: 10, Solo: true, CompletionFloor: 3400, RunMinutes: 3,
	RequirementPhases: true,
	Stage: []activities.Stage{{
		Phase: "accept", Title: "消耗一张奇喀喀羽毛，到村后选第①段找马伦", FreePets: 1, FreeBag: 1,
		Target: activities.Route{Floor: 3400, At: activities.Point{63, 48}, Action: "walk"},
		Travel: []activities.Route{{Floor: 3305, To: 3400, Action: "feather"}, {Floor: 3300, To: 3400, Action: "feather"}},
	}},
}

func fromUli(floor int) bool { return floor == 3305 || floor == 3300 }

func (w *World) marlonFlightGap(e *entity) string {
	if !fromUli(e.floor) {
		return "请从乌鲁力村或药剂师家出发"
	}
	for _, pet := range e.pets.Pets {
		if marlonPet(pet) {
			return "请先寄存已有的卡特利奴"
		}
	}
	_, it := w.residentScriptNamedItem(e, marlonFeather)
	if it == nil {
		return "请备一张奇喀喀村羽毛"
	}
	d := w.itemDef(it)
	if !playerFeatherFits(e, d, 3400) {
		return "请核对奇喀喀村羽毛"
	}
	arg := strings.Join(strings.Fields(d.Argument), " ")
	if !(it.ID == 13066 && arg == "0 3400 63 48" || it.ID == 13046 && arg == "1 3400 63 48") {
		return "奇喀喀村羽毛或落点已变化"
	}
	return ""
}

// Approval for a single feather cannot spend a more expensive group feather.
func (w *World) confirmMarlonFlight(e *entity, task *playerAssistTask) bool {
	_, feather := w.residentScriptNamedItem(e, marlonFeather)
	if feather == nil {
		w.pausePlayerAssistTask(e, "请核对奇喀喀村羽毛")
		return false
	}
	if task.confirmTravelTicket && task.marlonTicketID == feather.ID {
		return true
	}
	task.confirmTravelTicket = false
	task.marlonTicketID = feather.ID
	kind := "单人"
	if feather.ID == 13046 {
		kind = "集体"
	}
	w.pausePlayerAssistForTicket(e, "奇喀喀村"+kind+"羽毛（消耗 1 张）", "请确认飞往奇喀喀村，到村后选第①段找马伦")
	return false
}
