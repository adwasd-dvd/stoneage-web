package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
)

// The native axe route walks back to Baal. Unlike manuscript 35 (lines
// 362, 970, 1774), it can stock both Dodo flights at the first landing.
const southTickets = "south-fooba-tickets"

func southFeatherStop(e *entity) bool {
	return e.floor == 3300 && max(abs(e.x-69), abs(e.y-48)) <= 3
}

func (w *World) southTicketOffer(e *entity, state residentDecisionState) (residentSupplyPurchase, residentChoice) {
	var none residentSupplyPurchase
	var skip residentChoice
	if !southFeatherStop(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: southTickets}) || e.eventNow(18) || w.hasItem(e, 2481) || w.hasItem(e, 2447) || w.hasItem(e, 2449) || w.hasItem(e, 2446) || w.hasItem(e, 13051) || !w.canPlanCedar(e) {
		return none, skip
	}
	for _, id := range []string{"forestry-permit", foobaPlan, foobaFatherPlan} {
		p := w.aiActors.activityScripts[id]
		if p == nil || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id}) {
			return none, skip
		}
		if o := e.aiActor.resident.scriptExperience[p.ID]; !o.Useful && w.now().Before(o.Until) {
			return none, skip
		}
	}
	permit, ok := playerAssistPlan(playerQuestPrefix + "forestry-permit")
	if !ok {
		return none, skip
	}
	step, ok := w.residentActivityStep(e, permit)
	if !ok || step.Phase != "accept" || step.Blocked != "" || step.Target.Floor != 3300 || w.residentActivityNPC(step.Target) == nil {
		return none, skip
	}
	if remedies, gap := w.residentActivityStartCheck(e, permit, step); gap != nil || len(remedies) > 0 {
		return none, skip
	}
	need := 2 - w.countItem(e, 13071)
	if need <= 0 || w.freeBagSlots(e) < 16+need || w.poolItemCount(e, activities.ContractItem{ID: 13071}) > 0 {
		return none, skip
	}
	bonus, _ := w.foobaRewardOpportunity(e, state)
	if bonus <= 0 {
		return none, skip
	}
	offer := w.residentFeatherOffer(e, 3300, "feather:3300", w.residentDiscretionaryGold(e))
	if offer.shop == nil || offer.good.def.ID != 13071 || offer.good.price != 2000 || offer.shop.x != 69 || offer.shop.y != 44 {
		return none, skip
	}
	cost := need * offer.good.price
	distance := w.residentScriptStartDistance(e, residentCounter(offer.shop))
	if distance < 0 || cost > w.residentDiscretionaryGold(e) {
		return none, skip
	}
	// Discount the follow-up by its share of the wood payment and travel time.
	minutes := float64(max(3, permit.Reward.Minutes))
	score := (cedarWorkValue*(1-float64(cost)/cedarPay) + bonus/2) * minutes / (minutes + float64(distance)/30)
	if score <= cedarWorkValue {
		return none, skip
	}
	offer.count = need
	return offer, residentChoice{"quest", fmt.Sprintf("为伐木后去多多村和交骨，补 %d 张乌鲁力单人羽毛，花 %d 石币", need, cost), min(6, score)}
}

func (w *World) stepSouthTickets(e *entity) bool {
	offer, _ := w.southTicketOffer(e, w.residentDecisionState(e))
	return w.stepSouthPurchase(e, offer)
}

func (w *World) stepSouthPurchase(e *entity, offer residentSupplyPurchase) bool {
	if offer.shop == nil {
		return false
	}
	goal := residentCounter(offer.shop)
	if !goal.reached(e.x, e.y) {
		w.walkAIResident(e, goal)
		return true
	}
	w.face(e, offer.shop)
	if !w.shopBuyUnits(e, offer.shop, offer.good, offer.count, offer.good.price, true) {
		return false
	}
	r := e.aiActor.resident
	r.intent.Until, r.nextIntent = w.now(), w.now()
	w.itemsChanged(e)
	return true
}

