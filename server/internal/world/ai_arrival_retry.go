package world

import "time"

// An in-memory opportunity, not a second active intent. The resident can
// work on other goals while the same-route cooldown runs.
type arrivalRetry struct {
	trip        string
	ready, next time.Time
	stock       int
}

func (w *World) rememberPartialArrival(e *entity, run *residentScriptRun) {
	r, j := e.aiActor.resident, run.arrival
	l := r.workLedger
	if w.residentLedgerMode() != residentLedgerOn || l == nil || l.fromPreviousLife(e) || j.need < 2 || j.received < 1 || run.casualtyCost > 0 || run.deaths > 0 || !j.at(e) {
		return
	}
	stock := w.countItem(e, j.item)
	if stock <= j.before {
		return
	}
	for i := range l.Blocked {
		b := &l.Blocked[i]
		if b.Reason == residentBlockItem && b.NeedItem.ID == j.item && stock < b.NeedCount && b.filling(w.now()) && b.Filler.Bid.Script == run.entryID && b.materialRetry == nil {
			// A repeated shortage can outlast the route cooldown.
			ready := r.lastScriptUntil
			if b.RetryAfter.After(ready) {
				ready = b.RetryAfter
			}
			b.materialRetry = &arrivalRetry{trip: run.entryID, ready: ready, stock: stock}
			return
		}
	}
}

func (w *World) retryPartialArrival(e *entity) bool {
	r := e.aiActor.resident
	l := r.workLedger
	if l == nil || len(l.Blocked) == 0 {
		return false
	}
	now := w.now()
	if w.residentLedgerMode() != residentLedgerOn || l.fromPreviousLife(e) || l.Resume != nil || len(l.ResumeNext) > 0 ||
		r.returning || r.script != nil || r.sharedAssist != nil || e.busy() || e.window != nil || e.party != nil || e.bus != nil || e.assistTask != nil || e.aiActor.owner != nil || residentHasFreight(e) ||
		now.Before(r.intent.Until) && r.intent.Goal != "" && r.intent.Goal != "explore" {
		return false
	}
	for i := range l.Blocked {
		if l.Blocked[i].filling(now) {
			return false
		}
	}
	for i := range l.Blocked {
		b := &l.Blocked[i]
		a := b.materialRetry
		if a == nil || a.trip == "" || now.Before(a.ready) || now.Before(a.next) || !now.Before(a.ready.Add(residentBlockFillerWindow)) || b.Released.IsZero() ||
			b.Reason != residentBlockItem || b.Bid.Goal != "script" || b.checkpoint != nil || w.countItem(e, b.NeedItem.ID) < a.stock || w.residentWorkGapClosed(e, b) {
			continue
		}
		parent := w.aiActors.scripts[b.Bid.Script]
		if parent == nil || !parent.Starts(e.floor) {
			continue
		}
		if x := l.find(residentTierShort, b.Key); x != nil && residentWorkClosed(x.Status) {
			continue
		}
		a.next = now.Add(15 * time.Second)
		gaps := w.scriptShortfalls(e, parent)
		if len(gaps) != 1 || gaps[0].Kind != shortfallItem || gaps[0].Item.ID != b.NeedItem.ID || gaps[0].Need != b.NeedCount {
			continue
		}
		bid := w.itemGapBid(e, b, now)
		if bid.Script != a.trip {
			continue
		}
		// Reopen just once without recording another failure of the parent.
		a.trip = ""
		b.At, b.RetryAfter, b.Released = now, now.Add(residentBlockFillerWindow), time.Time{}
		b.Switched = false
		w.bookWorkFiller(e, l, b, now, bid)
		stats := &w.aiActors.workLedgerStats
		stats.Blocks++
		stats.BlockedByReason.add(residentBlockItem)
		return true
	}
	return false
}
