package world

import (
	"strings"
	"time"
)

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

const ledgerFirstFlightOrdinary = ledgerPlanLife | ledgerPlanCompleted | ledgerPlanChanged | ledgerPlanReview

// Identify the interrupted, named feather use without quoting on its behalf
// from another floor. A generic blocked bit does not name an order.
func (w *World) ledgerFirstFlightGap(e *entity, l *residentWorkLedger, now time.Time) *residentWorkBlock {
	p, r := &l.planner, e.aiActor.resident
	if p.events&ledgerPlanBlocked == 0 || p.events&^(ledgerPlanBlocked|ledgerFirstFlightOrdinary) != 0 || len(p.triggers) != 1 || p.gapRetry != nil || p.flightRetry != nil ||
		l.fromPreviousLife(e) || !now.Before(p.until) || !w.ledgerQuestionReady(e, l) {
		return nil
	}
	for key, gap := range p.triggers {
		b, entry := l.block(key), l.find(residentTierShort, key)
		if b == nil || b.checkpoint == nil || b.Reason != residentBlockItem || b.NeedCount != 1 ||
			!strings.HasPrefix(b.NeedItem.Name, "feather:") || ledgerGapOf(b) != gap ||
			!b.blocked(now) || w.residentWorkGapClosed(e, b) || entry == nil || (entry.Status != residentWorkWaiting && entry.Status != residentWorkPaused) {
			return nil
		}
		c := b.checkpoint
		run, program := c.run, w.aiActors.scripts[b.Bid.Script]
		if c.floor != r.circuit.villageFloor || run == nil || program == nil || program.Unavailable != "" || b.Key != "script:"+program.ID ||
			run.script != program || run.pc < 0 || run.pc >= len(program.Code) || !r.canResumeScriptGap(key, now) ||
			!now.Before(run.expires) || !p.next.Before(minLedgerFlightTime(p.until, b.RetryAfter, run.expires, r.lastScriptUntil)) {
			return nil
		}
		line := program.Code[run.pc]
		if scriptArg(line, 0) != "useitem" || len(line) < 2 || scriptArg(run.args(e, line[1:]), 0) != b.NeedItem.Name {
			return nil
		}
		return b
	}
	return nil
}

func (w *World) ledgerFirstFlightUncommitted(e *entity, b *residentWorkBlock) bool {
	r := e.aiActor.resident
	if e.party != nil || residentHasFreight(e) || r.earnGoal != nil || r.shinkuSale != nil ||
		decisionHP(e.char.HP, w.stats(e).MaxHP) < residentLedgerSafeHP {
		return false
	}
	work := w.residentCurrentWork(e).Key
	return work == "" || work == b.Key
}

func (w *World) ledgerFirstFlightQuotable(e *entity, b *residentWorkBlock) bool {
	state := w.residentDecisionState(e)
	best := w.residentLedgerPlanRanking(e, state)[0]
	safe := residentLedgerPlanSafe(best, state) && state.Gold >= state.Reserve+state.Debt && state.ReviewShortfall <= 0
	q := w.ledgerSupplyQuote(e, b, safe)
	return q.fact.Option != "" && q.fact.Method == remedyBuy && q.fact.Use == "ITEM_useWarp" && q.fact.Count == 1 && q.localFlight(e.floor)
}

// A local first question that could not sell the original remedy does not
// consume its ownership. Store no answer, quote, seller or payment authority.
type ledgerLocalFlightWait struct {
	key                     string
	gap                     ledgerGapIdentity
	checkpoint              *residentItemCheckpoint
	entry, pc, level, trans int
	until, cooldown         time.Time
}

func (w *World) parkLocalLedgerFirstFlight(e *entity, l *residentWorkLedger, b *residentWorkBlock) {
	p, r := &l.planner, e.aiActor.resident
	run := b.checkpoint.run
	until := minLedgerFlightTime(p.until, b.RetryAfter, run.expires, r.lastScriptUntil)
	if old := p.firstFlightRestored; old != nil && old.gaps[b.Key] == ledgerGapOf(b) {
		until = minLedgerFlightTime(until, old.until)
	}
	p.localFirstFlight = &ledgerLocalFlightWait{key: b.Key, gap: ledgerGapOf(b), checkpoint: b.checkpoint,
		entry: l.find(residentTierShort, b.Key).ID, pc: run.pc, level: e.char.Level, trans: e.char.Trans,
		until: until, cooldown: r.lastScriptUntil}
}

func (w *World) wakeLocalLedgerFirstFlight(e *entity, l *residentWorkLedger, now time.Time) {
	p, r := &l.planner, e.aiActor.resident
	hold := p.localFirstFlight
	if hold == nil {
		return
	}
	b, entry := l.block(hold.key), l.find(residentTierShort, hold.key)
	run := hold.checkpoint.run
	program := w.aiActors.scripts[run.entryID]
	if !now.Before(hold.until) || l.fromPreviousLife(e) || hold.level != e.char.Level || hold.trans != e.char.Trans ||
		!hold.cooldown.Equal(r.lastScriptUntil) || !r.canResumeScriptGap(hold.key, now) ||
		b == nil || b.checkpoint != hold.checkpoint || !b.blocked(now) || ledgerGapOf(b) != hold.gap || w.residentWorkGapClosed(e, b) ||
		entry == nil || entry.ID != hold.entry || (entry.Status != residentWorkWaiting && entry.Status != residentWorkPaused) ||
		program == nil || run.script != program || program.Unavailable != "" || run.pc != hold.pc {
		p.localFirstFlight = nil
		return
	}
	// Ordinary changes (including new funds) can share a decision, but
	// do not extend the original step. A competing gap or a targeted
	// retry keeps its own turn. No missing quote moves cadence.
	if p.pending != nil || p.flightRetry != nil || p.gapRetry != nil || len(p.triggers) != 0 ||
		p.events&^ledgerFirstFlightOrdinary != 0 && now.Before(p.until) || w.aiActors.brain == nil || now.Before(p.next) || e.floor != hold.checkpoint.floor ||
		!w.ledgerQuestionReady(e, l) || !w.ledgerFirstFlightUncommitted(e, b) || !w.ledgerFirstFlightQuotable(e, b) {
		return
	}
	check := &ledgerGapRetry{afterMove: true, firstFlight: true, localFirstKey: hold.key, level: hold.level, trans: hold.trans,
		gaps: map[string]ledgerGapIdentity{hold.key: hold.gap}, until: hold.until, deadline: hold.until}
	p.localFirstFlight = nil
	w.restoreLedgerFlightTriggers(e, l, check, now)
}

