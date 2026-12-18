package world

import "time"

// One local handoff, never saved or renewed by subsequent packing.
type packedForage struct {
	key       string
	at, until time.Time
	need      int
	intent    residentIntent
}

func (w *World) packBeforeForage(e *entity) bool {
	r := e.aiActor.resident
	waiting := r.training.gateLayover && e.floor == fishingVillage && r.circuit.villageFloor == fishingVillage && w.freeBagSlots(e) < 2
	if !w.stackResidentMaterials(e) {
		return false
	}
	if waiting && r.packedForage == nil && r.gateForageUntil.IsZero() && w.freeBagSlots(e) >= 2 && w.residentLedgerMode() == residentLedgerOn && r.workLedger != nil {
		now := w.now()
		for _, b := range r.workLedger.Blocked {
			if b.Reason == residentBlockGold && b.Key != "" && b.NeedGold > 0 && b.NeedGold > e.char.Gold && b.blocked(now) && !b.filling(now) {
				r.packedForage = &packedForage{key: b.Key, at: b.At, until: now.Add(3 * time.Minute), need: b.NeedGold, intent: r.intent}
				break
			}
		}
	}
	return true
}

func (w *World) resumePackedForage(e *entity) bool {
	r := e.aiActor.resident
	p, now := r.packedForage, w.now()
	// Consume first so every failed check cancels the handoff.
	r.packedForage = nil
	if p == nil || !now.Before(p.until) || r.intent != p.intent || w.residentLedgerMode() != residentLedgerOn || r.workLedger == nil || !w.aiActors.adaptiveTraining ||
		r.training.gateTransport.floor != 0 || r.workLedger.fromPreviousLife(e) || w.residentWorkResumePending(e) ||
		r.circuit.villageFloor != fishingVillage || !r.gateForageUntil.IsZero() || r.returning || r.script != nil || r.sharedAssist != nil || r.scriptCheckpoint != nil || r.trainingRoute != nil || r.nativeRouteID != "" || r.stockTrip != nil || r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil || r.captureStorage != nil || e.assistOffer != nil || e.assistTask != nil || e.busy() || w.residentTripCommitment(e) != "" {
		return false
	}
	for _, b := range r.workLedger.Blocked {
		if b.Key != p.key || b.At != p.at || b.Reason != residentBlockGold || b.NeedGold != p.need || !b.blocked(now) || b.filling(now) || w.residentWorkGapClosed(e, &b) {
			continue
		}
		field := e
		if e.floor == fishingVillage {
			door := r.circuit.leaveVillage[r.doorOffset]
			var ok bool
			field, ok = w.gateArrival(e, door, fishingOutskirts)
			if !ok || !w.residentPathReaches(e, door, 85) {
				return false
			}
		}
		if field.floor != fishingOutskirts || field.eqRand >= 100 || w.encounterBlocked(field) {
			return false
		}
		hp, _ := w.maxHPMP(e)
		if !w.residentLedgerForageAvailable(field, residentDecisionState{HP: decisionHP(e.char.HP, hp)}) || w.fixedResidentLeveling(e) && !w.residentCampaignGoalAllowed(e, w.residentDecisionState(e), "forage", "", false) {
			return false
		}
		spot, ok := w.residentForageSpot(field)
		area := w.residentForageArea(field, spot.x, spot.y)
		if !ok || area == nil || w.residentDownBlocked(field, area.Index) || !w.residentPathReaches(field, spot, 80) {
			return false
		}
		r.training.gateLayover = false
		r.training.gateRest = aiWaypoint{}
		r.packedForage = p
		return w.walkResidentForage(e, spot)
	}
	return false
}
