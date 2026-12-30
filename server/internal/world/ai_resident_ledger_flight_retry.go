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
	return c.ineligible(w, e, l, now) == ""
}

// Return the first actual rejection, without a second eligibility evaluation.
func (c *ledgerFlightRecheck) ineligible(w *World, e *entity, l *residentWorkLedger, now time.Time) string {
	r := e.aiActor.resident
	switch {
	case !now.Before(c.until):
		return "expired"
	case r.workLedger != l || l.fromPreviousLife(e) || e.char.ID != c.life || e.char.Trans != c.trans || e.char.Level != c.level:
		return "life_or_level"
	case e.floor != c.checkpoint.floor:
		return "floor"
	case !r.lastScriptUntil.Equal(c.cooldown) || !r.canResumeScriptGap(c.key, now):
		return "script_cooldown"
	case !w.ledgerQuestionReady(e, l):
		return "busy:" + ledgerFlightBusy(e, l)
	}
	// A generic rerank isn't a new job. A different quest/script or a native
	// commitment (including one started by the preceding rule step) wins.
	bid := residentSelectedBid(r.intent)
	if work := w.residentCurrentWork(e).Key; work != "" && work != c.key {
		return "other_work"
	}
	if bid.Quest != "" || (bid.Script != "" && bid.Script != c.checkpoint.run.entryID) ||
		residentHasFreight(e) || r.earnGoal != nil || r.shinkuSale != nil {
		return "other_commitment"
	}
	x, b := l.find(residentTierShort, c.key), l.block(c.key)
	if x == nil || x.ID != c.entry || residentWorkClosed(x.Status) || x.Status == residentWorkDrop ||
		b == nil || b.checkpoint != c.checkpoint || !b.blocked(now) || ledgerGapOf(b) != c.gap || w.residentWorkGapClosed(e, b) {
		return "entry_or_gap"
	}
	run := c.checkpoint.run
	program := w.aiActors.scripts[run.entryID]
	if run.pc != c.pc || program == nil || program.Unavailable != "" || !c.checkpoint.valid(e, program, now) {
		return "instance_or_pc"
	}
	return ""
}

// The focused question cannot service another blocked goal. Park only
// attributable, independent block episodes, not the stale answer or its event
// bit. A new event raised after the question retains normal staleness rules.
func parkLedgerFlightTriggers(p *residentLedgerPlanState, origin string, now time.Time) *ledgerGapRetry {
	if p.events&ledgerPlanBlocked == 0 || !now.Before(p.until) {
		return nil
	}
	var gaps map[string]ledgerGapIdentity
	for key, gap := range p.triggers {
		if key != origin {
			if gaps == nil {
				gaps = make(map[string]ledgerGapIdentity)
			}
			gaps[key] = gap
		}
	}
	if len(gaps) == 0 {
		return nil
	}
	return &ledgerGapRetry{gaps: gaps, until: p.until, deadline: p.until}
}

func (w *World) restoreLedgerFlightTriggers(e *entity, l *residentWorkLedger, parked *ledgerGapRetry, now time.Time) {
	if !parked.valid(w, e, l, now) {
		return
	}
	p := &l.planner
	if p.events == 0 || !now.Before(p.until) {
		p.clearQueuedPlan()
		p.until = parked.until
	}
	if p.triggers == nil {
		p.triggers = make(map[string]ledgerGapIdentity)
	}
	for key, gap := range parked.gaps {
		if _, newer := p.triggers[key]; !newer {
			p.triggers[key] = gap
		}
	}
	p.events |= ledgerPlanBlocked
}

func (c *ledgerFlightRecheck) matches(offer residentLedgerSupplyQuote) bool {
	return offer.fact.Option == c.option && offer.run == c.checkpoint.run && offer.pc == c.pc &&
		offer.revision == c.revision && offer.fact.ItemID == c.item && offer.fact.Method == remedyBuy &&
		offer.fact.Use == "ITEM_useWarp" && offer.fact.Count == 1 && offer.localFlight(c.checkpoint.floor) &&
		offer.remedy.npc == c.seller
}

func (w *World) queueLedgerFlightRecheck(e *entity, l *residentWorkLedger, q *residentLedgerPlanRequest, now time.Time) {
	p, c := &l.planner, q.flightCheck
	switch {
	case c == nil:
		return
	case c.checkpoint.flightReasked || p.flightRetry != nil:
		w.traceLedgerFlight(e, "not_armed:already_used", 0)
		return
	case !p.next.Before(c.until):
		w.traceLedgerFlight(e, "not_armed:cadence_past_deadline", 0)
		return
	}
	if why := c.ineligible(w, e, l, now); why != "" {
		w.traceLedgerFlight(e, "not_armed:"+why, 0)
		return
	}
	c.checkpoint.flightReasked = true
	p.flightRetry = c
	w.traceLedgerFlight(e, "armed", 0)
}
