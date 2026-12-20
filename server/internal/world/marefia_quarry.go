package world

import (
	"slices"

	"sa/server/internal/activities"
)

const (
	mmQuarryReturn       = "s2-9cefd2582c82"
	mmQuarryReturnAdvice = "从奇努伊走海底通路回福村，通行费 300 石币。抵达后请先备好福村返程票和药。"
	mmQuarry             = "s2-fd2538a07c3b"
	mmDoor               = "s2-8dcb8360e7ed"
	mmGateRoad           = "gems-gate"
	mmGateAdvice         = "从福村单人出发，人物须满 65 级并完成成人礼。到地图 300（247,223）与守门人对话，进洞后继续。"
)

func (w *World) mmCaveGate() *entity {
	step := activities.NativeRouteStep{Floor: 300, At: activities.Point{247, 222}, Action: activities.RouteGate, To: 30301}
	n, arrival, ok := w.script2GateNPC(step, []string{"LV>64&ENDEV=4"})
	if !ok || arrival != (activities.Point{23, 37}) {
		return nil
	}
	return n
}

// Map 300 occurs on both sides of the cave. Only join a nearby walkable
// segment. The interior roads also visit 30305 and 30306 twice.
func (w *World) mmCaveRoad(e *entity, level, floor int) (string, string) {
	id, advice := mmQuarry, mmGateAdvice
	if level == 65 {
		id, advice = mmDoor, mmDoorAdvice
		if block := w.mmDoorBlock(e, id); block != "" {
			return "", block
		}
	}
	d := w.importedAssistRoutes[id]
	if d.script == nil || d.floor != floor || len(d.script.Steps) == 0 {
		return "", "请检查洞内路线。"
	}
	near := func(r residentTrainingDestination) bool {
		if r.script == nil || len(r.script.Steps) == 0 || !r.script.IncludesFloor(e.floor) {
			return false
		}
		s, index, ok := w.nativeTrainingRouteStep(e, r, -1)
		if !ok {
			return false
		}
		if s.Floor == e.floor && max(abs(e.x-s.At[0]), abs(e.y-s.At[1])) <= 14 {
			return true
		}
		// The route cursor advances when the nearest point has been reached.
		// Some pairs of checkpoints are more than 20 tiles apart.
		if index > 0 && index <= len(r.script.Steps) {
			prev := r.script.Steps[index-1]
			return prev.Floor == e.floor && nativeRouteWaypoint(prev).reached(e.x, e.y)
		}
		return false
	}
	if near(d) {
		if k := w.sceneryKnowledge(e, id); k != nil && k.Phase == "travel" {
			return id, k.Next
		}
		return "", "请检查洞内路线和 MM 状态。"
	}
	if d.script.IncludesFloor(e.floor) && e.floor != 300 {
		return "", "请回到洞内带路点后继续。"
	}
	if w.mmCaveGate() == nil || w.importedAssistRoutes[mmGateRoad].script == nil {
		return "", "请核对守门人和福村路线，暂勿使用羽毛。"
	}
	if e.party != nil || e.char.Level < 65 || !e.eventDone(4) {
		return "", advice
	}
	if e.floor == 300 && max(abs(e.x-247), abs(e.y-222)) == 1 {
		return "", advice
	}
	if near(w.importedAssistRoutes[mmGateRoad]) {
		if full := fordTripFor(level).walk; e.floor == 5000 && near(w.importedAssistRoutes[full]) {
			return full, advice
		}
		return mmGateRoad, advice
	}
	if e.floor != 5000 && e.floor != 300 && !d.script.IncludesFloor(e.floor) && !w.kelFlightBlocked(e) && w.airportFeatherSlot(e) >= 0 {
		return "", "可手动使用福尔德单人羽毛（13065）。" + advice
	}
	return "", advice
}

const (
	mmQuarryFull   = "mm-quarry-60"
	mmDoorFull     = "mm-door-65"
	mmQuarryTicket = "mm-quarry-ticket"
	mmDoorTicket   = "mm-door-ticket"
)

