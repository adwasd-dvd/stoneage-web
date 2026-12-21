package world

import (
	"fmt"
	"time"
)

// A rule-selected forage filler can hand off a load on an existing village
// stop. Only this trip may bring subsequent loads back from the field.
// The ledger, not the trip, owns the savings deadline and the single resume.
type residentFareBatch struct {
	freight    *[13]residentBid // Paid return load, only until the first depot exit.
	direct     *[13]residentBid // Only the selected market visit.
	makeRoom   bool             // A single surplus ration before a two-slot hunt.
	fare, goal *residentEarnGoal
	key        string
	at         time.Time
	balance    int // actual balance at dispatch or after the previous batch
	proceeds   int // native shop receipts since the last field leg
}

// An active village dispatch may already have enough surplus to pay the
// fare. Reuse the market's exit and departure checks without booking a hunt.
func (w *World) heroFareSaleReady(e *entity, b *residentWorkBlock) bool {
	return w.heroMarketReady(e, b) && w.wholeRationsCover(e, b.NeedGold) && w.heroMarketReachable(e, b)
}

func (w *World) heroMarketReady(e *entity, b *residentWorkBlock) bool {
	r := e.aiActor.resident
	if b.earnQuest != "hero-island-entry" || b.modelFare != nil || e.floor != fishingVillage || w.residentFareBlock(e) != b ||
		r.gateFare != nil || !r.gateForageUntil.IsZero() || r.gateBatch != nil || r.stockTrip != nil || r.packedForage != nil ||
		r.trainingRoute != nil || r.nativeRouteID != "" || r.freightAccount.ReturnClerk != 0 || r.workLedger.Resume != nil ||
		w.residentClinicBeforeMarket(e) || w.residentWorkBlocked(e, residentBid{Goal: "market"}) ||
		r.workLedger.find(residentTierShort, b.Key) != nil || !w.heroFareSaleSafe(e) {
		return false
	}
	return true
}

func (w *World) heroMarketReachable(e *entity, b *residentWorkBlock) bool {
	r := e.aiActor.resident
	probe, actor, copyResident := *e, *e.aiActor, *r
	probe.aiActor, actor.resident = &actor, &copyResident
	copyResident.gateFare = w.gateFareSnapshot(e)
	copyResident.gateForageUntil = b.earnStartUntil
	_, ok := w.gateForageMarket(&probe)
	return ok
}

// A profitable backhaul may outlast the original filler. Consume the
// receipt on the first exit even when other work precludes a market visit.
// Keep the receipt pinned until the fare is covered or a paid sale frees a hunt slot.
func (w *World) freightSaleExit(e *entity, b *residentWorkBlock) bool {
	r, t := e.aiActor.resident, b.freightSale
	if t.direct != nil {
		if r.gateBatch != t || !w.fareBatchCurrent(e, w.residentFareBlock(e)) {
			b.freightSale, b.earnStartUntil, b.earnQuest = nil, time.Time{}, ""
		}
		return false
	}
	same := r.intent.Goal == "freight" && r.intent.Ranking == t.freight && r.earnGoal == t.goal &&
		e.char.Gold == t.balance && !r.returning && w.now().Before(b.earnStartUntil)
	if same && e.floor == fishingFreight.floor {
		return false
	}
	b.freightSale = nil
	return same && e.floor == fishingVillage
}

func (w *World) startFreightFareSale(e *entity, b *residentWorkBlock) bool {
	hp, _ := w.maxHPMP(e)
	if b == nil || e.char.HP*2 < hp || !w.heroMarketReady(e, b) {
		return false
	}
	bid := residentBid{Goal: "market", Rate: 1, fareSale: true, Reason: "回程货运已结清，出售多余口粮补齐英雄岛路费"}
	makeRoom := !w.wholeRationsCover(e, b.NeedGold)
	if makeRoom {
		if !w.freightRationForSpace(e) {
			return false
		}
		bid.Reason = "回程货运已结清，卖一份余肉腾格采猎，补筹英雄岛路费"
	}
	if !w.heroMarketReachable(e, b) {
		return false
	}
	ranking := &[13]residentBid{bid}
	if !w.setResidentIntentRanking(e, bid.Goal, bid.Reason, ranking, nil) {
		return false
	}
	b.freightSale = w.beginHeroFareSale(e, b, ranking, w.now().Add(residentLedgerResumeIntent))
	b.freightSale.makeRoom = makeRoom
	return true
}

