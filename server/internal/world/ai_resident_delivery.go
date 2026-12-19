package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
)

type residentFreightStop struct {
	circuit *aiResidentCircuit
	floor   int
	in, out aiWaypoint
	cargo   int
}

var samugirFreight = residentFreightStop{&samugirCircuit, 1011, aiWaypoint{x: 63, y: 117, exitFloor: 1011}, aiWaypoint{x: 10, y: 15, exitFloor: 1000}, 2402}
var fishingFreight = residentFreightStop{&fishingCircuit, 2011, aiWaypoint{x: 103, y: 80, exitFloor: 2011}, aiWaypoint{x: 15, y: 21, exitFloor: 2000}, 2405}

// Each leg uses ordinary movement on the road through Sainas.
var freightToFishing = []aiWaypoint{
	{x: 599, y: 461}, {x: 565, y: 427}, {x: 531, y: 393}, {x: 497, y: 364},
	{x: 463, y: 398}, {x: 429, y: 430}, {x: 395, y: 461}, {x: 386, y: 470},
	{x: 352, y: 497}, {x: 318, y: 530}, {x: 284, y: 563}, {x: 250, y: 597},
	{x: 216, y: 628}, {x: 182, y: 629}, {x: 148, y: 656},
	fishingCircuit.returnVillage[0],
}
var freightToSamugir = func() []aiWaypoint {
	route := slices.Clone(freightToFishing[:len(freightToFishing)-1])
	slices.Reverse(route)
	return append(route, samugirCircuit.returnVillage[0])
}()

func (w *World) freightClerk(stop *residentFreightStop) *entity {
	for _, n := range w.floors[stop.floor] {
		if n.npc != nil && !n.hidden() && n.npc.Function == "ItemShop" &&
			n.name == "长毛象快递" && strings.Contains(n.npc.Arg, "EXPRESS") {
			return n
		}
	}
	return nil
}

func residentCargoSlot(e *entity, stop *residentFreightStop) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] != nil && e.inv[i].ID == stop.cargo {
			return i
		}
	}
	return -1
}

func residentHasFreight(e *entity) bool {
	return residentCargoSlot(e, &fishingFreight) >= 0 || residentCargoSlot(e, &samugirFreight) >= 0 ||
		residentCargoSlot(e, &jiajiaShuttleHome) >= 0 || residentCargoSlot(e, &jiajiaShuttleAway) >= 0
}

const residentFreightFull = "货运名额已满"

func (w *World) residentFreightHasCapacity(candidate *entity) bool {
	carriers := 0
	for _, p := range w.aiActors.profiles {
		// A door preview copies the entity but retains the carrier profile.
		if e := p.entity; e != nil && p != candidate.aiActor && p.resident != nil &&
			(residentHasFreight(e) || p.resident.freightAccount.ShuttleLegs > 0 ||
				p.resident.script != nil && residentFreightProgram(p.resident.script.entryID)) {
			carriers++
		}
	}
	return carriers < 3
}

func (w *World) residentDeliveryStep(e *entity) bool {
	if e.aiActor.resident.freightAccount.LongRoute {
		return w.stepResidentJiajiaFreight(e)
	}
	for _, stop := range []*residentFreightStop{&fishingFreight, &samugirFreight} {
		if slot := residentCargoSlot(e, stop); slot >= 0 {
			return w.residentFreight(e, stop, slot)
		}
	}
	for _, stop := range []*residentFreightStop{&fishingFreight, &samugirFreight} {
		if e.floor == stop.floor {
			if w.residentWorkStep(e) {
				return true
			}
			if account := &e.aiActor.resident.freightAccount; account.ReturnClerk == stop.floor || account.ShuttleLegs > 0 {
				account.ReturnClerk = 0
				account.ShuttleLegs, account.StartFlight = 0, false
				w.saveAIActor(e)
			}
			w.leaveResidentFreight(e, stop)
			return true
		}
	}
	return false
}

func (w *World) residentWorkOffer(e *entity, compare bool) (source, target *residentFreightStop, backhaul bool) {
	source, target, backhaul, _ = w.residentPickupOffer(e, compare)
	return
}

