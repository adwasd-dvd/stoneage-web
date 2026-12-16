package world

import (
	"slices"

	"sa/server/internal/activities"
)

const sotPassword = "在卡坦有梦德"

func sotThiefLeg(b, next int) bool {
	return b == 0 && next == 10 || b == 1 && next == 3
}

func atSOTThief(e *entity) bool {
	return e.floor == 100 && e.x == 442 && e.y == 127
}

// WarpMan can apply event actions before warping. Only speak to the
// original free, single-destination gate, never broadcast a chat message.
func (w *World) sotThief() *entity {
	for _, n := range w.floors[100] {
		if n.x == 443 && n.y == 127 && n.npc != nil && !n.hidden() && n.npc.Function == "WarpMan" &&
			slices.Contains(n.npc.Args, "file:genout/wpm_100_443_127") &&
			n.npc.Arg == "WARP:11101,33,29|FREE:LV>0|warp_msg:"+sotPassword+"|nomal_msg:干么，有什么事吗？,喂，你看什么看。|" {
			return n
		}
	}
	return nil
}

func (w *World) stepSOTThief(e *entity, t *playerAssistTask) {
	if atSOTThief(e) {
		gate := w.sotThief()
		if gate == nil || t.sotAttempted {
			w.finishPlayerAssistTask(e, "stopped", "请重新确认盗贼入口")
			return
		}
		t.sotAttempted = true
		w.face(e, gate)
		w.warpmanTalk(e, gate, sotPassword)
		if e.floor != 11101 || e.x != 33 || e.y != 29 {
			w.finishPlayerAssistTask(e, "stopped", "暗语未能进入盗贼基地，保留检查石")
		}
		return
	}
	var x, y, to, dx, dy int
	switch e.floor {
	case 11101:
		x, y, to, dx, dy = 64, 5, 11102, 46, 7
	case 11102:
		x, y, to, dx, dy = 9, 44, 11103, 11, 37
	case 11103:
		x, y, to, dx, dy = 7, 3, 11104, 7, 3
	default:
		w.finishPlayerAssistTask(e, "stopped", "请回到盗贼基地")
		return
	}
	exit, ok := w.game.WarpAt(e.floor, x, y)
	if !ok || exit.Free != "" || exit.ToFloor != to || exit.ToX != dx || exit.ToY != dy {
		w.finishPlayerAssistTask(e, "stopped", "盗贼基地出口变化，请手动核对")
		return
	}
	route := activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to, Action: "walk"}
	w.walkPlayerAssistRoute(e, t, route, aiWaypoint{x: x, y: y, exitFloor: to})
}
