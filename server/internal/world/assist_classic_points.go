package world

import (
	"slices"
	"strconv"

	"sa/server/internal/activities"
)

type classicWalkPoint struct{ x, y, to int }

func (w *World) classicWalkBuilder(list *[]*activities.Script, prefix, evidence string) func(string, string, int, []classicWalkPoint) {
	return func(id, title string, floor int, path []classicWalkPoint) {
		if len(path) == 0 {
			return
		}
		programs := *list
		if slices.ContainsFunc(programs, func(p *activities.Script) bool { return p.ID == id || slices.Contains(p.Aliases, id) }) {
			return
		}
		start := activities.Point{path[0].x, path[0].y}
		p := &activities.Script{
			ID: id, Title: prefix + title, Category: "任务", Folder: "版本任务 › 1.82",
			Floor: floor, Anchor: start, Entries: []activities.ScriptEntry{{Floor: floor, Anchor: start}},
			Purpose:  "仅带路，" + title + "。到站后停止，手动对话或遇敌。",
			Contract: &activities.ScriptContract{Status: activities.ContractPending, Evidence: evidence, Requires: activities.ContractRequires{At: &activities.ContractPlace{Floor: floor, Anchor: start}}},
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
			*list = append(programs, p)
		}
	}
}
