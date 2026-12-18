package world

import (
	"crypto/sha256"
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/store"
)

// Event 35 takes one fish from each site per exchange. The receipt
// selects the second pair. The airline's event 81 takes dragons instead.
type katanCatch struct {
	arrivalTarget
	temp, low, high, area int
}

// PET=25 accepts ordinary pets only. A higher-level fish or an event
// pet can never meet that condition and must not block another catch.
func katanProspect(p *Pet) bool {
	return p != nil && p.TempNo >= 221 && p.TempNo <= 224 && !p.EventPet && p.Level >= 1 && p.Level <= 25
}

// PET=25 is an equality check. Reserve only this resident's verified
// captures while event 35 is active. Never cap or discard earned XP.
func katanAtTarget(c *store.Character, p *Pet) bool {
	return p != nil && p.KatanCatch && p.Owner == c.ID && p.Level == 25 && katanProspect(p) && hasFlag(c.NowEvents, 35) && !hasFlag(c.EndEvents, 35)
}

// Enforce the same selection rule after normal settlement and at battle
// entry, including scripts which already picked a slot. The caller handles
// publication with the rest of its role or battle changes.
func (w *World) restKatanFish(e *entity) bool {
	if !isResident(e) {
		return false
	}
	changed := false
	if katanAtTarget(&e.char, w.petAt(e, e.pets.Ride)) {
		w.dismount(e)
		changed = true
	}
	if katanAtTarget(&e.char, w.petAt(e, e.pets.Battle)) {
		e.pets.Battle = -1
		changed = true
	}
	return changed
}

// Shared by verified resident routes and read-only reference lookups.
func katanSite(id string, second bool) (katanCatch, bool) {
	var j katanCatch
	switch id {
	case airlineFishPrepared, airlineFishQika:
		j = katanCatch{arrivalTarget{floor: 200, x: 174, y: 781, pet: "邦恩吉"}, 224, 15, 17, 163}
		if second {
			j.temp, j.pet = 221, "克邦凯斯"
		}
	case airlineFishSam, airlineFishKuo:
		j = katanCatch{arrivalTarget{floor: 10201, x: 7, y: 7, pet: "加格"}, 223, 18, 22, 203}
		if second {
			j.temp, j.pet = 222, "加克拉"
		}
	default:
		return katanCatch{}, false
	}
	return j, true
}

func (w *World) katanTarget(e *entity, p *activities.Script) *katanCatch {
	if !w.katanWalks[p] || !e.eventNow(35) || e.eventDone(35) || !isResident(e) || e.aiActor.owner != nil ||
		!w.aiActors.adaptiveTraining || w.Rules.EncounterRate <= 0 || e.party != nil || e.bus != nil || e.aiActor.commission.State == "accepted" ||
		e.pets.free() < 0 || residentHasFreight(e) {
		return nil
	}
	j, ok := katanSite(p.ID, w.hasItem(e, 2607))
	if !ok {
		return nil
	}
	// The collector looks through carried slots in order. A personal fish
	// there can collide with the requested catch, even after renaming.
	for _, pet := range e.pets.Pets {
		if katanProspect(pet) && pet.TempNo == j.temp {
			return nil
		}
	}
	// A stored personal companion never participates in the exchange.
	// Only allow a fresh catch alongside a known, unmarked companion.
	// Never withdraw it, infer provenance or duplicate a stored quest catch.
	for _, pet := range e.pets.Pool {
		if katanProspect(pet) && pet.TempNo == j.temp && (pet.KatanCatch || pet.Owner == 0 || pet.Owner != e.char.ID) {
			return nil
		}
	}
	return &j
}

func (k *katanCatch) matches(f *battle.Fighter) bool {
	return f != nil && f.Seed != nil && f.Seed.TempNo == k.temp && f.Seed.Capture && f.Level >= k.low && f.Level <= k.high
}

func (w *World) katanHuntValid(e *entity, run *residentScriptRun) bool {
	k := run.fish
	if k == nil {
		return true
	}
	current := w.katanTarget(e, run.script)
	return current != nil && *current == *k && k.at(e) && run.entryID == run.script.ID &&
		run.patrolEncounter != nil && run.patrolEncounter.Index == k.area && run.patrolEncounter.Floor == k.floor && w.now().Before(run.expires)
}

const katanFishQuest = "katan-fish"

// Accept the first request only when the wandering collector is actually
// nearby. Never click through a cancellation or an exchange on a later visit.
func (w *World) katanRequest(e *entity) *entity {
	if e.floor != 100 || e.eventNow(35) || w.hasItem(e, 2607) || e.pets.freeCount() < 2 || w.freeBagSlots(e) < 1 {
		return nil
	}
	return w.nearKatan(e, katanFishQuest)
}

