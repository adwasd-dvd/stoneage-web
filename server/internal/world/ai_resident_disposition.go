package world

import (
	"time"

	"sa/server/internal/data"
)

// A quote lives only for the current decision. In particular, neither a
// walk to a counter nor an old stall listing reserves an inventory slot.
type residentDispositionStep struct {
	offer    residentShopOffer
	door     aiWaypoint
	peer     *entity
	sidestep bool
}

func (w *World) residentDispositionAvailable(e *entity, target int) bool {
	_, ok := w.planResidentDisposition(e, target)
	return ok
}

func (w *World) stepResidentDisposition(e *entity, target int) bool {
	step, ok := w.planResidentDisposition(e, target)
	if !ok {
		return false
	}
	offer := step.offer
	if step.peer != nil {
		return w.giveResidentSpare(e, step.peer, offer.slot)
	}
	if step.sidestep {
		x, y := e.x, e.y
		w.walkAIResident(e, step.door)
		return e.x != x || e.y != y
	}
	if offer.shop == nil {
		return w.recordResidentJunkDrop(e, []int{offer.slot}, "丢掉商店不收的多余%s，腾空背包")
	}
	dest := step.door
	if e.floor == offer.shop.floor {
		dest = residentCounter(offer.shop)
		if dest.reached(e.x, e.y) {
			return w.sellResidentSupplyOffer(e, offer)
		}
	}
	floor, x, y := e.floor, e.x, e.y
	w.walkAIResident(e, dest)
	return e.floor != floor || e.x != x || e.y != y
}

func dispositionReady(e *entity) bool {
	if e == nil || !isResident(e) || e.aiActor.owner != nil || e.inv == nil || e.pets == nil || e.busy() || e.party != nil || e.follow != nil ||
		e.window != nil || e.bus != nil || e.assistOffer != nil || e.assistTask != nil || e.char.HP == 0 || e.char.HP < -1 {
		return false
	}
	r := e.aiActor.resident
	return r.circuit != nil && r.script == nil && r.scriptCheckpoint == nil && r.sharedAssist == nil &&
		r.prepTrip == nil && r.stockTrip == nil && r.pendingSupply == nil && r.afterSupply == nil &&
		r.captureStorage == nil && r.nativeRouteID == "" && r.startingTransfer == nil &&
		r.freightAccount.ShuttleLegs == 0 && !residentHasFreight(e)
}