func (w *World) residentPickupOffer(e *entity, compare bool) (source, target *residentFreightStop, backhaul bool, reason string) {
	source, target, backhaul, reason = w.residentPickupRoute(e, compare)
	if source == nil {
		return nil, nil, false, reason
	}
	clerk := w.freightClerk(source)
	_, count, reason := w.residentFreightLoad(e, clerk, target)
	if count == 0 {
		return nil, nil, false, reason
	}
	account := &e.aiActor.resident.freightAccount
	if backhaul && account.ReturnClerk != source.floor && account.ShuttleLegs == 0 {
		cost, priced := w.residentFreightFeatherCost(e, target)
		_, _, margin := w.residentFreightQuote(clerk, target)
		if !priced || !residentFreightFlightPays(count*margin, cost, residentFreightRoadSeconds(e.aiActor.resident)) {
			return nil, nil, false, "返程飞行收益不达标或未找到羽毛报价"
		}
	}
	// Check the source entrance before spending a slot or buying feathers,
	// even when the resident is still walking back to the village.
	// Morning lasts longer than the entire pickup window.
	if warp, ok := w.freightEntrance(source); e.floor != source.floor && ok && warp.Period == "M" && w.warpClosedReason(warp) != "" {
		deadline := w.now().Add(residentFreightPickupWindow)
		if run := e.aiActor.resident.script; run != nil && run.pendingFreightPickup(e) {
			deadline = run.entryAt.Add(residentFreightPickupWindow)
		}
		if lsSection(saHourAt(deadline.Add(-time.Nanosecond))) != 1 {
			return nil, nil, false, "揽货时限内货站不会开门"
		}
	}
	return source, target, backhaul, ""
}

func (w *World) residentWorkRoute(e *entity, compare bool) (source, target *residentFreightStop, backhaul bool) {
	source, target, backhaul, _ = w.residentPickupRoute(e, compare)
	return
}

// A funded order predating the elimination must still be allowed to
// consume its earmarked stake and repay the lender. Never grant new credit.
func (r *aiResident) pendingFreightRetirement() bool {
	return r.livelihood != nil && r.livelihood.Reincarnate != nil && r.credit.FreightStake == 0
}

