package world

import "sa/server/internal/proto"

const (
	sotCKatan      = "sot-c9-via-katan"
	sotCSa         = "sot-c9-via-sa"
	sotCKatanQuest = sotPrefix + "C-9-katan"
	sotCSaQuest    = sotPrefix + "C-9-sa"
)

func (w *World) sotCDetourReady(id string) bool {
	gate, found := w.game.WarpAt(100, 622, 194)
	if !found || gate.Free != "" || gate.ToFloor != 1300 || gate.ToX != 24 || gate.ToY != 63 {
		return false
	}
	p := w.importedAssistRoutes[id].program
	if p == nil || p.Unavailable != "" {
		return false
	}
	if id == sotCKatan {
		x, ok := w.game.WarpAt(1400, 71, 116)
		return ok && x.Free == "" && x.ToFloor == 100 && x.ToX == 259 && x.ToY == 171
	}
	x, ok := w.game.WarpAt(1000, 49, 116)
	return id == sotCSa && ok && x.Free == "" && x.ToFloor == 100 && x.ToX == 637 && x.ToY == 491
}

func (w *World) sotCDetour(e *entity) proto.AssistScript {
	route, id, goal := sotCKatan, sotCKatanQuest, aiWaypoint{x: 74, y: 104}
	if e.floor == 1000 {
		route, id, goal = sotCSa, sotCSaQuest, aiWaypoint{x: 92, y: 99}
	} else if e.floor != 1400 {
		return proto.AssistScript{}
	}
	if !w.sotDWalkAllowed(e, route) {
		return proto.AssistScript{}
	}
	if isResident(e) && (w.aiActors.activeScriptTrials >= 6 || !w.sotCProgramReady(route) || route == sotCSa && !w.sotBridgeCanPass(e)) {
		return proto.AssistScript{}
	}
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) == 0 {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: id, Title: w.importedAssistRoutes[route].program.Title}
}

func (w *World) sotCDetourSlot(e *entity) int {
	ready := func(route string) bool {
		return w.sotCDetourReady(route) && (!isResident(e) || w.sotCProgramReady(route))
	}
	if ready(sotCKatan) {
		if slot := w.sotFeather(e, sotFlights[[2]int{1, 4}]); slot >= 0 {
			return slot
		}
	}
	// The last Sa ticket belongs to the prize leg.
	if ready(sotCSa) && (!isResident(e) || w.countItem(e, 13061) > 1 && w.sotBridgeCanPass(e)) {
		return w.sotFeather(e, sotFlights[[2]int{0, 13}])
	}
	return -1
}

const (
	sotCHotelOnly = sotPrefix + "C-9-hotel"
	sotCHotelBuy  = sotPrefix + "C-9-buy-hotel"
	sotCKatanBuy  = sotPrefix + "C-9-buy-katan"
	sotCSaBuy     = sotPrefix + "C-9-buy-sa"
)

func (w *World) sotCHotelOnlyEntry(e *entity) proto.AssistScript {
	if !sotCHolds(e, 9) || e.floor != 1200 {
		return proto.AssistScript{}
	}
	a := w.sotEntry(e)
	if a.Reason != "" || len(a.MaterialIDs) != 2 || sotFlightFor(0, 9, a.MaterialIDs[1]).floor != 1300 {
		return proto.AssistScript{}
	}
	a.ID = sotCHotelOnly
	a.Title = "萨岛环岛 SOT-C · 只飞霍特尔村"
	a.Purpose = "消耗一张霍特尔羽毛，保留检查石。到村后可单独确认补购或直接换石。"
	a.Materials = a.Materials[1:]
	a.Steps = []string{"飞到霍特尔村", "刷新后另选补购或答题"}
	return a
}
func (w *World) sotCHotelDoors() bool {
	a, ok := w.game.WarpAt(1300, 33, 42)
	b, back := w.game.WarpAt(1302, 15, 21)
	return ok && back && a.Free == "" && a.ToFloor == 1302 && a.ToX == 15 && a.ToY == 21 && b.Free == "" && b.ToFloor == 1300 && b.ToX == 33 && b.ToY == 42
}
func (w *World) sotCNinthBid(e *entity) proto.AssistScript {
	if !sotCHolds(e, 9) {
		return proto.AssistScript{}
	}
	if e.floor == 1200 && w.sotCPathReady(9) && w.countItem(e, 13072) == 1 && w.residentDiscretionaryGold(e) >= sotReturnPrice && w.sotCHotelDoors() && w.sotReplacement(e, sotShop(9, 1300)).shop != nil {
		return w.sotCHotelOnlyEntry(e)
	}
	a := w.sotCDetour(e)
	if a.ID != "" || e.floor == 1302 || e.floor == 1300 && max(abs(e.x-27), abs(e.y-23)) <= 4 {
		if buy := w.sotReturnEntry(e); buy.ID != "" && !w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: buy.ID}) {
			return buy
		}
	}
	if e.floor == 1302 && w.sotCHotelDoors() {
		return w.sotEntry(e)
	}
	return a
}

func sotCDetourRoute(id string) bool { return id == sotCKatan || id == sotCSa }
func sotVerifiedWalk(id string) bool {
	return id == sotApproach || sotCDetourRoute(id) || sotDWalkStep(id) >= 11
}
