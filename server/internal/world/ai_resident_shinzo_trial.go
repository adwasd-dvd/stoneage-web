package world

// Plan the walk only if another participant can make the same trip.
// Both must still arrive independently with their own beads. Never ask a
// player or an unrelated helper to join an experimental run.
func (w *World) shinzoPartner(e *entity) *entity {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !w.shinzoParticipant(e) {
		return nil
	}
	for _, p := range w.aiActors.profiles {
		if o := p.entity; o != e && w.shinzoParticipant(o) {
			return o
		}
	}
	return nil
}

func (w *World) shinzoParticipant(e *entity) bool {
	return residentCampaignProfile(e) && e.aiActor.owner == nil && e.aiActor.commission.State != "accepted" && e.char.Level == MaxLevel && e.char.Trans == 0 && e.eventDone(4) && !kingGateIncomplete(e) && !e.eventDone(69) && !e.eventDone(70) && !residentHasFreight(e)
}

func (w *World) shinzoFormationReady(e, n *entity) bool {
	if w.guardAttackRisk(e, n, n.name) == "" {
		return true
	}
	o := w.shinzoPartner(e)
	if o == nil || n != w.shinzoNPC(30605) {
		return false
	}
	if e.floor == fishingVillage {
		return e.party == nil
	}
	return e.floor == 30605 && e.isLeader() && e.party.slots[1] == o && o.party == e.party && e.party.slots[2] == nil &&
		o.floor == e.floor && w.hasItem(o, 19622) && w.hasItem(e, 19622) && !w.belowEncounterHP(o, 75) && !w.belowEncounterHP(e, 75)
}

func (w *World) assembleShinzo(e, n *entity) bool {
	o := w.shinzoPartner(e)
	if o == nil || e.floor != 30605 || n == nil || w.guardAttackRisk(e, n, n.name) == "" {
		return false
	}
	e.aiActor.goal = "等持金珠的同伴一起挑战里昂蛙王"
	if e.party != nil || o.party != nil || o.floor != e.floor || o.busy() || o.window != nil || o.assistTask != nil || o.aiActor.resident.sharedAssist != nil || o.aiActor.resident.script != nil || !w.hasItem(o, 19622) || !w.hasItem(e, 19622) || chebyshev(o, n) > 1 || w.npcEnemyBusy(n) || w.belowEncounterHP(o, 75) || w.belowEncounterHP(e, 75) {
		return true
	}
	if w.partyCandidate(o, e) != e {
		if chebyshev(e, o) > 1 {
			w.walkAIResident(e, aiWaypoint{x: o.x, y: o.y, radius: 1})
		}
		return true
	}
	w.joinPartyMain(o, e)
	if !w.talkShinzo(e, n) || e.fight == nil {
		if e.party != nil && e.fight == nil {
			w.leaveParty(e, false)
		}
	}
	return true
}

// The losing pair stays in the frog room. Release only the two campaign
// members, then tend to injuries before allowing another native challenge.
func (w *World) prepareShinzoParty(e *entity) bool {
	if !w.aiActors.petFirstCampaign || !w.shinzoParticipant(e) || e.busy() || e.window != nil || e.assistTask != nil || e.aiActor.resident.sharedAssist != nil || e.aiActor.resident.script != nil || e.follow != nil || e.bus != nil {
		return false
	}
	// Never infer the replacement pet after acquiring the bead or after
	// ownership changes. Keep the exact original veteran for this session.
	if e.aiActor.mmTarget == nil && e.floor == fishingVillage && !e.eventNow(69) && e.party == nil && e.pets != nil {
		if pet := w.petAt(e, e.pets.Battle); pet != nil && pet.Level >= 80 && pet.Trans == 0 && pet.Owner == e.char.ID && !petIsMarefia(pet) && w.residentBattlePetAvailable(e, e.pets.Battle) {
			e.aiActor.mmTarget = pet
		}
	}
	if e.floor == 30605 && w.hasItem(e, 19622) {
		if e.party != nil {
			if o := w.shinzoPartner(e); o != nil && e.isLeader() && e.party.slots[1] == o && e.party.slots[2] == nil && !o.busy() && o.floor == 30605 && w.hasItem(o, 19622) {
				w.leaveParty(e, false)
				return true
			}
			return false
		}
		care := basicResidentFieldRecovery()
		care.healHP, care.petHP = 95, 90
		if w.recoverWithAssist(e, care) {
			return true
		}
	}
	if e.party != nil || e.eventNow(69) || e.aiActor.resident.returning {
		return false
	}
	c := w.fishingResidentCircuit()
	_, mp := w.maxHPMP(e)
	need := w.belowEncounterHP(e, 95) || e.char.MP >= 0 && e.char.MP*4 < mp*3
	switch e.floor {
	case fishingVillage:
		if !need || w.shinzoPartner(e) == nil {
			return false
		}
		w.walkAIResident(e, c.enterClinic[e.aiActor.resident.doorOffset])
	case fishingClinic:
		if !need {
			w.walkAIResident(e, c.leaveClinic[e.aiActor.resident.doorOffset])
		} else if !c.nurse.reached(e.x, e.y) {
			w.walkAIResident(e, c.nurse)
		} else if n := w.careNurse(c); n != nil && w.residentDiscretionaryGold(e) >= healerCost(e, n, true, true) {
			w.residentClinicAt(e, n, true, true)
		} else {
			return false
		}
	default:
		return false
	}
	return true
}
