package world

import (
	"time"

	"sa/server/internal/data"
)

// Tied to one choice, never persisted. Extra pickups cannot authorize more sales.
type shinkuSaleTrip struct {
	ranking   *[13]residentBid
	remaining int
}

// Only ordinary surplus rations, never a partial stack or another shop's offer.
// Rehearse the return to the village before committing to the first sale.
func (w *World) shinkuMarket(e *entity) (residentShopOffer, residentQuestFare, bool) {
	var first residentShopOffer
	no := func() (residentShopOffer, residentQuestFare, bool) {
		return residentShopOffer{}, residentQuestFare{}, false
	}
	r := e.aiActor.resident
	c := r.circuit
	if c == nil || c.villageFloor != fishingVillage ||
		e.floor != fishingVillage && e.floor != c.marketFloor ||
		!e.eventNow(40) || w.hasItem(e, 2706) || e.inv == nil || e.pets == nil ||
		w.residentQuestFeatherCount(e, "feather:3300") == 0 || w.residentQuestFeatherCount(e, "feather:30502") != 0 ||
		e.busy() || e.aiActor.owner != nil || e.assistTask != nil || e.assistOffer != nil ||
		r.script != nil || r.sharedAssist != nil || r.scriptCheckpoint != nil || r.pendingSupply != nil || r.prepTrip != nil || r.afterSupply != nil ||
		r.stockTrip != nil || r.captureStorage != nil || r.spendRoom != nil ||
		r.trainingRoute != nil || r.nativeRouteID != "" || !r.gateForageUntil.IsZero() ||
		w.residentTripCommitment(e) != "" || w.now().Before(r.nextPetQuest) ||
		w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts["shinku-cave"]) {
		return no()
	}
	plan, ok := playerAssistPlan("quest:shinku-cave")
	if !ok {
		return no()
	}
	inside := *e
	if e.floor == fishingVillage {
		door := c.enterMarket[r.doorOffset]
		entry, ok := w.gateArrival(e, door, c.marketFloor)
		if !ok || !door.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, door, 85)) == 0 {
			return no()
		}
		inside = *entry
	}
	leave := c.leaveMarket[r.doorOffset]
	exit, ok := w.gateArrival(&inside, leave, fishingVillage)
	if !ok {
		return no()
	}
	bag := *e.inv
	exit.inv = &bag
	for n := 0; n <= 3; n++ {
		q, ready := w.residentQuestTravelQuote(exit, plan)
		if ready {
			return first, q, true
		}
		if !q.needsBagSpace || n == 3 {
			return no()
		}
		offer := w.residentMeatOffer(exit, c.marketFloor, false)
		stock := 0
		for _, it := range bag[data.EquipSlots:] {
			if it != nil && !it.QuestReward && !it.Merged && residentMeat(w.itemDef(it)) {
				stock += it.count()
			}
		}
		if offer.shop == nil || stock-offer.count < residentMeatReserve ||
			offer.total <= 0 || offer.count != bag[offer.slot].count() || !residentMeat(w.itemDef(bag[offer.slot])) || exit.char.Gold > maxGold(exit.char.Trans)-offer.total {
			return no()
		}
		if n == 0 {
			first = offer
			counter := residentCounter(first.shop)
			if !counter.reached(inside.x, inside.y) {
				path := w.searchAIResidentPath(&inside, inside.x, inside.y, counter, 85)
				if len(path) == 0 {
					return no()
				}
				for _, dir := range path {
					inside.x += MOVE[dir][0]
					inside.y += MOVE[dir][1]
				}
			}
			if len(w.searchAIResidentPath(&inside, inside.x, inside.y, leave, 85)) == 0 {
				return no()
			}
		} else if first.shop != offer.shop {
			return no()
		}
		exit.char.Gold += offer.total
		bag[offer.slot] = nil
	}
	return no()
}

func (w *World) stepShinkuMarket(e *entity) bool {
	p := e.aiActor
	r := p.resident
	t := r.shinkuSale
	if t == nil {
		return false
	}
	r.shinkuSale = nil
	b := residentSelectedBid(r.intent)
	if r.intent.Ranking != t.ranking || !w.now().Before(r.intent.Until) || b.Goal != "quest" || b.Quest != "shinku-cave" || w.residentWorkBlocked(e, b) {
		return false
	}
	c := r.circuit
	if c == nil || e.busy() || e.party != nil || r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || e.aiActor.owner != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	var offer residentShopOffer
	if t.remaining > 0 && 3-w.freeBagSlots(e) <= t.remaining {
		offer, _, _ = w.shinkuMarket(e)
	}
	if e.floor == fishingVillage {
		if offer.shop == nil {
			return false
		}
		p.goal = "深红洞窟 · 去市场出售余粮腾出道具栏"
		w.walkAIResident(e, c.enterMarket[r.doorOffset])
	} else if e.floor == c.marketFloor {
		if offer.shop == nil {
			t.remaining = 0
			p.goal = "深红洞窟 · 结束出售，回村复查羽毛"
			w.walkAIResident(e, c.leaveMarket[r.doorOffset])
		} else if counter := residentCounter(offer.shop); !counter.reached(e.x, e.y) {
			p.goal = "深红洞窟 · 到柜台出售余粮"
			w.walkAIResident(e, counter)
		} else if w.residentMeatOffer(e, e.floor, true) != offer || !w.sellResidentSupplyOffer(e, offer) {
			t.remaining = 0
			w.walkAIResident(e, c.leaveMarket[r.doorOffset])
		} else {
			t.remaining--
		}
	} else {
		return false
	}
	r.shinkuSale = t
	return true
}

func (w *World) shinkuSaleWindow(e *entity, b residentBid) time.Duration {
	if b.Goal == "quest" && b.Quest == "shinku-cave" && e.floor == fishingVillage && w.freeBagSlots(e) < 3 {
		if offer, _, ok := w.shinkuMarket(e); ok && offer.shop != nil {
			return 4 * time.Minute
		}
	}
	return 0
}
