package world

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
)

// Only this quest can answer the native dialogue. The composite script
// still requires a human, including when requested by a general script bid.
const (
	darkTrialQuest    = "king-dark-trial"
	darkTrialApproach = "s2-864e072cc5ae-1"
	darkTrialMaze     = "s2-864e072cc5ae-walk828"
)

func (w *World) darkTrialNPC(floor int) *entity {
	var x, y int
	var fn, file, hash string
	switch floor {
	case 30695:
		x, y, fn, file, hash = 31, 15, "WarpMan", "king/event69_26", "19f006357fcad2781f94ab650661f1db3b6e8d8237db9a559831291953299f7d"
	case 30689:
		x, y, fn, file, hash = 46, 29, "NPCEnemy", "king/event69_23.arg", "376c9e8557954ef9301c86f175a9d0b370c96030f6dee08984befa456983aab0"
	case 30670:
		x, y, fn, file, hash = 15, 5, "ExChangeMan", "king/event69_24", "6ecc5b738afe6fccd514801b007e58e31a971c90aa498515ede790f0add30855"
	default:
		return nil
	}
	var found *entity
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.hidden() || n.x != x || n.y != y {
			continue
		}
		if found != nil || n.name != "柯黑穆肯" || n.npc.Function != fn || !slices.Contains(n.npc.Args, "file:"+file) || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != hash {
			return nil
		}
		found = n
	}
	return found
}

func (w *World) darkTrialReady(e *entity) bool {
	return w.darkTrialEligible(e) && (e.floor == 30670 || !w.belowEncounterHP(e, 65))
}

func (w *World) darkApproachAvailable() bool {
	d := w.importedAssistRoutes[darkTrialApproach]
	return w.residentSharedAssistProgram(d.program) && d.floor == 30695 && d.anchor.x == 31 && d.anchor.y == 16
}

func (w *World) darkMazeAvailable() bool {
	d := w.importedAssistRoutes[darkTrialMaze]
	return w.residentSharedAssistProgram(d.program) && d.floor == 30689 && d.anchor.x == 44 && d.anchor.y == 30
}

func (w *World) darkTrialEligible(e *entity) bool {
	if e.floor != 30695 && e.floor != 30689 && e.floor != 30670 {
		return false
	}
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.party != nil || e.busy() || e.window != nil ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil ||
		!e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || !e.eventDone(71) || !e.eventNow(72) || e.eventDone(72) || e.pets.freeCount() < 1 ||
		w.now().Before(r.nextPetQuest) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: darkTrialQuest}) {
		return false
	}
	if w.darkTrialNPC(e.floor) == nil {
		return false
	}
	if e.floor == 30695 && e.x == 28 && e.y == 45 && !w.darkApproachAvailable() {
		return false
	}
	return e.floor == 30670 || w.darkMazeAvailable()
}

func (w *World) stepDarkTrial(e *entity) bool {
	intent := e.aiActor.resident.intent
	if !w.now().Before(intent.Until) || residentSelectedBid(intent).Quest != darkTrialQuest || !w.darkTrialReady(e) {
		return false
	}
	r := e.aiActor.resident
	n := w.darkTrialNPC(e.floor)
	if chebyshev(e, n) > 1 {
		if e.floor == 30695 && e.x == 28 && e.y == 45 {
			d := w.importedAssistRoutes[darkTrialApproach]
			if w.residentSharedAssistProgram(d.program) && d.floor == 30695 && d.anchor.x == 31 && d.anchor.y == 16 {
				return w.startResidentSharedAssist(e, darkTrialApproach, "暗之界 · 找守门人")
			}
		}
		if e.floor == 30689 && e.x == 12 && (e.y == 34 || e.y == 33) {
			return w.startResidentSharedAssist(e, darkTrialMaze, "暗之界 · 通过迷宫")
		}
		goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
		if e.floor == 30689 && len(w.aiResidentPath(e, goal)) == 0 {
			// A rejoin preserves position but loses the shared route cursor.
			// Only take a reachable forward exit in the original maze script.
			for _, step := range slices.Backward(w.importedAssistRoutes[darkTrialMaze].script.Steps) {
				if step.Action != activities.RouteWarp || step.Floor != e.floor || step.To != e.floor {
					continue
				}
				exit := nativeRouteWaypoint(step)
				if len(w.aiResidentPath(e, exit)) > 0 {
					goal = exit
					break
				}
			}
		}
		x, y := e.x, e.y
		w.walkAIResident(e, goal)
		if e.x == x && e.y == y {
			r.nextPetQuest = w.now().Add(time.Minute)
			return false
		}
		return true
	}
	floor := e.floor
	if floor == 30689 {
		if !w.npcEnemyValid(n) || w.npcEnemyBusy(n) {
			return false
		}
		if reason := w.guardAttackRisk(e, n, "柯黑穆肯"); reason != "" {
			r.nextPetQuest = w.now().Add(3 * time.Minute)
			w.recordAIProfile(e.aiActor, "暂缓挑战", reason)
			return false
		}
	}
	result := e.captureResidentNPC()
	defer func() { e.window = nil; e.residentNPC = nil }()
	w.face(e, n)
	w.talkNPC(e, n)
	for range 8 {
		win := e.window
		if win == nil || win.npc != n.id || result.refused != "" {
			break
		}
		button := 0
		switch floor {
		case 30695:
			if win.seq == seqNewWarpMan && win.event == 1 && win.cost == -1 && win.buttons == BtnYesNo {
				button = BtnYes
			}
		case 30689:
			button = activityReply(activities.Step{Target: activities.Route{Action: "battle"}}, 72, win)
		case 30670:
			button = activityReply(activities.Step{DialogueType: "exchange", Target: activities.Route{Action: "exchange"}}, 72, win)
		}
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if floor == 30695 && e.floor == 30689 && e.x == 12 && e.y == 34 || floor == 30670 && e.eventDone(72) {
		w.saveAIActor(e)
		return true
	}
	if floor == 30689 && e.fight != nil {
		return true
	}
	r.nextPetQuest = w.now().Add(time.Minute)
	return false
}
