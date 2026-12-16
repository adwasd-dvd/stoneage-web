package world

import "sa/server/internal/proto"

const (
	sotDGate        = "sot-d10-to-guard"
	sotDThieves     = "sot-guard-to-d11"
	sotGateQuest    = sotPrefix + "D-11-approach"
	sotThievesQuest = sotPrefix + "D-11-cave"
	sotGateHint     = "请在阿布七层（29,40）向北手动挑战查罕三兄弟。胜利传送到（29,37）后刷新，保留检查石。"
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
	if sotVictoryLanding(e) {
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
