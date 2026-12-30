package world

import "time"

// A stale question can justify one new observation, never a checkout. Keep
// the interrupted work and seller identity, not its answer, price or order.
type ledgerFlightRecheck struct {
	key, option, revision         string
	gap                           ledgerGapIdentity
	checkpoint                    *residentItemCheckpoint
	seller                        *entity
	life                          int64
	entry, pc, item, level, trans int
	cooldown, until               time.Time
}

func (w *World) ledgerFlightRecheck(e *entity, l *residentWorkLedger, q *residentLedgerPlanRequest, until time.Time) *ledgerFlightRecheck {
	if !q.blocked || q.flightRecheck != nil {
		return nil
	}
	var check *ledgerFlightRecheck
	for option, offer := range q.supply {
		if offer.run == nil || !offer.localFlight(q.floor) || offer.fact.Method != remedyBuy || offer.fact.Use != "ITEM_useWarp" || offer.fact.Count != 1 {
			continue
		}
		// Do not choose between multiple interrupted orders on behalf of the model.
		if check != nil {
			return nil
		}
		b := l.block(offer.fact.Work)
		x := l.find(residentTierShort, offer.fact.Work)
		if x == nil || b == nil || b.checkpoint == nil || b.checkpoint.run != offer.run || b.checkpoint.flightReasked {
			return nil
		}
		check = &ledgerFlightRecheck{
			key: b.Key, option: option, revision: offer.revision,
			gap: ledgerGapOf(b), checkpoint: b.checkpoint, seller: offer.remedy.npc,
			life: e.char.ID, entry: x.ID, pc: offer.pc, item: offer.fact.ItemID,
			level: e.char.Level, trans: e.char.Trans, cooldown: offer.resumeUntil,
			until: minLedgerFlightTime(until, b.RetryAfter, offer.run.expires, offer.resumeUntil),
		}
	}
	return check
}

func minLedgerFlightTime(t time.Time, limits ...time.Time) time.Time {
	for _, limit := range limits {
		if limit.Before(t) {
			t = limit
		}
	}
	return t
}

func (c *ledgerFlightRecheck) live(w *World, e *entity, l *residentWorkLedger, now time.Time) bool {
	r := e.aiActor.resident
	if !now.Before(c.until) || r.workLedger != l || l.fromPreviousLife(e) || e.char.ID != c.life ||
		e.char.Trans != c.trans || e.char.Level != c.level || e.floor != c.checkpoint.floor ||
		!r.lastScriptUntil.Equal(c.cooldown) || !r.canResumeScriptGap(c.key, now) || !w.ledgerQuestionReady(e, l) {
		return false
	}
	// A generic rerank isn't a new job. A different quest/script or a native
	// commitment (including one started by the preceding rule step) wins.
	bid := residentSelectedBid(r.intent)
	if work := w.residentCurrentWork(e).Key; work != "" && work != c.key {
		return false
	}
	if bid.Quest != "" || (bid.Script != "" && bid.Script != c.checkpoint.run.entryID) ||
		residentHasFreight(e) || r.earnGoal != nil || r.shinkuSale != nil {
		return false
	}
	x, b := l.find(residentTierShort, c.key), l.block(c.key)
	if x == nil || x.ID != c.entry || residentWorkClosed(x.Status) || x.Status == residentWorkDrop ||
		b == nil || b.checkpoint != c.checkpoint || !b.blocked(now) || ledgerGapOf(b) != c.gap || w.residentWorkGapClosed(e, b) {
		return false
	}
	run := c.checkpoint.run
	program := w.aiActors.scripts[run.entryID]
	return run.pc == c.pc && program != nil && program.Unavailable == "" &&
		c.checkpoint.valid(e, program, now)
}

func (c *ledgerFlightRecheck) matches(offer residentLedgerSupplyQuote) bool {
	return offer.fact.Option == c.option && offer.run == c.checkpoint.run && offer.pc == c.pc &&
		offer.revision == c.revision && offer.fact.ItemID == c.item && offer.fact.Method == remedyBuy &&
		offer.fact.Use == "ITEM_useWarp" && offer.fact.Count == 1 && offer.localFlight(c.checkpoint.floor) &&
		offer.remedy.npc == c.seller
}

func (w *World) queueLedgerFlightRecheck(e *entity, l *residentWorkLedger, q *residentLedgerPlanRequest, now time.Time) {
	p, c := &l.planner, q.flightCheck
	if c == nil || c.checkpoint.flightReasked || p.flightRetry != nil || !p.next.Before(c.until) || !c.live(w, e, l, now) {
		return
	}
	c.checkpoint.flightReasked = true
	p.flightRetry = c
}