func (w *World) residentPickupRoute(e *entity, compare bool) (source, target *residentFreightStop, backhaul bool, reason string) {
	r := e.aiActor.resident
	if r.pendingFreightRetirement() {
		return nil, nil, false, "等待投胎，先结清已有货物"
	}
	if r.freightAccount.LongRoute {
		return nil, nil, false, "正在执行其他货运路线"
	}
	source, target = &fishingFreight, &samugirFreight
	if r.circuit.villageFloor == samugirCircuit.villageFloor {
		source, target = target, source
	}
	budget := w.residentDiscretionaryGold(e)
	merchant := r.disposition.Style == "经商"
	shuttle := r.freightAccount.ShuttleLegs > 0
	backhaul = e.floor == target.floor &&
		(shuttle || r.freightAccount.ReturnClerk == target.floor || w.residentFreightFeatherSlot(e, source) >= 0)
	if backhaul {
		source, target = target, source
	}
	door := source.circuit.returnVillage[0]
	atSource := e.floor == source.circuit.villageFloor || e.floor == source.floor ||
		e.floor == fishingOutskirts && max(abs(e.x-door.x), abs(e.y-door.y)) <= 18
	// Unplanned rescue errands retain their cash ceiling. A scored job can
	// compete even before the resident is short on treatment money.
	switch {
	case r.returning:
		return nil, nil, false, "正在返村补给"
	case !atSource:
		return nil, nil, false, "当前位置接不上揽货路线"
	case !backhaul && residentIsNewcomer(e):
		return nil, nil, false, "新手暂不出村揽货"
	case !backhaul && !shuttle && w.now().Before(r.nextFreight):
		return nil, nil, false, "上次货运结束后仍在休息"
	case !backhaul && !shuttle && !compare && budget >= 900 && (!merchant || budget >= 10000):
		return nil, nil, false, "周转金充足，暂不临时揽货"
	case e.party != nil:
		return nil, nil, false, "组队中，暂不揽货"
	case residentFullBag(e):
		return nil, nil, false, "背包没有空位"
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 {
		return nil, nil, false, "体力不足，先治疗"
	}
	if !w.residentFreightHasCapacity(e) {
		return nil, nil, false, residentFreightFull
	}
	return source, target, backhaul, ""
}

func (w *World) residentWorkStep(e *entity) bool {
	return w.stepResidentFreightWork(e, e.aiActor.resident.intent.Goal == "freight")
}

func (w *World) stepResidentFreightWork(e *entity, compare bool) bool {
	acted, _ := w.tryResidentFreightPickup(e, compare)
	return acted
}

func (w *World) tryResidentFreightPickup(e *entity, compare bool) (bool, string) {
	source, target, backhaul, reason := w.residentPickupOffer(e, compare)
	if source == nil {
		return false, reason
	}
	if !backhaul && e.floor == source.circuit.villageFloor && e.aiActor.resident.freightAccount.ShuttleLegs == 0 {
		if w.startResidentFreightShuttle(e, source, target) || w.buyResidentFreightFeather(e, source, target) {
			return true, ""
		}
	}
	e.aiActor.goal = "送货"
	markResidentActivity(e, activityDelivery)
	if backhaul {
		e.aiActor.goal = "揽货返程"
	}
	if !w.residentFreight(e, target, -1) {
		return false, "无法抵达揽货柜台"
	}
	return true, ""
}

func (w *World) residentFreight(e *entity, target *residentFreightStop, slot int) bool {
	source := &samugirFreight
	if target == source {
		source = &fishingFreight
	}
	return w.residentFreightBetween(e, source, target, slot, true)
}

// Do not repeatedly cross a closed doorway or buy another load.
func (w *World) nearFreightDoor(e *entity, stop *residentFreightStop) (data.Warp, bool) {
	if e.floor != stop.circuit.villageFloor || max(abs(e.x-stop.in.x), abs(e.y-stop.in.y)) > 1 {
		return data.Warp{}, false
	}
	return w.freightEntrance(stop)
}

func (w *World) freightEntrance(stop *residentFreightStop) (data.Warp, bool) {
	warp, ok := w.game.WarpAt(stop.circuit.villageFloor, stop.in.x, stop.in.y)
	return warp, ok && warp.ToFloor == stop.floor
}

func (w *World) waitFreightDoor(e *entity, stop *residentFreightStop) bool {
	warp, ok := w.nearFreightDoor(e, stop)
	if !ok {
		return false
	}
	if why := w.warpClosedReason(warp); why != "" {
		e.aiActor.goal = "送货 · " + why
		if run := e.aiActor.resident.script; run != nil && residentFreightProgram(run.entryID) {
			run.stagnant = 0
		}
		return true
	}
	return false
}

func (w *World) residentFreightBetween(e *entity, source, target *residentFreightStop, slot int, overland bool) bool {
	canLoad := false
	if slot < 0 && e.char.Gold > w.residentCashReserve(e) && !residentFullBag(e) {
		if clerk := w.freightClerk(source); clerk != nil {
			_, count := w.residentFreightOffer(e, clerk, target)
			canLoad = count > 0
		}
	}
	if slot < 0 {
		if e.floor == source.circuit.villageFloor {
			if !canLoad && !overland {
				return false
			}
			goal := source.circuit.leaveVillage[0]
			if canLoad {
				if w.waitFreightDoor(e, source) {
					return true
				}
				goal = source.in
			}
			w.walkAIResident(e, goal)
			return true
		}
		if e.floor == source.floor {
			if !canLoad || !w.residentFreightTrade(e, source, target, slot) {
				w.leaveResidentFreight(e, source)
			}
			return true
		}
	} else if e.floor == source.floor {
		w.leaveResidentFreight(e, source)
		return true
	} else if e.floor == source.circuit.villageFloor {
		if w.useResidentFreightFeather(e, source, target) {
			return true
		}
		if !overland {
			return false
		}
		w.walkAIResident(e, source.circuit.leaveVillage[0])
		return true
	}
	switch e.floor {
	case fishingOutskirts:
		if !overland {
			return false
		}
		if slot < 0 && canLoad {
			source := samugirCircuit.returnVillage[0]
			if target == &samugirFreight {
				source = fishingCircuit.returnVillage[0]
			}
			if max(abs(e.x-source.x), abs(e.y-source.y)) <= 18 {
				w.walkAIResident(e, source)
				return true
			}
		}
		e.aiActor.goal = "送货"
		markResidentActivity(e, activityDelivery)
		w.walkResidentFreightRoad(e, target)
		return true
	case target.circuit.villageFloor:
		if slot >= 0 && w.restockResidentShuttleFeather(e, target) {
			return true
		}
		if w.waitFreightDoor(e, target) {
			return true
		}
		w.walkAIResident(e, target.in)
		return true
	case target.floor:
		if slot < 0 {
			w.walkAIResident(e, target.out)
		} else {
			w.residentFreightTrade(e, target, target, slot)
		}
		return true
	}
	return false
}

func (w *World) walkResidentFreightRoad(e *entity, target *residentFreightStop) {
	route := freightToFishing
	if target == &samugirFreight {
		route = freightToSamugir
	}
	r := e.aiActor.resident
	if r.deliveryStep == 0 {
		r.deliveryStep = nearestResidentWaypoint(route, e.x, e.y) + 1
	}
	goal := route[r.deliveryStep-1]
	if goal.exitFloor == 0 && goal.reached(e.x, e.y) {
		r.deliveryStep++
		goal = route[r.deliveryStep-1]
	}
	w.walkAIResident(e, goal)
	if e.floor != fishingOutskirts {
		r.deliveryStep = 0
	}
}

func (w *World) startResidentFreightWalkHome(e *entity) bool {
	r := e.aiActor.resident
	if e.floor == r.circuit.villageFloor || (e.floor != fishingVillage && e.floor != samugirCircuit.villageFloor) ||
		e.party != nil || residentHasFreight(e) || !w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.DropAtLogout }) {
		return false
	}
	r.freightWalkHome, r.deliveryStep = true, 0
	r.intent, r.nextIntent = residentIntent{}, time.Time{}
	w.recordAIProfile(e.aiActor, "路线恢复", "任务道具限制回记录点，沿原生货运公路步行回本村")
	w.saveAIActor(e)
	return w.stepResidentFreightWalkHome(e)
}

