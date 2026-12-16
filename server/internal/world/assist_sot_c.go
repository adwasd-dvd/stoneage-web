package world

import (
	"fmt"
	"sa/server/internal/proto"
)

const (
	sotCSignup    = sotPrefix + "C-0"
	sotCCompleted = "sot:completed-C"
)

var sotCWalks = [...]string{2: sotFirstWalk, 3: sotThirdWalk, 4: sotFourthWalk, 5: sotFifthWalk, 6: sotSixthWalk, 7: sotSeventhWalk, 8: sotEighthWalk, 9: sotNinthWalk, 10: sotTenthWalk, 11: sotEleventhWalk, 12: sotTwelfthWalk}

func sotCWalkQuest(step int) string { return fmt.Sprintf("%sC-%d-walk", sotPrefix, step) }

func (w *World) sotCPathReady(step int) bool {
	id := sotCWalks[step]
	p := w.importedAssistRoutes[id].program
	return p != nil && p.Unavailable == "" && w.aiActors.scripts[id] == p
}

func (w *World) residentSOTCWalk(e *entity, step int) proto.AssistScript {
	if step < 2 || step > 12 || w.aiActors.activeScriptTrials >= 6 || !nearSOT(e, sotStops[0][step-1], 4) || !w.sotCPathReady(step) {
		return proto.AssistScript{}
	}
	if step == 9 && (w.sotFlightSlot(e, 0, 9) >= 0 || !w.sotBridgeCanPass(e)) || step == 6 && !sotBattle.ready(w, e) || step == 10 && w.sotThief() == nil || step == 11 && w.sotWellGate(e) == nil {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: sotCWalkQuest(step), Title: w.aiActors.scripts[sotCWalks[step]].Title}
}

// Some imported routes can also be started as standalone guides. Only
// a resident that entered a C leg with that stone owes a C continuation.
func sotCWalkStep(id string) int {
	if id == "" {
		return 0
	}
	for i, walk := range sotCWalks {
		if walk == id {
			return i
		}
	}
	return 0
}

func sotCHolds(e *entity, step int) bool {
	b, n := sotProgress(e)
	return b == 0 && n == step && e.party == nil && e.bus == nil && !residentHasFreight(e)
}
