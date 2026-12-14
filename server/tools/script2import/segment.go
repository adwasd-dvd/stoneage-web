package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Phases of a script: long scripts of the pack chain several of them (walk to
// a town, buy, talk through a quest step, then train). A segment is one
// phase run that can be checked and reused on its own (#530).
const (
	phaseTravel = "travel"
	phaseQuest  = "quest"
	phaseBuy    = "buy"
	phaseTrain  = "train"
	phaseItem   = "item"
	phaseOther  = "other"
	phaseNone   = "" // attaches to a neighbouring phase
)

var phaseLabels = map[string]string{phaseTravel: "赶路", phaseQuest: "任务对话", phaseBuy: "购买",
	phaseTrain: "练级", phaseItem: "道具", phaseOther: "其他"}

// carriedSettings stay in effect across a run's segments; a segment that is
// run on its own starts with the ones the original had set before it.
var carriedSettings = map[string]bool{"自动逃跑": true, "快速行走": true, "快速战斗": true, "走路步伐": true}

func stepPhase(s []string) string {
	if len(s) == 0 {
		return phaseNone
	}
	switch s[0] {
	case "walkpos", "chmap":
		return phaseTravel
	case "w", "talk", "button", "waitdlg", "ifdlg", "npc_keyword", "activity", "input":
		return phaseQuest
	case "buy", "sellitem":
		return phaseBuy
	case "encounter", "waitbattle":
		return phaseTrain
	case "useitem", "pickup", "petmail", "dropitem":
		return phaseItem
	case "set":
		if len(s) >= 3 && s[2] != "0" {
			switch s[1] {
			case "原地遇敌", "快速遇敌", "走动遇敌", "自动捉宠":
				return phaseTrain
			}
		}
		return phaseNone
	case "waitmap", "waitpos", "pause", "delay", "label", "log", "end", "exit", "return":
		return phaseNone
	}
	return phaseOther
}

// phasePattern is the order of phases a program goes through, with repeated
// phases collapsed: "travel>quest>travel".
func phasePattern(steps [][]string) []string {
	var out []string
	for _, s := range steps {
		if p := stepPhase(s); p != phaseNone && (len(out) == 0 || out[len(out)-1] != p) {
			out = append(out, p)
		}
	}
	return out
}

// multiPhase reports a program that chains at least two kinds of work, for
// example travel then a quest step, or travel then training.
func multiPhase(pattern []string) bool {
	kinds := map[string]bool{}
	for _, p := range pattern {
		kinds[p] = true
	}
	return len(kinds) >= 2 && len(pattern) >= 2
}

// segmentAnalysis summarises the phase structure of the readable library
// (ok and fixable scripts). Only aggregate counts are written.
func segmentAnalysis(entries []*entry) string {
	patterns := map[string]int{}
	usable, multi := 0, 0
	kinds := map[string]int{}
	for _, e := range entries {
		if e.Report == nil || e.DuplicateOf != "" {
			continue
		}
		if s := e.status(); s != "ok" && s != "fixable" {
			continue
		}
		usable++
		pattern := phasePattern(e.Program.steps)
		if !multiPhase(pattern) {
			continue
		}
		multi++
		seen := map[string]bool{}
		for _, p := range pattern {
			if !seen[p] {
				seen[p] = true
				kinds[p]++
			}
		}
		key := strings.Join(pattern, ">")
		if len(pattern) > 5 {
			key = strings.Join(pattern[:5], ">") + ">…"
		}
		patterns[key]++
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n## 分段分析\n\n可用和可修的脚本 %d 个，其中串联多个阶段的 %d 个。\n\n", usable, multi)
	fmt.Fprintf(&b, "含各阶段的多阶段脚本数：")
	for _, k := range []string{phaseTravel, phaseQuest, phaseBuy, phaseTrain, phaseItem, phaseOther} {
		fmt.Fprintf(&b, "%s %d；", phaseLabels[k], kinds[k])
	}
	fmt.Fprintf(&b, "\n\n| 阶段顺序 | 脚本数 |\n|---|---|\n")
	keys := make([]string, 0, len(patterns))
	for k := range patterns {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if patterns[a] != patterns[b] {
			return patterns[b] - patterns[a]
		}
		return strings.Compare(a, b)
	})
	for i, k := range keys {
		if i == 25 {
			fmt.Fprintf(&b, "| …其余 %d 种 | |\n", len(keys)-i)
			break
		}
		label := k
		for code, name := range phaseLabels {
			label = strings.ReplaceAll(label, code, name)
		}
		fmt.Fprintf(&b, "| %s | %d |\n", label, patterns[k])
	}
	return b.String()
}

// segment is one phase run of a program, ready to be written as its own
// native program.
type segment struct {
	phase      string
	start, end int // step range [start, end) in the original program
	floor      int
	at         [2]int
	endFloor   int
	endAt      [2]int
	endKnown   bool
	points     [][3]int
	steps      [][]string
	lines      []int
}

// splitSegments cuts a program into phase segments. Waits and delays stay
// with the phase before them (the map change after an NPC's warp belongs to
// the talk), labels with the phase after them. A cut moves back to a label
// when a later segment jumps to it; a program whose jumps would still cross
// a cut is not split. Programs with branches other than labelled waits, or
// with a single phase, return nil.
func splitSegments(p *program) []segment {
	labels := map[string]int{}
	for i, s := range p.steps {
		if len(s) == 2 && s[0] == "label" {
			labels[strings.ToLower(s[1])] = i
		}
	}
	phases := make([]string, len(p.steps))
	last := phaseNone
	for i, s := range p.steps {
		if phase := stepPhase(s); phase == phaseOther || phase == phaseItem && s[0] != "useitem" {
			return nil
		} else if phase != phaseNone {
			last = phase
		}
		phases[i] = last
	}
	// Labels belong to the phase after them; leading neutral steps too.
	next := phaseNone
	for i := len(p.steps) - 1; i >= 0; i-- {
		s := p.steps[i]
		if phase := stepPhase(s); phase != phaseNone {
			next = phase
		} else if len(s) > 0 && s[0] == "label" || phases[i] == phaseNone {
			phases[i] = next
		}
	}
	var cuts []int
	for i := 1; i < len(phases); i++ {
		if phases[i] != phases[i-1] && phases[i] != phaseNone {
			cuts = append(cuts, i)
		}
	}
	if len(cuts) == 0 {
		return nil
	}
	targets := func(s []string) []int {
		target, ok := jumpTarget(s)
		if !ok {
			return nil
		}
		if at, known := labels[strings.ToLower(target)]; known {
			return []int{at}
		}
		return []int{-1} // relative or unknown: never inside a segment
	}
	bounds := append(append([]int{0}, cuts...), len(p.steps))
	// Move a cut back to a label that a step after it jumps to.
	for changed := true; changed; {
		changed = false
		for c := 1; c < len(bounds)-1; c++ {
			for i := bounds[c]; i < bounds[c+1]; i++ {
				for _, t := range targets(p.steps[i]) {
					if t < bounds[c] && t > bounds[c-1] {
						bounds[c], changed = t, true
					}
				}
			}
		}
	}
	for c := 0; c+1 < len(bounds); c++ {
		for i := bounds[c]; i < bounds[c+1]; i++ {
			if s := p.steps[i]; len(s) > 0 && (s[0] == "goto" || s[0] == "call") {
				return nil
			}
			for _, t := range targets(p.steps[i]) {
				if t < bounds[c] || t >= bounds[c+1] {
					return nil
				}
			}
		}
	}
	var out []segment
	floor, x, y, known := 0, 0, 0, false
	for c := 0; c+1 < len(bounds); c++ {
		seg := segment{phase: phaseTravel, start: bounds[c], end: bounds[c+1]}
		if seg.start == seg.end {
			continue
		}
		// A segment is named after the work it does beyond walking.
		for _, kind := range []string{phaseQuest, phaseBuy, phaseTrain, phaseItem} {
			if slices.Contains(phases[seg.start:seg.end], kind) {
				seg.phase = kind
				break
			}
		}
		seg.floor, seg.at = floor, [2]int{x, y}
		if !known {
			for _, s := range p.steps[seg.start:seg.end] {
				if len(s) == 0 {
					continue
				}
				if (s[0] == "walkpos" || s[0] == "chmap") && len(s) >= 3 {
					seg.at = [2]int{scriptInt(s[1]), scriptInt(s[2])}
					break
				}
				if s[0] == "waitmap" && seg.floor == 0 {
					seg.floor = scriptInt(s[1])
				}
			}
		}
		for _, s := range p.steps[seg.start:seg.end] {
			if len(s) == 0 {
				continue
			}
			switch s[0] {
			case "waitmap":
				if f := scriptInt(s[1]); f != floor {
					floor, known = f, false
				}
			case "walkpos", "chmap":
				if len(s) >= 3 {
					x, y, known = scriptInt(s[1]), scriptInt(s[2]), true
					seg.points = append(seg.points, [3]int{floor, x, y})
				}
			case "button", "talk", "w":
				known = false // the NPC may move the character, even on the same map
			}
		}
		if seg.floor == 0 {
			seg.floor = floor
		}
		seg.endFloor, seg.endAt, seg.endKnown = floor, [2]int{x, y}, known
		out = append(out, seg)
	}
	// After a warp the position is only known from the next segment's start.
	for i := 0; i+1 < len(out); i++ {
		if !out[i].endKnown && out[i+1].floor == out[i].endFloor {
			out[i].endAt, out[i].endKnown = out[i+1].at, true
		}
	}
	if len(out) < 2 {
		return nil
	}
	// Merge a segment without any real work (only waits) into the one before.
	for i := 1; i < len(out); i++ {
		if len(out[i].points) == 0 && out[i].phase == phaseTravel {
			out[i-1].end, out[i-1].endFloor, out[i-1].endAt, out[i-1].endKnown = out[i].end, out[i].endFloor, out[i].endAt, out[i].endKnown
			out = slices.Delete(out, i, i+1)
			i--
		}
	}
	if len(out) < 2 {
		return nil
	}
	settings := map[string][]string{}
	var order []string
	for i := range out {
		seg := &out[i]
		first, line := []string{""}, p.lines[seg.start]
		for _, s := range p.steps[seg.start:seg.end] {
			if len(s) > 0 {
				first = s
				break
			}
		}
		if i > 0 {
			for _, name := range order {
				seg.steps = append(seg.steps, settings[name])
				seg.lines = append(seg.lines, line)
			}
			if first[0] != "waitmap" {
				seg.steps = append(seg.steps, []string{"waitmap", strconv.Itoa(seg.floor), "3"})
				seg.lines = append(seg.lines, line)
			}
			if first[0] != "walkpos" && first[0] != "chmap" && first[0] != "waitmap" && seg.at != [2]int{} {
				seg.steps = append(seg.steps, []string{"walkpos", strconv.Itoa(seg.at[0]), strconv.Itoa(seg.at[1])})
				seg.lines = append(seg.lines, line)
			}
		}
		for pc := seg.start; pc < seg.end; pc++ {
			s := p.steps[pc]
			if len(s) == 0 {
				continue
			}
			if s[0] == "set" && len(s) >= 3 && carriedSettings[s[1]] {
				if _, ok := settings[s[1]]; !ok {
					order = append(order, s[1])
				}
				settings[s[1]] = slices.Clone(s)
			}
			seg.steps = append(seg.steps, slices.Clone(s))
			seg.lines = append(seg.lines, p.lines[pc])
		}
		if i < len(out)-1 {
			seg.steps = append(seg.steps, []string{"end"})
			seg.lines = append(seg.lines, p.lines[seg.end-1])
		}
	}
	return out
}

// jumpTarget is the label a step may jump to: the timeout branch of a wait,
// the target of goto and call, the last argument of a condition.
func jumpTarget(s []string) (string, bool) {
	if len(s) < 2 {
		return "", false
	}
	args := s[1:]
	at := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch s[0] {
	case "goto", "call":
		return at(0), true
	case "waitmap", "waitpos", "waitdlg", "waititem", "waitpet":
		ti := 2
		if s[0] == "waitmap" {
			ti = 1
		}
		branch := at(ti)
		if n, err := strconv.Atoi(branch); err == nil && n > 0 && !strings.HasPrefix(branch, "+") {
			branch = at(ti + 1)
		}
		return branch, branch != ""
	}
	if strings.HasPrefix(s[0], "if") || s[0] == "check" {
		return args[len(args)-1], true
	}
	return "", false
}

func scriptInt(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// segmentContract is the pending contract of one segment: where it starts and
// ends, the gates that stand on its own floors, the wild levels on its own
// path and its share of the measured time.
func segmentContract(g *data.Game, e *entry, seg segment, whole *activities.ScriptContract, share float64, last bool) *activities.ScriptContract {
	c := &activities.ScriptContract{Status: activities.ContractPending, Evidence: "片段：" + whole.Evidence}
	c.Requires.At = &activities.ContractPlace{Floor: seg.floor, Anchor: activities.Point(seg.at)}
	floors := map[int]bool{seg.floor: true}
	for _, pt := range seg.points {
		floors[pt[0]] = true
	}
	var gates []string
	for _, gate := range e.Report.Gates {
		name, _ := activities.GateCondition(gate)
		for floor := range floors {
			if slices.ContainsFunc(g.NPCs[floor], func(n data.NPC) bool { return n.Name == name && n.Function == "WarpMan" }) &&
				seg.phase == phaseQuest {
				gates = appendUnique(gates, gate)
			}
		}
	}
	applyGates(g, &c.Requires, gates)
	c.Requires.WildLevel = routeLevels(g, seg.points)
	applySteps(&c.Requires, &c.Consumes, &c.Produces, seg.steps)
	if whole.Consumes.Minutes > 0 {
		c.Consumes.Minutes = max(1, int(math.Ceil(float64(whole.Consumes.Minutes)*share)))
	}
	switch {
	case last && whole.Produces.At != nil:
		c.Produces.At = whole.Produces.At
	case seg.endFloor > 0 && seg.endKnown:
		c.Produces.At = &activities.ContractPlace{Floor: seg.endFloor, Anchor: activities.Point(seg.endAt)}
	}
	if last {
		c.Produces.Pets = slices.Clone(whole.Produces.Pets)
		c.Consumes.Gold = whole.Consumes.Gold
	}
	c.Produces.XP = seg.phase == phaseTrain
	return c
}