func (w *World) stepResidentFreightWalkHome(e *entity) bool {
	r := e.aiActor.resident
	target, source := &fishingFreight, &samugirFreight
	if r.circuit.villageFloor == samugirCircuit.villageFloor {
		target, source = source, target
	}
	e.aiActor.goal = "沿货运公路步行回本村"
	switch e.floor {
	case source.circuit.villageFloor:
		w.walkAIResident(e, source.circuit.leaveVillage[0])
	case fishingOutskirts:
		w.walkResidentFreightRoad(e, target)
	default:
		r.freightWalkHome, r.deliveryStep = false, 0
		w.saveAIActor(e)
		return false
	}
	if e.floor == target.circuit.villageFloor {
		r.freightWalkHome = false
		w.recordAIProfile(e.aiActor, "路线恢复", "沿货运公路抵达本村，保留任务物品")
		w.saveAIActor(e)
	}
	return true
}

func (w *World) leaveResidentFreight(e *entity, stop *residentFreightStop) {
	r := e.aiActor.resident
	exit := stop.out
	if !exit.reached(e.x, e.y) && (r.destination != exit || len(r.path) == 0) &&
		len(w.aiResidentPath(e, exit)) == 0 && !w.now().Before(r.nextTravel) {
		for _, other := range w.warpTiles(e.floor, stop.circuit.villageFloor) {
			if other != exit && (other.reached(e.x, e.y) || len(w.aiResidentPath(e, other)) > 0) {
				w.walkAIResident(e, other)
				return
			}
		}
		r.nextTravel = w.now().Add(30 * time.Second)
		if w.returnHome(e) {
			w.recordResidentTravel(e, "柜台旁走不通，使用返回记录点")
			return
		}
	}
	w.walkAIResident(e, exit)
}

