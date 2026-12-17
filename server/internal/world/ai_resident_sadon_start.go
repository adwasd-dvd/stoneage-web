package world

const sadonDeparture = "sadon-departure"

// North 34, lines 133–162 and 2213–2239. Use the actual awards and
// commission flags as the checkpoint, without renaming the first pet.
func (w *World) planSadonDeparture(e *entity) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 1200, 2006, 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	if !e.eventDone(9) || !e.eventDone(10) || !e.eventDone(11) || !e.eventDone(12) || !e.eventDone(4) || e.eventNow(13) || e.eventDone(13) ||
		e.eventDone(38) || e.eventNow(37) || e.eventDone(37) || w.hasItem(e, 2687) ||
		!w.hasItem(e, 2474) || e.party != nil || e.bus != nil || w.automaticWarpBlocked(e) ||
		!w.residentIslandQuestReady(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sadonDeparture}) {
		return none
	}
	probe, trip, ok := w.northExchange(e, sadonTickets)
	if !ok {
		return none
	}
	_, v := w.residentSadon(&probe)
	if v <= 0 || !w.sadonDepartureReady(&probe) {
		return none
	}
	trip.value *= v
	return trip
}

func (w *World) stepSadonDeparture(e *entity) bool {
	trip := w.planSadonDeparture(e)
	return w.stepNorthExchange(e, trip, sadonTickets)
}
