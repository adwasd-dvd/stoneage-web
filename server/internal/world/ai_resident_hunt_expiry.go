package world

import "fmt"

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
		if b.peerFare {
			stats.PeerFare.ExpiredShort++
		}
		b.modelFare, b.peerFare = nil, false
		w.recordAIProfile(e.aiActor, "模型筹款", fmt.Sprintf("%s · 采猎到期，仍差 %d 石币", trip.For, b.lastHuntGap))
		return
	}
}