// Retain the standalone interior walks for a character already through
// the gate. For a new departure compile a single route from both sources.
func (w *World) withMMCaveRoads(programs []*activities.Script) []*activities.Script {
	if w.game == nil || w.mmCaveGate() == nil {
		return programs
	}
	var gate *activities.Script
	for _, p := range programs {
		if p.ID == mmGateRoad {
			gate = p
		}
	}
	if gate == nil || gate.Contract == nil || len(gate.Code) == 0 || gate.Unavailable != "" || !slices.Equal(gate.Code[len(gate.Code)-1], []string{"end"}) {
		return programs
	}
	for _, p := range programs {
		id, title := mmQuarryFull, "60级 · 福村到吉鲁采石场"
		if p.ID == mmDoor {
			id, title = mmDoorFull, "65级 · 福村到门的洞窟"
		} else if p.ID != mmQuarry {
			continue
		}
		if slices.ContainsFunc(programs, func(s *activities.Script) bool { return s.ID == id || slices.Contains(s.Aliases, id) }) || p.Floor != 30301 || p.Anchor != (activities.Point{23, 34}) || p.Contract == nil || p.Contract.Produces.At == nil || p.Unavailable != "" || p.Goal != nil || p.Composite() {
			continue
		}
		road, err := w.compileScript2Route(p, nil)
		if err != nil || slices.ContainsFunc(road.Steps, func(s activities.NativeRouteStep) bool {
			return s.Action != activities.RouteWalk && s.Action != activities.RouteWarp
		}) {
			continue
		}
		full := *p
		full.ID, full.Title, full.Purpose = id, "MM · "+title, mmGateAdvice
		full.SourceLines, full.Aliases = nil, nil
		full.Floor, full.Anchor, full.Entries = gate.Floor, gate.Anchor, slices.Clone(gate.Entries)
		c := *p.Contract
		c.Requires.At = gate.Contract.Requires.At
		c.Requires.CharLevel = max(c.Requires.CharLevel, 65)
		c.Requires.Events = append(slices.Clone(c.Requires.Events), 4)
		c.Requires.Gates = append(slices.Clone(c.Requires.Gates), "守门人：LV>64&ENDEV=4")
		if id == mmDoorFull {
			full.Purpose = mmDoorAdvice
			c.Requires.CharLevel = max(c.Requires.CharLevel, 80)
			c.Requires.Gates = append(c.Requires.Gates, "守门人（118,171）："+mmDoorFree)
			c.Requires.FreeBag = max(3, c.Requires.FreeBag)
		}
		c.Evidence = "福村到守门人，原生免费进洞，接 MM 洞内步行段。"
		full.Contract = &c
		full.Code = append(slices.Clone(gate.Code[:len(gate.Code)-1]), []string{"talk", "247", "222"}, []string{"button", "左键"}, []string{"waitmap", "30301", "3"})
		full.Code = append(full.Code, p.Code...)
		if r, err := w.compileScript2Route(&full, nil); err == nil && r.Destination.Floor == road.Destination.Floor && r.Destination.At == road.Destination.At {
			programs = append(programs, &full)
		}
	}
	return programs
}

const mmDeepWalk = "mm-dana-deep"

var mmDeepAnchor = aiWaypoint{x: 13, y: 63}

const mmDanaWalk = "mm-dana-practice"

var mmDanaAnchor = aiWaypoint{x: 29, y: 45}

func (w *World) mmDanaTicket(e *entity) int { return w.marefiaSoloFeather(e, 13067, "0 5106 20 36") }

// Only public paths to the training floors. No brothers' choice or dialogue.
func (w *World) withDanaPractice(programs []*activities.Script) []*activities.Script {
	if w.game == nil {
		return programs
	}
	n := len(programs)
	path := []classicWalkPoint{
		{20, 36, 0}, {17, 49, 5100}, {26, 33, 0}, {46, 37, 0}, {50, 38, 300},
		{514, 150, 0}, {521, 141, 0}, {522, 130, 0}, {518, 119, 0}, {506, 114, 0}, {495, 117, 0}, {485, 122, 0}, {469, 124, 0}, {454, 130, 0}, {439, 133, 0}, {431, 142, 0}, {427, 153, 0}, {417, 155, 0}, {403, 157, 0}, {390, 162, 0}, {378, 168, 0}, {366, 175, 0}, {351, 179, 0}, {339, 185, 0}, {341, 191, 0}, {343, 191, 31701}}
	add := w.classicWalkBuilder(&programs, "MM · ", "达那商店出口及五兄弟公共步行路。")
	add(mmDanaWalk, "60–64 级 · 达那到练宠点", 5106, append(path, classicWalkPoint{mmDanaAnchor.x, mmDanaAnchor.y, 0}))
	add(mmDeepWalk, "65–69 级 · 达那到五层练宠点", 5106, append(path, []classicWalkPoint{{11, 4, 31702}, {37, 41, 31703}, {10, 4, 31704}, {37, 45, 31705}, {mmDeepAnchor.x, mmDeepAnchor.y, 0}}...))
	for _, p := range programs[n:] {
		p.Folder = "玛蕾菲雅 › 带MM看风景脚本"
	}
	return programs
}

func (w *World) danaPracticeHint(e *entity, trip *fordTrip) (string, string) {
	advice := "从达那走到五兄弟洞窟一层 31701（29,45），练到 65 级后留三个空位，换回主战宠，使用福村单人羽毛（13065）。"
	site := trip.site()
	if trip.cap > 65 {
		advice = trip.training() + trip.advice
	}
	d := w.importedAssistRoutes[site.walk]
	if d.script == nil {
		return "", "缺少达那练宠路线。"
	}
	if e.floor == site.floor && max(abs(e.x-site.anchor.x), abs(e.y-site.anchor.y)) <= 2 {
		if trip.cap == 79 {
			return "", "已到深红洞窟七层练宠点。让一代 MM 出战，注意人宠体力，练到 79 级即可。无需挑战首领。"
		}
		return "", advice
	}
	if d.script.IncludesFloor(e.floor) {
		if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
			return site.walk, advice
		}
		return "", advice
	}
	if w.kelFlightBlocked(e) {
		return "", kelNoFlight
	}
	if w.mmDanaTicket(e) >= 0 && w.airportFeatherSlot(e) >= 0 {
		return "", "可手动使用达那单人羽毛（13067）。" + advice
	}
	return "", advice
}
