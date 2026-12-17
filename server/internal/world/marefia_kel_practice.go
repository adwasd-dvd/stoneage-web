package world

var kelPracticeExit = aiWaypoint{x: 49, y: 26, exitFloor: 10103}
var kelPracticeAnchor = aiWaypoint{x: 43, y: 43}

const kelPracticeAdvice = "一代 MM 解限后，可从柯尔克（49,26）进坑道 10103，在（43,43）附近练到 25 级。敌人约 23–26 级，先核对战力和补给。"

func kelPracticeStage(e *entity, pet *Pet) bool {
	return (e.floor == 1200 || e.floor == 10103) && pet != nil && !pet.Away && pet.Owner == e.char.ID && pet.TempNo == transPetRebel && pet.Level >= 20 && pet.Level < 25 && pet.LimitLevel == 25
}

// The third tunnel floor has a single encounter table. Stay near the
// village exit, independent of the resident's home circuit.
func (w *World) kelPracticeReady(e *entity, slot int) bool {
	r := e.aiActor.resident
	pet := e.pets.Pets[slot]
	if !w.aiActors.expeditions || e.aiActor.owner != nil || e.assistTask != nil || r.sharedAssist != nil || e.bus != nil || e.follow != nil || e.window != nil || !w.residentBattlePetAvailable(e, slot) || pet.MailItem != nil || r.defeats > 0 || w.residentTripCommitment(e) != "" {
		return false
	}
	if e.floor == 1200 {
		warp, ok := w.game.WarpAt(1200, kelPracticeExit.x, kelPracticeExit.y)
		if !ok || warp.ToFloor != 10103 || max(abs(e.x-kelPracticeExit.x), abs(e.y-kelPracticeExit.y)) > 24 {
			return false
		}
	} else if max(abs(e.x-kelPracticeAnchor.x), abs(e.y-kelPracticeAnchor.y)) > 10 {
		return false
	}
	area := w.game.Battle.AreaAt(10103, kelPracticeAnchor.x, kelPracticeAnchor.y)
	if area == nil || area.Index != 81 || w.residentDownBlocked(e, area.Index) || w.residentRecentTrainingDanger(e, r.training.known[81]) {
		return false
	}
	probe := *residentWithBattlePet(e, slot)
	probe.floor, probe.x, probe.y = 10103, kelPracticeAnchor.x, kelPracticeAnchor.y
	if w.encounterBlocked(&probe) || probe.eqRand >= 100 {
		return false
	}
	// Sample actual groups with the trainee before switching. Reuse the
	// native combat risk check without advancing the world's RNG.
	if (r.practicePet != pet || e.pets.Battle != slot) && !w.residentCaptureTripReady(&probe, kelPracticeAnchor) {
		return false
	}
	probe.char.Level = pet.Level
	return w.residentTrainingAreaFitsWithin(&probe, area, 16, 20)
}
