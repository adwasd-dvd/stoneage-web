package world

import (
	"fmt"
	"time"
)

const continuityNaturalExpiryFollow2178 = 30

// This is the direct A fixture's naturally crossed authorization boundary,
// not the clock jump in expired_during_bag_return or the native B scheduler.
// Capture the actual step and ledger phases; neither is rerun for observation.
type continuityExpiryFrame2178 struct {
	clock, intent, deadline, fee time.Time
	wallet, tickets, debits      int
	queued, applied, resumed     uint64
	head, vacant, bound, linked  bool
	backlog                      int
	paid, valid, armed, replayed bool
}

func continuityExpiryAt2178(w *World, e *entity, l *residentWorkLedger, original *residentWorkResume, feather string, now time.Time, debits int) continuityExpiryFrame2178 {
	r, stats := e.aiActor.resident, w.aiActors.workLedgerStats
	bid := residentSelectedBid(r.intent)
	return continuityExpiryFrame2178{
		clock: now, intent: r.intent.Until, deadline: original.Deadline, fee: r.nativeRouteFees[heroEntryFareKey],
		wallet: e.char.Gold, tickets: w.residentQuestFeatherCount(e, feather), debits: debits,
		queued: stats.ResumeQueued, applied: stats.ResumeApplied, resumed: stats.Resumed,
		head: l.Resume == original, vacant: l.Resume == nil, backlog: len(l.Stack) + len(l.ResumeNext),
		bound: bid.fundedDispatch == original, linked: bid.fundedDispatch != nil,
		paid: original.ticketPaid, valid: w.validSupplyResume(e, original), armed: original.heroBagReturn != nil,
		replayed: e.floor == 500 || r.script != nil && r.script.entryID == original.Bid.Script,
	}
}

func (f continuityExpiryFrame2178) live() bool {
	return f.head && f.bound && f.armed && f.valid && f.clock.Before(f.intent) && f.clock.Before(f.deadline)
}

func (f continuityExpiryFrame2178) unpaid() bool {
	return !f.paid && !f.replayed && f.fee.IsZero() && f.tickets == 0 && f.debits == 0
}

type continuityNaturalExpiryTrace2178 struct {
	previous                     continuityExpiryFrame2178
	lastTick, lossTick, followed int
}

func (r *continuityNaturalExpiryTrace2178) observe(tick int, before, after, ledger continuityExpiryFrame2178) error {
	prev := r.previous
	if before.clock.IsZero() || !after.clock.Equal(before.clock) || !ledger.clock.Equal(before.clock) ||
		r.lastTick != 0 && (tick != r.lastTick+1 || !before.clock.Equal(prev.clock.Add(time.Second))) {
		return fmt.Errorf("missing or non-adjacent step/ledger samples")
	}
	for _, f := range []continuityExpiryFrame2178{before, after, ledger} {
		if !f.unpaid() || f.backlog != 0 || f.queued != before.queued || f.applied != before.applied || f.resumed != before.resumed ||
			r.lastTick != 0 && (f.queued != prev.queued || f.applied != prev.applied || f.resumed != prev.resumed) {
			return fmt.Errorf("fare, original script or resume counters advanced")
		}
	}
	switch {
	case r.lossTick != 0:
		if !before.vacant || !after.vacant || !ledger.vacant || before.linked || after.linked || ledger.linked ||
			after.wallet < before.wallet || ledger.wallet < after.wallet {
			return fmt.Errorf("expired order or debit reappeared")
		}
		r.followed++
	case before.live():
		if !after.live() || !ledger.live() || !after.intent.Equal(before.intent) || !ledger.intent.Equal(before.intent) ||
			!after.deadline.Equal(before.deadline) || !ledger.deadline.Equal(before.deadline) ||
			r.lastTick != 0 && (!prev.intent.Equal(before.intent) || !prev.deadline.Equal(before.deadline)) {
			return fmt.Errorf("original order lost or renewed while still eligible")
		}
	default:
		if r.lastTick == 0 || !prev.live() || !before.intent.Equal(prev.intent) || !before.deadline.Equal(prev.deadline) ||
			before.clock.Before(before.intent) || !before.clock.Before(before.deadline) ||
			!before.head || !before.bound || !before.armed || before.valid ||
			!after.head || after.linked || after.valid || !ledger.vacant || ledger.linked || ledger.valid ||
			!after.deadline.Equal(before.deadline) || !ledger.deadline.Equal(before.deadline) {
			return fmt.Errorf("did not witness live original → step-pre expiry → step unbind → ledger clear")
		}
		if before.wallet != prev.wallet || after.wallet != before.wallet || ledger.wallet != after.wallet {
			return fmt.Errorf("wallet changed across the expiry boundary")
		}
		r.lossTick = tick
	}
	r.previous, r.lastTick = ledger, tick
	return nil
}
