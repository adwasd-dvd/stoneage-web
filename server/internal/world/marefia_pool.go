package world

import (
	"slices"

	"sa/server/internal/activities"
)

const (
	mmPool       = "s2-43befbcd4f6b"
	mmPoolTicket = "mm-pool-ticket"
	mmRedWalk    = "mm-practice-red"
	mmRedGate    = "人物须满 65 级且完成成人礼，单人通过深红洞窟守人。"
)

var mmRedAnchor = aiWaypoint{x: 6, y: 42}

// Reuse the road, never the late boss fight or its checkpoint. The only
// permitted dialogue is the verified free crossing into the first floor.
func (w *World) withRedPractice(programs []*activities.Script) []*activities.Script {
	var road, inside *activities.Script
	for _, p := range programs {
		if p.ID == mmRedWalk || slices.Contains(p.Aliases, mmRedWalk) {
			return programs
		}
		switch p.ID {
		case toothRoute + "-1":
			road = p
		case toothRoute + "-3":
			inside = p
		}
	}
	if w.game == nil || road == nil || inside == nil || road.Unavailable != "" || inside.Unavailable != "" || !danaChildDetour(road) || road.Floor != 5106 || road.Anchor != (activities.Point{19, 36}) || inside.Floor != 30001 {
		return programs
	}
	p := &activities.Script{ID: mmRedWalk,
		Title: "MM · 70–74 级 · 达那到练宠点", Category: "任务", Folder: "玛蕾菲雅 › 带MM看风景脚本",
		Purpose: mmRedGate + "到 30003 练级，止于三层。",
		Floor:   5106, Anchor: road.Anchor, Entries: []activities.ScriptEntry{{Floor: 5106, Anchor: road.Anchor}}}
	p.Contract = &activities.ScriptContract{Status: activities.ContractPending, Evidence: "原版达那公共道路与免费守人，练宠止于三层。",
		Requires: activities.ContractRequires{At: &activities.ContractPlace{Floor: 5106, Anchor: p.Anchor}, Events: []int{4}, CharLevel: 65, Gates: []string{"守人：LV>64&ENDEV=4"}},
		Produces: activities.ContractProduces{At: &activities.ContractPlace{Floor: 30003, Anchor: activities.Point{mmRedAnchor.x, mmRedAnchor.y}}}}
	// Skip the legacy excursion onto the child NPC in the shop.
	p.Code = [][]string{{"walkpos", "19", "36"}}
	add := func(lines [][]string, end []string) bool {
		for _, l := range lines {
			if slices.Equal(l, end) {
				return true
			}
			switch scriptArg(l, 0) {
			case "walkpos", "chmap", "waitmap":
				p.Code = append(p.Code, l)
			case "delay":
				continue
			case "set":
				if !slices.Equal(l, []string{"set", "自动逃跑", "1"}) {
					return false
				}
			default:
				return false
			}
		}
		return false
	}
	if w.mmRedKeeper() == nil || !add(road.Code[10:], []string{"end"}) {
		return programs
	}
	p.Code = append(p.Code, []string{"walkpos", "44", "41"}, []string{"talk", "45", "41"}, []string{"button", "左键"}, []string{"waitmap", "30001", "3"})
	if !add(inside.Code, []string{"waitmap", "30003", "3"}) {
		return programs
	}
	p.Code = append(p.Code, []string{"waitmap", "30003", "3"}, []string{"walkpos", "6", "42"}, []string{"end"})
	r, err := w.compileScript2Route(p, nil)
	if err != nil || r.Destination.Floor != 30003 || r.Destination.At != p.Contract.Produces.At.Anchor {
		return programs
	}
	return append(programs, p)
}

// Additional floors eligible for a resume probe. The compiled route must
// still include the floor and have a reachable waypoint.
func redPracticeFloor(f int) bool {
	return f >= 30201 && f <= 30205 || f >= 30401 && f <= 30403 || f >= 30505 && f <= 30511 || f == 30502 || f >= 30001 && f <= 30003
}

// A cached route does not authorize a changed, missing or paid crossing.
func (w *World) mmRedKeeper() *entity {
	step := activities.NativeRouteStep{Floor: 30502, At: activities.Point{45, 41}, Action: activities.RouteGate, To: 30001}
	n, at, ok := w.script2GateNPC(step, []string{"守人：LV>64&ENDEV=4"})
	if !ok || at != (activities.Point{29, 14}) {
		return nil
	}
	return n
}
