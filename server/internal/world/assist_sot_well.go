package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// ⑥ SOT-D 531–587. The C checker is on the landing map. D needs
// the next free exit in the opposite direction.
var sotWellStep = activities.NativeRouteStep{Action: activities.RouteGate, Floor: 1400, At: activities.Point{100, 97}, To: 10402}
var sotWellConditions = []string{"水井的看守：LV>0"}

func (w *World) sotWellGate(e *entity) *entity {
	n, at, ok := w.script2GateNPC(sotWellStep, sotWellConditions)
	if !ok || at != (activities.Point{25, 19}) || n.name != "水井的看守" {
		return nil
	}
	free, _ := data.ArgField(n.npc.Arg, "FREE")
	if free != "LV>0" || !w.passCheck(e, free) {
		return nil
	}
	return n
}

func (w *World) sotWellReady(e *entity) bool {
	exit, ok := w.game.WarpAt(10402, 44, 16)
	return ok && exit.Free == "" && exit.ToFloor == 10404 && exit.ToX == 44 && exit.ToY == 16 && (e.floor == 10402 || w.sotWellGate(e) != nil)
}

func (w *World) stepSOTWell(e *entity, t *playerAssistTask) {
	if e.floor == 10402 {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: 10402, At: activities.Point{44, 16}, To: 10404, Action: "walk"}, aiWaypoint{x: 44, y: 16, exitFloor: 10404})
		return
	}
	if e.x != 99 || e.y != 97 {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: 1400, At: activities.Point{99, 97}, Action: "walk"}, aiWaypoint{x: 99, y: 97})
		return
	}
	n := w.sotWellGate(e)
	if n == nil || !w.script2GateReady(e, n, sotWellStep, sotWellConditions) || e.window != nil || t.sotAttempted {
		w.finishPlayerAssistTask(e, "stopped", "请重新核对水井看守")
		return
	}
	t.sotAttempted = true
	t.answering = true
	defer func() { t.answering = false }()
	w.face(e, n)
	w.talkNPC(e, n)
	if win := e.window; win != nil && win.npc == n.id && win.seq == seqWarpMan && win.buttons&BtnYes != 0 && win.cost == -1 {
		w.npcWindowReply(e.id, n.id, win.seq, BtnYes, "")
	}
	if e.floor != 10402 || e.x != 25 || e.y != 19 {
		w.finishPlayerAssistTask(e, "stopped", "免费下井未成功，请核对入口")
	}
}
