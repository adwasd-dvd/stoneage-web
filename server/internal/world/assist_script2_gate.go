package world

import (
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// script2Gate folds only a single unconditional Yes followed by confirmation
// of a different map. The executor must still talk to the real NPC.
func (w *World) script2Gate(code [][]string, floor int, from activities.Point, gates []string) (step activities.NativeRouteStep, arrival activities.Point, used int, ok bool) {
	line := code[0]
	var point activities.Point
	switch {
	case line[0] == "talk" && len(line) == 3:
		var valid bool
		if point, valid = scriptPoint(line[1:]); !valid {
			return
		}
	case line[0] == "w" && len(line) == 4 && line[1] == "0" && line[2] == "0":
		offset, valid := map[string]activities.Point{"北": {0, -1}, "东北": {1, -1}, "东": {1, 0}, "东南": {1, 1}, "南": {0, 1}, "西南": {-1, 1}, "西": {-1, 0}, "西北": {-1, -1}}[line[3]]
		if !valid {
			return
		}
		point = activities.Point{from[0] + offset[0], from[1] + offset[1]}
	default:
		return
	}
	if max(abs(from[0]-point[0]), abs(from[1]-point[1])) != 1 {
		return
	}
	i := 1
	next := func() []string {
		for i < len(code) && code[i][0] == "delay" {
			i++
		}
		if i == len(code) {
			return nil
		}
		i++
		return code[i-1]
	}
	button := next()
	if !slices.Equal(button, []string{"button", "左键"}) {
		return
	}
	confirm := next()
	if len(confirm) != 3 || confirm[0] != "waitmap" {
		return
	}
	to, err := strconv.Atoi(confirm[1])
	if err != nil || to <= 0 || to == floor {
		return
	}
	step = activities.NativeRouteStep{Action: activities.RouteGate, Floor: floor, At: point, To: to}
	_, arrival, ok = w.script2GateNPC(step, gates)
	return step, arrival, i, ok
}

// A positive MONEY or even a zero-cost paid fallback is not a free gate.
// In the original data MONEY:-1 with an unpriced PayMsg is refusal only.
// ArgField matches substrings, including in dialogue, so reject action keys
// anywhere in the argument rather than trusting field-name prefixes.
func assistGateWithoutCostsOrActions(arg string) bool {
	for _, key := range []string{"NEWWARPMAN", "warp_msg", "NPCPOINT", "PROFESSION", "AddGold", "DelGold", "AddItem", "DelItem", "AddPet", "DelPet", "EvEnd", "EvNow", "Event_End", "Event_Now", "EvClr", "TOXICATION"} {
		if strings.Contains(arg, key) {
			return false
		}
	}
	free, _ := data.ArgField(arg, "FREE")
	message, _ := data.ArgField(arg, "FreeMsg")
	if message == "" || free == "" {
		return false
	}
	money, priced := data.ArgField(arg, "MONEY")
	pay, hasPay := data.ArgField(arg, "PayMsg")
	if priced && money != "-1" || hasPay && (!priced || strings.Contains(pay, "%8d")) {
		return false
	}
	return true
}

func script2FreeGate(arg string, gates []string) bool {
	if !assistGateWithoutCostsOrActions(arg) {
		return false
	}
	free, _ := data.ArgField(arg, "FREE")
	if free == "ALLFREE" {
		return true
	}
	for _, atom := range strings.Split(free, "&") {
		if !gateAtomLevel.MatchString(atom) && !gateAtomEvent.MatchString(atom) {
			return false
		}
	}
	return slices.ContainsFunc(gates, func(g string) bool { _, cond := activities.GateCondition(g); return cond == free })
}

func (w *World) script2GateNPC(step activities.NativeRouteStep, gates []string) (*entity, activities.Point, bool) {
	var npc *entity
	for _, n := range w.floors[step.Floor] {
		if n.npc == nil || n.x != step.At[0] || n.y != step.At[1] {
			continue
		}
		if npc != nil || n.hidden() || n.npc.Function != "WarpMan" || n.npc.X1 != n.npc.X2 || n.npc.Y1 != n.npc.Y2 ||
			n.npc.X != n.x || n.npc.Y != n.y || !script2FreeGate(n.npc.Arg, gates) {
			return nil, activities.Point{}, false
		}
		npc = n
	}
	if npc == nil {
		return nil, activities.Point{}, false
	}
	warp, _ := data.ArgField(npc.npc.Arg, "WARP")
	parts := strings.Split(warp, ",")
	f := w.game.Floors[step.To]
	if len(parts) != 3 || parts[0] != strconv.Itoa(step.To) || f == nil {
		return nil, activities.Point{}, false
	}
	at, valid := scriptPoint(parts[1:])
	return npc, at, valid && f.In(at[0], at[1])
}

func (w *World) script2GateReady(e, npc *entity, step activities.NativeRouteStep, gates []string) bool {
	found, _, ok := w.script2GateNPC(step, gates)
	if !ok || found != npc || e.floor != step.Floor || chebyshev(e, npc) != 1 {
		return false
	}
	free, _ := data.ArgField(npc.npc.Arg, "FREE")
	return free == "ALLFREE" || w.passCheck(e, free)
}
