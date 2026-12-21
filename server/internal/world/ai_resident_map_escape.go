package world

import (
	"sa/server/internal/activities"
	"time"
)

// A walk retry is local to one resident and one place. Waiting for a
// timed entrance or an occupied tile does not establish a navigation fault.
type residentMapEscape struct {
	lastMiss, nextLogin, nextRecall time.Time
	pending                         *residentReentry
}

type residentReentry struct {
	from         *entity
	floor, x, y  int
	script, next *residentScriptRun
}

func (w *World) residentEscapeSafe(e *entity) bool {
	if !isResident(e) || e.busy() || e.party != nil || e.assistTask != nil || e.assistOffer != nil || e.aiPending != nil || e.stay || e.floor == ticketFloor || e.inTransmigration {
		return false
	}
	p := e.aiActor
	r := p.resident
	if p.entity != e || w.players[e.id] != e || p.owner != nil || p.retiring || p.inSceneryTalk || p.sparring || p.planning || p.chatting || r.sharedAssist != nil || r.stockTrip != nil || r.captureStorage != nil || r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil || r.scriptCheckpoint != nil || w.residentTripCommitment(e) != "" || w.residentWorkResumePending(e) {
		return false
	}
	// Doctor trips retain live pet pointers across ticks.
	if r.doctorFirst != nil || r.doctorTraining != nil || r.doctorOut != nil || r.doctorPet != nil {
		return false
	}
	if l := r.workLedger; l != nil && (l.planner.withdrawal != nil || l.planner.pending != nil) {
		return false
	}
	_, block := w.checkReturnHome(e)
	return block == returnHomeAllowed
}

func (w *World) canReenterResident(e *entity) bool {
	if !w.residentEscapeSafe(e) || w.now().Before(e.aiActor.resident.escape.nextLogin) || waterFloors[e.floor] || e.window != nil || e.noenemy > 0 || e.water > 0 || e.tohelos.steps > 0 || e.metamo != nil || e.toxicated || w.followPetOf(e) != nil {
		return false
	}
	r := e.aiActor.resident
	// Rebuilding the roster would invalidate session pet references
	// and reset the next feeding time for incubating eggs.
	if r.marlon != nil || r.marlonPrep != nil || r.petSwap != nil || r.abuPracticePet != nil || r.freshCapture != nil || r.practicePet != nil || r.previousBattlePet != nil || w.now().Before(r.seaPetPrepUntil) {
		return false
	}
	if e.pets != nil {
		for _, pet := range e.pets.Pets {
			if pet.incubating() {
				return false
			}
		}
	}
	if r.script != nil && (r.script.mountChosen || r.script.battleChosen || r.returning || r.script.help != nil || w.residentPauseExclusion(r.script) != "" || w.aiActors.scripts[r.script.entryID] == nil) {
		return false
	}
	return true
}

func (w *World) requestResidentReentry(e *entity) bool {
	if !w.canReenterResident(e) {
		return false
	}
	r := e.aiActor.resident
	q := &residentReentry{from: e, floor: e.floor, x: e.x, y: e.y, script: r.script}
	if r.script != nil {
		// Stage the next instruction without changing the running cursor.
		next := *r.script
		next.advance()
		next.acted, next.stagnant, next.lastFloor = true, 0, 0
		cp := w.residentScriptCheckpoint(e, &next, true)
		if cp == nil {
			return false
		}
		if why, wait := w.residentCheckpointProblem(e, cp); why != "" || wait {
			return false
		}
		q.next = &next
	}
	r.escape.pending = q
	return true
}

// Only replace the entity after its scheduled action has unwound. A
// normal logout persists inventory and a supported script's next step.
func (w *World) finishResidentReentry(e *entity) bool {
	p := e.aiActor
	r := p.resident
	q := r.escape.pending
	r.escape.pending = nil
	if q == nil || q.from != e || q.floor != e.floor || q.x != e.x || q.y != e.y || q.script != r.script || !w.canReenterResident(e) {
		return false
	}
	if q.script != nil {
		if q.next.pc != q.script.pc+1 || q.next.script != q.script.script {
			return false
		}
		r.script = q.next
		if w.trySuspendResidentScript(e, "原地重登") != "" {
			r.script = q.script
			return false
		}
	}
	r.escape.nextLogin = w.now().Add(10 * time.Minute)
	r.path, r.blockedWalk = nil, 0
	w.removeAIActor(p)
	fresh := w.placeAIActor(p, q.floor, q.x, q.y)
	if fresh != nil {
		w.recordAIProfile(p, "路线恢复", "原地重新登录，重新寻路")
		p.nextStep = w.now().Add(time.Second)
	}
	return true
}

func (w *World) noteResidentNoPath(e *entity, goal aiWaypoint) {
	r, now := e.aiActor.resident, w.now()
	if r.script != nil || !w.aiActors.adaptiveTraining || goal.reached(e.x, e.y) {
		return
	}
	if w.playerOnScriptTarget(e.floor, activities.Point{goal.x, goal.y}) {
		r.blockedWalk = 0
		return
	}
	if warp, ok := w.game.WarpAt(e.floor, goal.x, goal.y); ok && w.warpClosedReason(warp) != "" {
		r.blockedWalk = 0
		return
	}
	if now.Sub(r.escape.lastMiss) > 15*time.Second {
		r.blockedWalk = 0
	}
	if r.blockedWalk > 0 && now.Sub(r.escape.lastMiss) < 4*time.Second {
		return
	}
	r.escape.lastMiss = now
	r.pathFloor, r.pathX, r.pathY = e.floor, e.x, e.y
	r.blockedWalk++
	if r.blockedWalk < 4 {
		return
	}
	r.blockedWalk = 0
	if now.Before(r.escape.nextRecall) || !w.residentEscapeSafe(e) || len(w.findAIResidentPath(e, e.x, e.y, goal, 0, false)) != 0 {
		return
	}
	if w.requestResidentReentry(e) {
		return
	}
	r.escape.nextRecall = now.Add(10 * time.Minute)
	w.resetResidentAtRecordPoint(e, "连续找不到通路，已按原生规则返回记录点")
}
