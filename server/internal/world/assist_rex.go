package world

import (
	"slices"
	"strconv"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	rexVillage  = "s2-2634425c03e1"
	rexGate     = rexVillage + "-p314"
	rexChief    = "s2-b4b6788d6e37"
	rexPermit   = rexChief + "-p346"
	rexApproach = "rex-dana-mine"
	rexDig      = "rex-mine-ore"
	rexReturn   = "rex-mine-return"
)

// ⑨暴龙之路. Keep only walking waypoints and the original map exits.
// Buying, encounters, competing and spending the ticket remain separate.
func (w *World) withRexWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(p *activities.Script) bool {
		return p.ID == rexGate && p.Floor == 31805 && p.Unavailable == "" && p.Contract != nil && p.Contract.Produces.At != nil && *p.Contract.Produces.At == (activities.ContractPlace{Floor: 31805, Anchor: activities.Point{22, 5}})
	}) {
		return programs
	}
	type point struct{ x, y, to int }
	add := func(id, title string, floor int, path []point) {
		if slices.ContainsFunc(programs, func(p *activities.Script) bool { return p.ID == id || slices.Contains(p.Aliases, id) }) {
			return
		}
		start := activities.Point{path[0].x, path[0].y}
		p := &activities.Script{
			ID: id, Title: "⑨暴龙之路 · " + title, Category: "任务", Folder: "版本任务 › 1.82",
			Floor: floor, Anchor: start, Entries: []activities.ScriptEntry{{Floor: floor, Anchor: start}},
			Purpose:  "仅带路，" + title + "。到站后停止，手动对话或遇敌。",
			Contract: &activities.ScriptContract{Status: activities.ContractPending, Evidence: "脚本2 ⑨暴龙之路，原生矿山出口", Requires: activities.ContractRequires{At: &activities.ContractPlace{Floor: floor, Anchor: start}}},
			Code:     [][]string{{"waitmap", strconv.Itoa(floor), "3"}, {"set", "自动逃跑", "1"}},
		}
		for _, pt := range path {
			op := "walkpos"
			if pt.to != 0 {
				op = "chmap"
			}
			p.Code = append(p.Code, []string{op, strconv.Itoa(pt.x), strconv.Itoa(pt.y)})
			if pt.to != 0 {
				floor = pt.to
				p.Code = append(p.Code, []string{"waitmap", strconv.Itoa(floor), "3"})
			}
		}
		p.Code = append(p.Code, []string{"end"})
		last := path[len(path)-1]
		end := activities.Point{last.x, last.y}
		p.Contract.Produces.At = &activities.ContractPlace{Floor: floor, Anchor: end}
		route, err := w.compileScript2Route(p, nil)
		if err == nil && route.Destination.Floor == floor && route.Destination.At == end && route.Destination.Encounter == 0 {
			programs = append(programs, p)
		}
	}
	add(rexApproach, "达那到五层帖尼姆", 5106, []point{
		{19, 36, 0}, {17, 49, 5100}, {39, 53, 300}, {483, 196, 31801},
		{37, 25, 0}, {21, 21, 0}, {12, 41, 0}, {6, 25, 31802},
		{22, 15, 0}, {37, 29, 0}, {30, 39, 31803},
		{5, 45, 0}, {3, 15, 0}, {19, 5, 0}, {13, 16, 31804},
		{43, 4, 0}, {43, 12, 0}, {5, 12, 0}, {17, 20, 0}, {5, 28, 0}, {29, 35, 31805}, {19, 22, 0},
	})
	add(rexDig, "五层巴巴洛到三层采矿点", 31805, []point{
		{34, 23, 0}, {44, 40, 31804}, {6, 36, 0}, {16, 28, 0}, {5, 20, 0}, {43, 12, 0}, {43, 4, 0}, {7, 3, 31803}, {20, 17, 0},
	})
	add(rexReturn, "三层采矿点回五层巴巴洛", 31803, []point{
		{20, 17, 0}, {13, 16, 31804}, {43, 4, 0}, {43, 11, 0}, {5, 11, 0}, {16, 20, 0}, {5, 28, 0}, {29, 35, 31805}, {34, 23, 0},
	})
	return programs
}

func (w *World) describeRex(e *entity, entry *proto.AssistScript) {
	switch entry.ID {
	case rexVillage, rexGate, rexChief, rexPermit, rexApproach, rexDig, rexReturn:
	default:
		return
	}
	has := func(id int) bool { return w.exBagEntries(e, id) > 0 }
	var hint string
	switch {
	case has(2527):
		hint = "找五层入场管理人（22,4），确认上楼会消耗一张最上层入场许可证。"
	case e.eventDone(27):
		if !has(2391) {
			hint = "已完成采矿权之争。要再入场，可找帖尼姆手动补票（1000 石币）。"
		} else {
			hint = "已完成采矿权之争，携带其他任务物时请先核对帖尼姆的对话。"
		}
	case has(2533):
		hint = "把采掘权利书交给五层帖尼姆（19,21），换最上层入场许可证。"
	case !e.eventNow(27):
		hint = "30 级起找五层帖尼姆（19,21）接委托。原稿建议成人礼后、65 级以上挑战。"
	case has(2535):
		hint = "持参加许可证找五层矿工巴卡斯挑战，胜后检查采掘权利书。"
	case has(2534):
		hint = "带阿斯玛鲁矿石找五层巴巴洛（33,23）换参加许可证。"
	case has(2536):
		hint = "持巴巴洛的许可证到三层（20,17），手动遇敌打阿斯马尔原石，取得阿斯玛鲁矿石后返回五层。"
	default:
		hint = "找五层巴巴洛（33,23）领采矿用的许可证。"
	}
	entry.Purpose += " " + hint
}