func (w *World) nearKatan(e *entity, quest string) *entity {
	if e.floor != 100 {
		return nil
	}
	n := w.katanContact(e, quest)
	if n == nil || max(abs(e.x-n.x), abs(e.y-n.y)) > 12 || w.residentScriptStartDistance(e, aiWaypoint{x: n.x, y: n.y, radius: 1}) < 0 {
		return nil
	}
	return n
}

func (w *World) katanContact(e *entity, quest string) *entity {
	if !w.katanWalks[w.aiActors.scripts[airlineFishPrepared]] || !w.katanWalks[w.aiActors.scripts[airlineFishSam]] || e.eventDone(35) ||
		!w.aiActors.adaptiveTraining || w.Rules.EncounterRate <= 0 || !isResident(e) || e.aiActor.owner != nil ||
		e.aiActor.commission.State == "accepted" || e.party != nil || e.bus != nil || e.busy() || e.window != nil || e.assistTask != nil ||
		e.char.Level < 25 || e.char.Charm < 30 || residentHasFreight(e) || w.fixedResidentReadyForRebirth(e) {
		return nil
	}
	r := e.aiActor.resident
	if r.script != nil || r.returning || r.sharedAssist != nil || r.afterSupply != nil || r.prepTrip != nil || w.now().Before(r.nextPetQuest) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: quest}) {
		return nil
	}
	return w.katanCollector()
}

func (w *World) katanCollector() *entity {
	n := w.residentActivityNPC(activities.Route{Floor: 100, Action: "exchange", Mobile: true, NPC: "seimu/event/event02_1"})
	if n == nil ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "b1f9430dccc0b21ea406546903a05d2cf7bdf0db6483cb7771f5c00d0961ee9a" {
		return nil
	}
	return n
}

