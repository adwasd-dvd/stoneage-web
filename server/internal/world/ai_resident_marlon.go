package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const marlonQuest = "marlon-tiger"
const marlonPetName = "加特力奴"

// A pointer binds consent to this expedition's catch, not to a template,
// a pet slot or a name. After a reload an existing pet is never eligible.
type marlonTrip struct {
	hunting bool
	until   time.Time
	caught  *Pet
	leg     int
	stalled int
}

// Short legs through the northern pass keep the same path search budget
// as ordinary travel. On capture retrace only legs actually traversed.
var marlonTrail = [...]aiWaypoint{
	{x: 157, y: 987, radius: 2}, {x: 183, y: 981, radius: 2}, {x: 204, y: 964, radius: 2},
	{x: 226, y: 948, radius: 2}, {x: 251, y: 938, radius: 2}, {x: 285, y: 928, radius: 2},
}

// Travelling to the habitat, rolling a wild spawn and returning with
// this trip's catch have different costs. Only real phase transitions
// start a new window; walking and repeated encounters never refresh it.
const marlonTravelTime = 12 * time.Minute
const marlonHuntTime = 30 * time.Minute

func (trip *marlonTrip) enterHabitat(now time.Time) {
	if !trip.hunting && trip.caught == nil && now.Before(trip.until) {
		trip.hunting = true
		trip.until = now.Add(marlonHuntTime)
	}
}

func (w *World) walkMarlon(e *entity, goal aiWaypoint) bool {
	trip := e.aiActor.resident.marlon
	x, y := e.x, e.y
	w.walkAIResident(e, goal)
	if e.x != x || e.y != y {
		trip.stalled = 0
	} else {
		trip.stalled++
		if trip.stalled >= 5 {
			return w.endMarlon(e, "路线受阻，暂停委托")
		}
	}
	return true
}

func marlonPet(p *Pet) bool { return p != nil && p.TempNo == 524 }

// Suitability alone cannot identify a new catch. Residents also require
// the exact pet captured during the active trip.
func marlonPetAvailable(e *entity, pet *Pet, slot int) bool {
	return marlonPet(pet) && pet.Level == 15 && pet.Owner == e.char.ID && pet.HP > 0 &&
		e.pets.Battle != slot && e.pets.Ride != slot && !pet.Away && !pet.Guard && pet.CommissionID == 0 &&
		!pet.EventPet && pet.MailItem == nil && len(pet.Items) == 0 && !pet.AutoSwap && pet.Trans == 0 &&
		pet.Fused == 0 && !pet.incubating() && e.pets.Standby&(1<<slot) == 0
}

func (w *World) marlonReady(e *entity) bool {
	return !w.belowEncounterHP(e, 65) && w.marlonEligible(e)
}

func (w *World) marlonEligible(e *entity) bool {
	a := e.aiActor
	r := a.resident
	if w.Rules.EncounterRate <= 0 || r.prepTrip != nil || r.afterSupply != nil || !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" ||
		r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || e.party != nil ||
		e.busy() || e.window != nil || e.char.Level < 30 || e.char.Charm < 50 || w.freeBagSlots(e) < 1 ||
		w.fixedResidentReadyForRebirth(e) {
		return false
	}
	for _, slot := range []int{e.pets.Battle, e.pets.Ride} {
		if pet := w.petAt(e, slot); pet != nil && pet.Level < 15 {
			return false
		}
	}
	if e.floor == 3406 {
		// Only a newly completed letter delivery invites a village errand.
		if !e.eventDone(21) || !e.eventDone(22) || !w.hasItem(e, 2489) || r.lastScript != janID || (r.marlon == nil && !w.now().Before(r.followUpUntil)) {
			return false
		}
	} else if e.floor != 3400 && e.floor != 3412 && e.floor != 200 {
		return false
	}
	if r.marlon == nil && (e.floor == 200 || w.now().Before(r.nextMarlon) ||
		w.now().Before(r.nextPetQuest) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: marlonQuest})) {
		return false
	}
	if r.marlon != nil && !w.now().Before(r.marlon.until) {
		return false
	}
	for id := 2451; id <= 2454; id++ {
		if w.hasItem(e, id) {
			return false
		}
	}
	var caught *Pet
	if r.marlon != nil {
		caught = r.marlon.caught
	}
	found := false
	for slot, pet := range e.pets.Pets {
		if !marlonPet(pet) {
			continue
		}
		if pet != caught || found || pet.FreeName != "" || !marlonPetAvailable(e, pet, slot) {
			return false
		}
		found = true
	}
	if caught != nil {
		return found && w.countItem(e, 2456) == 0
	}
	bait := w.countItem(e, 2456)
	if e.pets.freeCount() < 2 || bait > 1 || (bait == 0 && w.freeBagSlots(e) < 2) {
		return false
	}
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.petLoyalty(e, pet) < 80 {
		return false
	}
	for _, id := range pet.Skills {
		if skill := w.game.Battle.Skills[id]; skill != nil && skill.Func == "PETSKILL_ShowMercy" && skill.Field != 2 {
			return true
		}
	}
	// Low attack, unmounted residents can soften a wild tiger alone.
	// Re-evaluate actual damage against each rolled fighter in combat.
	return e.pets.Ride < 0 && w.stats(e).Atk <= 48
}

