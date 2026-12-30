package world

// The isolated observer records actual gates and receipts, not an extra planner
// pass. No production setup, persistent state, or model input installs it.
func (w *World) traceLedgerFlight(e *entity, stage string, amount int) {
	if trace := w.aiActors.ledgerFlightTrace; trace != nil {
		trace(e, stage, amount)
	}
}

// Called only if the native readiness guard has already rejected this phase.
func ledgerFlightBusy(e *entity, l *residentWorkLedger) string {
	p, r := e.aiActor, e.aiActor.resident
	switch {
	case r.stockTrip != nil:
		return "stock_trip"
	case r.packedForage != nil || !r.gateForageUntil.IsZero():
		return "forage_trip"
	case r.captureStorage != nil:
		return "capture_storage"
	case p.retiring || p.owner != nil || p.entity != e:
		return "not_autonomous"
	case e.fight != nil || e.watch != nil:
		return "battle"
	case e.trade != nil || e.buying != nil || e.stall != nil:
		return "trade_or_stall"
	case r.returning || r.defeats != 0:
		return "returning_or_defeated"
	case e.assistTask != nil || r.sharedAssist != nil:
		return "assist"
	case r.script != nil:
		return "script"
	case r.nativeRouteID != "" || r.trainingRoute != nil:
		return "training_route"
	case l.Resume != nil || len(l.ResumeNext) != 0:
		return "resume"
	default:
		return "filler"
	}
}
