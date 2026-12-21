package world

import (
	"fmt"
	"time"
)

// A rule-selected forage filler can hand off a load on an existing village
// stop. Only this trip may bring subsequent loads back from the field.
// The ledger, not the trip, owns the savings deadline and the single resume.
type residentFareBatch struct {
	direct     *[13]residentBid // Only the selected full-fare sale; never authorizes a field leg.
	fare, goal *residentEarnGoal
	key        string
	at         time.Time
	balance    int // actual balance at dispatch or after the previous batch
	proceeds   int // native shop receipts since the last field leg
}

// An active village dispatch may already have enough surplus to pay the
// fare. Reuse the market's exit and departure checks without booking a hunt.
func (w *World) heroFareSaleReady(e *entity, b *residentWorkBlock) bool {
	r := e.aiActor.resident
	if b.earnQuest != "hero-island-entry" || b.modelFare != nil || e.floor != fishingVillage || w.residentFareBlock(e) != b ||
		r.gateFare != nil || !r.gateForageUntil.IsZero() || r.gateBatch != nil || r.stockTrip != nil || r.packedForage != nil ||
		r.trainingRoute != nil || r.nativeRouteID != "" || r.freightAccount.ReturnClerk != 0 || r.workLedger.Resume != nil ||
		w.residentClinicBeforeMarket(e) || w.residentWorkBlocked(e, residentBid{Goal: "market"}) ||
		!w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).Quest != b.earnQuest ||
		r.workLedger.find(residentTierShort, b.Key) != nil || !w.heroFareSaleSafe(e) ||
		!w.wholeRationsCover(e, b.NeedGold) {
		return false
	}
	probe, actor, copyResident := *e, *e.aiActor, *r
	probe.aiActor, actor.resident = &actor, &copyResident
	copyResident.gateFare = w.gateFareSnapshot(e)
	copyResident.gateForageUntil = b.earnStartUntil
	_, ok := w.gateForageMarket(&probe)
	return ok
}

func (w *World) heroFareSaleSafe(e *entity) bool {
	return w.aiActors.activeScriptTrials < 6 && e.aiActor.owner == nil && e.assistTask == nil && e.assistOffer == nil && w.residentTripCommitment(e) == "" &&
		!w.now().Before(e.aiActor.resident.nativeRouteFees[heroEntryFareKey])
}

func (w *World) fareBatchCurrent(e *entity, b *residentWorkBlock) bool {
	r := e.aiActor.resident
	if t := r.gateBatch; t != nil && t.direct != nil {
		return b != nil && b.earnQuest == "hero-island-entry" && b.Key == t.key && b.At.Equal(t.at) && b.blocked(w.now()) &&
			b.filling(w.now()) && b.Filler.Bid.fareSale && b.modelFare == nil && r.workLedger.Resume == nil && len(r.workLedger.ResumeNext) == 0 &&
			r.intent.Goal == "market" && r.intent.Ranking == t.direct && w.now().Before(r.intent.Until) && w.heroFareSaleSafe(e) &&
			r.gateFare == t.fare && r.earnGoal == t.goal && w.gateFareMatches(e, t.fare) && w.now().Before(r.gateForageUntil)
	}
	if b == nil || b.modelFare != nil || r.workLedger.Resume != nil || len(r.workLedger.ResumeNext) > 0 ||
		e.aiActor.owner != nil || e.assistTask != nil || e.assistOffer != nil || w.residentTripCommitment(e) != "" ||
		r.intent.Goal != "" && r.intent.Goal != "train" && r.intent.Goal != "forage" {
		return false
	}
	if f := b.Filler; f != nil && (f.Bid.Goal != "forage" || !f.Frame.Resumable || f.Frame.Key != b.Key) {
		return false
	}
	if t := r.gateBatch; t != nil {
		return r.gateFare == t.fare && r.earnGoal == t.goal && b.Key == t.key && b.At.Equal(t.at) &&
			w.now().Before(r.gateForageUntil) && w.gateFareMatches(e, t.fare)
	}
	return r.gateFare == nil && e.floor == fishingVillage && r.training.gateLayover &&
		b.blocked(w.now()) && b.filling(w.now())
}

// Called after gateForageMarket has admitted a sale. Leave full-fare
// and bag-space trips on their existing paths.
func (w *World) partialFareStop(e *entity, b *residentWorkBlock) bool {
	return e.aiActor.resident.gateFare == nil && w.freeBagSlots(e) >= 2 &&
		w.fareBatchCurrent(e, b) && w.surplusCoveringFare(e, b.NeedGold) == 0
}

// Reprice only ordinary whole rations. A mixed supply quote can include
// medicines or partial stacks that this trip is never allowed to sell.
func (w *World) fareBatchDue(e *entity, b *residentWorkBlock) bool {
	r := e.aiActor.resident
	if !w.fareBatchCurrent(e, b) {
		return false
	}
	if t := r.gateBatch; t != nil && t.direct != nil {
		return (e.floor == fishingVillage || e.floor == r.circuit.marketFloor) && w.wholeRationsCover(e, b.NeedGold)
	}
	if e.floor == r.circuit.marketFloor {
		return w.wholeSurplusRation(e, w.residentMeatOffer(e, e.floor, false))
	}
	if e.floor != fishingVillage && e.floor != fishingOutskirts {
		return false
	}
	var balance int
	if r.gateBatch != nil {
		balance = r.gateBatch.balance
	} else {
		balance = b.Filler.startGold
	}
	// A new walk must recover any losses and at least one treatment,
	// unless it can finish the fare. No cash is reserved or credited here.
	threshold := min(b.NeedGold, max(balance, e.char.Gold)+w.residentCashReserve(e)/2)
	return w.wholeRationsCover(e, threshold)
}

func (w *World) wholeRationsCover(e *entity, threshold int) bool {
	r := e.aiActor.resident
	probe, bag := *e, *e.inv
	probe.inv = &bag
	for {
		offer := w.residentMeatOffer(&probe, r.circuit.marketFloor, false)
		if !w.wholeSurplusRation(&probe, offer) {
			return false
		}
		probe.char.Gold += offer.total
		if probe.char.Gold >= threshold {
			return true
		}
		bag[offer.slot] = nil
	}
}

// Finish at the counter, even when the last sale has just removed the
// block. Only a real net gain buys another bounded leg, never a quote.
func (w *World) finishFareBatch(e *entity) {
	r := e.aiActor.resident
	t := r.gateBatch
	if t == nil {
		return
	}
	if e.char.Gold < t.fare.Target && !w.gateFareNeeded(e) {
		r.gateSaleStopped = true
	}
	if t.proceeds == 0 {
		return
	}
	net := e.char.Gold - t.balance
	w.recordAIProfile(e.aiActor, "筹款", fmt.Sprintf("%s · 本批出售 %d，净增 %d 石币，还差 %d", t.fare.For, t.proceeds, net, max(0, t.fare.Target-e.char.Gold)))
	t.balance, t.proceeds = e.char.Gold, 0
	if net <= 0 {
		r.gateSaleStopped = true
	}
	if t.direct == nil && !r.gateSaleStopped {
		w.allowQuestHunt(e)
	}
}