func (w *World) startMarlon(e *entity) bool {
	r := e.aiActor.resident
	if r.marlon != nil || !w.marlonReady(e) {
		return false
	}
	r.marlon = &marlonTrip{until: w.now().Add(marlonTravelTime)}
	return w.stepMarlon(e)
}

func (w *World) endMarlon(e *entity, reason string) bool {
	r := e.aiActor.resident
	if e.floor == 3412 {
		r.leaveMarlonUntil = w.now().Add(time.Minute)
	}
	now := w.now()
	r.nextMarlon = now.Add(30 * time.Minute)
	if trip := r.marlon; trip != nil && trip.hunting && trip.caught == nil && !now.Before(trip.until) {
		// A fruitless full hunt should not trigger another expensive trip
		// while the resident still has the same bait.
		r.nextMarlon = now.Add(2 * time.Hour)
		reason = "本轮寻虎超时，保留诱饵，暂缓再次出发"
	}
	r.marlon = nil
	r.path = nil
	e.aiActor.goal = reason
	w.recordAIProfile(e.aiActor, "马伦的红虎", reason)
	return true
}

func marlonFirstDoor(hunting bool) aiWaypoint {
	if hunting {
		return aiWaypoint{x: 60, y: 40, exitFloor: 200}
	}
	return aiWaypoint{x: 59, y: 75, exitFloor: 3412}
}

func (w *World) stepMarlon(e *entity) bool {
	trip := e.aiActor.resident.marlon
	if trip == nil {
		return false
	}
	// Restore the active team before dropping the only identity proof of
	// this catch. Keep the original deadline, payment and health checks.
	if w.belowEncounterHP(e, 65) && w.marlonEligible(e) && w.recoverWithAssist(e, fieldRecovery{healHP: 65, petHP: 65, medicine: true, spirits: true}) {
		return true
	}
	if !w.marlonReady(e) {
		return w.endMarlon(e, "条件变化，保留现有宠物与物品")
	}
	hunting := trip.caught == nil && w.hasItem(e, 2456)
	var door aiWaypoint
	switch e.floor {
	case 3406:
		door = aiWaypoint{x: 10, y: 15, exitFloor: 3400}
	case 3400:
		door = marlonFirstDoor(hunting)
	case 200:
		if hunting {
			e.aiActor.goal = "寻找马伦的卡特利奴"
			area := w.game.Battle.AreaAt(200, e.x, e.y)
			if area != nil && area.Index == 143 && w.residentAreaOffersCapture(e, *area, 524, false) {
				trip.enterHabitat(w.now())
				w.walkResidentPracticeArea(e, aiWaypoint{x: e.x, y: e.y}, 143)
			} else {
				for trip.leg < len(marlonTrail) && marlonTrail[trip.leg].reached(e.x, e.y) {
					trip.leg++
				}
				if trip.leg == len(marlonTrail) {
					return w.endMarlon(e, "捕获区域不再可用")
				}
				return w.walkMarlon(e, marlonTrail[trip.leg])
			}
			return true
		}
		for trip.leg > 0 {
			goal := marlonTrail[trip.leg-1]
			if !goal.reached(e.x, e.y) {
				return w.walkMarlon(e, goal)
			}
			trip.leg--
		}
		door = aiWaypoint{x: 139, y: 1008, exitFloor: 3400}
	case 3412:
		if !hunting {
			return w.visitMarlon(e, trip)
		}
		door = aiWaypoint{x: 10, y: 15, exitFloor: 3400}
	}
	if !w.walkPublicResidentExitWithin(e, door, "马伦的红虎 · 往返奇喀喀", 0) {
		return w.endMarlon(e, "通路不可达，暂停任务")
	}
	return true
}

