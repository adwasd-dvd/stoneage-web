package world

import (
	"slices"
	"strconv"

	"sa/server/internal/activities"
)

const (
	sealFord     = "seal-ford-pool"
	sealTunnel   = "s2-4692bcf73b25"
	sealEntrance = "s2-bb076ffd7c36-walk828"
	sealDescent  = "s2-2854421f3e55"
	sealReturn   = "s2-e40d2567176b"
)

// The pool maze (30621–30628) and material maze (30611–30618) look
// alike but are separated by a story NPC. Never cross that gate implicitly.
func (w *World) withSealRoutes(programs []*activities.Script) []*activities.Script {
	if w.game == nil {
		return programs
	}
	var enabled, down, up bool
	for _, p := range programs {
		if p.ID == sealEntrance && p.Floor == 30621 && p.Unavailable == "" && p.Contract != nil && p.Contract.Produces.At != nil && p.Contract.Produces.At.Floor == 30620 {
			enabled = true
		}
		down = down || p.ID == sealDescent || slices.Contains(p.Aliases, sealDescent)
		up = up || p.ID == sealReturn || slices.Contains(p.Aliases, sealReturn)
	}
	if !enabled {
		return programs
	}
	// The original skips the optional shop via OKF. Preserve the tunnel
	// entry as a separate choice for players already inside.
	for _, p := range programs {
		if p.ID != sealTunnel || p.Floor != 31301 || p.Unavailable != "" || p.Contract == nil {
			continue
		}
		route, err := w.compileScript2Route(p, nil)
		if err != nil || route.Destination.Floor != 40 || route.Destination.At != (activities.Point{9, 10}) {
			break
		}
		path := []classicWalkPoint{{45, 48, 0}, {45, 43, 0}, {47, 29, 0}, {46, 25, 0}, {45, 21, 0}, {46, 18, 31301}}
		walkOnly := true
		for _, step := range route.Steps {
			switch step.Action {
			case activities.RouteWalk, activities.RouteWarp:
				path = append(path, classicWalkPoint{step.At[0], step.At[1], step.To})
			default:
				walkOnly = false
			}
		}
		if !walkOnly {
			break
		}
		w.classicWalkBuilder(&programs, "封印之间 · ", "脚本2 福村经海底通道到水池")(sealFord, "福村直达暗语水池", 5000, path)
		break
	}
	type exit struct{ x, y, to int }
	add := func(id, title, purpose string, from, to activities.ContractPlace, exits []exit) {
		p := &activities.Script{
			ID: id, Title: title, Category: "任务", Folder: "版本任务 › 2.5", Purpose: "仅带路，" + purpose,
			Floor: from.Floor, Anchor: from.Anchor, Entries: []activities.ScriptEntry{{Floor: from.Floor, Anchor: from.Anchor}},
			Contract: &activities.ScriptContract{
				Status: activities.ContractPending, Evidence: "脚本2 封印迷宫，按原生出口带路",
				Requires: activities.ContractRequires{At: &from},
				Produces: activities.ContractProduces{At: &to},
			},
			Code: [][]string{{"waitmap", strconv.Itoa(from.Floor), "3"}, {"set", "自动逃跑", "1"}},
		}
		for _, e := range exits {
			p.Code = append(p.Code, []string{"chmap", strconv.Itoa(e.x), strconv.Itoa(e.y)}, []string{"waitmap", strconv.Itoa(e.to), "3"})
		}
		p.Code = append(p.Code, []string{"end"})
		route, err := w.compileScript2Route(p, nil)
		if err == nil && route.Destination.Floor == to.Floor && route.Destination.At == to.Anchor {
			programs = append(programs, p)
		}
	}
	hall := activities.ContractPlace{Floor: 30619, Anchor: activities.Point{34, 20}}
	first := activities.ContractPlace{Floor: 30611, Anchor: activities.Point{25, 22}}
	if !down {
		start := activities.ContractPlace{Floor: 30619, Anchor: activities.Point{14, 20}}
		add(sealDescent, "封印之间 · 从精灵王大厅下到材料区一层", "从大厅（30619）出发，到一层（30611）后自行打材料。", start, first, []exit{
			{34, 20, 30618}, {7, 42, 30618}, {7, 23, 30618}, {43, 10, 30615}, {25, 22, 30614}, {7, 42, 30614}, {19, 22, 30614}, {43, 30, 30611},
		})
	}
	var exits []exit
	for _, f := range []int{30611, 30615} {
		exits = append(exits, exit{7, 23, f}, exit{44, 4, f + 1}, exit{16, 25, f + 1}, exit{40, 14, f + 2}, exit{26, 29, f + 2}, exit{35, 41, f + 3}, exit{43, 20, f + 3}, exit{43, 40, f + 4})
	}
	for i, id := range sealClimbs {
		if slices.ContainsFunc(programs, func(p *activities.Script) bool { return p.ID == id || slices.Contains(p.Aliases, id) }) {
			continue
		}
		end := []activities.Point{{25, 25}, {24, 23}, {28, 25}}[i]
		title := []string{"二层 · 水原石与水之宝石", "三层 · 火原石与火之宝石", "四层 · 风原石与风之宝石"}[i]
		add(id, "封印之间 · "+title, "从材料区一层向上走，到站后原地遇敌。", first, activities.ContractPlace{Floor: 30612 + i, Anchor: end}, exits[:2*i+2])
	}
	if !up {
		add(sealReturn, "封印之间 · 材料区一层返回精灵王大厅", "从一层（30611）返回大厅（30619），到站后自行换装备或挑战黑暗精灵王。", first, hall, exits)
	}
	return programs
}
