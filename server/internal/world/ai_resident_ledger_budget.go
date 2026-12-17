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

type ledgerBudgetRetry struct {
	gaps            map[string]ledgerGapIdentity
	refresh         *forumPriceRefresh
	until, deadline time.Time
}

func (p *residentLedgerPlanState) clearQueuedPlan() {
	p.events, p.triggers, p.refresh, p.budgetRetry = 0, nil, nil, nil
}

func (r *ledgerBudgetRetry) valid(w *World, e *entity, l *residentWorkLedger, now time.Time) bool {
	if !now.Before(r.until) || now.After(r.deadline) {
		return false
	}
	for key, gap := range r.gaps {
		b := l.block(key)
		if b != nil && b.blocked(now) && ledgerGapOf(b) == gap && !w.residentWorkGapClosed(e, b) {
			return true
		}
	}
	if f := r.refresh; f != nil {
		return w.forumRefreshValid(e, l.block("script:"+f.key.Program), f)
	}
	return false
}
