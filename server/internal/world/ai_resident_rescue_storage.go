package world

import (
	"time"

	"sa/server/internal/activities"
)

const heroStorageBlocked = "先为英雄岛救援腾出宠物位，暂不购票"

// The local rescue cannot start with a full roster. Reserve the storage
// fee in the quote but never treat that reserve as a free reward slot.
func needsHeroStorage(e *entity) bool {
	return isResident(e) && !e.eventDone(63) && e.pets != nil && e.pets.freeCount() == 0
}

func heroStorageReserve(e *entity, plan activities.Plan) int {
	if plan.ID == "hero-island-entry" && e.floor == fishingVillage && needsHeroStorage(e) {
		return petPoolCost(e)
	}
	return 0
}

// The rescue accepts the quest in 5500 but requires a free reward slot
// on the next leg. Prepare at home only for a selected island departure.
type rescueStorageTrip struct {
	ranking  *[13]residentBid
	initial  time.Time
	program  *activities.Script
	dispatch *residentWorkResume
	pet      *Pet
	fee      int
	until    time.Time
}

func (w *World) beginRescueStorage(e *entity, bid residentBid) bool {
	r := e.aiActor.resident
	if r.rescueStorage != nil || e.floor != fishingVillage || bid.Script != residentHeroIslandEntryScript.ID ||
		e.pets == nil || e.pets.freeCount() != 0 || e.eventDone(63) {
		return false
	}
	slot := w.residentRewardStorageSlot(e)
	if slot < 0 {
		return false
	}
	t := &rescueStorageTrip{}
	if pending := r.intent.heroStorage; pending != nil {
		if !pending.until.IsZero() || !pending.initial.Equal(r.intent.Until) || !w.selectedRescueStorage(e, pending) {
			return false
		}
		t = pending
	}
	t.program, t.dispatch = w.aiActors.activityScripts[bid.Quest], bid.fundedDispatch
	t.pet, t.fee, t.until = e.pets.Pets[slot], petPoolCost(e), w.now().Add(2*time.Minute)
	r.rescueStorage = t
	if !w.stepRescueStorage(e) {
		return false
	}
	// Only a started trip may replace the ordinary 30-second selection.
	// Its original two-minute limit never slides on later steps.
	if t.ranking != nil && r.intent.heroStorage == t {
		r.intent.Until = t.until
	}
	return true
}

func (w *World) selectedRescueStorage(e *entity, t *rescueStorageTrip) bool {
	intent := e.aiActor.resident.intent
	bid := residentSelectedBid(intent)
	return intent.heroStorage == t && t.ranking == intent.Ranking && e.eventNow(63) && !e.eventDone(63) &&
		bid.Goal == "quest" && bid.Quest == "hero-island-entry" && bid.Script == residentHeroIslandEntryScript.ID &&
		bid.fundedDispatch == nil && bid.freightProof == nil
}

// Leave a full paced decision (rounded up to the next whole second)
// for consuming the ticket. Do not charge at the expiry boundary.
func (w *World) rescueStorageCheckout(e *entity, t *rescueStorageTrip) bool {
	const gap = (residentStepGap + time.Second - 1) / time.Second * time.Second
	next := w.now().Add(gap)
	return w.selectedRescueStorage(e, t) && t.pet == nil && e.pets != nil && e.pets.freeCount() > 0 &&
		t.program != nil && w.aiActors.activityScripts["hero-island-entry"] == t.program && w.aiActors.scripts[t.program.ID] == t.program &&
		next.Before(t.until) && next.Before(e.aiActor.resident.intent.Until)
}

