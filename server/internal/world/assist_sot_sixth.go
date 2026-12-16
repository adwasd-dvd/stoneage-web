package world

import (
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	sotDMine          = "sot-d5-to-mine"
	sotDInside        = "s2-43788513dec5"
	sotMineQuest      = sotPrefix + "D-6-mine"
	sotInsideQuest    = sotPrefix + "D-6-inside"
	sotMinerCondition = "矿工：LV>0"
)

func (w *World) sotMiner(e *entity) *entity {
	step := activities.NativeRouteStep{Action: activities.RouteGate, Floor: 100, At: activities.Point{412, 339}, To: 10601}
	n, at, ok := w.script2GateNPC(step, []string{sotMinerCondition})
	if !ok || n.name != "矿工" || at != (activities.Point{28, 49}) {
		return nil
	}
	free, _ := data.ArgField(n.npc.Arg, "FREE")
	cost, _ := data.ArgField(n.npc.Arg, "MONEY")
	if free != "LV>0" || cost != "-1" || !w.passCheck(e, free) {
		return nil
	}
	return n
}

func (w *World) sotInsideReady() bool {
	p := w.importedAssistRoutes[sotDInside].program
	if p == nil || p.Unavailable != "" || fmt.Sprintf("%x", experienceSourceVersion(p)) != "de1788191b6436bcee1a814f42510efd421a6318508edf6a29d21a1e6f00074e" {
		return false
	}
	exit, ok := w.game.WarpAt(10601, 45, 43)
	return ok && exit.Free == "" && exit.ToFloor == 10602 && exit.ToX == 7 && exit.ToY == 41
}

func (w *World) sotMineReady(e *entity) bool {
	p := w.importedAssistRoutes[sotDMine].program
	exit, ok := w.game.WarpAt(1000, 49, 116)
	return p != nil && p.Unavailable == "" && ok && exit.Free == "" && exit.ToFloor == 100 && exit.ToX == 637 && exit.ToY == 491 && e.party == nil && e.bus == nil && w.sotMiner(e) != nil && w.sotInsideReady()
}

func (w *World) residentSOTSixthWalk(e *entity) proto.AssistScript {
	if w.aiActors.activeScriptTrials >= 6 {
		return proto.AssistScript{}
	}
	var id string
	var goal aiWaypoint
	switch {
	case e.floor == 1000 && w.sotMineReady(e):
		id, goal = sotMineQuest, aiWaypoint{x: 97, y: 121}
	case e.floor == 10601 && w.sotInsideReady():
		id, goal = sotInsideQuest, aiWaypoint{x: 29, y: 40}
	default:
		return proto.AssistScript{}
	}
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) == 0 {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: id, Title: w.importedAssistRoutes[sotWalkForBid(id)].program.Title}
}
