package world

import (
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const karutaDepartureID = "karuta-departure"

type karutaTrip struct {
	southDeparturePlan
	reason string
	offer  residentSupplyPurchase
}

// Manuscript 35, N05. A ticket already in hand at the herb recipient
// belongs to the native Goaya route. Only return for a real deposit.
func (w *World) karutaDeparture(e *entity, state residentDecisionState) karutaTrip {
	var none karutaTrip
	switch e.floor {
	case 3110, 2006, 2000, 2009, 7407, 7119, 7203, 7305, 4000:
	default:
		return none
	}
	if !e.eventDone(1) || !w.hasItem(e, 2427) || e.eventNow(6) || e.eventDone(6) || e.eventDone(8) ||
		e.party != nil || e.bus != nil || residentHasFreight(e) || !w.residentIslandQuestReady(e) ||
		w.automaticWarpBlocked(e) || e.pets.freeCount() < 1 {
		return none
	}
	r := e.aiActor.resident
	p := w.aiActors.activityScripts["goaya"]
	if p == nil || r.marlon != nil || r.marlonPrep != nil || !r.livelihoodDue().IsZero() {
		return none
	}
	if o := r.scriptExperience[p.ID]; !o.Useful && w.now().Before(o.Until) {
		return none
	}
	for _, id := range []string{karutaDepartureID, "goaya"} {
		if w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id}) {
			return none
		}
	}
	plan, ok := playerAssistPlan("quest:goaya")
	if !ok || !playerFeatherFits(e, w.game.Items[13064], 4000) {
		return none
	}
	if strings.Join(strings.Fields(w.game.Items[13064].Argument), " ") != "0 4000 66 55" {
		return none
	}
	stored := w.poolItemCount(e, activities.ContractItem{ID: 13064})
	slot := residentFreightFeatherItemSlot(e, 13064)
	if w.hasItem(e, 13044) || (e.floor == 4000 && (slot >= 0 || stored > 0)) || (e.floor == 3110 && slot >= 0) || (e.floor != 4000 && slot < 0 && stored == 0) {
		return none
	}
	probe := *e
	if e.floor != 4000 {
		probe.floor, probe.x, probe.y = 4000, 66, 55
		// The flight spends one ticket. Only the remainder can pay for a return.
		if slot >= 0 {
			bag := *e.inv
			it := *bag[slot]
			it.Pile = it.count() - 1
			if it.Pile == 0 {
				bag[slot] = nil
			} else {
				bag[slot] = &it
			}
			probe.inv = &bag
		}
	}
	// The general preparation check stops at unknown doors. Before
	// spending a ticket or gold, require both public entrances to be open.
	if !w.karutaRouteOpen(&probe, plan) {
		return none
	}
	step, ok := w.residentActivityStep(&probe, plan)
	if !ok || step.Blocked != "" || !w.canPlanGoayaMail(&probe) {
		return none
	}
	if _, gap := w.residentActivityStartCheck(&probe, plan, step); gap != nil {
		return none
	}
	value := w.residentQuestOpportunity(&probe, plan, step, state).value
	// Share the approach across the pet and mail jobs, as in residentQuestOpportunity.
	minutes := 2 * float64(plan.Reward.Minutes)
	// Before withdrawal, one deposited ticket will pay for the outbound flight.
	var extra residentScriptRemedy
	if e.floor == 4000 || (slot < 0 && stored == 1) || (slot >= 0 && stored == 0) {
		offer, bonus := w.ranchFare(&probe, state)
		value += bonus
		if slot >= 0 && bonus > 0 {
			extra = w.janPoolDraw(e)
		}
		if e.floor == 4000 {
			if offer.shop == nil || bonus <= 0 {
				return none
			}
			return karutaTrip{southDeparturePlan: southDeparturePlan{value: value}, reason: "花 2000 石币备卡鲁单人票，哥亚山送信后可返村打工", offer: offer}
		}
	}
	trip := karutaTrip{reason: "取回卡鲁单人票，前往哥亚山领宠送信"}
	if slot >= 0 {
		trip.value = value
		trip.reason = "使用卡鲁单人票，前往哥亚山领宠送信"
		if extra.npc != nil {
			trip.draw = extra
			trip.reason = "在寄放店顺取奇喀喀票，牧场领薪后可接强恩"
		}
		return trip
	}
	if w.freeBagSlots(e) < 3 {
		return none
	}
	probe = *e
	if e.floor == 3110 {
		h, block := w.checkReturnHome(e)
		if block != returnHomeAllowed {
			return none
		}
		switch h.Floor {
		case 2006, 2000, 2009, 7407, 7119, 7203, 7305:
		default:
			return none
		}
		probe.floor, probe.x, probe.y = h.Floor, h.X, h.Y
	}
	var exit aiWaypoint
	if probe.floor == 2006 {
		exit = fishingCircuit.leaveHome[0]
		wp, ok := w.game.WarpAt(2006, exit.x, exit.y)
		if !ok || !w.waypointExit(&probe, wp, exit) || w.warpClosedReason(wp) != "" {
			return none
		}
		if !exit.reached(probe.x, probe.y) && len(w.searchAIResidentPath(&probe, probe.x, probe.y, exit, 32)) == 0 {
			return none
		}
		probe.floor, probe.x, probe.y = wp.ToFloor, wp.ToX, wp.ToY
	}
	trip.southDeparturePlan = w.southPoolApproach(&probe, 13064, 1, minutes, value)
	if e.floor == 2006 {
		trip.door = exit
	}
	return trip
}

