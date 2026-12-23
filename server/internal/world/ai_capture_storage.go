package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
)

// A short-lived trip to the home village's pet counter. The exact pet and
// goal are pinned so a changed roster never authorizes a second deposit.
type captureStorageTrip struct {
	goal  *activities.Script
	pet   *Pet
	until time.Time
}

// genout/warp_y2.create and ps_3003_12_13. The visitor keeps their
// home circuit; only this round trip uses the local pet counter.
var jiajiaCaptureCircuit = aiResidentCircuit{
	villageFloor: 3000, petShopFloor: 3003,
	enterPetShop: [2]aiWaypoint{{x: 77, y: 91, exitFloor: 3003}, {x: 77, y: 91, exitFloor: 3003}},
	leavePetShop: [2]aiWaypoint{{x: 15, y: 21, exitFloor: 3000}, {x: 16, y: 21, exitFloor: 3000}},
}

func captureCircuit(e *entity, p *activities.Script) *aiResidentCircuit {
	if p.ID == jiajiaMountHunt {
		return &jiajiaCaptureCircuit
	}
	return e.aiActor.resident.circuit
}

func (w *World) captureStorageSlot(e *entity, p *activities.Script) int {
	t, ok := arrivalFor(p)
	r := e.aiActor.resident
	c := captureCircuit(e, p)
	if !ok || t.pet == "" || r.circuit == nil || e.pets.free() >= 0 || !w.aiActors.adaptiveTraining || e.aiActor.owner != nil ||
		e.party != nil || e.bus != nil || e.busy() || r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil ||
		residentHasFreight(e) || w.now().Before(r.nextBackupStorage) || poolFree(e) < 0 ||
		(e.floor != c.villageFloor && e.floor != c.petShopFloor) ||
		w.Rules.EncounterRate <= 0 || slices.Contains(w.Rules.NoEscapeFloors, t.floor) ||
		w.residentDiscretionaryGold(e) < petPoolCost(e) || w.residentPetStorageClerkAt(e, c.petShopFloor) == nil {
		return -1
	}
	if heroMountSource(p.ID) != "" && !w.heroMountDeparture(e, p) {
		return -1
	}
	req := p.Requirements()
	if req.Pet != nil || req.FreePetSlots > 1 || p.StartFeather != 0 && (fordMountSource(p.ID) == "" || !w.fordMountDeparture(e, p) || w.holdFordMountFare(e, p)) {
		return -1
	}
	best, spare := -1, -1
	for i, pet := range e.pets.Pets {
		if w.residentPetSlotProtected(e, i) || w.residentKeepForPractice(e, pet) || pet.Rare > 0 || pet.Trans != 0 || pet.Level*2 >= e.char.Level || pet.Name == t.pet {
			continue
		}
		// Owner zero does not authorize sale. Only a first mount outing
		// can put such a pet in the same resident's personal pool.
		if pet.Owner != e.char.ID {
			if pet.Owner != 0 || (p.ID != jiajiaMountHunt && fordMountSource(p.ID) == "" && heroMountSource(p.ID) == "") ||
				pet.Fused != 0 || pet.Egg != nil || pet.KatanCatch || pet.NameKey != nil ||
				residentKeepsMarefia(pet) || katanProspect(pet) || pet.TempNo >= 901 && pet.TempNo <= 904 ||
				!w.residentFirstMountRoute(e, t) || w.game.Ride != nil && w.mountSprite(e, w.petSprite(pet)) != 0 {
				continue
			}
			if veteran := w.petAt(e, e.pets.Battle); veteran != nil && w.residentPetInvestmentUpgrade(pet, []*Pet{veteran}) {
				continue
			}
			if spare < 0 || pet.Level < e.pets.Pets[spare].Level {
				spare = i
			}
			continue
		}
		if best < 0 || pet.Level < e.pets.Pets[best].Level {
			best = i
		}
	}
	if best < 0 {
		return spare
	}
	return best
}

