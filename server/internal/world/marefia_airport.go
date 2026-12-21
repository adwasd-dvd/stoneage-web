package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	mmAirportFeather = "mm-airport-ford"
	mmAirportWalk    = "s2-2716f66b1dc2"
	mmAirportFare    = "mm-airport-25"
)

// The pet bid authorizes one leg only. Never recover spending authority
// from a saved intent: the live pet and departure must still match.
func (w *World) residentMarefiaLeg(e *entity) (*Pet, string) {
	switch e.floor {
	case 3404, 4005, 1005, 5106, 5100, 31701, 31702, 31703, 31704, 31705, 31201, 31202, 31203, 31204, 31205, 31901, 30301, 30302, 30303, 30304, 30305, 30306, 30307, 30701, 30702, 30703, 20101, 20102, 20103, 20104, 20105, 3300, 300, 30104, 3400, 21201, fishingElderHouse, fishingVillage, 5000, 5001, 5005, 31301, 40, 6000, 5543, 5540, 5542, 3000, 200, 4000, 20301, 1000, 100, 10101, 10102, 10103:
	default:
		if !redPracticeFloor(e.floor) {
			return nil, ""
		}
	}
	p := e.aiActor
	if p == nil || p.owner != nil || p.resident == nil || w.aiActors == nil || !w.aiActors.expeditions || e.pets == nil || e.inv == nil || e.party != nil || e.bus != nil || e.follow != nil || e.window != nil || e.busy() || e.assistTask != nil {
		return nil, ""
	}
	r := p.resident
	if r.script != nil || r.sharedAssist != nil || r.returning || r.defeats > 0 || w.residentTripCommitment(e) != "" || w.residentWorkBlocked(e, residentBid{Goal: "pet"}) {
		return nil, ""
	}
	if e.floor == 5000 || e.floor == 5001 || e.floor == 5005 {
		if m := w.residentMMFordSupply(e); m != nil {
			return m, mmFordSupply
		}
		if e.floor != 5000 {
			return nil, ""
		}
	}
	if e.floor == fishingVillage {
		if m := w.residentKatanApproach(e); m != nil {
			return m, mmKatanApproach
		}
	}
	if pick := w.pickSceneryPet(e, 30, 4000, true); pick.pet != nil {
		if m, leg := w.residentKaluLeg(e, pick.pet); leg != "" {
			return m, leg
		}
	}
	if e.floor == 10103 || (e.floor == fishingVillage || e.floor == fishingElderHouse) && w.aiActors.petFirstCampaign && residentCampaignProfile(e) {
		if m := w.residentKinzoDeparture(e); m != nil {
			return m, mmKinzoFeather
		}
	}
	if m, leg := w.residentKinzoLeg(e); leg != "" {
		if e.floor == 3000 && m.Level == 40 && (r.lastScript != mmKelStock || !w.now().Before(r.lastScriptUntil)) && !w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmKelStock}) {
			if a, q := w.kelEntry(e); a.ID != "" && q.forest && q.pet == m {
				return m, mmKelStock
			}
		}
		return m, leg
	}
	if m, leg := w.kinzoReserveLeg(e); m != nil {
		return m, leg
	}
	if a, q := w.blueEntry(e); a.ID != "" && (r.lastScript != mmBlueStock || !w.now().Before(r.lastScriptUntil)) && !w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmBlueStock}) && w.marefiaRouteReady(e, blueApproach, 3300, 3400) && w.marefiaRouteReady(e, mmFordWalk, 5000, 30104) {
		return q.pet, mmBlueStock
	}
	if m, leg := w.residentFordLeg(e); leg != "" {
		return m, leg
	}
	if a, q := w.kelMedicine(e); a.ID != "" && (r.lastScript != mmKelMedicine || !w.now().Before(r.lastScriptUntil)) && !w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmKelMedicine}) && w.marefiaRouteReady(e, mmKelReturn, 1000, 10103) {
		// Evaluate the same trainee and actual encounter groups used for departure.
		at := *e
		at.floor, at.x, at.y = 10103, kelPracticeAnchor.x, kelPracticeAnchor.y
		if slot, _, _ := journeyPet(e); q.doses == 0 || w.residentPetPracticeOffer(&at) == slot {
			return q.pet, mmKelMedicine
		}
	}
	if m, leg := w.residentKelReturn(e); leg != "" {
		return m, leg
	}
	m := w.pickSceneryPet(e, 25, 5542, true).pet
	if m == nil {
		m = w.residentPoruReturn(e)
	} else if m.TempNo != transPetRebel || !w.marefiaRouteReady(e, mmAirportWalk, 5543, 5542) {
		return nil, ""
	}
	if m == nil {
		return nil, ""
	}
	hp, mp := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 || e.char.MP >= 0 && e.char.MP*2 < mp || w.freeBagSlots(e) < 2 {
		return nil, ""
	}
	if e.floor == 5543 || e.floor == 5540 || e.floor == 5542 {
		if poruRaised(e, m) {
			if id, _ := w.poruJourney(e); id == mmPoruReturn {
				return m, id
			}
			return nil, ""
		}
		d := w.importedAssistRoutes[mmAirportWalk]
		if e.floor != 5543 {
			if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); !ok {
				return nil, ""
			}
		}
		if !w.residentScriptReady(e, d.program) {
			return nil, ""
		}
		return m, mmAirportWalk
	}
	if w.now().Before(r.nativeRouteFees[mmAirportFare]) || w.residentDiscretionaryGold(e) < 1000 || w.automaticWarpBlocked(e) {
		return nil, ""
	}
	n, ready := w.mirandaPlane()
	if w.mirandaBoardingBlock(e, n) != "" {
		return nil, ""
	}
	if e.floor != 6000 {
		if !w.marefiaRouteReady(e, flightStop, 5000, 6000) {
			return nil, ""
		}
		if e.floor == fishingElderHouse || e.floor == fishingVillage {
			if w.mirandaDepartureSlot(e) < 0 {
				return nil, ""
			}
			return m, mmAirportFeather
		}
		if e.floor != 5000 {
			if _, _, ok := w.nativeTrainingRouteStep(e, w.importedAssistRoutes[flightStop], -1); !ok {
				return nil, ""
			}
		}
		return m, flightStop
	}
	if !w.residentPathReaches(e, airportPlatform, 32) {
		return nil, ""
	}
	if (!ready || n.party != nil && n.party.free() < 0) && !r.airportWaitUntil.IsZero() && !w.now().Before(r.airportWaitUntil) {
		return nil, ""
	}
	return m, mmAirportFare
}