func (w *World) stepKarutaDeparture(e *entity) bool {
	trip := w.karutaDeparture(e, w.residentDecisionState(e))
	if trip.value <= 0 {
		return false
	}
	switch {
	case trip.offer.shop != nil:
		return w.stepSouthPurchase(e, trip.offer)
	case e.floor == 3110:
		return w.tryReturnHome(e) == returnHomeAllowed
	case trip.door.exitFloor != 0:
		w.walkAIResident(e, trip.door)
		return true
	case trip.draw.npc != nil:
		return w.prepareResidentScript(e, w.aiActors.activityScripts["goaya"], trip.draw)
	default:
		slot := residentFreightFeatherItemSlot(e, 13064)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != 4000 {
			return false
		}
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordResidentTravel(e, "取回寄放票飞往卡鲁它那村")
		return true
	}
}

// Like the Fooba follow-up, credit half the next opportunity while
// charging for the purchase and walk. Ranch work alone pays only 450.
func (w *World) ranchFare(e *entity, state residentDecisionState) (residentSupplyPurchase, float64) {
	var none residentSupplyPurchase
	if w.hasItem(e, 2589) || w.hasItem(e, 13064) || w.hasItem(e, 13044) || w.poolItemCount(e, activities.ContractItem{ID: 13044}) > 0 || w.freeBagSlots(e) < 6 || e.pets.freeCount() < 2 || !w.residentRanchReady(e) {
		return none, 0
	}
	offer := w.residentFeatherOffer(e, 4000, "feather:4000", w.residentDiscretionaryGold(e))
	if offer.shop == nil || offer.shop.x != 68 || offer.shop.y != 57 || offer.good.def.ID != 13064 || offer.good.price != 2000 {
		return none, 0
	}
	goal := residentCounter(offer.shop)
	steps := 0
	if !goal.reached(e.x, e.y) {
		steps = len(w.searchAIResidentPath(e, e.x, e.y, goal, 12))
		if steps == 0 || steps > 12 {
			return none, 0
		}
	}
	return offer, ranchWorkValue/2 - .2 - .6*float64(offer.good.price)/float64(max(1, state.Spendable)) - float64(steps)/30
}

// mailApproach covers the outbound gates. With no shells the resident
// must also walk back to the village merchant before submitting event 6.
func (w *World) karutaRouteOpen(e *entity, plan activities.Plan) bool {
	if _, ok := w.mailApproach(e); !ok {
		return false
	}
	for _, stage := range plan.Stage {
		if stage.Phase == "collect" && w.countItem(e, 2414) > 0 {
			continue
		}
		if w.residentActivityNPC(stage.Target) == nil {
			return false
		}
		if stage.Phase == "collect" {
			for _, r := range stage.Travel {
				gate, ok := w.game.WarpAt(r.Floor, r.At[0], r.At[1])
				if !ok || r.Action != "walk" || gate.ToFloor != r.To || gate.Free != "" || gate.Period != "" {
					return false
				}
			}
		}
	}
	return true
}

// The training bracelet blocks a return to the record point after
// payroll. At the same counter take the outbound Jan ticket while we
// still can, reserving both village fares and room for the ranch job.
func (w *World) janPoolDraw(e *entity) residentScriptRemedy {
	var none residentScriptRemedy
	switch e.floor {
	case 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	if janFeather(e) >= 0 || !w.janFeatherValid(13066) ||
		w.freeBagSlots(e) < 7 || w.residentDiscretionaryGold(e) < 2000+janFare ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: janID}) {
		return none
	}
	// drawItem moves the entire first matching slot. Never take a
	// stack when the itinerary calls for one outbound ticket.
	var ticket *Item
	for _, it := range parsePool(e.char.Pool) {
		if it != nil && it.ID == 13066 {
			ticket = it
			break
		}
	}
	if ticket == nil || ticket.count() != 1 {
		return none
	}
	probe := *e
	probe.floor = 3400
	if p, why := w.janProgress(&probe); p != janFlower || why != "" {
		return none
	}
	shop := w.janNPC(janShop)
	if shop == nil {
		return none
	}
	goods := w.buyerShopGoods(&probe, shop)
	if len(goods) == 0 || goods[0].def == nil || goods[0].def.ID != 13066 || goods[0].price != janFare || goods[0].fame > 0 {
		return none
	}
	for _, n := range w.floors[e.floor] {
		if n.npc != nil && !n.hidden() && n.npc.Function == "PoolItemShop" && residentCounter(n).reached(e.x, e.y) {
			return residentScriptRemedy{kind: remedyWithdraw, npc: n, count: 1, shortfall: scriptShortfall{Kind: shortfallItem, Item: activities.ContractItem{ID: 13066, Name: w.game.Items[13066].Name}, Need: 1}}
		}
	}
	return none
}
