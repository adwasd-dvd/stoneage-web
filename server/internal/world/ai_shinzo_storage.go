package world

import "time"

// A full roster can conceal the quest before the normal bid is even made.
// Preview one deposit, but only walk to the counter after choosing the quest.
type shinzoStorageTrip struct {
	pet   *Pet
	leg   string
	fee   int
	until time.Time
}

func (w *World) shinzoBidLeg(e *entity) string {
	if id := w.shinzoLeg(e); id != "" {
		return id
	}
	if t := w.planShinzoStorage(e); t != nil {
		return t.leg
	}
	return ""
}

func (w *World) planShinzoStorage(e *entity) *shinzoStorageTrip {
	r := e.aiActor.resident
	c := &fishingCircuit
	if e.pets == nil || e.inv == nil || r.circuit == nil || e.floor != fishingVillage && (r.shinzoStorage == nil || e.floor != c.petShopFloor) ||
		!e.eventDone(4) || e.eventDone(70) || e.eventNow(69) && !e.eventDone(69) ||
		e.pets.freeCount() > 0 || poolFree(e) < 0 || w.now().Before(r.nextBackupStorage) ||
		r.captureStorage != nil || r.marlonPrep != nil || r.spendRoom != nil || r.stockTrip != nil || r.pendingSupply != nil ||
		w.residentTripCommitment(e) != "" || w.residentPetStorageClerkAt(e, c.petShopFloor) == nil {
		return nil
	}
	fee := petPoolCost(e)
	if w.residentDiscretionaryGold(e) < fee {
		return nil
	}
	best := w.residentRewardStorageSlot(e)
	if best < 0 {
		return nil
	}
	// Reuse the same ticket, native NPC, risk and claim checks at both doors.
	probe, bag := *e, *e.pets
	probe.floor, probe.pets = fishingVillage, &bag
	probe.char.Gold -= fee
	bag.Pets[best] = nil
	leg := w.shinzoLeg(&probe)
	if leg != shinzoStart && leg != shinzoGrandma {
		return nil
	}
	return &shinzoStorageTrip{e.pets.Pets[best], leg, fee, w.now().Add(2 * time.Minute)}
}

func (w *World) stepShinzoStorage(e *entity) bool {
	r := e.aiActor.resident
	t := r.shinzoStorage
	c := &fishingCircuit
	if t == nil {
		return false
	}
	if !w.now().Before(t.until) || e.aiActor.owner != nil || e.party != nil || e.busy() || e.bus != nil ||
		r.returning || r.script != nil || e.assistTask != nil || r.sharedAssist != nil || e.floor != fishingVillage && e.floor != c.petShopFloor {
		r.shinzoStorage = nil
		return false
	}
	if t.pet == nil {
		if e.floor == c.petShopFloor {
			w.walkAIResident(e, c.leavePetShop[r.doorOffset])
			return true
		}
		// Finish the chosen step before a new ranking can divert the resident
		// at the shop door. Recheck the live ticket and quest before every action.
		moved := residentSelectedBid(r.intent).Quest == shinzoQuest && w.shinzoLeg(e) == t.leg && w.advanceShinzo(e, t.leg)
		// Keep the selected departure through the next tick. A fresh
		// ranking here can spend the fare on an unrelated expedition.
		if moved && t.leg == shinzoStart && e.eventNow(69) {
			t.leg = shinzoFlight
			return true
		}
		if !moved || e.eventDone(70) || t.leg == shinzoFlight {
			r.shinzoStorage = nil
			r.intent.Until, r.nextIntent = time.Time{}, time.Time{}
		}
		return moved
	}
	q := w.planShinzoStorage(e)
	if q == nil || q.leg != t.leg || q.pet != t.pet || q.fee != t.fee || residentSelectedBid(r.intent).Quest != shinzoQuest {
		r.shinzoStorage = nil
		return false
	}
	slot := -1
	for i, p := range e.pets.Pets {
		if p == t.pet {
			slot = i
			break
		}
	}
	if slot < 0 {
		r.shinzoStorage = nil
		return false
	}
	e.aiActor.goal = "为领取玛蕾菲雅寄放闲置宠物"
	stored, why := w.residentPetPoolStepAt(e, slot, c)
	if why != "" {
		r.shinzoStorage = nil
		r.nextBackupStorage = w.now().Add(5 * time.Minute)
		e.aiActor.goal = why
		return false
	}
	if stored {
		t.pet = nil
		r.nextBackupStorage = w.now().Add(2 * time.Hour)
		w.recordAIProfile(e.aiActor, "找新藏", "已在渔村宠物店寄放一只闲置宠物，留出领宠位置")
		w.saveAIActor(e)
	}
	return true
}

// On reload a pending gift and routine gear shopping run before the
// resident can resume or rank a paid departure. Defer only while viable.
func (w *World) shinzoDepartureReady(e *entity) bool {
	if e.floor != fishingVillage || e.inv == nil || e.pets == nil || !e.eventDone(4) || e.eventDone(69) {
		return false
	}
	intent := e.aiActor.resident.intent
	if intent.Goal != "" && residentSelectedBid(intent).Quest != shinzoQuest {
		return false
	}
	if _, back := w.playerHeldFeather(e, fishingVillage); back == nil {
		return false
	}
	leg := w.shinzoLeg(e)
	return leg == shinzoStart || leg == shinzoFlight
}

// Event 70 is still owed even during dialogue cooldown, a different
// activity or a temporary lack of bag space. Don't depend on shinzoLeg.
func (w *World) shinzoClaimPending(e *entity) bool {
	return e.pets != nil && e.inv != nil && e.eventDone(4) && e.eventDone(69) &&
		e.eventNow(70) && !e.eventDone(70) && !hasShinzoMarefia(e) && !w.hasItem(e, 19624) &&
		w.aiActors != nil && w.aiActors.adaptiveTraining && e.aiActor != nil && e.aiActor.resident != nil && e.aiActor.owner == nil
}

func (w *World) shinzoNeedsLastSlot(e *entity) bool {
	return e.pets != nil && e.pets.freeCount() == 1 && (w.shinzoDepartureReady(e) || w.shinzoClaimPending(e))
}

// Only an owned, idle pet may make room for a quest reward.
func (w *World) residentRewardStorageSlot(e *entity) int {
	best := -1
	for i, p := range e.pets.Pets {
		if w.residentPetSaleProtected(e, i) || w.residentKeepForPractice(e, p) || p.AutoSwap || p.Fused != 0 || p.Trans != 0 || p.Rare > 0 || p.Level*2 >= e.char.Level || p.KatanCatch || p.NameKey != nil {
			continue
		}
		if best < 0 || p.Level < e.pets.Pets[best].Level {
			best = i
		}
	}
	return best
}