// Both walks are free. Reject changed contracts and recent losses before
// consuming a feather or exposing a resident to another fare.
func (w *World) marefiaRouteReady(e *entity, id string, from, to int) bool {
	d := w.importedAssistRoutes[id]
	if d.program == nil || d.program.ID != id || d.program.Floor != from || d.floor != to || d.script == nil || d.script.TravelBudget != 0 || d.program.Unavailable != "" || e.char.Level < max(10, d.program.AutoMinLevel) {
		return false
	}
	if w.residentScriptOnHold(id, from) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: id}) {
		return false
	}
	for _, step := range d.script.Steps {
		if w.residentFreshOwnDownOnFloor(e, step.Floor) {
			return false
		}
	}
	return true
}

var airportPlatform = aiWaypoint{x: 40, y: 78, radius: 1}

func (w *World) mirandaPlane() (*entity, bool) {
	return w.activityVehicle(activities.Route{Floor: 6000, At: activities.Point{40, 78}, To: 5543, NPC: "chatroom/airplane6.arg"})
}

// Check lasting admission rules before the first ticket is spent. The
// native bus still checks the live stop, capacity and payment on boarding.
func (w *World) mirandaBoardingBlock(e, n *entity) string {
	if n == nil || n.bus.stone != 1000 || len(n.bus.allow) > 0 {
		return "请核对米兰达航班、票价与登机要求，暂勿使用羽毛。"
	}
	if e.char.Level < n.bus.level {
		return "人物等级不足，暂时无法登机。"
	}
	for _, id := range n.bus.deny {
		if w.hasItem(e, id) {
			return "携带航班禁运物品，先检查背包，暂勿使用羽毛。"
		}
	}
	return ""
}

