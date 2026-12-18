package world

import (
	"strings"

	"sa/server/internal/data"
)

// The office entrance has a different fallback landing and can disband a party.
// Inspect only the audited first branch. freeWarpDest itself has side effects
// and must run only on the actual step through the portal.
func officeExit(warp data.Warp) (data.Warp, string, bool) {
	if warp.Floor != 7000 || warp.X != 27 || warp.Y != 161 {
		return warp, "", false
	}
	first, _, ok := strings.Cut(warp.Free, "OVER")
	if !ok {
		return warp, "", false
	}
	cond, _ := data.ArgField(first, "FREE")
	to, _ := data.ArgField(first, "TO")
	if cond != "LV>89&ENDEV=4&ENDEV=81&ENDEV=112&ENDEV=113&ENDEV=114&NOWEV=115&ITEM=20214" || to != "7024,18,19" {
		return warp, "", false
	}
	warp.ToFloor, warp.ToX, warp.ToY = 7024, 18, 19
	return warp, cond, true
}

func (w *World) scriptExit(e *entity, warp data.Warp, dest int) (data.Warp, bool) {
	if warp.Free == "" {
		return warp, warp.ToFloor == dest
	}
	exit, cond, ok := officeExit(warp)
	return exit, ok && exit.ToFloor == dest && e.party == nil && w.passCheck(e, cond)
}

func (w *World) waypointExit(e *entity, wp data.Warp, goal aiWaypoint) bool {
	if goal.princess {
		_, ok := w.princessDoor(e, wp, goal.exitFloor)
		return ok
	}
	if goal.love {
		_, ok := w.loveExit(e, wp, goal.exitFloor)
		return ok
	}
	if goal.kuga {
		_, ok := w.kugaExit(e, wp)
		return ok && goal.exitFloor == 7130
	}
	if wp.Free == "" {
		return wp.ToFloor == goal.exitFloor
	}
	if !goal.office {
		return false
	}
	_, ok := w.scriptExit(e, wp, goal.exitFloor)
	return ok
}
