package world

import (
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	sotFirstQuest  = sotPrefix + "D-1-walk"
	sotSecondQuest = sotPrefix + "D-2-walk"
	sotThirdQuest  = sotPrefix + "D-3-walk"
	sotBridgeQuest = sotPrefix + "D-4-bridge"
	sotDFirst      = "sot-d0-to-d1"
	sotDSecond     = "sot-d1-to-d2"
	sotDFourth     = "sot-d3-via-sa"
	sotDThird      = "sot-d2-to-d3"
	sotDStoneHint  = "请先核对萨岛环岛分线和本站检查石"
)

func nearSOT(e *entity, s sotStop, radius int) bool {
	return e.floor == s.floor && max(abs(e.x-s.x), abs(e.y-s.y)) <= radius
}

func sotDWalkStep(id string) int {
	switch id {
	case sotDFirst:
		return 1
	case sotDSecond:
		return 2
	case sotDFourth:
		return 4
	case sotDSaFinal, sotDMarinaFinal, sotDCaveFinal:
		return 12
	case sotDPrizeReturn, sotDPrizeVillage:
		return 13
	case sotDGate, sotDThieves, sotDReturnGate:
		return 11
	case sotDTenth, sotDMarina:
		return 10
	case sotDEighth:
		return 8
	case sotDNinth:
		return 9
	case sotDSeventh:
		return 7
	case sotDMine:
		return 6
	case sotDOut:
		return 5
	case sotDThird:
		return 3
	}
	return 0
}

func (w *World) sotDWalkAllowed(e *entity, id string) bool {
	if sotCDetourRoute(id) {
		return sotCHolds(e, 9) && w.sotCDetourReady(id)
	}
	step := sotDWalkStep(id)
	if step == 0 {
		return true
	}
	b, n := sotProgress(e)
	if b != 1 || step != n {
		return false
	}
	if step < 8 {
		return true
	}
	if e.party != nil || e.bus != nil {
		return false
	}
	if step >= 12 {
		return w.sotFinalExits(id)
	}
	if id == sotDReturnGate {
		return w.sotAbuExits(sotDMarina) && w.sotThievesExits()
	}
	if step == 11 {
		return w.sotThievesExits()
	}
	if step == 10 {
		return w.sotAbuExits(id)
	}
	return w.sotCaveExits(step)
}

func (w *World) sotHotelExitReady() bool {
	exit, ok := w.game.WarpAt(1300, 23, 61)
	return ok && exit.Free == "" && exit.ToFloor == 100 && exit.ToX == 621 && exit.ToY == 192
}
func (w *World) stepSOTHotelExit(e *entity, t *playerAssistTask) {
	if !w.sotHotelExitReady() {
		w.finishPlayerAssistTask(e, "stopped", "霍特尔村出口变化，请手动核对")
		return
	}
	route := activities.Route{Floor: 1300, At: activities.Point{23, 61}, To: 100, Action: "walk"}
	w.walkPlayerAssistRoute(e, t, route, aiWaypoint{x: 23, y: 61, exitFloor: 100})
}

// Start the next outdoor walk only from its previous checker. On the
// shared island floor the destination can be hundreds of tiles away.
func (w *World) residentSOTOpening(e *entity, next int) proto.AssistScript {
	village := next == 1 && e.floor == 1000
	if next < 1 || next > 3 || w.aiActors.activeScriptTrials >= 6 || !village && !nearSOT(e, sotStops[1][next-1], 12) {
		return proto.AssistScript{}
	}
	id := [...]string{"", sotFirstQuest, sotSecondQuest, sotThirdQuest}[next]
	p := w.importedAssistRoutes[sotWalkForBid(id)].program
	if p == nil || p.Unavailable != "" || w.aiActors.scripts[p.ID] != p {
		return proto.AssistScript{}
	}
	// A resident waiting for a free script slot can wander a few tiles.
	// In Sa, a resident can also be partway to the shop after a restart.
	// Outside the village stay near the previous checker.
	goal := [...]aiWaypoint{1: {x: 33, y: 78}, 2: {x: 721, y: 498}, 3: {x: 667, y: 243}}[next]
	limit := 48
	if village {
		limit = 160
	}
	if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, limit)) == 0 {
		return proto.AssistScript{}
	}
	switch next {
	case 2:
		if w.sotFlightSlot(e, 1, 2) >= 0 || !w.sotBridgeCanPass(e) {
			return proto.AssistScript{}
		}
	case 3:
		if w.sotThief() == nil {
			return proto.AssistScript{}
		}
	}
	return proto.AssistScript{ID: id, Title: p.Title}
}

func sotWalkForBid(id string) string {
	if id == sotApproachQuest {
		return sotApproach
	}
	if id != "" {
		if strings.HasPrefix(id, sotPrefix+"C-") {
			for step := 2; step <= 12; step++ {
				if sotCWalkQuest(step) == id {
					return sotCWalks[step]
				}
			}
		}
		for route, leg := range sotFinalLegs {
			if id == leg.quest {
				return route
			}
		}
	}
	switch id {
	case sotFirstQuest:
		return sotDFirst
	case sotSecondQuest:
		return sotDSecond
	case sotThirdQuest:
		return sotDThird
	case sotCKatanQuest:
		return sotCKatan
	case sotCSaQuest:
		return sotCSa
	case sotBridgeQuest:
		return sotDFourth
	case sotReturnGateQuest:
		return sotDReturnGate
	case sotGateQuest:
		return sotDGate
	case sotThievesQuest:
		return sotDThieves
	case sotTenthQuest:
		return sotDTenth
	case sotMarinaQuest:
		return sotDMarina
	case sotEighthQuest:
		return sotDEighth
	case sotNinthQuest:
		return sotDNinth
	case sotSeventhQuest:
		return sotDSeventh
	case sotMineQuest:
		return sotDMine
	case sotInsideQuest:
		return sotDInside
	case sotOutQuest:
		return sotDOut
	case sotFifthQuest:
		return sotDFifth
	}
	return ""
}

// Do not divert a resident with a concrete next leg into a new adult
// rite. A rite already under way retains its normal priority.
func (w *World) residentContinuingSOT(e *entity) bool {
	if e.floor == adultRiteHall || e.eventNow(4) {
		return false
	}
	b, n := sotProgress(e)
	if b != 1 || n < 1 || n > 13 {
		return false
	}
	_, v := w.residentSOT(e)
	return v > 0
}