const jajaReturnTicket = "jaja-dragon-ticket"

// After the wood payment the route still passes the Jaja shop before
// leaving for Dodo. The seventh floor accepts only the single Jaja fare.
func (w *World) jajaReturnOffer(e *entity, state residentDecisionState) (residentSupplyPurchase, residentChoice) {
	var none residentSupplyPurchase
	var skip residentChoice
	if e.floor != 3000 || !e.eventDone(18) || !e.eventDone(19) || e.eventDone(17) || e.eventNow(17) ||
		!w.hasItem(e, 2481) || !w.hasItem(e, 2484) || w.hasItem(e, dragonJajaFeather) || w.countItem(e, 13071) < 2 ||
		w.cedarHeroNeedsPermit(e) || w.hasItem(e, 2478) || e.party != nil || w.automaticWarpBlocked(e) || residentHasFreight(e) ||
		w.hasItem(e, 2446) || w.hasItem(e, 2447) || w.hasItem(e, 2449) || !w.residentIslandQuestReady(e) ||
		w.freeBagSlots(e) < w.foobaSpace(e)+1 || w.poolItemCount(e, activities.ContractItem{ID: dragonJajaFeather}) > 0 {
		return none, skip
	}
	r := e.aiActor.resident
	if r.marlon != nil || r.marlonPrep != nil || w.hasItem(e, 13066) || w.hasItem(e, 13046) {
		return none, skip
	}
	for _, id := range []string{jajaReturnTicket, foobaPlan, foobaFatherPlan, dragonReturnID} {
		if w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id}) {
			return none, skip
		}
	}
	for _, id := range []string{foobaPlan, foobaFatherPlan} {
		p := w.aiActors.activityScripts[id]
		if p == nil {
			return none, skip
		}
		if o := r.scriptExperience[p.ID]; !o.Useful && w.now().Before(o.Until) {
			return none, skip
		}
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + foobaPlan)
	if !ok {
		return none, skip
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Phase != "accept" || step.Blocked != "" {
		return none, skip
	}
	if remedies, gap := w.residentActivityStartCheck(e, plan, step); gap != nil || len(remedies) > 0 {
		return none, skip
	}
	if v, _ := w.foobaFollowUp(e, state); v <= 0 {
		return none, skip
	}
	probe := *e
	probe.floor, probe.x, probe.y = wuliClinicFloor, 11, 14
	_, score := w.residentDragonHunt(&probe)
	if score <= 0 {
		return none, skip
	}
	budget := w.residentDiscretionaryGold(e)
	offer := w.residentFeatherOffer(e, 3000, "feather:3000", budget)
	if offer.shop == nil || offer.shop.x != 94 || offer.shop.y != 94 ||
		offer.good.def.ID != dragonJajaFeather || offer.good.price != 2000 || !playerFeatherFits(e, offer.good.def, 3000) ||
		strings.Join(strings.Fields(offer.good.def.Argument), " ") != "0 3000 94 97" {
		return none, skip
	}
	distance := w.residentScriptStartDistance(e, residentCounter(offer.shop))
	if distance < 0 {
		return none, skip
	}
	// Compare with the same quest without the detour, accounting for time
	// and the fare as a fraction of the actual logging reward.
	bid := w.residentQuestOpportunity(e, plan, step, state)
	minutes := float64(max(3, plan.Reward.Minutes))
	// Discount the hunt twice because both the delivery and the hunt
	// have to win their own decisions later.
	base := bid.value
	bid.value = min(6, (base+score/4-score*float64(offer.good.price)/cedarPay)*minutes/(minutes+float64(distance)/30))
	if bid.value <= base {
		return none, skip
	}
	bid.reason = "伐木后补一张加加单人羽毛，花 2000 石币，送药后再评估龙洞与返程"
	return offer, bid
}
