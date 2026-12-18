package world

import "time"

// drawItem transfers one whole pool row into one empty bag slot.
// Quote the actual units and any remaining deficit, not the total in storage.
func (w *World) quoteLedgerWithdrawal(e *entity, q *residentLedgerSupplyQuote, clerk *entity) bool {
	pool := parsePool(e.char.Pool)
	if poolString(pool) != e.char.Pool || len(pool) > itemPoolLimit(e) {
		return false
	}
	f := &q.fact
	f.FreeSlots = w.freeBagSlots(e)
	for _, it := range pool {
		if it == nil || !contractItemMatches(w.itemDef(it), f.Item) {
			continue
		}
		if f.Item.ID == 0 && !scriptItemMatches(w.itemDef(it), w.itemName(it), f.Item.Name) {
			return false
		}
		f.Count += it.count()
		f.DrawSlots++
		if f.Count+f.Have >= f.Need || f.DrawSlots >= f.FreeSlots {
			break
		}
	}
	if f.Count == 0 || f.DrawSlots > f.FreeSlots {
		return false
	}
	f.Remaining = max(0, f.Need-f.Have-f.Count)
	q.pool = e.char.Pool
	q.counter = residentCounter(clerk)
	return true
}

// Session only. Bind the walk to the exact quote and decision.
type ledgerWithdrawal struct {
	offer        residentLedgerSupplyQuote
	gap          ledgerGapIdentity
	intent       residentIntent
	until        time.Time
	level, trans int
}

func (w *World) stepLedgerWithdrawal(e *entity, l *residentWorkLedger) bool {
	p := &l.planner
	trip := p.withdrawal
	p.withdrawal = nil
	if trip == nil {
		return false
	}
	r := e.aiActor.resident
	now := w.now()
	b := l.block(trip.offer.fact.Work)
	if !w.residentLedgerPlannerEnabled() || !now.Before(trip.until) || r.workLedger != l || l.fromPreviousLife(e) || b == nil || ledgerGapOf(b) != trip.gap || !b.blocked(now) ||
		!w.residentLedgerPlanReady(e, l) || p.pending != nil || e.floor != trip.offer.fact.Floor || e.char.Level != trip.level || e.char.Trans != trip.trans || r.intent != trip.intent ||
		r.decision.active != nil || r.decision.pending != nil || r.training.gateTransport.floor != 0 ||
		r.stockTrip != nil || r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil || r.captureStorage != nil || r.scriptCheckpoint != nil || e.party != nil || e.assistOffer != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	// Walking does not require reranking every script. Check the exact
	// source and available space on each step, then requote at the counter.
	offer := trip.offer
	clerk := offer.remedy.npc
	if clerk == nil || clerk.floor != e.floor || clerk.hidden() || clerk.npc == nil || clerk.npc.Function != "PoolItemShop" ||
		residentCounter(clerk) != offer.counter || e.char.Pool != offer.pool || w.freeBagSlots(e) != offer.fact.FreeSlots ||
		w.contractItemCount(e, b.NeedItem) != offer.fact.Have || w.residentClinicBeforeMarket(e) {
		return false
	}
	if !offer.counter.reached(e.x, e.y) {
		if !w.residentPathReaches(e, offer.counter, 50) {
			return false
		}
		p.withdrawal = trip
		e.aiActor.goal = "台账补给 · 前往寄放柜台取物"
		w.walkAIResident(e, offer.counter)
		return true
	}
	state := w.residentDecisionState(e)
	if !residentLedgerPlanSafe(w.residentLedgerPlanRanking(e, state)[0], state) || state.Gold < state.Reserve+state.Debt || state.ReviewShortfall > 0 {
		return false
	}
	q := w.ledgerSupplyQuote(e, b, true)
	if q.fact.Method != remedyWithdraw || !q.sameSource(trip.offer) {
		return false
	}
	w.face(e, q.remedy.npc)
	if !w.withdrawResidentPoolItem(e, q.remedy.shortfall) {
		return false
	}
	w.aiActors.workLedgerStats.Model.SuppliesWithdrawn++
	w.saveAIActor(e)
	return true
}

func (q residentLedgerSupplyQuote) sameSource(o residentLedgerSupplyQuote) bool {
	return (q.fact.Method != remedyWithdraw || q.sameGuide(o) && q.resumeUntil.Equal(o.resumeUntil)) && q.fact == o.fact && q.at.Equal(o.at) && q.pool == o.pool && q.counter == o.counter && q.remedy.npc == o.remedy.npc
}
