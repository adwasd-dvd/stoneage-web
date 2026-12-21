package world

import (
	"fmt"
	"math"
)

// Quote the real merchant without the cash filter. Only consider saving
// when the same trip could otherwise start from here. The preview never
// enters an interpreter or touches the resident's actual purse.
func (w *World) residentMountFare(e *entity) residentScoreFactor {
	r := e.aiActor.resident
	if e.floor != fishingVillage || e.aiActor.owner != nil || !w.aiActors.adaptiveTraining ||
		e.pets == nil || e.pets.Ride >= 0 || e.char.Level < 18 || e.busy() || e.party != nil || e.bus != nil || r.returning ||
		r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil || e.assistTask != nil || r.prepTrip != nil ||
		r.captureStorage != nil || r.pendingSupply != nil || r.earnGoal != nil || w.fixedResidentLeveling(e) || w.fixedResidentReadyForRebirth(e) {
		return residentScoreFactor{}
	}
	for _, leg := range fordMountLegs {
		p := w.aiActors.scripts[leg.id]
		if p == nil || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: leg.id}) || !w.residentFirstMountRoute(e, arrivalTargets[leg.source]) {
			continue
		}
		cost := 0
		if _, it := w.residentScriptNamedItem(e, "feather:5000"); it == nil {
			offer := w.residentFeatherOffer(e, fishingVillage, "feather:5000", math.MaxInt)
			if offer.shop == nil {
				return residentScoreFactor{}
			}
			cost += offer.good.price
		}
		if e.pets.free() < 0 {
			cost += petPoolCost(e)
		}
		// No spending is required with a carried ticket and a free slot.
		// Treatment reserves alone are not a transport shortfall.
		if cost == 0 {
			return residentScoreFactor{}
		}
		total := w.residentProtectedGold(e) + cost
		if total <= e.char.Gold {
			return residentScoreFactor{}
		}
		probe := *e
		probe.char.Gold = total
		if _, ok := w.residentScriptStart(&probe, p); !ok {
			continue
		}
		if probe.pets.free() < 0 {
			slot := w.captureStorageSlot(&probe, p)
			if slot < 0 {
				continue
			}
			bag := *e.pets
			bag.Pets[slot] = nil
			probe.pets = &bag
			probe.char.Gold -= petPoolCost(e)
		}
		if len(w.scriptShortfalls(&probe, p)) > 0 || w.arrivalDeparture(&probe, p) != "" {
			continue
		}
		return residentScoreFactor{fmt.Sprintf("为「%s」准备出行费用，保留治疗费与欠款后还差 %d 石币", p.Title, total-e.char.Gold), 1.2}
	}
	if e.char.Level >= 80 && w.hasItem(e, 2414) {
		for _, leg := range heroMountLegs {
			p := w.aiActors.scripts[leg.id]
			if p == nil || !w.residentFirstMountRoute(e, arrivalTargets[leg.source]) {
				continue
			}
			cost := 0
			if _, item := w.residentScriptNamedItem(e, "feather:1000"); item == nil {
				offer := w.residentFeatherOffer(e, fishingVillage, "feather:1000", math.MaxInt)
				if offer.shop == nil {
					continue
				}
				// Same working reserve as residentQuestTravelQuote.
				cost = offer.good.price + 500
			}
			if e.pets.free() < 0 {
				cost += petPoolCost(e)
			}
			probe := *e
			probe.char.Gold = w.residentProtectedGold(e) + cost
			if cost == 0 || probe.char.Gold <= e.char.Gold || !w.residentScriptReady(&probe, p) {
				continue
			}
			if _, ok := w.residentScriptStart(&probe, p); !ok {
				continue
			}
			if probe.pets.free() < 0 {
				slot := w.captureStorageSlot(&probe, p)
				if slot < 0 {
					continue
				}
				bag := *e.pets
				bag.Pets[slot] = nil
				probe.pets = &bag
				probe.char.Gold -= petPoolCost(e)
			}
			if len(w.scriptShortfalls(&probe, p)) == 0 && w.heroMountDeparture(&probe, p) {
				return residentScoreFactor{fmt.Sprintf("为「%s」准备出行费用，保留补给、治疗费与欠款后还差 %d 石币", p.Title, w.residentProtectedGold(e)+cost-e.char.Gold), 1.2}
			}
		}
	}
	flight := w.aiActors.scripts[jiajiaMountFlight]
	if flight == nil || flight.StartFeather != 3000 || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: flight.ID}) ||
		!w.residentFirstMountRoute(e, arrivalTargets[jiajiaMountHunt]) {
		return residentScoreFactor{}
	}
	probe := *e
	probe.char.Gold = math.MaxInt
	feather, cost := w.residentScriptFeatherQuote(&probe, flight.StartFeather)
	if feather == nil {
		return residentScoreFactor{}
	}
	if e.pets.free() < 0 {
		cost += petPoolCost(e)
	}
	probe.char.Gold = w.residentProtectedGold(e) + cost
	if cost == 0 || probe.char.Gold <= e.char.Gold {
		return residentScoreFactor{}
	}
	if _, ok := w.residentScriptStart(&probe, flight); !ok {
		return residentScoreFactor{}
	}
	// Validate the connecting hunt as well as the trip at exactly this budget.
	if _, _, goal := w.residentTransportOpportunity(&probe, flight, w.residentDecisionState(&probe)); goal == jiajiaMountHunt {
		return residentScoreFactor{fmt.Sprintf("为加加村捕捉贝鲁卡准备出行费用，保留治疗费与欠款后还差 %d 石币", probe.char.Gold-e.char.Gold), 1.2}
	}
	return residentScoreFactor{}
}
