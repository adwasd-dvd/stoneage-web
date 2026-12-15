package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
)

// These gates have native branches the assistant must never answer for
// the player. A manual pause with To set waits at the same cursor until
// the player reaches the reviewed landing tile, even for same-map gates.
type script2Handoff struct {
	floor           int
	from            activities.Point
	direction, name string
	to              int
	landing         activities.Point
	confirm         []string
}

var script2Handoffs = map[string]script2Handoff{
	"s2-36b04297da5e": {702, activities.Point{213, 26}, "北", "克拉肯", 151, activities.Point{41, 36}, []string{"waitmap", "151", "3", "入门"}},
	"s2-864e072cc5ae": {30695, activities.Point{31, 16}, "北", "柯黑穆肯", 30689, activities.Point{12, 34}, []string{"waitmap", "30689", "3"}},
	"s2-e1fb0e978102": {60040, activities.Point{20, 10}, "东", "少年", 60041, activities.Point{3, 29}, []string{"waitmap", "60041", "6"}},
	"s2-e8f37b3259e2": {10202, activities.Point{21, 28}, "东", "海底洞窟关卡", 10202, activities.Point{21, 33}, nil},
}

func (w *World) script2ManualGate(id string, code [][]string, floor int, at activities.Point) (step activities.NativeRouteStep, arrival activities.Point, used int, ok bool) {
	g, found := script2Handoffs[id]
	if !found || floor != g.floor || at != g.from || !slices.Equal(code[0], []string{"w", "0", "0", g.direction}) {
		return
	}
	x, y := at[0], at[1]
	if g.direction == "北" {
		y--
	} else {
		x++
	}
	warp := fmt.Sprintf("WARP:%d,%d,%d", g.to, g.landing[0], g.landing[1])
	matches := 0
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.x != x || n.y != y {
			continue
		}
		if n.hidden() || n.name != g.name || n.npc.Function != "WarpMan" || !slices.Contains(strings.Split(n.npc.Arg, "|"), warp) {
			return
		}
		matches++
	}
	f := w.game.Floors[g.to]
	if matches != 1 || f == nil || !f.In(g.landing[0], g.landing[1]) {
		return
	}
	i := 1
	take := func(line []string) bool {
		for i < len(code) && code[i][0] == "delay" {
			i++
		}
		if i >= len(code) || !slices.Equal(code[i], line) {
			return false
		}
		i++
		return true
	}
	if g.confirm != nil && !take([]string{"waitdlg", "?", "0", "3"}) {
		return
	}
	if !take([]string{"button", "左键"}) || g.confirm != nil && !take(g.confirm) {
		return
	}
	hint := fmt.Sprintf("请与%s（%d,%d）对话，过关到地图 %d（%d,%d）后点「继续」", g.name, x, y, g.to, g.landing[0], g.landing[1])
	if floor == g.to {
		hint = "请准备通行证。" + hint
	}
	return activities.NativeRouteStep{Floor: floor, At: g.landing, To: g.to, Action: activities.RoutePause, Note: hint}, g.landing, i, true
}
