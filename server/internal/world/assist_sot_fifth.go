package world

import (
	"fmt"

	"sa/server/internal/proto"
)

const (
	sotDOut       = "sot-d4-to-katan"
	sotDFifth     = "s2-d920df65e05f-p771"
	sotOutQuest   = sotPrefix + "D-5-out"
	sotFifthQuest = sotPrefix + "D-5-walk"
)

// Reuse the reviewed standalone walk from Katan rather than copying its
// outdoor path. Never spend a feather to hand off to a changed route.
func (w *World) sotFifthReady() bool {
	p := w.importedAssistRoutes[sotDFifth].program
	if p == nil || p.Unavailable != "" || fmt.Sprintf("%x", experienceSourceVersion(p)) != "8497206502bd57fb4b50516d62c1dd889ef75e7cb37e6b817b5b26731a66334a" {
		return false
	}
	exit, ok := w.game.WarpAt(1400, 71, 116)
	return ok && exit.Free == "" && exit.ToFloor == 100 && exit.ToX == 259 && exit.ToY == 171
}

func (w *World) sotOutReady(e *entity) bool {
	p := w.importedAssistRoutes[sotDOut].program
	if e.floor != 10404 || p == nil || p.Unavailable != "" {
		return false
	}
	// Waiting for a resident script slot can move the actor away from
	// the checker. Only the free walk may be rejoined from elsewhere.
	goal := aiWaypoint{x: 32, y: 7}
	return goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) > 0
}

// The standalone Katan walk remains available outside SOT as before.
// Only the resident's quest bids require the D stone and live route.
func (w *World) residentSOTFifthWalk(e *entity) proto.AssistScript {
	if e.party != nil || e.bus != nil || w.aiActors.activeScriptTrials >= 6 || !w.sotFifthReady() {
		return proto.AssistScript{}
	}
	if e.floor == 1400 {
		goal := aiWaypoint{x: 72, y: 98}
		if goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) > 0 {
			return proto.AssistScript{ID: sotFifthQuest, Title: "萨岛环岛 D · 卡坦村到第五站"}
		}
	} else if w.sotOutReady(e) && w.sotFlightSlot(e, 1, 5) < 0 {
		return proto.AssistScript{ID: sotOutQuest, Title: "萨岛环岛 D · 出井到卡坦"}
	}
	return proto.AssistScript{}
}

func sotWalkForBid(id string) string {
	switch id {
	case sotBridgeQuest:
		return sotDFourth
	case sotOutQuest:
		return sotDOut
	case sotFifthQuest:
		return sotDFifth
	}
	return ""
}
