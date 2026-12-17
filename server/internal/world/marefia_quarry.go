package world

import "sa/server/internal/activities"

const (
	mmQuarry     = "s2-fd2538a07c3b"
	mmDoor       = "s2-8dcb8360e7ed"
	mmGateRoad   = "gems-gate"
	mmGateAdvice = "从福村单人出发，人物须满 65 级并完成成人礼。到地图 300（247,223）与守门人对话，进洞后继续。"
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
	id := mmQuarry
	if level == 65 {
		id = mmDoor
	}
	d := w.importedAssistRoutes[id]
	if d.script == nil || d.floor != floor || len(d.script.Steps) == 0 {
		return "", "请检查洞内路线。"
	}
	near := func(r residentTrainingDestination) bool {
		if r.script == nil || len(r.script.Steps) == 0 || !r.script.IncludesFloor(e.floor) {
			return false
		}
		s, _, ok := w.nativeTrainingRouteStep(e, r, -1)
		return ok && max(abs(e.x-s.At[0]), abs(e.y-s.At[1])) <= 14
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
		return "", mmGateAdvice
	}
	if e.floor == 300 && max(abs(e.x-247), abs(e.y-222)) == 1 {
		return "", mmGateAdvice
	}
	if near(w.importedAssistRoutes[mmGateRoad]) {
		return mmGateRoad, mmGateAdvice
	}
	if e.floor != 5000 && e.floor != 300 && !d.script.IncludesFloor(e.floor) && !w.kelFlightBlocked(e) && w.airportFeatherSlot(e) >= 0 {
		return "", "可手动使用福尔德单人羽毛（13065）。" + mmGateAdvice
	}
	return "", mmGateAdvice
}