// Only the backhaul receipt can open this leg. A partial stack would
// consume food without freeing the missing slot.
func (w *World) freightRationForSpace(e *entity) bool {
	if w.freeBagSlots(e) != 1 {
		return false
	}
	offer := w.residentMeatOffer(e, e.aiActor.resident.circuit.marketFloor, false)
	// Unlike a fully funded departure, this still needs a field trip.
	// Keep the last spare ration on top of the ordinary reserve.
	return offer.count == 1 && w.wholeSurplusRation(e, offer) &&
		w.wholeRationsCover(e, e.char.Gold+offer.total+1)
}

// Keep the market exit guarded through the last step (including a reload).
// A quote or a net loss cannot authorize a hunt.
func (w *World) finishFreightSpaceSale(e *entity, t *residentFareBatch) {
	r := e.aiActor.resident
	b := w.residentFareBlock(e)
	hp, _ := w.maxHPMP(e)
	if r.gateBatch != t || !w.fareBatchCurrent(e, b) || b.freightSale != t ||
		t.proceeds <= 0 || e.char.Gold != t.balance+t.proceeds || w.freeBagSlots(e) < 2 || e.char.HP*2 < hp {
		r.gateSaleStopped = true
	}
	if e.floor == fishingVillage && !r.gateSaleStopped {
		b.freightSale, r.gateBatch = nil, nil
		w.allowQuestHunt(e)
	}
}

func (w *World) beginHeroFareSale(e *entity, b *residentWorkBlock, ranking *[13]residentBid, until time.Time) *residentFareBatch {
	r := e.aiActor.resident
	if b.earnStartUntil.Before(until) {
		until = b.earnStartUntil
	}
	r.intent.Until = until
	r.gateFare = w.gateFareSnapshot(e)
	r.gateForageUntil = until
	r.gateSaleStopped = false
	r.gateBatch = &residentFareBatch{fare: r.gateFare, goal: r.earnGoal, key: b.Key, at: b.At, balance: e.char.Gold, direct: ranking}
	return r.gateBatch
}

func (w *World) heroFareSaleSafe(e *entity) bool {
	return w.aiActors.activeScriptTrials < 6 && e.aiActor.owner == nil && e.assistTask == nil && e.assistOffer == nil && w.residentTripCommitment(e) == "" &&
		!w.now().Before(e.aiActor.resident.nativeRouteFees[heroEntryFareKey])
}

func (w *World) fareBatchCurrent(e *entity, b *residentWorkBlock) bool {
	r := e.aiActor.resident
	if t := r.gateBatch; t != nil && t.direct != nil {
		if b == nil || b.earnQuest != "hero-island-entry" || b.Key != t.key || !b.At.Equal(t.at) {
			return false
		}
		filler := b.blocked(w.now()) && b.filling(w.now()) && b.Filler.Bid.fareSale
		returnTrip := !b.Released.IsZero() && b.Filler == nil && b.freightSale == t
		return (filler || returnTrip) && b.modelFare == nil && r.workLedger.Resume == nil && len(r.workLedger.ResumeNext) == 0 &&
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
		if e.floor != fishingVillage && e.floor != r.circuit.marketFloor {
			return false
		}
		if t.makeRoom {
			hp, _ := w.maxHPMP(e)
			return e.char.HP*2 >= hp && t.proceeds == 0 && e.char.Gold == t.balance && w.freightRationForSpace(e)
		}
		return w.wholeRationsCover(e, b.NeedGold)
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