func (w *World) residentFreightTrade(e *entity, stop, destination *residentFreightStop, slot int) bool {
	n := w.freightClerk(stop)
	if n == nil {
		return false
	}
	goal := residentCounter(n)
	if !goal.reached(e.x, e.y) {
		w.walkAIResident(e, goal)
		return true
	}
	w.face(e, n)
	before := e.char.Gold
	if slot >= 0 {
		count := 0
		for i := slot; i < data.ItemSlots; i++ {
			if it := e.inv[i]; it != nil && it.ID == stop.cargo {
				qty := it.count()
				if w.applyShopSale(e, n, fmt.Sprintf("%d|%d", i, qty)) {
					count += qty
				}
			}
		}
		if count > 0 {
			r, now := e.aiActor.resident, w.now()
			if r.credit.Purpose == residentFreightCreditPurpose && r.credit.FreightStake == 0 {
				r.credit.Used = true
			}
			text := fmt.Sprintf("在%s交付%d件行李，收到%d石币", w.game.Floors[stop.circuit.villageFloor].Name, count, e.char.Gold-before)
			w.recordAIProfile(e.aiActor, "交货", text)
			w.sysMsg(e, "经济："+text, colorWhite)
			if w.countItem(e, stop.cargo) == 0 {
				account := &r.freightAccount
				if account.ShuttleLegs > 0 {
					account.ShuttleLegs--
				}
				if account.LongRoute && account.ShuttleLegs == 0 && stop == &jiajiaShuttleHome {
					account.LongRoute, account.LongRouteUnits = false, 0
					r.nextFreight = now.Add(10 * time.Minute)
				} else if !account.LongRoute && stop.circuit.villageFloor != r.circuit.villageFloor {
					account.ReturnClerk = stop.floor
				} else if account.ShuttleLegs == 0 {
					r.nextFreight = now.Add(10 * time.Minute)
				}
			}
			// Save the receipt, depleted cargo, return leg and repayment
			// eligibility together, even when the order spans multiple slots.
			w.itemsChanged(e)
			return true
		}
		return false
	}
	index, count := w.residentFreightOffer(e, n, destination)
	if count == 0 {
		return false
	}
	credit := &e.aiActor.resident.credit
	stake := credit.FreightStake
	credit.FreightStake = 0
	good := w.npcShopGoods(n)[index]
	if w.shopBuyUnits(e, n, good, count, good.price, true) {
		account := &e.aiActor.resident.freightAccount
		*account = residentFreightAccount{
			Cargo: good.def.ID, Units: count, Deposit: before - e.char.Gold, Started: w.now().UnixNano(),
			ShuttleLegs: account.ShuttleLegs, StartFlight: account.StartFlight, LongRoute: account.LongRoute,
			LongRouteUnits: account.LongRouteUnits,
		}
		text := fmt.Sprintf("往%s运送%d件行李，实付保证金%d石币，保留诊费周转金%d", w.game.Floors[destination.circuit.villageFloor].Name, count, before-e.char.Gold, w.residentCashReserve(e))
		w.recordAIProfile(e.aiActor, "揽货", text)
		w.sysMsg(e, "经济："+text, colorWhite)
		w.itemsChanged(e)
		return true
	}
	credit.FreightStake = stake
	return false
}

func (w *World) residentFreightOffer(e *entity, clerk *entity, destination *residentFreightStop) (index, count int) {
	index, count, _ = w.residentFreightLoad(e, clerk, destination)
	return
}

func (w *World) residentFreightLoad(e *entity, clerk *entity, destination *residentFreightStop) (index, count int, reason string) {
	if e.aiActor.resident.pendingFreightRetirement() {
		return 0, 0, "等待投胎，先结清已有货物"
	}
	i, good, margin := w.residentFreightQuote(clerk, destination)
	if margin <= 0 {
		if clerk == nil || w.freightClerk(destination) == nil {
			return 0, 0, "揽货或交货柜台暂不可用"
		}
		return 0, 0, "没有可获利的对应货单"
	}
	room := max(0, maxGold(e.char.Trans)-1-e.char.Gold)
	budget := w.residentDiscretionaryGold(e)
	if stake := e.aiActor.resident.credit.FreightStake; stake > 0 {
		budget = min(stake, max(0, e.char.Gold-w.residentCashReserve(e)))
	}
	slots := w.freeBagSlots(e)
	if account := e.aiActor.resident.freightAccount; account.LongRoute && account.LongRouteUnits > 0 {
		slots = min(slots, account.LongRouteUnits)
	} else if account.ShuttleLegs > 0 && account.StartFlight && w.residentFreightFeatherSlot(e, destination) < 0 {
		// Short shuttles size each load at the counter. A stack stays in
		// the bag after takeoff, so reserve space for the local restock.
		slot := residentFreightFeatherItemSlot(e, residentFreightFeatherID(destination, true))
		if slot >= 0 && e.inv[slot].count() > 1 {
			slots--
		}
	}
	switch {
	case slots <= 0:
		return i, 0, "背包没有空位"
	case budget < good.price:
		return i, 0, "可用保证金不足"
	case room < margin:
		return i, 0, "持币接近上限，无法收取运费"
	}
	return i, min(slots, budget/good.price, room/margin), ""
}

