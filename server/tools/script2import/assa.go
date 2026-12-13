package main

import (
	"fmt"
	"strconv"
	"strings"

	"sa/server/internal/activities"
)

// loadOldRoute promotes a linear ASSA program after checking it against the
// same map data as script2. Arbitrary legacy control flow stays in its library.
func loadOldRoute(path, id string, w *world) (*entry, error) {
	scripts, err := activities.LoadScripts(path)
	if err != nil {
		return nil, err
	}
	for _, script := range scripts {
		if script.ID == id {
			return translateOldRoute(script, w)
		}
	}
	return nil, fmt.Errorf("旧脚本库没有程序 %s", id)
}

func translateOldRoute(script *activities.Script, w *world) (*entry, error) {
	if script.Unavailable != "" || len(script.Entries) != 1 || script.StartItem != "" ||
		script.StartFeather != 0 || len(script.RequiredItems) != 0 || script.AutoMinLevel != 0 || script.Goal != nil {
		return nil, fmt.Errorf("%s 缺少唯一可用入口", script.ID)
	}
	start := script.Entries[0]
	x, y := start.Anchor[0], start.Anchor[1]
	f := w.floors[start.Floor]
	if f == nil || !w.walkable(f, x, y) {
		return nil, fmt.Errorf("%s 的旧入口不可走", script.ID)
	}
	p := &program{start: &startPoint{start.Floor, x, y}}
	p.steps = [][]string{{"waitmap", strconv.Itoa(start.Floor)}}
	p.lines = []int{0}
	operands := map[string]int{"walkpos": 2, "chmap": 2, "waitmap": 1, "delay": 1, "end": 0}
	for pc, step := range script.Code {
		if len(step) == 0 || step[0] == "label" {
			continue // no jumps are permitted below
		}
		minArgs, allowed := operands[step[0]]
		if !allowed || len(step) <= minArgs || p.steps[len(p.steps)-1][0] == "end" {
			return nil, fmt.Errorf("%s 第 %d 行无法转成线性路线", script.ID, script.Line(pc))
		}
		line := append([]string(nil), step[:minArgs+1]...)
		for _, arg := range line[1:] {
			if _, err := strconv.Atoi(arg); err != nil {
				return nil, fmt.Errorf("%s 第 %d 行含非数字参数", script.ID, script.Line(pc))
			}
		}
		// Legacy map waits carry client-specific timeout and error offsets.
		// The promoted route uses the native map assertion and failure path.
		p.steps = append(p.steps, line)
		p.lines = append(p.lines, script.Line(pc))
	}
	if p.steps[len(p.steps)-1][0] != "end" {
		p.steps = append(p.steps, []string{"end"})
		p.lines = append(p.lines, 0)
	}

	r := w.validate(p)
	e := &entry{ID: script.ID, Title: script.Title, Category: script.Category, Rel: script.ID, Program: p, Report: r}
	if !pilotReady(e) || len(r.Gates) > 0 {
		return nil, fmt.Errorf("%s 未通过本服固定路线校验（%s）：%s", script.ID, r.status(),
			strings.Join([]string{firstFindings(r.Errors, 3), firstFindings(r.Warnings, 3)}, "；"))
	}
	return e, nil
}
