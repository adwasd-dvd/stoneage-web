package world

import "sa/server/internal/proto"

const (
	sotRejoinQuest     = sotPrefix + "D-11-rejoin"
	sotDReturnGate     = "sot-d11-return-to-guard"
	sotReturnGateQuest = sotPrefix + "D-11-return"
	sotDGate           = "sot-d10-to-guard"
	sotDThieves        = "sot-guard-to-d11"
	sotGateQuest       = sotPrefix + "D-11-approach"
	sotThievesQuest    = sotPrefix + "D-11-cave"
	sotGateHint        = "请在阿布七层（29,40）向北手动挑战查罕三兄弟。胜利传送到（29,37）后刷新，保留检查石。"
)

func (w *World) sotThievesExits() bool {
	for _, p := range [][6]int{{10006, 14, 91, 10007, 41, 48}, {10007, 34, 8, 100, 191, 425}, {100, 132, 421, 10701, 76, 67}, {10701, 12, 4, 10702, 22, 3}, {10702, 37, 2, 10703, 64, 3}} {
		a, ok := w.game.WarpAt(p[0], p[1], p[2])
		if !ok || a.Free != "" || a.ToFloor != p[3] || a.ToX != p[4] || a.ToY != p[5] {
			return false
		}
	}
	return true
}

// Require the native victory landing at dispatch, not on subsequent
// movement ticks. A failed or cancelled challenge stays south of the guard.
func sotVictoryLanding(e *entity) bool { return e.floor == 10007 && e.x == 29 && e.y == 37 }
func (w *World) sotDWalkStart(e *entity, id string) bool {
	if id == sotDReturnGate {
		return e.floor == fishingVillage && w.sotDWalkAllowed(e, id)
	}
	if sotCDetourRoute(id) {
		return sotWalkForBid(w.sotCDetour(e).ID) == id
	}
	if sotDWalkStep(id) >= 12 {
		return sotFinalStart(e, id) && w.sotDWalkAllowed(e, id)
	}
	return w.sotDWalkAllowed(e, id) && (id != sotDThieves || sotVictoryLanding(e)) && (id != sotDGate || nearSOT(e, sotStops[1][10], 4))
}

func (w *World) sotEleventhWalkOffer(e *entity) proto.AssistScript {
	id, title := sotGateQuest, "第十站到查罕关前"
	if e.floor == fishingVillage {
		id, title = sotReturnGateQuest, "渔村重返查罕关前"
		first := aiWaypoint{x: 76, y: 65}
		if isResident(e) && (!w.sotGuardReturnReady(e) || !first.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, first, 160)) == 0) {
			return proto.AssistScript{}
		}
	} else if sotVictoryLanding(e) {
		id, title = sotThievesQuest, "查罕关后到第十一站"
	}
	route := sotWalkForBid(id)
	p := w.importedAssistRoutes[route].program
	if p == nil || p.Unavailable != "" || !w.sotDWalkStart(e, route) {
		return proto.AssistScript{}
	}
	if isResident(e) && (w.aiActors.activeScriptTrials >= 6 || w.aiActors.scripts[route] != p) {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: id, Title: title}
}

// Returning from the clinic never certifies a win. Require the ordinary
// guard again and let the native challenge validate the landing.
func (w *World) sotGuardReturnReady(e *entity) bool {
	r := e.aiActor.resident
	// Use the existing script cooldown to avoid repeating a costly clinic loop.
	if w.now().Before(r.scriptExperience[sotDReturnGate].Until) || r.defeats != 0 || r.scriptCheckpoint != nil ||
		!w.sotDWalkAllowed(e, sotDReturnGate) || !sotBattle.ready(w, e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sotReturnGateQuest}) {
		return false
	}
	for _, id := range []string{sotDReturnGate, sotDThieves} {
		if !w.sotCProgramReady(id) {
			return false
		}
	}
	return sotGuardian(sotBattle.guard(w, &entity{floor: 10007}, sotBattle.point))
}

// Never infer a victory from the stone. Only retrace public steps on the
// north side to the exact tile accepted by the ordinary departure check.
func (w *World) sotRejoinPath(e *entity) []int {
	r := e.aiActor.resident
	if e.floor != 10007 || e.y >= 39 || sotVictoryLanding(e) || r.defeats != 0 || r.scriptCheckpoint != nil || w.aiActors.activeScriptTrials >= 6 ||
		!w.sotDWalkAllowed(e, sotDThieves) || !w.sotCProgramReady(sotDThieves) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sotRejoinQuest}) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sotThievesQuest}) {
		return nil
	}
	path := w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: 29, y: 37}, 24)
	x, y := e.x, e.y
	for _, d := range path {
		x, y = x+MOVE[d][0], y+MOVE[d][1]
		if _, warp := w.game.WarpAt(e.floor, x, y); warp || y >= 39 {
			return nil
		}
	}
	return path
}