func (w *World) planResidentDisposition(e *entity, target int) (residentDispositionStep, bool) {
	var step residentDispositionStep
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || !dispositionReady(e) || w.freeBagSlots(e) >= target || w.residentClinicBeforeMarket(e) {
		return step, false
	}
	r := e.aiActor.resident
	c := r.circuit
	village := e.floor == c.villageFloor
	if !village && e.floor != c.marketFloor && e.floor != c.gearShopFloor && e.floor != c.accessoryShopFloor {
		return step, false
	}
	// Reserves count ordinary units only. A reward or customized copy is
	// never a substitute, even if it has the same item ID.
	stock := map[int]int{}
	meat := 0
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && *it == (Item{ID: it.ID, Pile: it.Pile, Dur: it.Dur}) {
			stock[it.ID] += it.count()
			if residentMeat(w.itemDef(it)) {
				meat += it.count()
			}
		}
	}
	// A mount-camp departure may already rely on particular high-power
	// cuts. Keep every promised stack in addition to the general minimum.
	var keep [data.ItemSlots]int
	if meat > residentMeatReserve {
		if pet := w.campSupplyPet(e, true); pet != nil {
			_, _, keep = w.campRationStock(e, pet)
		}
	}
	drop := -1
	reachable := make(map[*entity]bool)
	doors := [...]aiWaypoint{c.enterMarket[r.doorOffset], c.enterGearShop, c.enterAccessoryShop}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		d := w.itemDef(it)
		if d == nil || it.QuestReward || it.Merged || it.Name != "" || it.Memo != "" || it.Inlay != "" ||
			it.Magic != nil || it.InlaidDamage != nil || it.AngelMissionID != 0 || it.Arg != "" || it.Uses != 0 ||
			it.Used != 0 || it.Crush != 0 || d.DropAtLogout || residentReservesQuestItem(e, it.ID) {
			continue
		}
		// A stall preview is not a failed sale. After a real listing ends,
		// traders can hold a premium until the usual deadline; other styles
		// can reclaim the slot now. Never take back an item still on display.
		gear := data.EquipSlot(d.Type) >= 0
		egg := eggIngredientUse(d) != ""
		switch {
		case gear:
			if it.count() != 1 || w.residentSpareGear(e, slot) == nil || w.residentProtectedItem(d) {
				continue
			}
			_, offered := r.listedSince[it]
			if w.residentListingOpen(e, slot) && (!offered || r.disposition.Style == "经商" && w.residentListingHeld(e, slot)) {
				continue
			}
		case *it != (Item{ID: it.ID, Pile: it.Pile, Dur: it.Dur}):
			continue
		case egg:
			if w.residentLedgerMode() != residentLedgerOn || stock[it.ID]-it.count() < max(4, residentSupplyReserve(d)) {
				continue
			}
		case residentMeat(d):
			if keep[slot] > 0 || meat-it.count() < residentMeatReserve || w.stoneCampaignPet(e) != nil {
				continue
			}
		case residentSupplyReserve(d) > 0:
			if d.VanishDrop || stock[it.ID]-it.count() < residentSupplyReserve(d) || w.residentProtectedItem(d) {
				continue
			}
		default:
			if w.residentJunk(e, slot) == nil || residentExchangeDrop(it.ID) {
				continue
			}
		}
		if w.residentMaterialNeeded(e, d) {
			continue
		}
		if village && gear {
			if peer := w.residentDispositionPeer(e, slot, target); peer != nil {
				return residentDispositionStep{offer: residentShopOffer{slot: slot}, peer: peer}, true
			}
		}
		// Reprice the whole slot. A full wallet is not proof that an item
		// is worthless; neither a partial sale nor a zero quote frees it.
		quoted := false
		for _, door := range doors {
			if door.exitFloor == 0 {
				continue
			}
			shop, price := w.residentJunkBuyer(e, door.exitFloor, d, false)
			if shop == nil || price <= 0 {
				continue
			}
			quoted = true
			if !village && e.floor != shop.floor || it.count() > (maxGold(e.char.Trans)-e.char.Gold-1)/price ||
				price*it.count() <= step.offer.total {
				continue
			}
			canReach, checked := reachable[shop]
			if !checked {
				inside, ok := e, true
				if village {
					inside, ok = w.gateArrival(e, door, shop.floor)
					walking := door == r.destination && len(r.path) > 0 && e.floor == r.pathFloor && e.x == r.pathX && e.y == r.pathY
					ok = ok && (walking || door.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, door, 0)) > 0)
				}
				canReach = ok && w.residentScriptStartDistance(inside, residentCounter(shop)) >= 0
				reachable[shop] = canReach
			}
			if !canReach {
				continue
			}
			step = residentDispositionStep{offer: residentShopOffer{shop: shop, slot: slot, count: it.count(), total: price * it.count()}, door: door}
		}
		if village && !quoted && !gear && d.Cost < residentFieldKeepValue && d.UseFunc == "" &&
			(!d.BlocksWalk || d.VanishDrop) && (egg || w.residentJunk(e, slot) != nil) &&
			(drop < 0 || it.count() < e.inv[drop].count()) {
			drop = slot
		}
	}
	if step.offer.shop != nil || drop < 0 {
		return step, step.offer.shop != nil
	}
	return w.residentDropPosition(e, drop)
}
func (w *World) residentDropPosition(e *entity, drop int) (residentDispositionStep, bool) {
	var step residentDispositionStep
	step.offer.slot = drop
	if _, _, ok := w.dropTile(e, false, "item", "gold"); ok {
		return step, true
	}

	// Native drops release one unit at a time. Move one legal step to
	// the most open side, then check both the inventory and ground anew.
	best := 0
	for _, delta := range MOVE {
		x, y := e.x+delta[0], e.y+delta[1]
		if !w.residentCanStep(e, x, y) {
			continue
		}
		free := 0
		for _, side := range MOVE {
			if w.tileFree(e.floor, x+side[0], y+side[1], "item", "gold") {
				free++
			}
		}
		if free > best {
			step.sidestep, step.door, best = true, aiWaypoint{x: x, y: y}, free
		}
	}
	return step, step.sidestep
}

// The existing gift settlement persists both inventories together. Unlike
// a barter, a gift releases one slot and must leave the recipient room too.
func (w *World) residentDispositionPeer(e *entity, slot, target int) *entity {
	r := e.aiActor.resident
	now := w.now()
	if e.fs&fsTrade == 0 || now.Before(r.nextGearExchange) || w.residentCashShortfall(e) > 0 ||
		r.earnGoal != nil && now.Before(r.earnGoal.Until) || r.disposition.Style == "经商" {
		return nil
	}
	var best *entity
	for _, p := range w.floors[e.floor] {
		if p == e || !dispositionReady(p) || p.hidden() || p.fs&fsTrade == 0 || chebyshev(e, p) > 1 ||
			best != nil && p.id >= best.id || now.Before(p.aiActor.resident.nextGearExchange) ||
			r.disposition.Sociability < 3 && r.familiarity(p.aiActor.key) < 2 || w.residentDiscretionaryGold(p) >= 60 {
			continue
		}
		if w.residentTripCommitment(p) != "" || p.aiActor.resident.practicePet != nil || p.aiActor.resident.trainingRoute != nil {
			continue
		}
		room := w.residentIntakeRoom(p)
		if room.bag <= max(residentBagBufferSlots, target) || room.reserves(w.itemDef(e.inv[slot])) ||
			w.residentItemIntake(p, e.inv[slot], room).score == 0 {
			continue
		}
		if _, gain, _ := w.residentLootUpgrade(p, e.inv[slot]); gain >= 10 {
			best = p
		}
	}
	return best
}

func (w *World) giveResidentSpare(e, peer *entity, slot int) bool {
	t := &trade{aiGear: true, sides: [2]*tradeSide{{e: e}, {e: peer}}}
	if !w.tradePut(t.sides[0], t.sides[1], "item", slot, 0) || !w.tradeSwap(t) {
		return false
	}
	next := w.now().Add(2 * time.Minute)
	e.aiActor.resident.nextGearExchange, peer.aiActor.resident.nextGearExchange = next, next
	w.equipResidentLoot(peer)
	w.sendInventory(e)
	w.sendInventory(peer)
	return true
}