func (w *World) stepRescueStorage(e *entity) bool {
	r := e.aiActor.resident
	t := r.rescueStorage
	r.rescueStorage = nil // cancellation is the default, including after a changed selection
	bid := residentSelectedBid(r.intent)
	c := &fishingCircuit
	now := w.now()
	if t == nil || t.program == nil || t.ranking != nil && !w.selectedRescueStorage(e, t) || !now.Before(t.until) || !now.Before(r.intent.Until) ||
		bid.Goal != "quest" || bid.Quest != "hero-island-entry" || bid.Script != residentHeroIslandEntryScript.ID ||
		bid.fundedDispatch != t.dispatch || t.dispatch != nil && !w.validSupplyResume(e, t.dispatch) ||
		w.aiActors.activityScripts[bid.Quest] != t.program || w.aiActors.scripts[bid.Script] != t.program ||
		!w.aiActors.adaptiveTraining || r.circuit == nil || r.circuit.villageFloor != fishingVillage ||
		e.floor != c.villageFloor && e.floor != c.petShopFloor || e.pets == nil || e.inv == nil || e.eventDone(63) || !w.hasItem(e, 2414) ||
		e.aiActor.owner != nil || e.party != nil || e.bus != nil || e.busy() || r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil ||
		r.captureStorage != nil || r.shinzoStorage != nil || r.marlonPrep != nil || r.stockTrip != nil || r.spendRoom != nil || r.pendingSupply != nil ||
		w.residentTripCommitment(e) != "" || w.fixedResidentReadyForRebirth(e) || w.residentWorkBlocked(e, bid) ||
		w.residentActivityCoolingAfterDeath(e, t.program) {
		return false
	}
	if e.pets.freeCount() > 0 {
		if e.floor == c.petShopFloor {
			r.rescueStorage = t
			w.walkAIResident(e, c.leavePetShop[r.doorOffset])
			return true
		}
		return w.runResidentScoredAction(e, bid)
	}
	if t.pet == nil || now.Before(r.nextBackupStorage) || poolFree(e) < 0 || petPoolCost(e) != t.fee || w.residentDiscretionaryGold(e) < t.fee ||
		w.residentPetStorageClerkAt(e, c.petShopFloor) == nil {
		return false
	}
	slot := w.residentRewardStorageSlot(e)
	if slot < 0 || e.pets.Pets[slot] != t.pet {
		return false
	}
	// Check the escort, reserve and ticket again at the counter.
	probe, pets := *e, *e.pets
	probe.floor, probe.pets = c.villageFloor, &pets
	pets.Pets[slot] = nil
	probe.char.Gold -= t.fee
	plan, ok := playerAssistPlan("quest:hero-island-entry")
	if !ok {
		return false
	}
	if quote, ready := w.residentQuestTravelQuote(&probe, plan); !ready || quote.cost > 0 && w.holdHeroEntryFare(&probe, plan, "feather:1000") {
		return false
	}
	e.aiActor.goal = "为英雄岛前传奖励寄放闲置宠物"
	stored, why := w.residentPetPoolStepAt(e, slot, c)
	if why != "" {
		r.nextBackupStorage = now.Add(5 * time.Minute)
		e.aiActor.goal = why
		return false
	}
	if stored {
		t.pet = nil
		r.nextBackupStorage = now.Add(2 * time.Hour)
		w.recordAIProfile(e.aiActor, "寄放宠物", "英雄岛前传 · 已为龙王奖励保留一个宠物位")
		w.saveAIActor(e)
	}
	r.rescueStorage = t
	return true
}

// A gift or a pet box is instant, so it can consume the prepared slot
// between leaving the counter and starting the island script.
func (w *World) rescueNeedsLastSlot(e *entity) bool {
	if !isResident(e) || e.inv == nil || e.pets == nil || e.pets.freeCount() != 1 || e.eventDone(63) || !w.hasItem(e, 2414) {
		return false
	}
	r := e.aiActor.resident
	if r.rescueStorage != nil && w.now().Before(r.rescueStorage.until) {
		return true
	}
	if s := r.script; s != nil && (s.activityID == heroIslandRescuePlan || s.activityID == "hero-island-entry") {
		return true
	}
	if e.eventNow(63) && (e.floor == 500 || e.floor >= 5500 && e.floor <= 5511) {
		return true
	}
	bid := residentSelectedBid(r.intent)
	return w.now().Before(r.intent.Until) && bid.Goal == "quest" && (bid.Quest == "hero-island-entry" || bid.Quest == heroIslandRescuePlan)
}
