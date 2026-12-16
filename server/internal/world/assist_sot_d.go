package world

import "sa/server/internal/activities"

const (
	sotBridgeQuest = sotPrefix + "D-4-bridge"
	sotDFirst      = "sot-d0-to-d1"
	sotDSecond     = "sot-d1-to-d2"
	sotDFourth     = "sot-d3-via-sa"
	sotDThird      = "sot-d2-to-d3"
	sotDStoneHint  = "请先核对萨岛 D 线和本站检查石"
)

func nearSOT(e *entity, s sotStop, radius int) bool {
	return e.floor == s.floor && max(abs(e.x-s.x), abs(e.y-s.y)) <= radius
}

func sotDWalkStep(id string) int {
	switch id {
	case sotDFirst:
		return 1
	case sotDSecond:
		return 2
	case sotDFourth:
		return 4
	case sotDOut:
		return 5
	case sotDThird:
		return 3
	}
	return 0
}

func sotDWalkAllowed(e *entity, id string) bool {
	step := sotDWalkStep(id)
	if step == 0 {
		return true
	}
	b, n := sotProgress(e)
	return b == 1 && step == n
}

func (w *World) sotHotelExitReady() bool {
	exit, ok := w.game.WarpAt(1300, 23, 61)
	return ok && exit.Free == "" && exit.ToFloor == 100 && exit.ToX == 621 && exit.ToY == 192
}
func (w *World) stepSOTHotelExit(e *entity, t *playerAssistTask) {
	if !w.sotHotelExitReady() {
		w.finishPlayerAssistTask(e, "stopped", "霍特尔村出口变化，请手动核对")
		return
	}
	route := activities.Route{Floor: 1300, At: activities.Point{23, 61}, To: 100, Action: "walk"}
	w.walkPlayerAssistRoute(e, t, route, aiWaypoint{x: 23, y: 61, exitFloor: 100})
}
