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
	gateLevel = regexp.MustCompile(`LV>(\d+)`)
	gateItem  = regexp.MustCompile(`ITEM=(\d+)`)
)

// inferContract derives a pending contract for a program that reached its end
// in the isolated replay: the entry, conditions met on the way, what it spent
// and where it ended. Everything stays 待确认 until checked in play.
func inferContract(g *data.Game, e *entry, replay replayResult) *activities.ScriptContract {
	start := entryPoint(e)
	c := &activities.ScriptContract{Status: activities.ContractPending,
		Evidence: fmt.Sprintf("隔离重放：走到末尾，用时 %.1f 分钟（关闭遇敌）", replay.Minutes)}
	c.Requires.At = &activities.ContractPlace{Floor: start.floor, Anchor: activities.Point{start.x, start.y}}
	c.Requires.Gates = slices.Clone(e.Report.Gates)
	for _, gate := range e.Report.Gates {
		for _, m := range gateLevel.FindAllStringSubmatch(gate, -1) {
			if lv, _ := strconv.Atoi(m[1]); lv+1 > c.Requires.CharLevel {
				c.Requires.CharLevel = lv + 1
			}
		}
		for _, m := range gateItem.FindAllStringSubmatch(gate, -1) {
			if id, _ := strconv.Atoi(m[1]); g.Items[id] != nil {
				c.Requires.Items = appendUnique(c.Requires.Items, g.Items[id].Name)
			}
		}
	}
	c.Requires.WildLevel = routeLevels(g, e.Report.Points)
	c.Consumes.Minutes = int(math.Ceil(replay.Minutes))
	if replay.GoldDelta < 0 {
		c.Consumes.Gold = -replay.GoldDelta
	}
	for _, s := range e.Program.steps {
		if len(s) < 2 {
			continue
		}
		switch s[0] {
		case "useitem":
			c.Consumes.Items = appendUnique(c.Consumes.Items, itemLabel(s[1]))
		case "ifitem":
			if len(s) >= 4 && s[2] == "=" || len(s) >= 4 && s[2] == "!=" {
				c.Requires.Items = appendUnique(c.Requires.Items, itemLabel(s[3]))
			}
		case "set":
			if s[1] == "捉宠名称" && len(s) > 2 {
				for _, name := range strings.FieldsFunc(s[2], func(r rune) bool { return r == '|' || r == ',' }) {
					c.Produces.Pets = appendUnique(c.Produces.Pets, strings.TrimSpace(name))
				}
			}
		}
	}
	c.Produces.At = &activities.ContractPlace{Floor: replay.Floor, Anchor: activities.Point(replay.At)}
	return c
}

func itemLabel(name string) string {
	if floor, ok := strings.CutPrefix(name, "feather:"); ok {
		return "精灵的羽毛（飞往地图 " + floor + "）"
	}
	return name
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