func (w *World) takeResidentMarefiaLeg(e *entity, bid residentBid) bool {
	m, leg := w.residentMarefiaLeg(e)
	if m == nil || m != bid.trainee || leg != bid.marefiaLeg {
		return false
	}
	if (leg == mmKinzoFeather || kinzoCrossing(leg) != 0) && !kinzoBattle.ready(w, e) {
		if leg == mmKinzoFeather {
			i := w.jajaFeather(e)
			if i < 0 || e.inv[i] != bid.practiceFeather {
				return false
			}
		}
		// A successful swap is this turn's action. Re-evaluate the entire
		// departure and ticket identity before any later flight.
		slot := w.kinzoReserve(e)
		return slot >= 0 && w.requestPetState(e, slot, "battle")
	}
	if leg == mmBlueStock {
		a, q := w.blueEntry(e)
		return a.ID != "" && q.ford == bid.practiceFeather && a.GoldBudget == bid.marefiaCost && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: leg}, bid.Reason, nil)
	}
	if leg == mmKelMedicine {
		a, _ := w.kelMedicine(e)
		return a.ID != "" && a.GoldBudget == bid.marefiaCost && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: leg}, bid.Reason, nil)
	}
	if leg == mmKelStock {
		a, q := w.kelEntry(e)
		if a.ID == "" || a.GoldBudget != bid.marefiaCost || q.flight != bid.practiceFeather {
			return false
		}
		return w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: leg, ConfirmTicket: true}, bid.Reason, nil)
	}
	if leg == mmKaluTransfer {
		if q, ok := w.kaluOrder(e); !ok || q.price != bid.marefiaCost || q.ticket != bid.practiceFeather {
			return false
		}
		return w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: leg, ConfirmTicket: true}, bid.Reason, nil)
	}
	if leg == mmFordSupply {
		_, q := w.mmFordSupplyEntry(e)
		if q.total() != bid.marefiaCost {
			return false
		}
	}
	if trip := fordTicketLeg(leg); trip != nil || leg == mmKelFeather || leg == mmKinzoFeather {
		i, to := w.samugirPracticeTicket(e), 1000
		if leg == mmKinzoFeather {
			i, to = w.jajaFeather(e), 3000
		}
		if trip != nil {
			i, to = trip.ticket(w, e), trip.start
		}
		if i < 0 || e.inv[i] != bid.practiceFeather {
			return false
		}
		w.itemUse(e, i, 0)
		if e.floor != to {
			return false
		}
		w.recordResidentTravel(e, bid.Reason)
		return true
	}
	if leg == mmKaluDirect || leg == mmKaluViaJaja {
		_, i := w.kaluFeather(e)
		if i < 0 || e.inv[i] != bid.practiceFeather {
			return false
		}
		w.itemUse(e, i, 0)
		if leg == mmKaluDirect && e.floor != 4000 || leg == mmKaluViaJaja && e.floor != 3000 {
			return false
		}
		w.recordResidentTravel(e, bid.Reason)
		return true
	}
	if leg == mmFordTicket || leg == mmAirportFeather {
		i, to := w.mirandaDepartureSlot(e), 5000
		if leg == mmFordTicket {
			site := practiceTripFor(m.LimitLevel).site()
			i, to = site.ticket(w, e), site.village
		}
		if i < 0 || bid.practiceFeather != e.inv[i] {
			return false
		}
		w.itemUse(e, i, 0)
		if e.floor != to {
			return false
		}
		w.recordResidentTravel(e, bid.Reason)
		return true
	}
	if leg == mmQuarryReturn && e.floor != 6000 {
		step := w.quarrySuffix(e)
		if step < 0 {
			return false
		}
		d := w.importedAssistRoutes[leg]
		run, _ := w.holdResidentAssistAt(e, proto.AssistTaskControl{ID: leg}, bid.Reason, nil, &d, assistPaidCrossing)
		if run == nil {
			return false
		}
		run.task.training.step = step
		e.aiActor.resident.lastScript = leg
		e.aiActor.goal = "辅助 · " + bid.Reason
		return true
	}
	if leg != mmAirportFare {
		return w.startResidentSharedAssist(e, leg, bid.Reason)
	}
	if !airportPlatform.reached(e.x, e.y) {
		path := w.searchAIResidentPath(e, e.x, e.y, airportPlatform, 32)
		if len(path) == 0 || w.residentPathCrossesDownBlock(e, e.x, e.y, path) {
			return false
		}
		w.movePlayer(e, e.x, e.y, path[0])
		return true
	}
	n, ready := w.mirandaPlane()
	if !ready || n.party != nil && n.party.free() < 0 {
		r := e.aiActor.resident
		if r.airportWaitUntil.IsZero() {
			r.airportWaitUntil = w.now().Add(residentWaitRemedyAfter)
		}
		e.aiActor.goal = "等加美航空到站"
		return true
	}
	// busBoard saves immediately after charging. Include the existing retry
	// hold in that snapshot, and release it if the native NPC refuses us.
	w.rememberResidentRouteFee(e, leg)
	if _, reason := w.boardActivityVehicle(e, n, w.residentDiscretionaryGold(e)); reason != "" {
		delete(e.aiActor.resident.nativeRouteFees, leg)
		return false
	}
	e.aiActor.resident.airportWaitUntil = time.Time{}
	e.aiActor.goal = "乘加美航空前往米兰达"
	if poruRaised(e, m) {
		w.recordResidentTravel(e, "支付 1000 石币乘加美航空，带一代 MM 返回波拉岛练级")
	} else {
		w.recordResidentTravel(e, "支付 1000 石币乘加美航空，带一代 MM 去米兰达机场看风景")
	}
	return true
}

