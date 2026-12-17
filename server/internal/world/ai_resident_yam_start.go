package world

// North 34, 4236–4276. When the counter holds both fares, take
// Hottar first, put away the spare Samugir fare and fly to Katan.
// The walk from Hottar stays available without stored tickets.
const yamDeparture = "yam-departure"

var yamTickets = northTransfer{
	start: 1300, fly: 1, x: 74, y: 104,
	take:   [2]northTicket{{13072, 1300, "0 1300 27 23"}, {13070, 1400, "0 1400 74 104"}},
	store:  [2]int{13061, 0},
	script: &residentYamScript,
	reason: "飞到卡坦，备好回信票后找亚姆亚姆",
}

// Marju01 is EventNo 38 with EndSetFlg:37. It can leave NOWEV 37 set
// after both deliveries. Check completion and the actual parcel instead.
func (w *World) north34Axe(e *entity) bool {
	return e.eventDone(4) && e.eventDone(9) && e.eventDone(10) && e.eventDone(11) && e.eventDone(12) && e.eventDone(13) && e.eventDone(37) && e.eventDone(38) &&
		!e.eventNow(13) && !w.hasItem(e, 2687) &&
		!e.eventDone(3) && !e.eventNow(3) && !e.eventDone(5) && !e.eventNow(5) &&
		w.hasItem(e, 2474) && w.hasItem(e, 2697) && !w.hasItem(e, 2416) && !w.hasItem(e, 2423) && !w.hasItem(e, 2448)
}

func (w *World) planYamDeparture(e *entity) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 1300, 2006, 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	if !w.north34Axe(e) || e.party != nil || e.bus != nil || residentHasFreight(e) || w.automaticWarpBlocked(e) || !w.residentIslandQuestReady(e) {
		return none
	}
	r := e.aiActor.resident
	if w.aiActors.activityScripts[yamPlan] == nil || !r.livelihoodDue().IsZero() || r.lastScript == yamTripID && w.now().Before(r.lastScriptUntil) {
		return none
	}
	if _, next := sotProgress(e); next != 0 {
		return none
	}
	for _, q := range []string{yamDeparture, yamTripID, yamPlan} {
		if w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: q}) {
			return none
		}
	}
	// Do not spend a held flight or leave Hottar for the counter if
	// walking with the available tickets costs no more.
	if e.floor == 1300 && (w.hasItem(e, 13072) || w.hasItem(e, 13070)) {
		return none
	}
	probe, trip, ok := w.northExchange(e, yamTickets)
	if !ok {
		return none
	}
	a := w.yamTripEntry(&probe)
	if a.Reason != "" || a.GoldBudget > w.residentDiscretionaryGold(&probe) {
		return none
	}
	trip.value *= 5.5
	return trip
}
