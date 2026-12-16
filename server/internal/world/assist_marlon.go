package world

import "sa/server/internal/activities"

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
