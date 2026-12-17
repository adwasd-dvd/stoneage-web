package world

var kelPracticeExit = aiWaypoint{x: 49, y: 26, exitFloor: 10103}
var kelPracticeAnchor = aiWaypoint{x: 43, y: 43}

const kelPracticeAdvice = "一代 MM 解限后，可从柯尔克（49,26）进坑道 10103，在（43,43）附近练到 25 级。敌人约 23–26 级，先核对战力和补给。"

func kelPracticeStage(e *entity, pet *Pet) bool {
	return (e.floor == 1200 || e.floor == 10103) && pet != nil && !pet.Away && pet.Owner == e.char.ID && pet.TempNo == transPetRebel && pet.Level >= 20 && pet.Level < 25 && pet.LimitLevel == 25
}

const poruPracticeArea = 663

var poruPracticeExit = aiWaypoint{x: 31, y: 11, exitFloor: 5540}
var poruPracticeAnchor = aiWaypoint{x: 226, y: 430}

const poruPracticeAdvice = "米兰达机场内没有野怪。由（31,11）出机场，在波拉岛 5540（226,430）附近练到 30 级。先核对战力和补给。"

func poruPracticeStage(e *entity, pet *Pet) bool {
	return (e.floor == 5542 || e.floor == 5540) && pet != nil && !pet.Away && pet.Owner == e.char.ID && pet.TempNo == transPetRebel && pet.Level >= 25 && pet.Level < 30 && pet.LimitLevel == 30
}

func (w *World) fieldPracticeReady(e *entity, slot int) bool {
	exit, anchor, index, reach := kelPracticeExit, kelPracticeAnchor, 81, 10
	if poruPracticeStage(e, e.pets.Pets[slot]) {
		exit, anchor, index, reach = poruPracticeExit, poruPracticeAnchor, poruPracticeArea, 10
	}
	r := e.aiActor.resident
	pet := e.pets.Pets[slot]
	if !w.aiActors.expeditions || e.aiActor.owner != nil || e.assistTask != nil || r.sharedAssist != nil || e.bus != nil || e.follow != nil || e.window != nil || !w.residentBattlePetAvailable(e, slot) || pet.MailItem != nil || r.defeats > 0 || w.residentTripCommitment(e) != "" {
		return false
	}
	if e.floor != exit.exitFloor {
		warp, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
		if !ok || warp.ToFloor != exit.exitFloor || max(abs(e.x-exit.x), abs(e.y-exit.y)) > 24 {
			return false
		}
	} else if max(abs(e.x-anchor.x), abs(e.y-anchor.y)) > reach {
		return false
	}
	area := w.game.Battle.AreaAt(exit.exitFloor, anchor.x, anchor.y)
	if area == nil || area.Index != index || w.residentDownBlocked(e, area.Index) || w.residentRecentTrainingDanger(e, r.training.known[index]) {
		return false
	}
	probe := *residentWithBattlePet(e, slot)
	probe.floor, probe.x, probe.y = exit.exitFloor, anchor.x, anchor.y
	if w.encounterBlocked(&probe) || probe.eqRand >= 100 {
		return false
	}
	// Sample actual groups with the trainee before switching. Reuse the
	// native combat risk check without advancing the world's RNG.
	if (r.practicePet != pet || e.pets.Battle != slot) && !w.residentCaptureTripReady(&probe, anchor) {
		return false
	}
	probe.char.Level = pet.Level
	return w.residentTrainingAreaFitsWithin(&probe, area, 16, 20)
}
