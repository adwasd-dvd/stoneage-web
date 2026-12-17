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

// North 37, 55–80. Carry the Marina fare through the whole delivery.
// Score the actual quest after predicting the flight and shop purchase.
func (w *World) planMarjuDeparture(e *entity, state residentDecisionState) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 100:
		// Only continue an actual approach. Do not divert other island walks.
		if residentMarjuRoad(e) == nil {
			return none
		}
	case 2009, 1400, 1302, 1300:
	default:
		return none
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
	if e.floor == 2009 {
		var ok bool
		need, _, missing, ok = w.previewNorthTickets(e, &bag, false, []northTicket{{13070, 1400, "0 1400 74 104"}, {13062, 2000, "0 2000 65 58"}, {13061, 1000, "0 1000 92 99"}})
		if !ok {
			return none
		}
		previewFeatherUse(&bag, residentFreightFeatherItemSlot(&probe, 13070))
		probe.floor, probe.x, probe.y = 1400, 74, 104
	} else if !w.hasItem(e, 13062) || !w.hasItem(e, 13061) {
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
	} else if !w.hasItem(e, 13072) {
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