func (w *World) beginCaptureStorage(e *entity, p *activities.Script) bool {
	r := e.aiActor.resident
	if r.captureStorage != nil || r.circuit == nil || e.floor != captureCircuit(e, p).villageFloor {
		return false
	}
	slot := w.captureStorageSlot(e, p)
	if slot < 0 {
		return false
	}
	// Check the selected outing with the resulting roster and budget first.
	probe, pets := *e, *e.pets
	probe.pets = &pets
	pets.Pets[slot] = nil
	probe.char.Gold -= petPoolCost(e)
	if len(w.scriptShortfalls(&probe, p)) > 0 || w.arrivalDeparture(&probe, p) != "" {
		return false
	}
	r.captureStorage = &captureStorageTrip{p, e.pets.Pets[slot], w.now().Add(2 * time.Minute)}
	return w.stepCaptureStorage(e)
}

func (w *World) stepCaptureStorage(e *entity) bool {
	r := e.aiActor.resident
	trip := r.captureStorage
	if trip == nil {
		return false
	}
	c := captureCircuit(e, trip.goal)
	if r.circuit == nil || !w.aiActors.adaptiveTraining || !w.now().Before(trip.until) || w.aiActors.scripts[trip.goal.ID] != trip.goal ||
		e.aiActor.owner != nil || e.party != nil || e.bus != nil || e.busy() || r.script != nil || r.returning || residentHasFreight(e) ||
		(e.floor != c.petShopFloor && e.floor != c.villageFloor) {
		r.captureStorage = nil
		if retry := w.now().Add(5 * time.Minute); retry.After(r.nextBackupStorage) {
			r.nextBackupStorage = retry
		}
		return false
	}
	if e.pets.free() >= 0 {
		if e.floor == c.petShopFloor {
			w.walkAIResident(e, c.leavePetShop[r.doorOffset])
			return true
		}
		// Walk back to the selected entry before handing control back.
		start, ok := w.residentScriptStart(e, trip.goal)
		if ok && !start.reached(e.x, e.y) {
			w.walkAIResident(e, start)
			return true
		}
		r.captureStorage = nil
		return ok && w.runResidentScoredAction(e, residentBid{Goal: "script", Script: trip.goal.ID})
	}
	slot := w.captureStorageSlot(e, trip.goal)
	if slot < 0 || e.pets.Pets[slot] != trip.pet {
		r.captureStorage = nil
		return false
	}
	if heroMountSource(trip.goal.ID) != "" && e.floor == c.petShopFloor {
		probe, pets := *e, *e.pets
		probe.pets = &pets
		pets.Pets[slot] = nil
		if w.arrivalDeparture(&probe, trip.goal) != "" {
			r.captureStorage = nil
			return false
		}
	}
	e.aiActor.goal = "先寄放闲置宠物 · " + trip.goal.Title
	before := e.char.Gold
	stored, why := w.residentPetPoolStepAt(e, slot, c)
	if why != "" {
		r.captureStorage = nil
		if retry := w.now().Add(5 * time.Minute); retry.After(r.nextBackupStorage) {
			r.nextBackupStorage = retry
		}
		e.aiActor.goal = why
		return false
	}
	if stored {
		r.nextBackupStorage = w.now().Add(2 * time.Hour)
		w.recordAIProfile(e.aiActor, "抓宠准备", fmt.Sprintf("为%s寄放%s，实付 %d 石币", trip.goal.Title, trip.pet.displayName(), before-e.char.Gold))
		w.saveAIActor(e)
	}
	return true
}

// Keep the current practice pair together even between battles. Allow a
// suitable first mount to build loyalty before it can actually be ridden.
func (w *World) residentKeepForPractice(e *entity, p *Pet) bool {
	r := e.aiActor.resident
	return p == r.practicePet || p == r.previousBattlePet || p == r.abuPracticePet ||
		(e.pets.Ride < 0 && w.game.Ride != nil && w.rideRequirements(e, p, false) == "ok") ||
		(p.Level >= 16 && p.Level < w.residentPetPracticeTarget(e, p))
}
