package world

import (
	"maps"
	"time"

	"sa/server/internal/activities"
)

// Only a confirmed crossing followed by a fruitless training recall can
// suppress another autonomous entry. This is not a fare or a script lock.
type samugirRescueVisit struct {
	landed           time.Time
	x, y             int
	active, done     string
	recalled         bool
	escort           *Pet
	resumeUntil      time.Time
	petLevels, petXP int
	stone            *samugirStoneHold
}

// A later route failure starts a new attempt, even at the same quest stage.
type samugirStoneHold struct {
	at      time.Time
	loadout residentTrainingLoadout
	items   map[int]int
}

func (w *World) samugirStoneBlock(e *entity) *residentWorkBlock {
	if !e.eventDone(63) || e.eventNow(63) || !e.eventNow(64) || e.eventDone(64) || e.inv == nil ||
		!w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: heroWaterStonePlan}) {
		return nil
	}
	block := e.aiActor.resident.workLedger.block("quest:" + heroWaterStonePlan)
	if block == nil || block.Reason != residentBlockRoute {
		return nil
	}
	return block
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

// The standalone gate and the accepted rescue have different work keys.
// Even with space for the reward, the ledger may defer the rescue itself.
func (w *World) samugirRescueHeld(e *entity) bool {
	return w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: heroIslandRescuePlan})
}

func (w *World) noteSamugirArrival(e *entity) {
	r := e.aiActor.resident
	r.samugirVisit = nil
	stone := w.samugirStoneBlock(e)
	if e.pets != nil && (stone != nil || e.eventNow(63) && (needsHeroStorage(e) || w.samugirRescueHeld(e))) {
		r.samugirVisit = &samugirRescueVisit{
			landed: w.now(), x: e.x, y: e.y,
			active: e.char.NowEvents, done: e.char.EndEvents,
		}
		r.samugirVisit.petLevels, r.samugirVisit.petXP = samugirPetProgress(e)
		if stone != nil {
			r.samugirVisit.stone = &samugirStoneHold{stone.At, w.residentTrainingLoadout(e), residentScriptItemCounts(e)}
		}
	}
}

// Both the training fallback and the decision point can recall a resident.
// A failed return, a supply trip or a reset from another map is not evidence.
func (w *World) recallResidentForTraining(e *entity, reason string) {
	island := e.floor == 500
	w.resetResidentAtRecordPoint(e, reason)
	if !island || e.floor == 500 {
		return
	}
	r := e.aiActor.resident
	v := r.samugirVisit
	if v == nil || v.recalled {
		return
	}
	if e.pets == nil || v.stone == nil && !needsHeroStorage(e) && !w.samugirRescueHeld(e) || !r.lastXPAt.Before(v.landed) ||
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
		e.char.NowEvents != v.active || e.char.EndEvents != v.done {
		return false
	}
	if stone := v.stone; stone != nil {
		block := w.samugirStoneBlock(e)
		if block == nil || !block.At.Equal(stone.at) || e.pets == nil || e.party != nil ||
			w.residentTripCommitment(e) != "" || w.residentTrainingLoadout(e).improvesOn(stone.loadout) ||
			!maps.Equal(stone.items, residentScriptItemCounts(e)) {
			return false
		}
	} else {
		if !e.eventNow(63) || e.eventDone(63) {
			return false
		}
		storageBlocked := needsHeroStorage(e) && (poolFree(e) < 0 || w.residentRewardStorageSlot(e) < 0 ||
			w.residentDiscretionaryGold(e) < petPoolCost(e))
		if !storageBlocked && !w.samugirRescueHeld(e) {
			return false
		}
	}
	// The village's own XP estimate says nothing about training on the island.
	probe := *e
	probe.floor, probe.x, probe.y = 500, v.x, v.y
	_, training := w.residentLocalTrainingEstimate(&probe)
	return !training
}

// After practice restores the escort, let the accepted rescue compete
// directly. Borrow only the native free walk and gate, never a ticket or
// an old spending intent. The next landing consumes the visit.
func (w *World) samugirRescueApproach(e *entity, plan activities.Plan) (activities.Step, bool) {
	r, now := e.aiActor.resident, w.now()
	v := r.samugirVisit
	if v == nil || !v.recalled || v.escort == nil || !now.Before(v.resumeUntil) || !now.Before(v.landed.Add(residentScriptFailMemory)) ||
		!e.eventNow(63) || e.eventDone(63) || e.char.NowEvents != v.active || e.char.EndEvents != v.done ||
		e.aiActor.owner != nil || e.aiActor.retiring || e.assistTask != nil || r.practicePet != nil || r.sharedAssist != nil ||
		r.scriptCheckpoint != nil || r.afterSupply != nil || !r.livelihoodDue().IsZero() || w.residentTripCommitment(e) != "" ||
		e.pets == nil || e.pets.freeCount() == 0 || w.petAt(e, e.pets.Battle) != v.escort || w.residentQuestTravelPet(e) != e.pets.Battle ||
		e.inv == nil || !w.hasItem(e, 2414) || w.residentQuestDepartureBlock(e) != "" ||
		w.residentDiscretionaryGold(e) < w.residentTravelWorkingGold(e, plan) {
		return activities.Step{}, false
	}
	if r.script == nil && w.aiActors.activeScriptTrials >= 6 ||
		r.script != nil && (r.script.activityID != heroIslandRescuePlan || r.script.script != w.aiActors.activityScripts[heroIslandRescuePlan]) {
		return activities.Step{}, false
	}
	for _, id := range []string{"hero-island-entry", heroIslandRescuePlan} {
		p := w.aiActors.activityScripts[id]
		if p == nil || w.aiActors.scripts[p.ID] != p || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id, Script: p.ID}) {
			return activities.Step{}, false
		}
		if outcome := r.scriptExperience[p.ID]; !outcome.Useful && now.Before(outcome.Until) {
			return activities.Step{}, false
		}
	}
	entry, ok := playerAssistPlan("quest:hero-island-entry")
	if !ok {
		return activities.Step{}, false
	}
	step, ok := w.nativeActivityStepWithSubplan(e, entry, false)
	return step, ok && step.Blocked == "" && (step.Target.Action == "walk" && step.Target.To == 1000 || step.Target.Action == "gate" && step.Target.To == 500)
}
