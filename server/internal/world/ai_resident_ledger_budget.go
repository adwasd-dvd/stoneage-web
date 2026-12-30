package world

import (
	"time"

	"sa/server/internal/activities"
)

// Remember only the episodes that actually triggered this request. An
// unrelated older block must not keep a resolved request alive.
type ledgerGapIdentity struct {
	started time.Time
	episode residentLedgerPlanBlock
	item    activities.ContractItem
}

func ledgerGapOf(b *residentWorkBlock) ledgerGapIdentity {
	return ledgerGapIdentity{b.At, residentLedgerPlanBlock{b.Since, b.Reason, b.NeedGold, b.NeedCount}, b.NeedItem}
}

type ledgerGapRetry struct {
	afterMove, firstFlight bool
	localFirstKey          string // A parked first offer keeps its original cutoff across retries.
	level, trans           int
	gaps                   map[string]ledgerGapIdentity
	refresh                *forumPriceRefresh
	until, deadline        time.Time
}

func (p *residentLedgerPlanState) clearQueuedPlan() {
	p.waitedForIntent = false
	p.huntRefresh, p.firstFlightRestored = nil, nil
	p.events, p.triggers, p.refresh, p.gapRetry = 0, nil, nil, nil
}

func (r *ledgerGapRetry) valid(w *World, e *entity, l *residentWorkLedger, now time.Time) bool {
	if !now.Before(r.until) || now.After(r.deadline) {
		return false
	}
	if r.afterMove && (e.char.Level != r.level || e.char.Trans != r.trans) {
		return false
	}
	// Drop resolved identities before transferring a trigger to a pending
	// request. An unrelated block must not revive a previously closed gap.
	for key, gap := range r.gaps {
		b := l.block(key)
		if b != nil && b.blocked(now) && ledgerGapOf(b) == gap && !w.residentWorkGapClosed(e, b) {
			continue
		}
		delete(r.gaps, key)
	}
	if len(r.gaps) > 0 {
		return true
	}
	if f := r.refresh; f != nil {
		return w.forumRefreshValid(e, l.block("script:"+f.key.Program), f)
	}
	return false
}
