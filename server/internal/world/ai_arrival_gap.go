package world

// Prefer local purchase and withdrawal. Only a still-open, exact item
// requirement can justify an outing. A location-bound checkpoint must stay
// where it can be resumed, and a gap cannot be its own filler.
func (w *World) arrivalGapBid(e *entity, b *residentWorkBlock) residentBid {
	if b.Reason != residentBlockItem || b.NeedItem.ID <= 0 || b.NeedCount <= 0 || b.checkpoint != nil ||
		w.residentWorkGapClosed(e, b) || w.Rules.EncounterRate <= 0 || w.Rules.DropRate <= 0 ||
		e.aiActor.owner != nil || e.party != nil || e.bus != nil || residentHasFreight(e) ||
		w.fixedResidentLeveling(e) || w.fixedResidentReadyForRebirth(e) {
		return residentBid{}
	}
	var best residentBid
	distance := -1
	for _, entry := range w.aiActors.scriptStarts[e.floor] {
		p := entry.program
		if !entry.trial || p == nil || p.Category != "素材" || p.StartFeather != 0 {
			continue
		}
		t, ok := arrivalFor(p)
		if !ok || t.item != b.NeedItem.ID && t.secondItem != b.NeedItem.ID {
			continue
		}
		candidate := residentBid{Goal: "script", Script: p.ID}
		if residentBidWorkKey(candidate) == b.Key || w.residentWorkBlocked(e, candidate) || !w.residentScriptReady(e, p) {
			continue
		}
		d := w.residentScriptStartDistance(e, aiWaypoint{x: entry.anchor[0], y: entry.anchor[1], radius: residentScriptStartRadius})
		if d < 0 || distance >= 0 && (d > distance || d == distance && p.ID >= best.Script) {
			continue
		}
		if len(w.scriptShortfalls(e, p)) > 0 || w.arrivalDeparture(e, p) != "" {
			continue
		}
		distance, best = d, candidate
	}
	return best
}