func (w *World) visitMarlon(e *entity, trip *marlonTrip) bool {
	n := w.residentActivityNPC(activities.Route{Floor: 3412, At: activities.Point{15, 15}, Action: "exchange", NPC: "jaruga/event/kikukuev"})
	if n == nil {
		return w.endMarlon(e, "未遇到马伦")
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkAIResident(e, goal)
		return true
	}
	result := e.captureResidentNPC()
	defer func() {
		// The name is only a dialogue key. If the exchange refused the
		// unnamed catch, undo it before the final save, never on a replacement.
		if caught := result.handIn; caught != nil && caught.FreeName == marlonPetName {
			for i, pet := range e.pets.Pets {
				if pet == caught {
					w.renamePet(e, i, "")
					break
				}
			}
		}
		e.window = nil
		e.residentNPC = nil
		if result.marlon != nil {
			w.saveProgress(e)
		}
	}()
	step := activities.Step{DialogueType: "request", Target: activities.Route{Action: "exchange"}}
	if trip.caught != nil {
		result.marlon = n
		for i, pet := range e.pets.Pets {
			if pet == trip.caught {
				w.renamePet(e, i, marlonPetName)
			}
		}
		if trip.caught.FreeName != marlonPetName {
			return w.endMarlon(e, "改名失败，保留宠物")
		}
		result.handIn = trip.caught
		step.DialogueType = "exchange"
	}
	w.talkNPC(e, n)
	for range 6 {
		win := e.window
		if result.refused != "" || win == nil || win.npc != n.id {
			break
		}
		button := activityReply(step, 0, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if trip.caught == nil && w.hasItem(e, 2456) {
		return true
	}
	for i := 2451; i <= 2454; i++ {
		if w.hasItem(e, i) {
			return w.endMarlon(e, "交付本次捕获的卡特利奴，获得马伦的葡萄")
		}
	}
	return w.endMarlon(e, "对话未完成，暂停重试")
}

func (w *World) marlonTarget(e *entity, player *battle.Fighter) int {
	if e.fight.babyCaptureAttempts >= 4 || player.HP*2 < player.MaxHP || e.pets.freeCount() < 2 {
		return -1
	}
	return w.marlonEnemy(e)
}

func (w *World) marlonEnemy(e *entity) int {
	trip := e.aiActor.resident.marlon
	ft := e.fight
	if trip == nil || trip.caught != nil || e.floor != 200 || !w.now().Before(trip.until) ||
		ft.room.practiceArea == nil || ft.room.practiceArea.Index != 143 || !w.hasItem(e, 2456) || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 {
		return -1
	}
	for i, f := range ft.b.F {
		if f.Alive() && f.Enemy() && f.Seed != nil && f.Seed.TempNo == 524 && f.Level == 15 && f.Seed.Capture &&
			w.canCapture(e, f) {
			return i
		}
	}
	return -1
}

// Hero exchanges require the original recruit and recipient.
// A quest may collect only its own tracked catch during its dialogue.
func residentHandInIdentity(e *entity, pet *Pet, slot int) bool {
	if t := e.assistTask; t != nil && t.ranch != nil {
		return t.ranch.offered && t.ranch.caught == pet && ranchPetSafe(e, pet, slot)
	}
	if e.residentNPC.doctor != nil {
		if trip := e.aiActor.resident.doctorFirst; trip != nil {
			return trip.caught == pet && e.eventNow(15) && !e.eventDone(15) && pet.TempNo == 74 && pet.GetLevel >= 15 && pet.Level >= 15 && pet.Owner == e.char.ID && pet.FreeName == "" && pet.HP > 0 && slot != e.pets.Battle
		}
		return doctorRecruit(e, pet) && pet.Level >= 30 && slot != e.pets.Battle
	}
	n := e.residentNPC.marlon
	if n == nil {
		return residentHeroRecruit(e, pet)
	}
	trip := e.aiActor.resident.marlon
	return n.floor == 3412 && e.floor == 3412 && trip != nil && trip.caught == pet && marlonPet(pet) &&
		pet.Owner == e.char.ID && pet.FreeName == marlonPetName && e.pets.Battle != slot
}

func (o exchangeOffer) matchesMarlon(e, n *entity, b string) bool {
	if e.residentNPC == nil || e.residentNPC.marlon == nil {
		return true
	}
	if e.residentNPC.marlon != n || o.block != 0 || o.preview == "" {
		return false
	}
	for key, want := range map[string]string{"TYPE": "ACCEPT", "DelPet": "PET>14-524", "Pet_Name": marlonPetName, "GetRandItem": "2451,2452,2453,2454", "DelItem": "2456"} {
		if value, ok := data.ArgField(b, key); !ok || value != want {
			return false
		}
	}
	return true
}
