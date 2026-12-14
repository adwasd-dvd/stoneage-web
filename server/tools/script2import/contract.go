package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// replayResult is one line written by the isolated pilot replay
// (world.TestScript2PilotReplay).
type replayResult struct {
	ID        string  `json:"id"`
	Passed    bool    `json:"passed"`
	Minutes   float64 `json:"minutes"`
	Floor     int     `json:"floor"`
	At        [2]int  `json:"at"`
	GoldDelta int     `json:"gold_delta"`
}

func loadReplay(path string) (map[string]replayResult, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]replayResult{}
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var r replayResult
		if err := json.Unmarshal(scan.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out[r.ID] = r
	}
	return out, scan.Err()
}

var (
	gateLevel = regexp.MustCompile(`^LV>(\d+)$`)
	gateItem  = regexp.MustCompile(`^ITEM=(\d+)(?:\*(\d+))?$`)
	gateEvent = regexp.MustCompile(`^ENDEV=(\d+)$`)
)

// inferContract derives a pending contract for a program. A program that
// reached its end in the isolated replay gets the measured time, gold and
// end point; one that did not is inferred from the route alone. Everything
// stays 待确认 until measured runs match it (docs/脚本契约.md).
func inferContract(g *data.Game, e *entry, replay replayResult, replayed bool) *activities.ScriptContract {
	start := entryPoint(e)
	c := &activities.ScriptContract{Status: activities.ContractPending, Evidence: "静态推断：按路线和守门条件推出，未经重放"}
	if replayed && replay.Passed {
		c.Evidence = fmt.Sprintf("隔离重放：走到末尾，用时 %.1f 分钟（关闭遇敌）", replay.Minutes)
	} else if replayed {
		c.Evidence = "静态推断：隔离重放没有走到末尾，按路线和守门条件推出"
	}
	c.Requires.At = &activities.ContractPlace{Floor: start.floor, Anchor: activities.Point{start.x, start.y}}
	applyGates(g, &c.Requires, e.Report.Gates)
	c.Requires.WildLevel = routeLevels(g, e.Report.Points)
	if replayed && replay.Passed {
		c.Consumes.Minutes = int(math.Ceil(replay.Minutes))
		if replay.GoldDelta < 0 {
			c.Consumes.Gold = -replay.GoldDelta
		}
		c.Produces.At = &activities.ContractPlace{Floor: replay.Floor, Anchor: activities.Point(replay.At)}
	}
	applySteps(&c.Requires, &c.Consumes, &c.Produces, e.Program.steps)
	return c
}

// applyGates records the gates on the way. When a gate has a single
// alternative its level, item and finished-quest conditions also become
// structured requirements, so a missing one gets its own reason and remedy.
func applyGates(g *data.Game, req *activities.ContractRequires, gates []string) {
	for _, gate := range gates {
		req.Gates = appendUnique(req.Gates, gate)
		_, cond := activities.GateCondition(gate)
		if cond == "" || strings.Contains(cond, ",") {
			continue
		}
		for _, atom := range strings.Split(cond, "&") {
			if m := gateLevel.FindStringSubmatch(atom); m != nil {
				if lv, _ := strconv.Atoi(m[1]); lv+1 > req.CharLevel {
					req.CharLevel = lv + 1
				}
			} else if m := gateItem.FindStringSubmatch(atom); m != nil {
				id, _ := strconv.Atoi(m[1])
				count, _ := strconv.Atoi(m[2])
				if def := g.Items[id]; def != nil {
					req.Items = appendItem(req.Items, activities.ContractItem{ID: id, Name: def.Name, Count: max(0, count)})
				}
			} else if m := gateEvent.FindStringSubmatch(atom); m != nil {
				if ev, _ := strconv.Atoi(m[1]); ev > 0 && !slices.Contains(req.Events, ev) {
					req.Events = append(req.Events, ev)
				}
			}
		}
	}
}

func applySteps(req *activities.ContractRequires, use *activities.ContractConsumes, out *activities.ContractProduces, steps [][]string) {
	// A comparison selects a branch. Neither its operand nor a purchase or
	// catch setting inside that branch proves an unconditional prerequisite.
	straight := true
	for _, s := range steps {
		if len(s) == 0 {
			continue
		}
		if _, jump := jumpTarget(s); jump || s[0] == "end" || s[0] == "return" {
			straight = false
		}
		if len(s) < 2 {
			continue
		}
		switch s[0] {
		case "useitem":
			use.Items = appendItem(use.Items, activities.ContractItem{Name: s[1]})
		case "buy":
			if straight && len(s) >= 3 && scriptInt(s[2]) > 0 {
				req.FreeBag = max(1, req.FreeBag)
			}
		case "set":
			if s[1] == "捉宠名称" && len(s) > 2 {
				for _, name := range strings.FieldsFunc(s[2], func(r rune) bool { return r == '|' || r == ',' }) {
					name = strings.TrimSpace(name)
					if straight && name != "" {
						req.FreePetSlots = max(1, req.FreePetSlots)
					}
					out.Pets = appendUnique(out.Pets, name)
				}
			}
		}
	}
}

func appendItem(list []activities.ContractItem, item activities.ContractItem) []activities.ContractItem {
	for _, have := range list {
		if item.ID != 0 && have.ID == item.ID || item.ID == 0 && have.Name == item.Name {
			return list
		}
	}
	return append(list, item)
}

func appendUnique(list []string, v string) []string {
	if v == "" || slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// routeLevels is the range of enemy levels in the encounter areas the route
// walks through (the highest-order area at each point, as in battle).
func routeLevels(g *data.Game, points [][3]int) [2]int {
	if g.Battle == nil {
		return [2]int{}
	}
	lo, hi := 0, 0
	seen := map[int]bool{}
	for _, p := range points {
		var best *data.EncountArea
		for i := range g.Battle.Areas {
			a := &g.Battle.Areas[i]
			if a.Floor == p[0] && a.ZOrder > 0 && p[1] >= a.X1 && p[1] <= a.X2 && p[2] >= a.Y1 && p[2] <= a.Y2 &&
				(best == nil || a.ZOrder > best.ZOrder) {
				best = a
			}
		}
		if best == nil || seen[best.Index*100000+best.Floor] {
			continue
		}
		seen[best.Index*100000+best.Floor] = true
		for _, gid := range best.Groups {
			group := g.Battle.Groups[gid]
			if group == nil {
				continue
			}
			for _, id := range group.Enemies {
				if en := g.Battle.Enemies[id]; en != nil && en.LvMax > 0 {
					if lo == 0 || en.LvMin < lo {
						lo = en.LvMin
					}
					hi = max(hi, en.LvMax)
				}
			}
		}
	}
	return [2]int{lo, hi}
}
