package world

import (
	"fmt"
	"time"
)

const residentFordePracticeLimit = 2

type residentFordePractice struct {
	door, anchor, returnDoor      aiWaypoint
	until                         time.Time
	encounter, battles, xp, petXP int
	unsafe, walkingBack           bool
}

func (w *World) residentFordePracticeReady(e *entity) bool {
	r := e.aiActor.resident
	if (e.floor != 5000 && e.floor != 300) || e.party != nil || e.bus != nil || r.returning || r.script != nil ||
		r.nativeRouteID != "" || r.supportAssembly != nil || residentHasFreight(e) ||
		w.game.Battle == nil || w.Rules.EncounterRate <= 0 || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	pet := w.petAt(e, e.pets.Battle)
	return decisionHP(e.char.HP, hp) >= 75 && pet.HP*2 >= w.petMaxHP(pet) &&
		w.petLoyalty(e, pet) >= residentSafeBattleLoyalty
}

func (w *World) startResidentFordePractice(e *entity) bool {
	t := &e.aiActor.resident.training
	if e.floor != 5000 || w.now().Before(t.nextFordePractice) || !w.residentFordePracticeReady(e) {
		return false
	}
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
		anchor, ok := w.residentWiderTrainingAnchor(&landing, residentTrainingGateReturnSteps)
		if !ok {
			continue
		}
		returnDoor, ok := w.residentFordePracticeReturn(&landing, anchor)
		if !ok {
			continue
		}
		area := w.game.Battle.AreaAt(landing.floor, anchor.x, anchor.y)
		best = &residentFordePractice{door: door, anchor: anchor, returnDoor: returnDoor, encounter: area.Index}
		distance = steps
	}
	if best == nil {
		return false
	}
	best.until = w.now().Add(3 * time.Minute)
	t.fordePractice = best
	t.nextFordePractice = w.now().Add(30 * time.Minute)
	return w.stepResidentFordePractice(e)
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
	if e.party != nil || e.bus != nil || r.script != nil || r.nativeRouteID != "" || residentHasFreight(e) ||
		e.floor != 5000 && e.floor != step.door.exitFloor {
		return stop()
	}
	ready := w.residentFordePracticeReady(e) && w.now().Before(step.until)
	if !step.walkingBack && e.floor == 5000 {
		if ready && w.walkPublicResidentExitWithin(e, step.door, "走福尔德原生村门，去近处练级", residentTrainingGateReturnSteps) {
			return true
		}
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
		t.fordePractice = nil
		r.stall = residentStall{}
		w.recordAIProfile(e.aiActor, "福尔德村外短练", fmt.Sprintf("沿原生村门返村 · %d 场，人物经验 +%d，出战宠经验 +%d", step.battles, step.xp, step.petXP))
		w.saveAIActor(e)
	}
	return true
}
