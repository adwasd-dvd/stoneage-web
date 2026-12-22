package world

import (
	"fmt"
	"sa/server/internal/data"
	"time"
)

// A detour belongs to the current selection. Never restore a copy of an
// expired bid, a payment permission or a pointer to a pre-login script.
type residentBagTrip struct {
	intent  residentIntent
	until   time.Time
	free    int
	leaving bool
}

func (w *World) canSortResidentBag(e *entity) bool {
	if !dispositionReady(e) || e.aiActor.entity != e || !w.aiActors.adaptiveTraining ||
		w.residentLedgerMode() != residentLedgerOn || w.residentTripCommitment(e) != "" {
		return false
	}
	r := e.aiActor.resident
	return !r.returning && r.trainingRoute == nil && r.training.gateTransport.floor == 0 &&
		r.gateForageUntil.IsZero() && r.packedForage == nil && r.practicePet == nil && r.abuPracticePet == nil &&
		r.shinkuSale == nil && !r.heroSaleExit && r.rescueStorage == nil && r.shinzoStorage == nil &&
		len(r.assistWorkflow.legs) == 0 && r.decision.pending == nil && !w.belowEncounterHP(e, 50)
}

// Only store plain surplus. In particular a quest reward, the last pass,
// return supplies or an ingredient reserved by another plan stay on hand.
func (w *World) residentBufferDeposit(e *entity) int {
	seen := map[int]int{}
	best, value := -1, -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || *it != (Item{ID: it.ID, Pile: it.Pile}) {
			continue
		}
		d := w.itemDef(it)
		if !plainPoolItem(it, d) || residentReservesQuestItem(e, it.ID) {
			continue
		}
		keep := 1
		switch it.ID {
		case 21729, 21701, 21702, 21699, 20240, 1740, 2422:
		case waterBreathHerb:
			keep = 2
		default:
			continue
		}
		seen[it.ID] += it.count()
		if seen[it.ID]-it.count() < keep || w.residentMaterialNeeded(e, d) {
			continue
		}
		if worth := d.Cost * it.count(); worth > value {
			best, value = i, worth
		}
	}
	return best
}

func (w *World) storeResidentBuffer(e *entity) bool {
	if e.aiActor.resident.circuit.villageFloor != fishingVillage || (e.floor != fishingVillage && e.floor != stockEntrance.exitFloor) {
		return false
	}
	pool := parsePool(e.char.Pool)
	if len(pool) >= itemPoolLimit(e) || poolString(pool) != e.char.Pool {
		return false
	}
	slot := w.residentBufferDeposit(e)
	if slot < 0 {
		return false
	}
	clerk, _ := w.stockCounter(e)
	if clerk == nil || poolCost(clerk.npc.Arg) > w.residentDiscretionaryGold(e) {
		return false
	}
	e.aiActor.goal = "寄放闲置物资，继续原计划"
	if e.floor == fishingVillage {
		w.walkAIResident(e, stockEntrance)
		return true
	}
	counter := residentCounter(clerk)
	if !counter.reached(e.x, e.y) {
		w.walkAIResident(e, counter)
		return true
	}
	w.face(e, clerk)
	if w.poolItem(e, clerk, slot, pool) != "" {
		return false
	}
	w.recordAIProfile(e.aiActor, "道具寄放店", e.aiActor.goal)
	w.saveAIActor(e)
	return true
}

func (w *World) stepResidentBagBuffer(e *entity) bool {
	r := e.aiActor.resident
	now := w.now()
	trip := r.bagBuffer
	if trip == nil && (r.circuit == nil || e.floor != r.circuit.villageFloor || now.Before(r.bagRetry) ||
		!r.training.gateLayover && (r.intent.Goal != "train" || !now.Before(r.intent.Until))) {
		return false
	}
	if !w.canSortResidentBag(e) {
		r.bagBuffer = nil
		return false
	}
	c := r.circuit
	free := w.freeBagSlots(e)
	if trip == nil {
		if free >= residentTownJunkFree {
			return false
		}
		trip = &residentBagTrip{intent: r.intent, until: now.Add(3 * time.Minute), free: free}
		r.bagBuffer = trip
	}
	if !now.Before(trip.until) || r.intent != trip.intent {
		trip.leaving = true
	}
	if !trip.leaving && free < residentTownJunkFree {
		if w.stackResidentMaterials(e) || w.stepResidentDisposition(e, residentTownJunkFree) || w.storeResidentBuffer(e) {
			return true
		}
	}
	if e.floor != c.villageFloor && now.Before(trip.until.Add(time.Minute)) {
		var exit aiWaypoint
		switch e.floor {
		case c.marketFloor:
			exit = c.leaveMarket[r.doorOffset]
		case c.gearShopFloor:
			exit = c.leaveGearShop
		case c.accessoryShopFloor:
			exit = c.leaveAccessoryShop
		case stockEntrance.exitFloor:
			exit = stockExit
		}
		if exit.exitFloor == c.villageFloor {
			e.aiActor.goal = "整理完背包，回村复查原计划"
			w.walkAIResident(e, exit)
			return true
		}
	}
	r.bagBuffer = nil
	r.bagRetry = now.Add(3 * time.Minute)
	if e.floor != c.villageFloor || free <= trip.free {
		return false
	}
	w.recordAIProfile(e.aiActor, "整理背包", fmt.Sprintf("空位 %d → %d，重新核对出发条件", trip.free, free))
	if r.training.gateLayover && r.intent == trip.intent {
		r.training.gateProbe, r.training.gateRecheck = now, now
		return w.stepResidentGateLayover(e)
	}
	return false
}
