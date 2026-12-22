package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"
)

// Leave legacy helpers and unsupervised town drops on their original limits.
const residentBagBufferSlots = 16

// A detour belongs to the current selection. Never restore a copy of an
// expired bid, a payment permission or a pointer to a pre-login script.
type residentBufferSelection struct {
	script, quest string
	trainee       *Pet
	pair          trainingPair
	practice      [PetSlots]*Pet
}

// The ranking array is shared, so comparing just its address cannot detect
// an in-place reselection by the assistant between two counter steps.
func bufferSelection(intent residentIntent) residentBufferSelection {
	b := residentSelectedBid(intent)
	return residentBufferSelection{b.Script, b.Quest, b.trainee, b.trainingPets, b.practiceGoals}
}

func (w *World) residentBufferCommitted(e *entity) bool {
	r := e.aiActor.resident
	b := residentSelectedBid(r.intent)
	return w.residentWorkResumePending(e) || r.earnGoal != nil && w.now().Before(r.earnGoal.Until) ||
		r.intent.heroFallback != nil || r.intent.heroSlotWait != nil || r.gateFare != nil ||
		b.fundedDispatch != nil || b.freightProof != nil || b.transfer != nil || b.practiceFeather != nil ||
		b.fareSale || b.freightFiller != nil || b.shinzoStorage != nil || b.marefiaLeg != ""
}

type residentBagTrip struct {
	selection             residentBufferSelection
	intent                residentIntent
	until                 time.Time
	free, target, reserve int
	script                string
	leaving, afterPets    bool
}