func (w *World) stepKatanRequest(e *entity) bool {
	n := w.katanRequest(e)
	if n == nil {
		return false
	}
	at := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !at.reached(e.x, e.y) {
		w.walkAIResident(e, at)
		return true
	}
	result := e.captureResidentNPC()
	defer func() { e.window = nil; e.residentNPC = nil }()
	w.talkNPC(e, n)
	step := activities.Step{DialogueType: "request", DialogueEvent: 35, Target: activities.Route{Action: "exchange"}}
	for range 6 {
		win := e.window
		if result.refused != "" || win == nil || win.npc != n.id || (win.seq != seqExReqMain && win.seq != seqExReqThank) {
			break
		}
		button := activityReply(step, 35, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if !e.eventNow(35) {
		e.aiActor.resident.nextPetQuest = w.now().Add(time.Minute)
		return false
	}
	r := e.aiActor.resident
	r.intent.Until, r.nextIntent = w.now(), w.now()
	w.recordAIProfile(e.aiActor, "卡坦委托", "先找加格和邦恩吉，各练到 25 级")
	w.saveProgress(e)
	return true
}

// Verify the same individual for training and exchange. A species match
// alone cannot authorize either investment or surrender.
func (w *World) katanQuestPet(e *entity, slot int) bool {
	p := w.petAt(e, slot)
	if !katanProspect(p) || !p.KatanCatch || p.Owner != e.char.ID || p.FreeName != "" ||
		!w.residentPetRoleAvailable(e, slot) || p.AutoSwap || p.MailItem != nil || len(p.Items) != 0 || p.Trans != 0 || p.Fused != 0 || w.game.Battle == nil {
		return false
	}
	low, high := 15, 17
	if p.TempNo == 222 || p.TempNo == 223 {
		low, high = 18, 22
	}
	en := w.game.Battle.Enemies[p.EnemyID]
	return p.GetLevel >= low && p.GetLevel <= high && p.Level >= p.GetLevel && en != nil && en.TempNo == p.TempNo
}

func (w *World) katanTrainee(e *entity, slot int) bool {
	p := w.petAt(e, slot)
	if p == nil || !p.KatanCatch || p.Level >= 25 || petMaxLevel(p) < 25 || !isResident(e) || e.aiActor.owner != nil ||
		e.aiActor.commission.State == "accepted" || e.assistTask != nil || e.bus != nil || e.party != nil ||
		!w.aiActors.adaptiveTraining || !w.Rules.ShareExp || w.Rules.EncounterRate <= 0 ||
		e.aiActor.resident.script != nil || e.aiActor.resident.returning || residentHasFreight(e) ||
		!e.eventNow(35) || e.eventDone(35) || !w.katanQuestPet(e, slot) {
		return false
	}
	return (p.TempNo <= 222) == w.hasItem(e, 2607)
}

// The rite gives all fifteen beads at once (jaruga/event/event04_2).
// Avoid diverting an active trainee to a hall where the resident cannot
// collect them. Leave existing rites and in-hall bag management alone.
func (w *World) deferRiteForKatan(e *entity, id string) bool {
	if id == "adult-rite" && e.floor == 1000 && !e.eventNow(4) && !e.eventDone(4) && w.katanConnectionReady(e) {
		return true
	}
	return id == "adult-rite" && e.floor != adultRiteHall && !e.eventNow(4) && !e.eventDone(4) &&
		e.eventNow(35) && w.katanTrainee(e, e.pets.Battle) && w.freeBagSlots(e) < adultRiteBagSlots
}

// Each delivery needs exactly one of each species. Do not pick
// between duplicate catches or displace another training assignment.
func (w *World) katanRelaySlot(e *entity) int {
	r := e.aiActor.resident
	if !e.eventNow(35) || e.eventDone(35) || e.window != nil ||
		r.scriptCheckpoint != nil || r.practicePet != nil || r.sharedAssist != nil || w.residentTripCommitment(e) != "" {
		return -1
	}
	receipt, valid := w.katanReceipt(e)
	if !valid {
		return -1
	}
	first := 223
	if receipt != nil {
		first = 221
	}
	partner, slot := -1, -1
	for i, p := range e.pets.Pets {
		if p == nil || (p.TempNo != first && p.TempNo != first+1) {
			continue
		}
		if !w.katanQuestPet(e, i) {
			return -1
		}
		switch {
		case p.Level == 25 && partner < 0:
			partner = i
		case slot < 0 && w.katanTrainee(e, i):
			slot = i
		case partner < 0 && e.floor != 10001 && w.katanTrainee(e, i):
			// After a clinic stop both catches may still need practice.
			// Prefer the current fighter, then the one closer to delivery.
			partner = i
			if i == e.pets.Battle || slot != e.pets.Battle && p.Level > e.pets.Pets[slot].Level {
				slot, partner = partner, slot
			}
		default:
			return -1
		}
	}
	if partner < 0 || slot < 0 || e.pets.Pets[partner].TempNo == e.pets.Pets[slot].TempNo {
		return -1
	}
	return slot
}

func (w *World) katanRelay(e *entity) (int, residentAbuPractice) {
	slot := w.katanRelaySlot(e)
	if slot < 0 {
		return -1, residentAbuPractice{}
	}
	// Check ordinary Abu practice requirements before changing the fighter.
	probe, bag := *e, *e.pets
	probe.pets = &bag
	bag.Battle = slot
	plan := w.residentAbuPetPractice(&probe)
	if plan.floor != 10001 || plan.target != 25 || plan.recovery {
		return -1, residentAbuPractice{}
	}
	return slot, plan
}

// Both automatic selectors must leave the trainee available for field care.
// The assist still handles health and loyalty emergencies before quality.
func (w *World) keepKatanTrainee(e *entity) bool {
	if e.aiActor == nil || e.aiActor.resident == nil || e.pets == nil || e.pets.Battle < 0 {
		return false
	}
	r := e.aiActor.resident
	room := r.petChoiceRoom
	if e.floor != 10001 {
		if r.katanClinicTrainee == nil || r.katanClinicTrainee.Level != 15 || !w.now().Before(r.katanClinicUntil) ||
			(e.floor != fishingVillage && e.floor != fishingOutskirts) || w.petAt(e, e.pets.Battle) != r.katanClinicTrainee ||
			room != nil && (room.pvp || room.npc != nil || room.onEnd != nil || room.practiceArea == nil) {
			return false
		}
		return w.katanTrainee(e, e.pets.Battle) && w.residentPetPracticeOffer(e) == e.pets.Battle
	}
	// The scheduler may compare pets at the cave entrance, before the
	// practice goal has been published. Keep the approved trainee for
	// ordinary practice only, never for a guard, duel or scripted fight.
	if room != nil && (room.pvp || room.npc != nil || room.onEnd != nil || room.practiceArea == nil || room.practiceArea.Index != 72) {
		return false
	}
	if e.aiActor.goal != residentAbuPetPracticeGoal || w.katanRelaySlot(e) != e.pets.Battle {
		return r.scriptCheckpoint == nil && r.practicePet == nil && r.sharedAssist == nil && !e.eventNow(4) &&
			w.katanTrainee(e, e.pets.Battle) && w.bothKatanTrainees(e) && w.residentTripCommitment(e) == "" &&
			w.residentAbuPetPractice(e).target == 25
	}
	if room == nil {
		return w.petLoyalty(e, e.pets.Pets[e.pets.Battle]) >= residentSafeBattleLoyalty
	}
	return w.residentAbuPetPractice(e).target == 25
}

// Resume only a unique, current pair on the Koao corridor. Let other
// commitments, active rites and normal care take precedence. Recheck
// the pair on every map instead of keeping a stale destination on login.
func (w *World) stepKatanApproach(e *entity) bool {
	r := e.aiActor.resident
	switch e.floor {
	case 10201, 1100, 1105, fishingOutskirts, 10001:
	default:
		return false
	}
	if !e.eventNow(35) || e.eventDone(35) || e.char.Level < 43 || e.window != nil || e.busy() ||
		r.practicePet != nil || r.sharedAssist != nil || r.nativeRouteID != "" || r.defeats > 0 ||
		r.scriptCheckpoint != nil || e.eventNow(4) || w.residentTripCommitment(e) != "" || !w.katanTrainee(e, e.pets.Battle) {
		return false
	}
	if !w.bothKatanTrainees(e) {
		return false
	}
	switch e.floor {
	case 10201, 1100, 1105:
		return w.walkResidentKoaoRetreat(e)
	case fishingOutskirts:
		if plan := w.residentAbuPetPractice(e); plan.floor == 10001 && plan.target == 25 {
			near := residentAbuFromKoao[nearestResidentWaypoint(residentAbuFromKoao, e.x, e.y)]
			if max(abs(e.x-near.x), abs(e.y-near.y)) > 55 {
				return false
			}
			return w.travelResidentWithPractice(e, plan)
		}
	case 10001:
		if plan := w.residentAbuPetPractice(e); plan.floor == 10001 && plan.target == 25 {
			return w.stepResidentAbuTraining(e, plan, false)
		}
	}
	return false
}

// A clinic visit can leave a different fighter active. Start a new
// handoff only in the fishing village. Bind the walk to the same pet,
// and leave a sole active trainee on its normal route.
func (w *World) stepKatanAfterClinic(e *entity) bool {
	r := e.aiActor.resident
	pending := r.katanClinicTrainee
	r.katanClinicTrainee = nil
	if !e.eventNow(35) || e.eventDone(35) || r.circuit.villageFloor != fishingVillage ||
		(e.floor != fishingVillage && e.floor != fishingOutskirts) || e.eventNow(4) || e.busy() ||
		r.nativeRouteID != "" || r.defeats > 0 || w.residentCashShortfall(e) >= residentCashMaterialShortfall {
		return false
	}
	if pending != nil && !w.now().Before(r.katanClinicUntil) {
		return false
	}
	if pending == nil && e.floor != fishingVillage {
		return false
	}
	slot := w.katanRelaySlot(e)
	if slot < 0 {
		return false
	}
	pet := w.petAt(e, slot)
	if pending != nil && pending != pet {
		return false
	}
	trail := pet.Level == 15
	// Preview the active pet without changing the roster. Below Abu's
	// minimum, require a real village practice offer for this exact fish.
	probe, bag := *e, *e.pets
	probe.pets = &bag
	bag.Battle = slot
	var plan residentAbuPractice
	if trail {
		if e.floor != fishingVillage && e.pets.Battle != slot || w.residentWorkBlocked(e, residentBid{Goal: "pet"}) || w.residentPetPracticeOffer(&probe) != slot {
			return false
		}
	} else {
		if pending == nil && e.pets.Battle == slot && !w.bothKatanTrainees(e) {
			return false
		}
		plan = w.residentAbuPetPractice(&probe)
		if plan.floor != 10001 || plan.target != 25 || plan.recovery {
			return false
		}
	}
	if e.pets.Battle != slot && (w.residentPetSwapHolds(e) || w.assistPetSwapHolds(e) || !w.requestPetState(e, slot, "battle")) {
		return false
	}
	if trail {
		if !w.stepResidentPetPractice(e) {
			return false
		}
	} else if !w.travelResidentWithPractice(e, plan) {
		return false
	}
	if pending == nil {
		r.katanClinicUntil = w.now().Add(20 * time.Minute)
	}
	r.katanClinicTrainee = pet
	return true
}

func (w *World) bothKatanTrainees(e *entity) bool {
	receipt, ok := w.katanReceipt(e)
	if !ok {
		return false
	}
	first := 223
	if receipt != nil {
		first = 221
	}
	var seen [2]bool
	for i, p := range e.pets.Pets {
		if p == nil || p.TempNo < first || p.TempNo > first+1 {
			continue
		}
		j := p.TempNo - first
		if seen[j] || !w.katanTrainee(e, i) {
			return false
		}
		seen[j] = true
	}
	return seen[0] && seen[1]
}
