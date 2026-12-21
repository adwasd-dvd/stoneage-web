package world

import (
	"strconv"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// The walk outlasts the decision that started it. Only remember the exact
// stop on the island, never an old purchase authorization or a task handle.
func residentMarjuRoad(e *entity) *assistRoutePoint {
	return residentRoadStop(e, marjuApproachID, e.aiActor.resident.marjuRoad)
}

func residentYamRoad(e *entity) *assistRoutePoint {
	return residentRoadStop(e, yamTripID, e.aiActor.resident.yamRoad)
}

func residentRoadStop(e *entity, id string, saved *assistRoutePoint) *assistRoutePoint {
	if e.floor != 100 {
		return nil
	}
	r := e.aiActor.resident
	at := assistRoutePoint{e.floor, e.x, e.y}
	if run := r.sharedAssist; run != nil {
		if run.id == id && run.entity == e && e.assistTask == run.task && (run.task.result().State == assistTaskRunning || id == yamTripID && yamRoadWait(run.task)) {
			return &at
		}
		return nil
	}
	if saved != nil && *saved == at {
		return &at
	}
	return nil
}

// The fourth leg of North 34 starts at Sadon's house. Unlike North 37
// it deposits the Marina ticket and flies straight to Hottar.
func (w *World) north34Mail(e *entity) bool {
	return e.eventDone(4) && e.eventDone(9) && e.eventDone(10) && e.eventDone(11) && e.eventDone(12) &&
		e.eventDone(13) && !e.eventNow(13) && w.hasItem(e, 2474) && w.hasItem(e, 2450) &&
		!e.eventNow(37) && !e.eventDone(37) && !e.eventDone(38) && !w.hasItem(e, 2687) && !w.hasItem(e, 2697)
}

func (w *World) north34Counter(e *entity) bool {
	switch e.floor {
	case 1112, 2006, 2000, 2009, 7407, 7119, 7203, 7305:
		return w.north34Mail(e)
	}
	return false
}

type marjuDeparturePlan struct {
	southDeparturePlan
	direct bool
}

// A single counter serves two manuscripts. A previous Sadon hand-in
// must not suppress a feasible Katan trip when direct travel fails.
func (w *World) planMarjuDeparture(e *entity, state residentDecisionState) marjuDeparturePlan {
	if w.north34Counter(e) {
		trip := w.quoteMarjuDeparture(e, state, true)
		if trip.value > 0 || e.floor != 2009 {
			return marjuDeparturePlan{trip, true}
		}
	}
	return marjuDeparturePlan{w.quoteMarjuDeparture(e, state, false), false}
}

// North 37, 55–80. Carry the Marina fare through the whole delivery.
// Score the actual quest after predicting the flight and shop purchase.
func (w *World) quoteMarjuDeparture(e *entity, state residentDecisionState, direct bool) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 100:
		// Only continue an actual approach. Do not divert other island walks.
		if residentMarjuRoad(e) == nil {
			return none
		}
	case 2009, 1400, 1302, 1300:
	default:
		if !direct {
			return none
		}
	}
	if e.party != nil || e.bus != nil || residentHasFreight(e) || w.automaticWarpBlocked(e) || !w.residentIslandQuestReady(e) || e.eventNow(37) || e.eventDone(37) || e.eventDone(38) {
		return none
	}
	if _, n := sotProgress(e); n != 0 {
		return none
	}
	r := e.aiActor.resident
	p := w.aiActors.activityScripts[marjuPlan]
	if p == nil || !r.livelihoodDue().IsZero() || r.lastScript == marjuApproachID && w.now().Before(r.lastScriptUntil) {
		return none
	}
	if o := r.scriptExperience[p.ID]; !o.Useful && w.now().Before(o.Until) {
		return none
	}
	for _, id := range []string{marjuApproachID, marjuPlan} {
		if w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id}) {
			return none
		}
	}
	bag := *e.inv
	probe := *e
	probe.inv = &bag
	need, missing := 0, 0
	var trip southDeparturePlan
	if direct {
		var ok bool
		probe, trip, ok = w.northExchange(e, marjuTickets)
		if !ok {
			return none
		}
		bag = *probe.inv
		probe.inv = &bag
	} else if e.floor == 2009 {
		var ok bool
		need, _, missing, ok = w.previewNorthTickets(e, &bag, false, []northTicket{{13070, 1400, "0 1400 74 104"}, {13062, 2000, "0 2000 65 58"}, {13061, 1000, "0 1000 92 99"}})
		if !ok {
			return none
		}
		previewFeatherUse(&bag, residentFreightFeatherItemSlot(&probe, 13070))
		probe.floor, probe.x, probe.y = 1400, 74, 104
	} else if !w.hasItem(e, 13061) || !w.hasItem(e, 13062) && !((e.floor == 1300 || e.floor == 1302) && w.north34Mail(e)) {
		return none
	}
	if e.floor == 1300 && w.hasItem(e, 13072) {
		return none
	}
	a := w.marjuApproachEntry(&probe)
	if a.Reason != "" {
		return none
	}
	if a.GoldBudget > 0 {
		if w.addItem(&bag, &Item{ID: 13072, Pile: 1}) < 0 {
			return none
		}
	} else if !w.hasItem(&probe, 13072) {
		return none
	}
	probe.floor, probe.x, probe.y = 1300, 69, 51
	plan, ok := playerAssistPlan(playerQuestPrefix + marjuPlan)
	if !ok {
		return none
	}
	step, ok := w.residentActivityStep(&probe, plan)
	if !ok || step.Blocked != "" || step.Phase != "accept" {
		return none
	}
	if remedies, gap := w.residentActivityStartCheck(&probe, plan, step); gap != nil || len(remedies) > 0 {
		return none
	}
	value := w.residentQuestOpportunity(&probe, plan, step, state).value
	if direct {
		trip.value *= value
		// Allow the chosen walk to the counter to outlast the first bid.
		// Other needs may still win and all resources were checked above.
		if e.floor != 1112 && trip.value > 0 && residentSelectedBid(r.intent).Quest == marjuApproachID {
			trip.value = max(trip.value, 3.6)
		}
		return trip
	}
	if need != 0 {
		return w.southPoolApproach(e, need, missing, float64(plan.Reward.Minutes), value)
	}
	// On this exact island stop the trip was already underway. Give it
	// the same priority as an in-progress Katan delivery, still allowing
	// other needs to win. First departures compete at their original value.
	if e.floor == 100 && value > 0 {
		value = max(value, 3.6)
	}
	return southDeparturePlan{value: value}
}

func (w *World) stepMarjuDeparture(e *entity) bool {
	trip := w.planMarjuDeparture(e, w.residentDecisionState(e))
	if trip.value <= 0 {
		return false
	}
	if trip.direct {
		return w.stepNorthExchange(e, trip.southDeparturePlan, marjuTickets)
	}
	if trip.draw.npc != nil {
		return w.prepareResidentScript(e, &residentMarjuScript, trip.draw)
	}
	if e.floor == 2009 {
		slot := residentFreightFeatherItemSlot(e, 13070)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != 1400 {
			return false
		}
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordResidentTravel(e, "带萨村和渔村羽毛飞往卡坦，步行去霍特尔送信")
		return true
	}
	if !w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: marjuApproachID}, "步行到霍特尔备票", nil) {
		return false
	}
	e.aiActor.resident.marjuRoad = nil
	return true
}