// This runs after the native controllers, ahead of optional training and
// shopping walks. Only a due local question or a reachable public shop exit
// can use this turn. The return itself carries no quote or authority to pay.
func (w *World) stepOwnedLedgerFirstFlight(e *entity, l *residentWorkLedger) (checked, used bool) {
	now, r := w.now(), e.aiActor.resident
	w.pruneRestoredFirstFlight(e, l, now)
	w.wakeLocalLedgerFirstFlight(e, l, now)
	b := w.ledgerFirstFlightGap(e, l, now)
	if b == nil || l.planner.events != ledgerPlanBlocked || !w.ledgerFirstFlightUncommitted(e, b) {
		return false, false
	}
	if e.floor == b.checkpoint.floor {
		if now.Before(l.planner.next) || !w.ledgerFirstFlightQuotable(e, b) {
			return false, false
		}
		w.stepResidentLedgerPlanner(e)
		return true, l.planner.pending != nil
	}
	c := r.circuit
	if e.floor != c.gearShopFloor || b.checkpoint.floor != c.villageFloor {
		return false, false
	}
	// Let the same native sale controller reach the counter first. A
	// real offer is stronger evidence than a stale market goal label.
	if !w.residentClinicBeforeMarket(e) && (w.residentGearOffer(e, e.floor, false).shop != nil ||
		w.residentJunkOffer(e, e.floor, false).shop != nil) {
		return false, false
	}
	exit := c.leaveGearShop
	warp, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
	if !ok || w.warpClosedReason(warp) != "" || w.blockedByGround(e.floor, exit.x, exit.y) {
		return false, false
	}
	if w.walkPublicResidentExitWithin(e, exit, "原步缺票 · 步行回村复核", 16) {
		w.traceLedgerFlight(e, "first_flight:walk_to_checkpoint_floor", 0)
		return false, true
	}
	return false, false
}

// Keep independent life/review requests, but an interrupted purchase must
// be attributable to the current request (including its validated retry).
func (w *World) scopeLedgerFlightOffers(e *entity, l *residentWorkLedger, facts *residentLedgerPlanningFacts, quotes map[string]residentLedgerSupplyQuote, owners map[string]ledgerGapIdentity, retry *ledgerGapRetry, refresh *forumPriceRefresh, hold *ledgerLocalFlightWait) {
	for i, option := range facts.Supply {
		q, ok := quotes[option.Option]
		if !ok || q.run == nil {
			continue
		}
		b := l.block(q.fact.Work)
		failure := "unattributed_checkpoint"
		if hold != nil && b != nil && b.Key == hold.key && b.checkpoint == hold.checkpoint && ledgerGapOf(b) == hold.gap {
			// A valid but temporarily unavailable owner is not an unowned
			// event. No independent decision can dispatch this purchase.
			failure = "checkpoint_temporarily_unavailable"
		} else if q.fact.Method != remedyBuy || q.fact.Use != "ITEM_useWarp" || q.fact.Count != 1 {
			continue
		} else if b != nil {
			gap := ledgerGapOf(b)
			owned, hasOwner := owners[b.Key]
			if hasOwner && owned == gap || refresh != nil && b.forumRefresh == refresh {
				continue
			}
			if retry != nil {
				owned, hasOwner = retry.gaps[b.Key]
				if hasOwner && owned == gap || retry.refresh != nil && b.forumRefresh == retry.refresh && w.forumRefreshValid(e, b, retry.refresh) {
					continue
				}
			}
		}
		delete(quotes, option.Option)
		facts.Supply[i] = residentSupplyOption{residentLedgerSupplyFact: residentLedgerSupplyFact{
			Work: q.fact.Work, Item: q.fact.Item, Have: q.fact.Have, Need: q.fact.Need, Failure: failure,
		}}
	}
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
	if parked == nil || !parked.valid(w, e, l, now) {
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
	if parked.firstFlight {
		p.firstFlightRestored = parked
	}
}

// A concurrent life/review event may carry a later window. Its clock must
// not extend the parked checkout trigger or remove a newer gap identity.
func (w *World) pruneRestoredFirstFlight(e *entity, l *residentWorkLedger, now time.Time) {
	p := &l.planner
	old := p.firstFlightRestored
	if old == nil || now.Before(old.until) && old.level == e.char.Level && old.trans == e.char.Trans {
		return
	}
	for key, gap := range old.gaps {
		if current, ok := p.triggers[key]; ok && current == gap {
			delete(p.triggers, key)
		}
	}
	if len(p.triggers) == 0 {
		p.events &^= ledgerPlanBlocked
	}
	p.firstFlightRestored = nil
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
