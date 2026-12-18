package world

import (
	"fmt"
	"time"
)

// Observe the same unpaid trip before either the shop or field path clears it.
// The deadline is the end of an opportunity, not a failed quest or evidence
// against a peer. Never change the task's retry or the forum post.
func (w *World) noteExpiredHunt(e *entity) {
	r := e.aiActor.resident
	trip, l := r.gateFare, r.workLedger
	if trip == nil || l == nil || r.gateForageUntil.IsZero() || w.now().Before(r.gateForageUntil) ||
		r.earnGoal == nil || *r.earnGoal != *trip || e.char.Gold >= trip.Target || l.fromPreviousLife(e) ||
		w.residentLedgerMode() != residentLedgerOn || residentHasFreight(e) {
		return
	}
	for i := range l.Blocked {
		b := &l.Blocked[i]
		if b.modelFare != trip || b.modelFunded || b.Reason != residentBlockGold || b.earnQuest == "" ||
			b.NeedGold != trip.Target || !b.earnStartUntil.Equal(trip.Until) || residentLedgerQuestTitle(b.earnQuest) != trip.For {
			continue
		}
		b.lastHuntGap = trip.Target - e.char.Gold
		stats := &w.aiActors.workLedgerStats.Model
		stats.ForageExpiredShort++
		b.fareEvidence.record(stats, func(s *ledgerFareStats) { s.ExpiredShort++ })
		b.modelFare, b.fareEvidence = nil, ledgerFareEvidence{}
		w.recordAIProfile(e.aiActor, "模型筹款", fmt.Sprintf("%s · 采猎到期，仍差 %d 石币", trip.For, b.lastHuntGap))
		return
	}
}

// A ten-minute filler can outlive the original planner event. Give the
// still-unpaid trip one review after ordinary work yields. Keep this
// separate from new blocks so it cannot chain budget or movement retries.
func (w *World) queueExpiredHuntReview(e *entity, l *residentWorkLedger, now time.Time) {
	b := w.residentFareBlock(e)
	if b == nil || b.lastHuntGap <= 0 || b.huntRechecked || !w.ledgerQuestionReady(e, l) {
		return
	}
	h := w.ledgerHuntQuote(e)
	if h == nil || h.key != b.Key {
		return
	}
	until := b.RetryAfter
	if h.fare.Until.Before(until) {
		until = h.fare.Until
	}
	if !now.Add(residentLedgerPlanDeadline).Before(until) {
		return
	}
	p := &l.planner
	p.clearQueuedPlan()
	p.queue(ledgerPlanHuntRefresh, now)
	if until.Before(p.until) {
		p.until = until
	}
	p.huntRefresh = h
	b.huntRechecked = true
}
