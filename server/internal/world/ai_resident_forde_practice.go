package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	residentFordePracticeLimit = 2
	fordeSouthTrainingRoute    = "giiru-forde-south-training"
)

func fordeSouthTrainingLanding(warp data.Warp, route *activities.NativeRoute) bool {
	return route != nil && warp.Free == "" && warp.ToFloor == route.Destination.Floor &&
		warp.ToX == route.Destination.At[0] && warp.ToY == route.Destination.At[1]
}

type residentFordePractice struct {
	door, anchor, returnDoor      aiWaypoint
	peer                          *entity
	until                         time.Time
	encounter, battles, xp, petXP int
	unsafe, walkingBack           bool
}

func (w *World) residentFordeMemberReady(e *entity) bool {
	if !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	pet := w.petAt(e, e.pets.Battle)
	return decisionHP(e.char.HP, hp) >= 75 && pet.HP*2 >= w.petMaxHP(pet) &&
		w.petLoyalty(e, pet) >= residentSafeBattleLoyalty
}

func (w *World) residentFordePracticeReady(e *entity, peer *entity) bool {
	r := e.aiActor.resident
	if (e.floor != 5000 && e.floor != 300) || e.bus != nil || r.returning || r.script != nil ||
		r.nativeRouteID != "" || r.supportAssembly != nil || residentHasFreight(e) ||
		w.game.Battle == nil || w.Rules.EncounterRate <= 0 || !w.residentFordeMemberReady(e) {
		return false
	}
	if peer == nil {
		return e.party == nil
	}
	return residentSupportTrainingPeer(e) == peer && w.residentFordeMemberReady(peer)
}

func (w *World) startResidentFordePractice(e *entity) bool {
	if e.floor != 5000 || w.now().Before(e.aiActor.resident.training.nextFordePractice) ||
		!w.residentFordePracticeReady(e, nil) {
		return false
	}
	practice := w.findResidentFordePractice(e, nil)
	if practice == nil {
		return false
	}
	w.beginResidentFordePractice(e, practice)
	return w.stepResidentFordePractice(e)
}

// Preview with a real possible party and the same admission checks used
// after departure. The preview never changes either actor or their pets.
func (w *World) previewResidentFordePairPractice(e, peer *entity) *residentFordePractice {
	if w.now().Before(e.aiActor.resident.training.nextFordePractice) {
		return nil
	}
	leader, profile, resident := *e, *e.aiActor, *e.aiActor.resident
	ally, allyProfile := *peer, *peer.aiActor
	team := &party{}
	leader.aiActor, leader.party, profile.resident = &profile, team, &resident
	ally.aiActor, ally.party, allyProfile.owner = &allyProfile, team, &leader
	team.slots[0], team.slots[1] = &leader, &ally
	resident.supportPeers = [2]*entity{&ally}
	resident.residentTeamUntil = w.now().Add(time.Minute)
	if !w.residentFordePracticeReady(&leader, &ally) {
		return nil
	}
	practice := w.findResidentFordePractice(&leader, &ally)
	if practice != nil {
		practice.peer = peer
	}
	return practice
}

func (w *World) beginResidentFordePractice(e *entity, practice *residentFordePractice) {
	t := &e.aiActor.resident.training
	practice.until = w.now().Add(3 * time.Minute)
	t.fordePractice = practice
	t.nextFordePractice = w.now().Add(30 * time.Minute)
}

func (w *World) findResidentFordePractice(e, peer *entity) *residentFordePractice {
	var best *residentFordePractice
	distance := residentTrainingGateReturnSteps + 1
	for point, warp := range w.game.Warps[e.floor] {
		if warp.Free != "" || warp.ToFloor != 300 {
			continue
		}
		door := aiWaypoint{x: point[0], y: point[1], exitFloor: warp.ToFloor}
		steps := len(w.searchAIResidentPath(e, e.x, e.y, door, residentTrainingGateReturnSteps))
		if steps == 0 && !door.reached(e.x, e.y) || steps > distance {
			continue
		}
		if best != nil && steps == distance && (door.x > best.door.x || door.x == best.door.x && door.y >= best.door.y) {
			continue
		}
		landing := *e
		landing.floor, landing.x, landing.y = warp.ToFloor, warp.ToX, warp.ToY
		var anchor aiWaypoint
		if peer == nil {
			var ok bool
			anchor, ok = w.residentWiderTrainingAnchor(&landing, residentTrainingGateReturnSteps)
			if !ok {
				continue
			}
		} else {
			// Reserve the pair for the south gate where it can train
			// immediately and return without a long outdoor approach.
			south := residentNativeRouteByID(fordeSouthTrainingRoute)
			if !fordeSouthTrainingLanding(warp, south) {
				continue
			}
			ally, team := *peer, *e.party
			ally.floor, ally.x, ally.y = landing.floor, landing.x, landing.y
			team.slots[0], team.slots[1] = &landing, &ally
			landing.party = &team
			dest := residentTrainingDestination{floor: landing.floor, script: south, anchor: aiWaypoint{x: landing.x, y: landing.y}}
			var blocked string
			anchor, blocked = w.inspectResidentTrainingAnchor(&landing, dest)
			if blocked != "" {
				continue
			}
		}
		returnDoor, ok := w.residentFordePracticeReturn(&landing, anchor)
		if !ok {
			continue
		}
		area := w.game.Battle.AreaAt(landing.floor, anchor.x, anchor.y)
		best = &residentFordePractice{door: door, anchor: anchor, returnDoor: returnDoor, encounter: area.Index}
		distance = steps
	}
	return best
}