func (w *World) mirandaDepartureSlot(e *entity) int {
	slot := w.airportFeatherSlot(e)
	if slot >= 0 || w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || e.party != nil || e.floor != fishingVillage || noWarpFloors[e.floor] || !w.aiWalkable(5000, 45, 53) {
		return slot
	}
	return w.exactMarefiaFeather(e, 13045, "1 5000 45 53")
}

func (w *World) airportFeatherSlot(e *entity) int {
	if noWarpFloors[e.floor] || !w.aiWalkable(5000, 45, 53) {
		return -1
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		item := e.inv[i]
		if item == nil || item.ID != 13065 || item.QuestReward || item.Merged {
			continue
		}
		if d := w.itemDef(item); d != nil && d.UseFunc == "ITEM_useWarp" && d.Argument == "0 5000 45 53" && d.Field != 1 {
			return i
		}
	}
	return -1
}

// Bind the walking suffix to the paid route even across a long shutdown.
// The restored task never has permission or budget to pay another NPC.
func (w *World) quarrySuffix(e *entity) int {
	if e.floor != 31301 && e.floor != 300 {
		return -1
	}
	d := w.importedAssistRoutes[mmQuarryReturn]
	r := e.aiActor.resident
	if d.program == nil || d.script == nil || d.floor != 5000 || d.program.ID != mmQuarryReturn || d.script.ID != mmQuarryReturn || d.program.Unavailable != "" || e.party != nil || residentHasFreight(e) || r.quarryPaidRoute == "" || r.quarryPaidRoute != assistPlanRouteHash(d) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmQuarryReturn}) || w.residentScriptOnHold(mmQuarryReturn, e.floor) {
		return -1
	}
	gate, idx, dist := -1, -1, 60
	for i, s := range d.script.Steps {
		if s.Action == activities.RouteGate {
			if gate >= 0 || s.To != 31301 {
				return -1
			}
			gate = i
			continue
		}
		if gate < 0 || s.Floor != e.floor {
			continue
		}
		goal := nativeRouteWaypoint(s)
		delta := max(abs(goal.x-e.x), abs(goal.y-e.y))
		if delta < dist && w.residentPathReaches(e, goal, 60) {
			dist, idx = delta, i
		}
	}
	return idx
}
