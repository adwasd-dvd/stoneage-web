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