func (w *World) residentFordePracticeReturn(landing *entity, anchor aiWaypoint) (aiWaypoint, bool) {
	probe := *landing
	probe.x, probe.y = anchor.x, anchor.y
	best := aiWaypoint{}
	distance := residentTrainingGateReturnSteps + 1
	for point, warp := range w.game.Warps[landing.floor] {
		if warp.Free != "" || warp.ToFloor != 5000 ||
			max(abs(point[0]-landing.x), abs(point[1]-landing.y)) > 8 {
			continue
		}
		door := aiWaypoint{x: point[0], y: point[1], exitFloor: warp.ToFloor}
		steps := len(w.searchAIResidentPath(&probe, probe.x, probe.y, door, residentTrainingGateReturnSteps))
		if steps == 0 && !door.reached(probe.x, probe.y) || steps > distance ||
			steps == distance && (door.x > best.x || door.x == best.x && door.y >= best.y) {
			continue
		}
		best, distance = door, steps
	}
	return best, best.exitFloor != 0
}

func (w *World) stepResidentFordePractice(e *entity) bool {
	r := e.aiActor.resident
	t := &r.training
	step := t.fordePractice
	if step == nil {
		return false
	}
	stop := func() bool {
		t.fordePractice = nil
		t.nextAdvice = w.now().Add(45 * time.Second)
		return false
	}
	peer := step.peer
	if e.party != nil && (peer == nil || residentSupportTrainingPeer(e) != peer) ||
		e.bus != nil || r.script != nil || r.nativeRouteID != "" || residentHasFreight(e) ||
		e.floor != 5000 && e.floor != step.door.exitFloor {
		return stop()
	}
	if peer != nil && e.party == nil {
		step.walkingBack = true
		w.releaseFordePracticePeer(e, step)
	}
	if step.walkingBack && e.floor == 5000 {
		return stop()
	}
	ready := w.residentFordePracticeReady(e, step.peer) && w.now().Before(step.until)
	if !step.walkingBack && e.floor == 5000 {
		if ready && w.walkPublicResidentExitWithin(e, step.door, "走福尔德原生村门，去近处练级", residentTrainingGateReturnSteps) {
			return true
		}
		w.releaseFordePracticePeer(e, step)
		return stop()
	}
	if !step.walkingBack && ready && !step.unsafe && step.battles < residentFordePracticeLimit {
		area := w.game.Battle.AreaAt(e.floor, step.anchor.x, step.anchor.y)
		if w.residentTrainingSpotAllowed(e, area) {
			e.aiActor.goal = "福尔德村外短练"
			w.walkResidentPracticeArea(e, step.anchor, step.encounter)
			return true
		}
	}
	step.walkingBack = true
	if !w.walkPublicResidentExitWithin(e, step.returnDoor, "沿原生村门返回福尔德", residentTrainingGateReturnSteps) {
		t.fordePractice = nil
		r.returning = true
		return false
	}
	if e.floor == 5000 {
		w.releaseFordePracticePeer(e, step)
		t.fordePractice = nil
		r.stall = residentStall{}
		if step.battles > 0 && step.xp > 0 && step.petXP > 0 && !step.unsafe && w.residentFordeMemberReady(e) {
			// A safe, productive return can be reassessed after a short rest.
			// The next departure still runs the ordinary route and risk checks.
			next := w.now().Add(2 * time.Minute)
			t.nextFordePractice = next
			if peer != nil && w.players[peer.id] == peer && peer.party == nil && w.residentFordeMemberReady(peer) {
				if r.nextSocial.After(next) {
					r.nextSocial = next
				}
				if other := peer.aiActor.resident; other.nextSocial.After(next) {
					other.nextSocial = next
				}
			}
		}
		w.recordAIProfile(e.aiActor, "福尔德村外短练", fmt.Sprintf("沿原生村门返村 · %d 场，人物经验 +%d，出战宠经验 +%d", step.battles, step.xp, step.petXP))
		w.saveAIActor(e)
	}
	return true
}

// The native warp can move the leader before a follower reaches the door.
// Let the follower finish that same short walking return independently.
func (w *World) releaseFordePracticePeer(leader *entity, step *residentFordePractice) {
	peer := step.peer
	if peer == nil {
		return
	}
	leader.aiActor.resident.supportPeers = [2]*entity{}
	step.peer = nil
	if w.players[peer.id] != peer || peer.aiActor.owner != nil && peer.aiActor.owner != leader ||
		peer.party != nil && peer.party != leader.party {
		return
	}
	if peer.aiActor.owner == leader {
		w.releaseCompanion(peer.aiActor)
	}
	if peer.floor == step.door.exitFloor && peer.party == nil {
		peer.aiActor.resident.training.fordePractice = &residentFordePractice{
			door: step.door, returnDoor: step.returnDoor, walkingBack: true,
		}
	}
}