func (w *World) residentFreightQuote(clerk *entity, destination *residentFreightStop) (int, shopGood, int) {
	buyer := w.freightClerk(destination)
	if clerk == nil || buyer == nil {
		return 0, shopGood{}, 0
	}
	for i, good := range w.npcShopGoods(clerk) {
		if good.def.ID != destination.cargo || good.price <= 0 {
			continue
		}
		price, accepts := w.npcSellPrice(buyer, good.def)
		if accepts && price > good.price {
			return i, good, price - good.price
		}
		break
	}
	return 0, shopGood{}, 0
}

func (w *World) residentFreightFeatherSlot(e *entity, target *residentFreightStop) int {
	return residentFreightFeatherItemSlot(e, residentFreightFeatherID(target, false))
}

func residentFreightFeatherItemSlot(e *entity, id int) int {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if e.inv[slot] != nil && e.inv[slot].ID == id {
			return slot
		}
	}
	return -1
}

func (w *World) residentFreightFeatherCost(e *entity, target *residentFreightStop) (int, bool) {
	if w.residentFreightFeatherSlot(e, target) < 0 {
		return 0, false
	}
	good, ok := w.residentFreightFeatherGood(target.circuit.villageFloor, residentFreightFeatherID(target, false))
	return good.price, ok
}

func (w *World) residentFreightReturnQuote(e *entity, home, abroad *residentFreightStop) (*entity, int, int) {
	r := e.aiActor.resident
	if w.automaticWarpBlocked(e) || r.credit.FreightStake > 0 || w.residentFreightFeatherSlot(e, home) >= 0 {
		return nil, 0, 0
	}
	_, back, backMargin := w.residentFreightQuote(w.freightClerk(abroad), home)
	_, out, outMargin := w.residentFreightQuote(w.freightClerk(home), abroad)
	if backMargin <= 0 || outMargin <= 0 {
		return nil, 0, 0
	}
	for _, shop := range w.floors[e.floor] {
		if shop.npc == nil || shop.npc.Source != "genout/shop_nuke1.create" || shop.hidden() {
			continue
		}
		goods := w.npcShopGoods(shop)
		id := 13060 + home.circuit.villageFloor/1000
		if len(goods) == 0 || goods[0].def.ID != id {
			continue
		}
		feather := goods[0]
		budget, slots := w.residentDiscretionaryGold(e), w.freeBagSlots(e)
		if budget <= feather.price || slots <= 1 {
			return nil, 0, 0
		}
		headroom := max(0, maxGold(e.char.Trans)-1-e.char.Gold)
		afterFee := budget - feather.price
		outUnits := min(slots-1, afterFee/out.price, (headroom+feather.price)/outMargin)
		backUnits := min(slots-1, (afterFee+outUnits*outMargin)/back.price, (headroom+feather.price-outUnits*outMargin)/backMargin)
		road := residentFreightRoadSeconds(r)
		walkOutUnits := min(slots, budget/out.price, headroom/outMargin)
		walkBackUnits := min(slots, (budget+walkOutUnits*outMargin)/back.price, (headroom-walkOutUnits*outMargin)/backMargin)
		flyProfit := outUnits*outMargin + backUnits*backMargin - feather.price
		walkProfit := walkOutUnits*outMargin + walkBackUnits*backMargin
		if outUnits <= 0 || !residentFreightFlightPays(backUnits*backMargin, feather.price, road) ||
			flyProfit*(2*road) <= walkProfit*(road+residentFreightFlightSeconds) {
			return nil, 0, 0
		}
		return shop, flyProfit, road + residentFreightFlightSeconds
	}
	return nil, 0, 0
}

func (w *World) buyResidentFreightFeather(e *entity, home, abroad *residentFreightStop) bool {
	shop, _, _ := w.residentFreightReturnQuote(e, home, abroad)
	if shop == nil {
		return false
	}
	goal := residentCounter(shop)
	if !goal.reached(e.x, e.y) {
		if (e.aiActor.resident.destination != goal || len(e.aiActor.resident.path) == 0) && len(w.aiResidentPath(e, goal)) == 0 {
			return false
		}
		e.aiActor.goal = "为返程运货买羽毛"
		w.walkAIResident(e, goal)
		return true
	}
	price := w.npcShopGoods(shop)[0].price
	w.face(e, shop)
	if w.shopBuy(e, shop, "1|1") {
		w.recordResidentTravel(e, fmt.Sprintf("花%d石币买本村羽毛，留给返程货运", price))
		return true
	}
	return false
}