func (w *World) canSortResidentBag(e *entity) bool {
	if !dispositionReady(e) || e.aiActor.entity != e || !w.aiActors.adaptiveTraining ||
		w.residentLedgerMode() != residentLedgerOn || w.residentTripCommitment(e) != "" {
		return false
	}
	r := e.aiActor.resident
	return !w.residentBufferCommitted(e) && r.petBuffer == nil && r.trio == nil && r.intent.heroDeparture == nil && r.intent.heroFeather == nil && r.intent.genou == nil && !r.returning && r.trainingRoute == nil && r.training.gateTransport.floor == 0 &&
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
		if d == nil || !plainPoolItem(it, d) || residentReservesQuestItem(e, it.ID) {
			continue
		}
		keep := 1
		switch it.ID {
		case 21670, 21738, 21729, 21701, 21702, 21699, 20240, 1740, 2422:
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
	if best < 0 {
		// Reuse the departure planner's duplicate whitelist and its higher
		// reserve for common field supplies.
		if slot := w.stockSpare(e, nil, nil); slot >= 0 && !residentReservesQuestItem(e, e.inv[slot].ID) && !w.residentMaterialNeeded(e, w.itemDef(e.inv[slot])) {
			return slot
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
	if clerk == nil || poolCost(clerk.npc.Arg) > w.residentDiscretionaryGold(e)-e.aiActor.resident.bagBuffer.reserve {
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
		e.aiActor.resident.bagBuffer.leaving = true
		return true
	}
	w.recordAIProfile(e.aiActor, "道具寄放店", e.aiActor.goal)
	w.saveAIActor(e)
	return true
}

// A selected script may borrow the organizer only while blocked on
// space. The original bid stays in place and goes through ordinary dispatch.
func (w *World) newResidentBagTrip(e *entity, free int) *residentBagTrip {
	r, now := e.aiActor.resident, w.now()
	t := &residentBagTrip{intent: r.intent, selection: bufferSelection(r.intent), until: now.Add(3 * time.Minute), free: free, target: residentBagBufferSlots}
	if now.Before(r.intent.Until) && r.intent.Goal != "" {
		if r.intent.Until.Before(t.until) {
			t.until = r.intent.Until
		}
		b := residentSelectedBid(r.intent)
		if b.Goal == "script" {
			p := w.aiActors.scripts[b.Script]
			if p == nil || !p.Starts(e.floor) || w.residentWorkBlocked(e, b) {
				return nil
			}
			req := departureRequirements(e, p)
			t.target, t.script, t.reserve = max(2, req.FreeBag), p.ID, req.Gold+max(0, req.FreePetSlots-e.pets.freeCount())*petPoolCost(e)
			for _, sf := range w.scriptShortfalls(e, p) {
				if sf.Kind != shortfallBag && sf.Kind != shortfallPetSlot {
					return nil
				}
			}
		} else if b.Goal != "train" && !r.training.gateLayover {
			return nil
		}
	} else if !r.training.gateLayover {
		return nil
	}
	if free >= t.target {
		return nil
	}
	return t
}

// A pending freight stake or a recorded workflow cannot fund an errand.
// At a blocked gate we may still free space in place, without spending,
// moving to another map, disposing of contract items or resetting the goal.
func (w *World) tidyResidentGateInPlace(e *entity) bool {
	r := e.aiActor.resident
	if !r.training.gateLayover || w.freeBagSlots(e) >= residentBagBufferSlots || w.residentLedgerMode() != residentLedgerOn ||
		e.floor != r.circuit.villageFloor || !dispositionReady(e) || e.aiActor.entity != e || r.intent.Goal != "train" ||
		r.returning || r.practicePet != nil || r.abuPracticePet != nil || r.trainingRoute != nil || r.trio != nil || w.belowEncounterHP(e, 50) ||
		r.training.gateTransport.floor != 0 || r.decision.pending != nil || w.residentBufferCommitted(e) {
		return false
	}
	// Actual cargo and a walk home stay entirely with the carrier. A
	// retained stake alone must not prevent a non-spending consolidation.
	if r.freightWalkHome || r.credit.FreightStake <= 0 && len(r.assistWorkflow.legs) == 0 {
		return false
	}
	if w.stackResidentPiles(e, residentBagBufferSlots, 0) {
		return true
	}
	if step, ok := w.planResidentDisposition(e, residentBagBufferSlots); ok && step.offer.shop == nil && step.peer == nil && !step.sidestep {
		return w.recordResidentJunkDrop(e, []int{step.offer.slot}, "腾出出发空位，丢弃卖不掉的多余%s")
	}
	return false
}

// The counter may have opened the last two pet slots instead. Let the
// same route revalidate and walk back before incidental town purchases.
func (w *World) resumeAfterPetStorage(e *entity, t *residentPetBufferTrip) bool {
	r := e.aiActor.resident
	if t.leaving || !w.now().Before(t.until) || r.intent != t.intent || bufferSelection(r.intent) != t.selection || r.intent.Goal != "script" || e.floor != r.circuit.villageFloor {
		return false
	}
	b := residentSelectedBid(r.intent)
	p := w.aiActors.scripts[b.Script]
	if p == nil || p.Requirements().FreePetSlots == 0 || len(w.scriptShortfalls(e, p)) != 0 || w.residentWorkBlocked(e, b) {
		return false
	}
	r.bagBuffer = &residentBagTrip{intent: r.intent, selection: bufferSelection(r.intent), until: t.until, afterPets: true, target: max(2, p.Requirements().FreeBag), script: b.Script}
	return w.stepResidentBagBuffer(e)
}

func (w *World) stepResidentBagBuffer(e *entity) bool {
	r := e.aiActor.resident
	now := w.now()
	trip := r.bagBuffer
	if trip == nil && (r.circuit == nil || e.floor != r.circuit.villageFloor || now.Before(r.bagRetry)) {
		return false
	}
	if !w.canSortResidentBag(e) {
		r.bagBuffer = nil
		return trip == nil && w.tidyResidentGateInPlace(e)
	}
	c := r.circuit
	free := w.freeBagSlots(e)
	if trip == nil {
		trip = w.newResidentBagTrip(e, free)
		if trip == nil {
			return false
		}

		r.bagBuffer = trip
	}
	if !now.Before(trip.until) || r.intent != trip.intent || bufferSelection(r.intent) != trip.selection {
		trip.leaving = true
	}
	if !trip.afterPets && !trip.leaving && free < trip.target {
		if w.stackResidentPiles(e, trip.target, 0) || w.stepResidentDisposition(e, trip.target) || w.storeResidentBuffer(e) || w.discardBlockedMaterial(e) {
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
	// Keep the approach bound while returning to a script entrance.
	// prepareAIResident may otherwise replace that walk with routine supplies.
	if trip.script != "" && !trip.leaving && e.floor == c.villageFloor && free >= trip.target {
		b := residentSelectedBid(r.intent)
		p := w.aiActors.scripts[trip.script]
		if b.Script == trip.script && p != nil && len(w.scriptShortfalls(e, p)) == 0 && !w.residentWorkBlocked(e, b) {
			if start, ok := w.residentScriptStart(e, p); ok && !start.reached(e.x, e.y) {
				e.aiActor.goal = "整理完背包，返回原脚本入口"
				w.walkAIResident(e, start)
				return true
			}
		}
	}
	r.bagBuffer = nil
	r.bagRetry = now.Add(3 * time.Minute)
	if e.floor != c.villageFloor || !trip.afterPets && free <= trip.free {
		return false
	}
	if !trip.afterPets {
		w.recordAIProfile(e.aiActor, "整理背包", fmt.Sprintf("空位 %d → %d，重新核对出发条件", trip.free, free))
	}
	if trip.script != "" {
		b := residentSelectedBid(r.intent)
		p := w.aiActors.scripts[trip.script]
		if !trip.leaving && now.Before(trip.until) && r.intent == trip.intent && b.Script == trip.script && p != nil && free >= trip.target && !w.residentWorkBlocked(e, b) {
			if len(w.scriptShortfalls(e, p)) == 0 {
				return w.runResidentScoredAction(e, b)
			}
			if p.Requirements().FreePetSlots > e.pets.freeCount() {
				return w.stepResidentPetBuffer(e)
			}
		}
		return false
	}
	if !trip.leaving && r.training.gateLayover && r.intent == trip.intent {
		r.training.gateProbe, r.training.gateRecheck = now, now
		// Offer the second buffer before the gate chooses a filler.
		return w.stepResidentPetBuffer(e) || w.stepResidentGateLayover(e)
	}
	return false
}

// The adult rite and MM routes already treat these ordinary hunting drops
// as replaceable. Only fall back to discarding an unmarketable duplicate
// after personal storage is unavailable; retain a whole plain stack.
func (w *World) discardBlockedMaterial(e *entity) bool {
	if e.floor != e.aiActor.resident.circuit.villageFloor {
		return false
	}
	seen := map[int]bool{}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || *it != (Item{ID: it.ID, Pile: it.Pile}) {
			continue
		}
		switch it.ID {
		case 21670, 21702, 21729, 21738:
		default:
			continue
		}
		d := w.itemDef(it)
		if d == nil || d.UseFunc != "" || d.Type != data.ItemOther || d.DropAtLogout || d.BlocksWalk || d.VanishDrop || w.residentProtectedItem(d) || residentReservesQuestItem(e, it.ID) || w.residentMaterialNeeded(e, d) || w.residentHomeJunkPrice(e, d) > 0 {
			continue
		}
		if !seen[it.ID] {
			seen[it.ID] = true
			continue
		}
		step, ok := w.residentDropPosition(e, i)
		if !ok {
			return false
		}
		if step.sidestep {
			w.walkAIResident(e, step.door)
			return true
		}
		return w.recordResidentJunkDrop(e, []int{i}, "保留同种材料，丢弃无法卖店或寄放的多余%s")
	}
	return false
}
