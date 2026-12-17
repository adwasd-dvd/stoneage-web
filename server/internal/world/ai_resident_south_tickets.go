package world

import (
	"fmt"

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
