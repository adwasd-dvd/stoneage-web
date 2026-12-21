package world

import (
	"slices"

	"sa/server/internal/activities"
)

// A healthy pet can still fall to Kinzo's pair. Keep the ordinary roster
// when it passes. Otherwise compare only stronger, uncommitted reserves and
// apply the same level, recent-loss and retaliation checks to each copy.
func (w *World) kinzoReserve(e *entity) int {
	if !isResident(e) || e.aiActor.owner != nil || e.pets == nil || e.inv == nil ||
		e.party != nil || e.follow != nil || e.bus != nil || e.window != nil || e.busy() ||
		!w.residentReadyForDangerRetry(e) || kinzoBattle.ready(w, e) {
		return -1
	}
	r := e.aiActor.resident
	current := e.pets.Pets[e.pets.Battle]
	if w.kinzoPetReserved(e, e.pets.Battle) || r.defeats > 0 || r.returning ||
		r.script != nil && r.script.battleChosen || w.assistPetSwapHolds(e) || w.residentLevelsPet(e, current) {
		return -1
	}
	// residentPetSwapHolds also clears obsolete holds. Scoring must not.
	if hold := r.petSwap; hold != nil && hold.pet == current && w.now().Before(hold.until) {
		return -1
	}

	before := w.residentBattlePetValue(e, current)
	best, slot := before, -1
	for i, p := range e.pets.Pets {
		if i == e.pets.Battle || !w.residentBattlePetAvailable(e, i) || w.kinzoPetReserved(e, i) ||
			w.residentLevelsPet(e, p) || w.residentSeaReadinessBlocks(e, i) {
			continue
		}
		fit := w.residentBattlePetValue(e, p)
		// Match the normal resident's stronger-pet threshold.
		if fit > best && fit*100 >= before*115 && kinzoBattle.ready(w, residentWithBattlePet(e, i)) {
			best, slot = fit, i
		}
	}
	return slot
}

// The four common starter species are always protected from sale. Only
// their two-transmigration forms count as the elders' hand-in.
func (w *World) kinzoPetReserved(e *entity, slot int) bool {
	p := e.pets.Pets[slot]
	return p.Owner != e.char.ID || p == e.assist.lockedRide || p.EventPet || p.MailItem != nil ||
		p.KatanCatch || p.PrincessRecipient != 0 || p.KugaRecipient != 0 || p.HeroRecruit != 0 ||
		p.TempNo == transPetRebel || p.TempNo == transPetRebl2 || p.TempNo == transSixPet ||
		transSixPetOK(p) || slices.Contains(transGuardians[:], p.TempNo) || w.residentPetQuestReserved(e, slot)
}

// Consider only a carried ticket or a free walk. Do not turn a hypothetical
// swap into authority to buy supplies, open another trip or advance the task.
func (w *World) kinzoReserveLeg(e *entity) (*Pet, string) {
	if e.floor != 10103 && e.floor != 3000 && !(e.floor == 200 && e.y <= 507) {
		return nil, ""
	}
	_, trainee, block := journeyPet(e)
	if block != "" || trainee == nil || trainee.Level != trainee.LimitLevel || (trainee.Level != 35 && trainee.Level != 40) {
		return nil, ""
	}
	slot := w.kinzoReserve(e)
	if slot < 0 {
		return nil, ""
	}
	probe := residentWithBattlePet(e, slot)
	if e.floor == 10103 {
		if m := w.residentKinzoDeparture(probe); m == trainee {
			return m, mmKinzoFeather
		}
	} else if m, leg := w.residentKinzoLeg(probe); m == trainee && kinzoCrossing(leg) == m.Level {
		return m, leg
	}
	return nil, ""
}

// Travel can change the active fighter. At the bridge only the exact MM
// approach and guard allow another selection. Leave the cursor untouched:
// the next step must still issue the native challenge and wait for victory.
func (w *World) switchKinzoAtGuard(e, guard *entity, program *activities.Script) bool {
	level := kinzoCrossing(program.ID)
	if level == 0 || guard == nil || e.x != kinzoBattle.approach[0] || e.y != kinzoBattle.approach[1] ||
		kinzoBattle.guard(w, e, kinzoBattle.point) != guard ||
		!slices.Equal(enemyNo(guard.npc.Arg, 64), kinzoBattle.foes) || !kinzoBattle.validVictory(guard) {
		return false
	}
	slot := w.kinzoReserve(e)
	if slot < 0 {
		return false
	}
	d := w.importedAssistRoutes[program.ID]
	_, trainee, block := journeyPet(e)
	if block != "" || trainee == nil || d.program != program ||
		w.pickSceneryPet(e, level, d.floor, true).pet != trainee ||
		!w.residentSceneryReady(residentWithBattlePet(e, slot), program, level) {
		return false
	}
	return w.requestPetState(e, slot, "battle")
}
