package world

import (
	"sa/server/internal/proto"
)

const (
	sotDEighth     = "sot-d7-to-d8"
	sotDNinth      = "sot-d8-to-d9"
	sotCaveSource  = "s2-d920df65e05f-p1048"
	sotPitSource   = "s2-43788513dec5-p1015"
	sotEighthQuest = sotPrefix + "D-8-walk"
	sotNinthQuest  = sotPrefix + "D-9-walk"
)

// mapwarp.txt has two adjacent arrivals for each outdoor entrance.
// Reject changed conditions and all other landings, including on resume.
func (w *World) sotCaveExits(step int) bool {
	exit := func(f, x, y, to, tx, ty int) bool {
		a, ok := w.game.WarpAt(f, x, y)
		return ok && a.Free == "" && a.ToFloor == to && a.ToX == tx && a.ToY == ty
	}
	switch step {
	case 8:
		return (exit(100, 328, 633, 11001, 0, 43) || exit(100, 328, 633, 11001, 0, 44)) && exit(11001, 44, 5, 11002, 46, 42)
	case 9:
		return exit(11002, 46, 42, 11001, 44, 5) && exit(11001, 0, 43, 100, 328, 633) &&
			(exit(100, 237, 445, 10901, 25, 49) || exit(100, 237, 445, 10901, 26, 49)) && exit(10901, 46, 4, 10912, 6, 3)
	}
	return false
}

func (w *World) sotCaveWalk(e *entity, next int) proto.AssistScript {
	if e.party != nil || e.bus != nil || !nearSOT(e, sotStops[1][next-1], 12) || !w.sotCaveExits(next) {
		return proto.AssistScript{}
	}
	id, title, goal := sotEighthQuest, "第七站到第八站", aiWaypoint{x: 423, y: 540}
	if next == 9 {
		id, title, goal = sotNinthQuest, "第八站到第九站", aiWaypoint{x: 30, y: 44}
	}
	p := w.importedAssistRoutes[sotWalkForBid(id)].program
	if p == nil || p.Unavailable != "" {
		return proto.AssistScript{}
	}
	if isResident(e) && (w.aiActors.activeScriptTrials >= 6 || w.aiActors.scripts[p.ID] != p || !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 48)) == 0) {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: id, Title: title}
}