func (w *World) residentFreightFlightOffer(e *entity, source, target *residentFreightStop) (slot, cost int, startFlight bool) {
	if w.automaticWarpBlocked(e) {
		return -1, 0, false
	}
	account := &e.aiActor.resident.freightAccount
	slot = w.residentFreightFeatherSlot(e, target)
	cost, priced := w.residentFreightFeatherCost(e, target)
	startFlight = account.ShuttleLegs > 0 && account.StartFlight && slot < 0
	if startFlight {
		id := residentFreightFeatherID(target, true)
		slot = residentFreightFeatherItemSlot(e, id)
		good, ok := w.residentFreightFeatherGood(source.circuit.villageFloor, id)
		cost, priced = good.price, ok
	}
	if slot < 0 || !priced {
		return -1, 0, false
	}
	def := w.itemDef(e.inv[slot])
	if def == nil || def.UseFunc != "ITEM_useWarp" {
		return -1, 0, false
	}
	args := strings.Fields(def.Argument)
	destination := target.circuit.villageFloor
	floor := w.game.Floors[destination]
	if len(args) < 4 || data.Atoi(args[1]) != destination || floor == nil ||
		!floor.In(data.Atoi(args[2]), data.Atoi(args[3])) {
		return -1, 0, false
	}
	return slot, cost, startFlight
}

func (w *World) useResidentFreightFeather(e *entity, source, target *residentFreightStop) bool {
	if e.party != nil || e.busy() {
		return false
	}
	slot, cost, startFlight := w.residentFreightFlightOffer(e, source, target)
	if slot < 0 {
		return false
	}
	account := &e.aiActor.resident.freightAccount
	_, _, margin := w.residentFreightQuote(w.freightClerk(source), target)
	def := w.itemDef(e.inv[slot])
	road := residentFreightRoadSeconds(e.aiActor.resident)
	if account.LongRoute {
		road = 0
	}
	if !startFlight && !residentFreightFlightPays(w.countItem(e, target.cargo)*margin, cost, road) {
		return false
	}
	previous := *account
	if account.Cargo == target.cargo {
		account.Travel += cost
	}
	account.StartFlight = false
	w.useWarp(e, slot, def)
	if e.floor != target.circuit.villageFloor {
		*account = previous
		return false
	}
	e.aiActor.resident.deliveryStep = 0
	w.recordResidentTravel(e, fmt.Sprintf("载货飞往目的村，按%d石币计飞行成本", cost))
	return true
}

// Some walkable tiles behind the counter are disconnected from the door.
// Reuse the saved square or a nearby free tile on the customer side in the
// same shop. If crowded, wait for the next admission tick instead of spawning
// behind the counter or returning home with freight.
func (w *World) resumeFreightShopResident(p *aiActorProfile) bool {
	c := p.char
	for _, stop := range []*residentFreightStop{&samugirFreight, &fishingFreight} {
		if c.Floor != stop.floor {
			continue
		}
		probe := &entity{floor: c.Floor, aiActor: p}
		exits := w.warpTiles(c.Floor, stop.circuit.villageFloor)
		try := func(x, y int) bool {
			if !w.aiWalkable(c.Floor, x, y) {
				return false
			}
			for _, door := range exits {
				if len(w.findAIResidentPath(probe, x, y, door, 0, false)) > 0 {
					return w.placeAIActor(p, c.Floor, x, y) != nil
				}
			}
			return false
		}
		for _, at := range [][2]int{{c.X, c.Y}, {stop.out.x, stop.out.y}} {
			for radius := 0; radius <= 3; radius++ {
				for dy := -radius; dy <= radius; dy++ {
					for dx := -radius; dx <= radius; dx++ {
						if max(abs(dx), abs(dy)) == radius && try(at[0]+dx, at[1]+dy) {
							return true
						}
					}
				}
			}
		}
		return true
	}
	return false
}
