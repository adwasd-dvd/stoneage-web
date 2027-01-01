package world

import "time"

// One local handoff, never saved or renewed by subsequent packing.
type packedForage struct {
	key                    string
	at, until              time.Time
	need                   int
	intent                 residentIntent
	savings                *residentEarnGoal // bound savings goal, if any
	department, saleFailed bool              // local native sale handoff, never saved
}

// A funding quote alone must not let a full bag bypass ordinary sorting.
// Use the same session window that rememberSelectedFare bound to the script.
func (w *World) packedForageSavings(b *residentWorkBlock, g *residentEarnGoal, now time.Time) bool {
	if g == nil || !now.Before(g.Until) || !g.Until.Equal(b.earnStartUntil) || g.Target != b.NeedGold ||
		b.Bid.Script == "" || b.Key != "script:"+b.Bid.Script {
		return false
	}
	p := w.aiActors.scripts[b.Bid.Script]
	if p == nil || p.ID != b.Bid.Script {
		return false
	}
	if b.earnQuest != "" {
		return p == w.aiActors.activityScripts[b.earnQuest] && g.For == residentLedgerQuestTitle(b.earnQuest)
	}
	return p.Title != "" && g.For == p.Title
}

func (w *World) packBeforeForage(e *entity) bool {
	r := e.aiActor.resident
	free := w.freeBagSlots(e)
	waiting := r.training.gateLayover && e.floor == fishingVillage && r.circuit.villageFloor == fishingVillage && free < 2
	var handoff, savingsHandoff *packedForage
	needsSavings := waiting && free == 0 && w.residentDiscretionaryGold(e) > 0
	now := w.now()
	if waiting && r.packedForage == nil && r.gateForageUntil.IsZero() && w.residentLedgerMode() == residentLedgerOn && r.workLedger != nil {
		for i := range r.workLedger.Blocked {
			b := &r.workLedger.Blocked[i]
			if b.Reason != residentBlockGold || b.Key == "" || b.NeedGold <= e.char.Gold || b.NeedGold <= 0 || !b.blocked(now) || b.filling(now) {
				continue
			}
			p := packedForage{key: b.Key, at: b.At, until: now.Add(3 * time.Minute), need: b.NeedGold, intent: r.intent}
			if handoff == nil {
				first := p
				handoff = &first
			}
			if !needsSavings {
				break
			}
			if w.packedForageSavings(b, r.earnGoal, now) {
				p.savings = r.earnGoal
				savingsHandoff = &p
				break
			}
		}
	}
	if !w.stackResidentMaterials(e) {
		// Keep the old one-free-slot and zero-discretionary-cash paths.
		// A full bag with discretionary cash needs the bound savings goal.
		if needsSavings {
			handoff = savingsHandoff
		}
		const smallMeat = 1234
		if handoff == nil || !w.aiActors.adaptiveTraining ||
			r.training.gateTransport.floor != 0 || now.Before(r.waitCap.lowerTierUntil) ||
			r.decision.active != nil || r.decision.pending != nil ||
			r.workLedger.fromPreviousLife(e) || !w.residentLedgerPlanReady(e, r.workLedger) ||
			w.residentTripCommitment(e) != "" || !residentMeat(w.game.Items[smallMeat]) ||
			w.residentMaterialNeeded(e, w.game.Items[smallMeat]) || !w.stackResidentPiles(e, 2, smallMeat) {
			return false
		}
	}
	if handoff != nil && w.freeBagSlots(e) >= 2 {
		r.packedForage = handoff
	}
	return true
}

func (w *World) resumePackedForage(e *entity) bool {
	r := e.aiActor.resident
	p, now := r.packedForage, w.now()
	if p != nil && p.department && e.char.Gold < p.need && w.freeBagSlots(e) < residentForageSlots {
		// A one-slot sale is real but doesn't open a hunt. Recheck the
		// same handoff on the next village decision, not this route.
		if e.floor != fishingVillage || !now.Before(p.until) || r.intent != p.intent {
			r.packedForage = nil
		}
		return false
	}
	// Consume first so every failed check cancels the handoff.
	r.packedForage = nil
	if p == nil || !now.Before(p.until) || r.intent != p.intent || w.residentLedgerMode() != residentLedgerOn || r.workLedger == nil || !w.aiActors.adaptiveTraining ||
		r.training.gateTransport.floor != 0 || now.Before(r.waitCap.lowerTierUntil) ||
		r.decision.active != nil || r.decision.pending != nil ||
		r.workLedger.fromPreviousLife(e) || !w.residentLedgerPlanReady(e, r.workLedger) ||
		r.circuit.villageFloor != fishingVillage || !r.gateForageUntil.IsZero() ||
		r.scriptCheckpoint != nil || r.stockTrip != nil || r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil || r.captureStorage != nil ||
		e.assistOffer != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	for _, b := range r.workLedger.Blocked {
		if b.Key != p.key || b.At != p.at || b.Reason != residentBlockGold || b.NeedGold != p.need || !b.blocked(now) || b.filling(now) || w.residentWorkGapClosed(e, &b) ||
			p.savings != nil && (r.earnGoal != p.savings || !w.packedForageSavings(&b, p.savings, now)) {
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
