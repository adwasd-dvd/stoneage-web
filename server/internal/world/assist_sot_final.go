package world

import "sa/server/internal/proto"

const (
	sotDSaFinal       = "sot-sa-to-d12"
	sotDMarinaFinal   = "sot-marina-to-d12"
	sotDCaveFinal     = "sot-d11-to-d12"
	sotDPrizeReturn   = "sot-d12-to-marina"
	sotDPrizeVillage  = "sot-marina-to-prize"
	sotSaFinalBuy     = sotPrefix + "D-12-buy-sa"
	sotMarinaFinalBuy = sotPrefix + "D-12-buy"
	sotPrizeBuy       = sotPrefix + "D-13-buy"
)

type sotFinalLeg struct {
	quest, title string
	floor, x, y  int
}

var sotFinalLegs = map[string]sotFinalLeg{
	sotDSaFinal:      {sotPrefix + "D-12-sa", "萨村到第十二站", 1000, 90, 99},
	sotDMarinaFinal:  {sotPrefix + "D-12-marina", "渔村到第十二站", 2000, 76, 65},
	sotDCaveFinal:    {sotPrefix + "D-12-walk", "第十一站步行到第十二站", 10703, 54, 19},
	sotDPrizeReturn:  {sotPrefix + "D-13-return", "第十二站步行回渔村", 100, 82, 508},
	sotDPrizeVillage: {sotPrefix + "D-13-village", "渔村到领奖处", 2000, 67, 69},
}

func (w *World) sotFinalExits(id string) bool {
	exit := func(f, x, y, to, tx, ty int) bool {
		a, ok := w.game.WarpAt(f, x, y)
		return ok && a.Free == "" && a.ToFloor == to && a.ToX == tx && a.ToY == ty
	}
	switch id {
	case sotDSaFinal:
		return exit(1000, 49, 116, 100, 637, 491)
	case sotDMarinaFinal:
		return exit(2000, 74, 34, 100, 79, 615)
	case sotDCaveFinal:
		return exit(10703, 64, 3, 10702, 37, 2) && exit(10702, 22, 3, 10701, 12, 4) && exit(10701, 76, 67, 100, 132, 421)
	case sotDPrizeReturn:
		return exit(100, 78, 615, 2000, 72, 34)
	case sotDPrizeVillage:
		return true
	}
	return false
}

func (w *World) sotFinalReady(id string) bool {
	p := w.importedAssistRoutes[id].program
	return p != nil && p.Unavailable == "" && w.sotFinalExits(id)
}
func sotFinalStart(e *entity, id string) bool {
	switch id {
	case sotDCaveFinal:
		return nearSOT(e, sotStops[1][11], 4)
	case sotDPrizeReturn:
		return nearSOT(e, sotStops[1][12], 4)
	case sotDPrizeVillage:
		return e.floor == 2000 && !nearSOT(e, sotStops[1][13], 12)
	default:
		return e.floor == sotFinalLegs[id].floor
	}
}
func (w *World) sotFinalWalk(e *entity, next int) proto.AssistScript {
	id := sotDCaveFinal
	if next == 13 {
		id = sotDPrizeReturn
		if e.floor == 2000 {
			id = sotDPrizeVillage
		}
	} else if e.floor == 2000 {
		id = sotDMarinaFinal
	} else if e.floor == 1000 {
		id = sotDSaFinal
	}
	if !sotFinalStart(e, id) || !w.sotDWalkAllowed(e, id) || !w.sotFinalReady(id) {
		return proto.AssistScript{}
	}
	leg := sotFinalLegs[id]
	goal := aiWaypoint{x: leg.x, y: leg.y}
	if isResident(e) && (w.aiActors.activeScriptTrials >= 6 || w.aiActors.scripts[id] != w.importedAssistRoutes[id].program || !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) == 0) {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: leg.quest, Title: leg.title}
}
