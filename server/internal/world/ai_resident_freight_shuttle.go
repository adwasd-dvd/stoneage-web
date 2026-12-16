package world

import "fmt"

// A shuttle holds one feather for each village while loading. The more
// expensive foreign feather is needed only on the first leg.
type residentFreightShuttleLeg struct {
	deposit, margin, localFeather int
}

type residentFreightShuttle struct {
	legs, units, net int
}

func planResidentFreightShuttle(budget, slots, headroom, foreignFeather, roadSeconds int, outbound, inbound residentFreightShuttleLeg) residentFreightShuttle {
	if slots <= 2 || foreignFeather <= 0 || (roadSeconds != 0 && roadSeconds <= residentFreightFlightSeconds) ||
		outbound.deposit <= 0 || inbound.deposit <= 0 || outbound.margin <= 0 || inbound.margin <= 0 ||
		outbound.localFeather <= 0 || inbound.localFeather <= 0 {
		return residentFreightShuttle{}
	}
	units := slots - 2
	feathers := foreignFeather + outbound.localFeather + inbound.localFeather
	if roadSeconds == 0 {
		units = min(units, max(0, budget-feathers)/outbound.deposit)
	}
	initialCash := feathers + units*outbound.deposit
	if budget < initialCash {
		return residentFreightShuttle{}
	}
	outGross, inGross := units*outbound.margin, units*inbound.margin
	if budget-initialCash+units*(outbound.deposit+outbound.margin) < units*inbound.deposit ||
		!residentFreightFlightPays(outGross, inbound.localFeather, roadSeconds) ||
		!residentFreightFlightPays(inGross, outbound.localFeather, roadSeconds) {
		return residentFreightShuttle{}
	}

	walkNet := slots*outbound.margin + slots*inbound.margin
	hybridNet := (slots-1)*(outbound.margin+inbound.margin) - outbound.localFeather
	firstPairNet := outGross + inGross - foreignFeather - outbound.localFeather
	pairNet := outGross + inGross - inbound.localFeather - outbound.localFeather
	if roadSeconds == 0 {
		if firstPairNet <= 0 {
			return residentFreightShuttle{}
		}
		legs, net := 2, firstPairNet
		// A new crew also ties up cash in the two feathers it keeps. Plan
		// enough trips to recover that float before declaring income.
		if foreignFeather > inbound.localFeather && net <= outbound.localFeather+inbound.localFeather {
			legs, net = 4, net+pairNet
		}
		if net <= headroom {
			return residentFreightShuttle{legs: legs, units: units, net: net}
		}
		return residentFreightShuttle{}
	}
	// Start only when the resident can plan a complete, faster work session
	// that ends back home. A shorter interruption still uses normal costing.
	for legs, net := 2, firstPairNet; legs <= 16; legs, net = legs+2, net+pairNet {
		seconds := legs * residentFreightFlightSeconds
		preferFlight := net*2*roadSeconds > walkNet*seconds &&
			net*(roadSeconds+residentFreightFlightSeconds) > hybridNet*seconds
		if net > 0 && preferFlight && net <= headroom {
			return residentFreightShuttle{legs: legs, units: units, net: net}
		}
	}
	return residentFreightShuttle{}
}

func residentFreightFeatherID(stop *residentFreightStop, group bool) int {
	id := 13060 + stop.circuit.villageFloor/1000
	if group {
		id -= 20
	}
	return id
}

func (w *World) residentFreightFeatherGood(village int, id int) (shopGood, bool) {
	for _, good := range w.villageFeatherGoods(village) {
		if good.def.ID == id {
			return good, true
		}
	}
	return shopGood{}, false
}

func (w *World) residentFreightFeatherShop(village int) *entity {
	for _, shop := range w.floors[village] {
		if shop.npc != nil && shop.npc.Source == "genout/shop_nuke1.create" && !shop.hidden() {
			return shop
		}
	}
	return nil
}

