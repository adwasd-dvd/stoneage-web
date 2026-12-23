package world

import "time"

// Only a confirmed crossing followed by a fruitless training recall can
// suppress another autonomous entry. This is not a fare or a script lock.
type samugirRescueVisit struct {
	landed           time.Time
	x, y             int
	active, done     string
	recalled         bool
	petLevels, petXP int
}

func samugirPetProgress(e *entity) (levels, xp int) {
	for _, p := range e.pets.Pets {
		if p != nil {
			levels += p.Level
			xp += p.Exp
		}
	}
	return
}

func (w *World) noteSamugirArrival(e *entity) {
	r := e.aiActor.resident
	r.samugirVisit = nil
	if e.eventNow(63) && needsHeroStorage(e) {
		r.samugirVisit = &samugirRescueVisit{
			landed: w.now(), x: e.x, y: e.y,
			active: e.char.NowEvents, done: e.char.EndEvents,
		}
		r.samugirVisit.petLevels, r.samugirVisit.petXP = samugirPetProgress(e)
	}
}

func (w *World) noteSamugirRecall(e *entity) {
	r := e.aiActor.resident
	v := r.samugirVisit
	if v == nil || v.recalled {
		return
	}
	if !needsHeroStorage(e) || !r.lastXPAt.Before(v.landed) ||
		e.char.NowEvents != v.active || e.char.EndEvents != v.done {
		r.samugirVisit = nil
		return
	}
	if levels, xp := samugirPetProgress(e); levels != v.petLevels || xp != v.petXP {
		r.samugirVisit = nil
		return
	}
	v.recalled = true
}

// Filter the standalone entry bid, not the native gate or another plan's
// route. Recompute capacity and independent training value at each choice.
func (w *World) deferSamugirRescue(e *entity) bool {
	if e.floor != samugirCircuit.homeFloor && e.floor != samugirCircuit.villageFloor {
		return false
	}
	v := e.aiActor.resident.samugirVisit
	if v == nil || !v.recalled || !w.now().Before(v.landed.Add(residentScriptFailMemory)) ||
		!e.eventNow(63) || !needsHeroStorage(e) || e.char.NowEvents != v.active || e.char.EndEvents != v.done {
		return false
	}
	if poolFree(e) >= 0 && w.residentRewardStorageSlot(e) >= 0 && w.residentDiscretionaryGold(e) >= petPoolCost(e) {
		return false
	}
	// The village's own XP estimate says nothing about training on the island.
	probe := *e
	probe.floor, probe.x, probe.y = 500, v.x, v.y
	_, training := w.residentLocalTrainingEstimate(&probe)
	return !training
}
