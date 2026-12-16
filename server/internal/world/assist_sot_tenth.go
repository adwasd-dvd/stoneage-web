package world

import "sa/server/internal/proto"

const (
	sotDTenth         = "sot-d9-to-d10"
	sotDMarina        = "sot-d10-via-marina"
	sotAbuSource      = "s2-43788513dec5-p1437"
	sotTenthQuest     = sotPrefix + "D-10-walk"
	sotMarinaQuest    = sotPrefix + "D-10-marina"
	sotMarinaPurchase = sotPrefix + "D-10-buy"
)

// ⑥ SOT-D 1174–1515. Both departures join at Abu. A closed village
// exit must not prevent the walk out of the mine, or vice versa.
func (w *World) sotAbuExits(id string) bool {
	exit := func(f, x, y, to, tx, ty int) bool {
		a, ok := w.game.WarpAt(f, x, y)
		return ok && a.Free == "" && a.ToFloor == to && a.ToX == tx && a.ToY == ty
	}
	switch id {
	case sotDTenth:
		if !exit(10912, 6, 3, 10901, 46, 4) || !exit(10901, 26, 49, 100, 237, 445) {
			return false
		}
	case sotDMarina:
		if !exit(2000, 74, 34, 100, 79, 615) {
			return false
		}
	default:
		return false
	}
	return exit(100, 191, 365, 10001, 40, 3) && exit(10001, 25, 42, 10002, 16, 41) &&
		exit(10002, 8, 18, 10003, 26, 25) && exit(10003, 36, 3, 10004, 26, 25) &&
		exit(10004, 24, 33, 10005, 47, 23) && exit(10005, 19, 26, 10006, 17, 3)
}

func (w *World) sotAbuReady(id string) bool {
	p := w.importedAssistRoutes[id].program
	return p != nil && p.Unavailable == "" && w.sotAbuExits(id)
}
func (w *World) sotAbuWalk(e *entity) proto.AssistScript {
	if e.party != nil || e.bus != nil {
		return proto.AssistScript{}
	}
	id, title, goal := sotTenthQuest, "第九站步行到第十站", aiWaypoint{x: 30, y: 5}
	if e.floor == 2000 {
		id, title, goal = sotMarinaQuest, "渔村到第十站", aiWaypoint{x: 76, y: 65}
	} else if !nearSOT(e, sotStops[1][9], 12) {
		return proto.AssistScript{}
	}
	route := sotWalkForBid(id)
	if !w.sotAbuReady(route) {
		return proto.AssistScript{}
	}
	if isResident(e) && (w.aiActors.activeScriptTrials >= 6 || w.aiActors.scripts[route] != w.importedAssistRoutes[route].program || !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) == 0) {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: id, Title: title}
}