func (w *World) residentFreightShuttlePlan(e *entity, home, away *residentFreightStop) (residentFreightShuttle, shopGood, shopGood) {
	r := e.aiActor.resident
	if w.automaticWarpWouldDiscardItems(e) || r.pendingFreightRetirement() || r.credit.FreightStake > 0 || r.freightAccount.ShuttleLegs > 0 ||
		w.residentFreightFeatherShop(home.circuit.villageFloor) == nil || w.residentFreightFeatherShop(away.circuit.villageFloor) == nil {
		return residentFreightShuttle{}, shopGood{}, shopGood{}
	}
	homeFeather, homeOK := w.residentFreightFeatherGood(home.circuit.villageFloor, residentFreightFeatherID(home, false))
	foreignFeather, foreignOK := w.residentFreightFeatherGood(home.circuit.villageFloor, residentFreightFeatherID(away, true))
	awayFeather, awayOK := w.residentFreightFeatherGood(away.circuit.villageFloor, residentFreightFeatherID(away, false))
	if !homeOK || !foreignOK || !awayOK {
		return residentFreightShuttle{}, shopGood{}, shopGood{}
	}
	budget, slots := w.residentDiscretionaryGold(e), w.freeBagSlots(e)
	homeCost, firstCost := homeFeather.price, foreignFeather.price
	headroom := maxGold(e.char.Trans) - 1 - e.char.Gold
	if w.residentFreightFeatherSlot(e, home) >= 0 {
		budget, slots = budget+homeCost, slots+1
		homeFeather = shopGood{}
	}
	if w.residentFreightFeatherSlot(e, away) >= 0 {
		firstCost = awayFeather.price
		budget, slots = budget+firstCost, slots+1
		foreignFeather = shopGood{}
	} else if slot := residentFreightFeatherItemSlot(e, foreignFeather.def.ID); slot >= 0 {
		// Count the prepaid first flight at the same price as a new one.
		// Leave room for the saved purchase before the last restock:
		// cargo capacity is checked before buying the next local feather.
		headroom -= firstCost - homeFeather.price // zero home price if already stocked
		budget += firstCost
		// Only the last feather frees a slot for the destination restock.
		if e.inv[slot].count() == 1 {
			slots++
		}
		foreignFeather = shopGood{}
	}
	_, outgoing, outMargin := w.residentFreightQuote(w.freightClerk(home), away)
	_, incoming, inMargin := w.residentFreightQuote(w.freightClerk(away), home)
	road := residentFreightRoadSeconds(r)
	if home == &jiajiaShuttleHome && away == &jiajiaShuttleAway {
		road = 0 // This route crosses islands and uses both villages' feather stores.
	}
	plan := planResidentFreightShuttle(
		budget, slots, headroom,
		firstCost, road,
		residentFreightShuttleLeg{outgoing.price, outMargin, homeCost},
		residentFreightShuttleLeg{incoming.price, inMargin, awayFeather.price},
	)
	return plan, homeFeather, foreignFeather
}

func (w *World) walkResidentFreightFeatherCounter(e, shop *entity) (walking, reachable bool) {
	goal := residentCounter(shop)
	if goal.reached(e.x, e.y) {
		w.face(e, shop)
		return false, true
	}
	r := e.aiActor.resident
	if (r.destination != goal || len(r.path) == 0) && len(w.aiResidentPath(e, goal)) == 0 {
		return false, false
	}
	w.walkAIResident(e, goal)
	return true, true
}

func (w *World) startResidentFreightShuttle(e *entity, home, away *residentFreightStop) bool {
	plan, local, foreign := w.residentFreightShuttlePlan(e, home, away)
	if plan.legs == 0 {
		return false
	}
	shop := w.residentFreightFeatherShop(home.circuit.villageFloor)
	e.aiActor.goal = "筹备循环货运羽毛"
	if local.def != nil || foreign.def != nil {
		if walking, reachable := w.walkResidentFreightFeatherCounter(e, shop); walking || !reachable {
			return walking
		}
	}
	for _, good := range []shopGood{local, foreign} {
		if good.def != nil && !w.shopBuyUnits(e, shop, good, 1, good.price, true) {
			return false
		}
	}
	account := &e.aiActor.resident.freightAccount
	account.ShuttleLegs = plan.legs
	account.StartFlight = w.residentFreightFeatherSlot(e, away) < 0
	if home == &jiajiaShuttleHome && away == &jiajiaShuttleAway {
		account.LongRoute = true
		account.LongRouteUnits = plan.units
	}
	w.recordAIProfile(e.aiActor, "货运计划", fmt.Sprintf("预备两村羽毛，计划 %d 趟、每趟 %d 件，预计净收益 %+d 石币", plan.legs, plan.units, plan.net))
	w.itemsChanged(e)
	return true
}

func (w *World) restockResidentShuttleFeather(e *entity, stop *residentFreightStop) bool {
	r := e.aiActor.resident
	if w.automaticWarpWouldDiscardItems(e) || r.pendingFreightRetirement() || r.freightAccount.ShuttleLegs == 0 || w.residentFreightFeatherSlot(e, stop) >= 0 {
		return false
	}
	shop := w.residentFreightFeatherShop(stop.circuit.villageFloor)
	good, ok := w.residentFreightFeatherGood(stop.circuit.villageFloor, residentFreightFeatherID(stop, false))
	if shop == nil || !ok || w.freeBagSlots(e) == 0 || w.residentDiscretionaryGold(e) < good.price {
		if !r.freightAccount.LongRoute {
			r.freightAccount.ShuttleLegs = 1
		}
		return false
	}
	e.aiActor.goal = "补当地羽毛后交货"
	walking, reachable := w.walkResidentFreightFeatherCounter(e, shop)
	if walking {
		return true
	}
	if !reachable || !w.shopBuyUnits(e, shop, good, 1, good.price, true) {
		if !r.freightAccount.LongRoute {
			r.freightAccount.ShuttleLegs = 1
		}
		return false
	}
	w.recordResidentTravel(e, fmt.Sprintf("补货运回程羽毛，实付 %d 石币", good.price))
	w.itemsChanged(e)
	return true
}
