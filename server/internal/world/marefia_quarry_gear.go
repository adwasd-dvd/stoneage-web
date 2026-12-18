package world

import "sa/server/internal/data"

const quarryArmour = 20739 // 拉佛之铠, verified with the recovery spirit intact

func cappedQuarryPet(e *entity) *Pet {
	if e.pets == nil || e.inv == nil {
		return nil
	}
	_, m, block := journeyPet(e)
	if block != "" || m == nil || m.EnemyID != 1479 || m.TempNo != transPetRebel || m.Level != 60 || m.LimitLevel != 60 {
		return nil
	}
	return m
}

// Fixed trainees cannot rank a pet bid until training needs support.
func (w *World) quarryGoalAllowed(e *entity) bool {
	return !w.fixedResidentLeveling(e) || w.residentTrainingSupportNeed(e) != nil
}

func (w *World) quarryAtHome(e *entity) bool {
	if !isResident(e) || e.floor == 5000 {
		return false
	}
	c := e.aiActor.resident.circuit
	return c != nil && (e.floor == c.homeFloor || e.floor == c.villageFloor) && cappedQuarryPet(e) != nil && w.quarryGoalAllowed(e)
}

func (w *World) quarryCustomer(e *entity) *Pet {
	if !w.quarryAtHome(e) || !w.residentAtExchangeCounter(e) || w.kelFlightBlocked(e) || !w.aiActors.expeditions {
		return nil
	}
	r := e.aiActor.resident
	if r.returning || r.defeats > 0 || r.sharedAssist != nil || e.assistTask != nil || w.residentTripCommitment(e) != "" {
		return nil
	}
	return w.quarryTraveller(e)
}

// A training shortcut is offered both in town and just outside the gate.
// Only the counter needs the resident to still be in town.
func (w *World) quarryTraveller(e *entity) *Pet {
	m := cappedQuarryPet(e)
	if m == nil {
		return nil
	}
	trip := fordTripFor(60)
	if !trip.allowed(e) || trip.ticket(w, e) < 0 || w.mmCaveGate() == nil || w.pickSceneryPet(e, 60, 31901, true).pet != m || !w.marefiaRouteReady(e, mmQuarryFull, 5000, 31901) {
		return nil
	}
	return m
}

// Like the final bow, prefer a verified piece only within an existing
// surplus decision. Recheck the actual departure on a private inventory.
func (w *World) marefiaQuarryArmour(e *entity, open []*residentExchangeOffer) *residentExchangeOffer {
	var want *residentExchangeOffer
	for _, o := range open {
		if o.item != nil && o.item.ID == quarryArmour {
			want = o
			break
		}
	}
	m := w.quarryCustomer(e)
	if want == nil || m == nil || w.petAt(e, e.pets.Battle) == m || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.quarryRisk(e) == 0 {
		return nil
	}
	ready := func(it *Item) bool {
		slot, _, _ := w.residentLootUpgrade(e, it)
		if slot < 0 {
			return false
		}
		at, inv := *e, *e.inv
		inv[slot], at.inv = it, &inv
		w.refreshEquipmentSuit(&at)
		hp, mp := w.maxHPMP(&at)
		return w.fordRecoveryReady(&at, fordTripFor(60), hp, mp)
	}
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && ready(it) {
			return nil
		}
	}
	if ready(residentEquipmentQuote(want.item)) {
		return want
	}
	return nil
}

// Ordinary shopping can take a returning resident out of the village
// before the exchange counter is checked again.
func (w *World) stepQuarryExchange(e *entity) bool {
	r := e.aiActor.resident
	if !w.aiActors.adaptiveTraining || !w.quarryAtHome(e) || r.practicePet != nil || r.petChoiceRoom != nil || r.spendPending || r.spendRoom != nil || w.now().Before(r.nextBehaviorSpend) || r.netPoints() < residentSpendSurplus {
		return false
	}
	m := w.quarryCustomer(e)
	if m == nil {
		return false
	}

	// Preview the veteran first so a weak trainee does not force a
	// pet purchase. Change the active slot only for a feasible offer.
	at := e
	if w.petAt(e, e.pets.Battle) == m {
		v := w.fordVeteran(e, m)
		if v == nil || w.petLoyalty(e, v) < residentSafeBattleLoyalty {
			return false
		}
		for i, p := range e.pets.Pets {
			if p == v {
				at = residentWithBattlePet(e, i)
				break
			}
		}
	}
	risk := w.residentSpendRisk(at)
	if _, k := w.residentSpendTrigger(at); k != spendTriggerSurplus || risk.Trigger {
		return false
	}
	budget, _ := w.residentSpendBudgetFor(at, risk)
	for _, o := range w.residentPetCatalog().offers {
		if o.item != nil && o.item.ID == quarryArmour && w.residentSpendBlock(at, o, budget) == "" && w.marefiaQuarryArmour(at, []*residentExchangeOffer{o}) == o {
			if at != e {
				e.pets.Battle = at.pets.Battle
				w.petsChanged(e)
			}
			return w.stepResidentBehaviorSpend(e)
		}
	}
	return false
}

// Keep one usable ticket for the cap raise, including on the next
// training decision just outside the village. Ignore unusable copies.
func (w *World) reserveQuarryFeather(e *entity, slot int) bool {
	if e.inv[slot].ID != 13065 || !w.aiActors.adaptiveTraining || !w.aiActors.expeditions || !w.quarryGoalAllowed(e) || w.quarryTraveller(e) == nil || w.airportFeatherSlot(e) != slot {
		return false
	}
	after := afterPracticeFlight(e, slot, 5000, 45, 53)
	return w.airportFeatherSlot(&after) < 0
}

func (w *World) quarryTrainingUnsafe(e *entity) bool {
	if !w.aiActors.adaptiveTraining || !w.aiActors.expeditions || cappedQuarryPet(e) == nil || !w.quarryGoalAllowed(e) {
		return false
	}
	// giiru-sea can also be joined before or after paying the toll.
	switch e.floor {
	case fishingOutskirts, 31401, 40, 31301:
	default:
		if !w.beforeQuarry(e) {
			return false
		}
	}
	return w.quarryRisk(e) != 0
}
