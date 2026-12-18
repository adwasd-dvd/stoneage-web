package world

import "time"

const katanCrossing = "katan-sam-crossing"

type katanTransfer struct {
	home bool
	door aiWaypoint
	buy  residentSupplyPurchase
	slot int
}

func (w *World) katanSamTrip(e *entity) *katanTransfer {
	if !e.eventNow(35) || e.eventDone(35) || (e.floor != 200 && e.floor != 2006 && e.floor != 2000) || !w.Rules.ShareExp || e.char.Level < 25 || e.char.Charm < 30 {
		return nil
	}
	r := e.aiActor.resident
	if r.scriptCheckpoint != nil || r.returning || r.script != nil || r.sharedAssist != nil || r.afterSupply != nil || r.prepTrip != nil || e.assistTask != nil || e.busy() || e.window != nil || r.defeats >= 2 || w.now().Before(r.nextPetQuest) || w.belowEncounterHP(e, 65) || w.residentTripCommitment(e) != "" || w.automaticWarpBlocked(e) || w.fixedResidentReadyForRebirth(e) {
		return nil
	}
	p := w.aiActors.scripts[airlineFishSam]
	if w.katanTarget(e, p) == nil || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: katanCrossing}) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
		return nil
	}
	receipt, ok := w.katanReceipt(e)
	if !ok {
		return nil
	}
	from, _ := katanSite(airlineFishQika, receipt != nil)
	if e.floor == 200 && !from.at(e) {
		return nil
	}
	found := false
	for i, pet := range e.pets.Pets {
		if !katanProspect(pet) || pet.TempNo != from.temp {
			continue
		}
		if found || !pet.KatanCatch || pet.Owner != e.char.ID || pet.Guard || pet.Away || pet.CommissionID != 0 || i == e.pets.Battle || i == e.pets.Ride {
			return nil
		}
		found = true
	}
	if !found {
		return nil
	}
	trip := &katanTransfer{slot: -1}
	probe, bag := *e, *e.inv
	probe.inv = &bag
	slot, it := w.playerHeldFeather(e, 1000)
	if it != nil {
		if !mineFlightFits(e, w.itemDef(it)) {
			return nil
		}
		trip.slot = slot
		previewFeatherUse(&bag, slot)
	} else {
		if w.freeBagSlots(e) < 1 {
			return nil
		}
		if probe.floor == 200 {
			h, block := w.checkReturnHome(e)
			if block != returnHomeAllowed {
				return nil
			}
			probe.floor, probe.x, probe.y = h.Floor, h.X, h.Y
			trip.home = true
		}
		if probe.floor == 2006 {
			door := fishingCircuit.leaveHome[0]
			wp, ok := w.game.WarpAt(probe.floor, door.x, door.y)
			if !ok || !w.waypointExit(&probe, wp, door) || w.warpClosedReason(wp) != "" || !door.reached(probe.x, probe.y) && len(w.searchAIResidentPath(&probe, probe.x, probe.y, door, 32)) == 0 {
				return nil
			}
			trip.door = door
			probe.floor, probe.x, probe.y = wp.ToFloor, wp.ToX, wp.ToY
		}
		if probe.floor != fishingVillage {
			return nil
		}
		trip.buy = w.featherOffer(&probe, fishingVillage, "feather:1000", w.residentDiscretionaryGold(e), func(g shopGood) bool { return g.fame <= 0 && g.price > 0 && mineFlightFits(&probe, g.def) })
		if trip.buy.shop == nil {
			return nil
		}
		// Only the preview pays here. The shop debits the actual actor.
		probe.char.Gold -= trip.buy.good.price
		goal := residentCounter(trip.buy.shop)
		if !goal.reached(probe.x, probe.y) && len(w.searchAIResidentPath(&probe, probe.x, probe.y, goal, 80)) == 0 {
			return nil
		}
	}
	probe.floor, probe.x, probe.y = 1000, 92, 99
	// Start includes residentScriptReady (cooldown, health and bag).
	// This transfer only covers the fare. Decline extra supply trips.
	if _, ok := w.residentScriptStart(&probe, p); !ok {
		return nil
	}
	if orders, gap := w.residentScriptPreparation(&probe, p); gap != nil || len(orders) != 0 || len(w.scriptShortfalls(&probe, p)) != 0 {
		return nil
	}
	return trip
}

func (w *World) stepKatanCrossing(e *entity) bool {
	trip := w.katanSamTrip(e)
	if trip == nil {
		return false
	}
	r := e.aiActor.resident
	switch {
	case trip.home:
		if !w.returnHome(e) {
			return false
		}
	case trip.door.exitFloor != 0:
		w.walkAIResident(e, trip.door)
		return true
	case trip.buy.shop != nil:
		return w.stepSouthPurchase(e, trip.buy)
	default:
		w.useWarp(e, trip.slot, w.itemDef(e.inv[trip.slot]))
		if e.floor != 1000 {
			r.nextPetQuest = w.now().Add(time.Minute)
			return false
		}
	}
	r.intent.Until, r.nextIntent = w.now(), w.now()
	w.saveAIActor(e)
	return true
}
