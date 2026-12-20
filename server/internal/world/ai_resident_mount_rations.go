package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/data"
)

// The Danna replay used ten field heals in one level. Carry a small
// margin, still leaving space for loot and the next task.
const campDoses = 12

// Check the actual departure again at the clinic or market. Ignore only
// the supply trip itself. A different candidate needs a new order.
func (w *World) campSupplyPet(e *entity, forSale bool) *Pet {
	if !isResident(e) || w.aiActors == nil || !w.aiActors.adaptiveTraining || e.pets == nil {
		return nil
	}
	r := e.aiActor.resident
	if r.circuit == nil || r.circuit.villageFloor != fishingVillage || r.scriptCheckpoint != nil || r.prepTrip != nil || r.returning && !forSale || r.script != nil ||
		e.floor != fishingVillage && e.floor != r.circuit.marketFloor && e.floor != r.circuit.clinicFloor {
		return nil
	}
	probe, p, copyR := *e, *e.aiActor, *r
	probe.floor, probe.aiActor, p.resident = fishingVillage, &p, &copyR
	// The market visit is part of coming home. Preview the next departure
	// without changing the real return state or authorizing a purchase.
	if forSale {
		copyR.returning = false
	} else if e.floor == r.circuit.clinicFloor && r.sharedAssist != nil && r.sharedAssist.task == e.assistTask && r.sharedAssist.care == careSupply {
		if r.intent.Goal != "pet" {
			return nil
		}
		probe.assistTask, copyR.sharedAssist = nil, nil
	}
	slot := w.residentBabyForPractice(&probe)
	if _, ok := w.residentMountCamp(&probe, slot); !ok {
		return nil
	}
	return w.petAt(e, slot)
}

func (w *World) campSupplyOffer(e *entity, pet *Pet) residentSupplyPurchase {
	return w.campSupplyReserve(e, pet, 8)
}

func (w *World) campSupplyReserve(e *entity, pet *Pet, keepFree int) residentSupplyPurchase {
	var best residentSupplyPurchase
	budget, free := w.residentDiscretionaryGold(e)/8, w.freeBagSlots(e)-keepFree
	if pet == nil || budget <= 0 || free <= 0 {
		return best
	}
	dose, need, _ := w.campRationStock(e, pet)
	if need <= 0 {
		return best
	}
	strength := 0
	for _, n := range w.floors[fishingCircuit.clinicFloor] {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) {
			continue
		}
		for _, o := range w.npcShopGoods(n) {
			d := o.def
			if d.ID != 1500 && d.ID != 1501 || !isBattleRecovery(d) || d.Field == 1 || d.DropAtLogout || o.price <= 0 || o.fame > 0 || e.char.Trans == 0 && e.char.Level < d.Level {
				continue
			}
			amount := min(dose, argNum(d.Argument, "体", 0))
			if amount <= strength || o.price > budget {
				continue
			}
			count := min(campDoses, free, budget/o.price, (need+amount-1)/amount)
			best, strength = residentSupplyPurchase{n, o, count}, amount
		}
	}
	return best
}

func (w *World) startMountCampSupply(e *entity, pet *Pet) bool {
	r := e.aiActor.resident
	if !r.canStartSupply(w.now()) || w.now().Before(r.nextCampSupply) || r.scriptCheckpoint != nil || r.prepTrip != nil {
		return false
	}
	o := w.campSupplyOffer(e, pet)
	if o.shop == nil {
		return false
	}
	line := supplyLine{category: supplyCamp, campPet: pet, shop: o.shop, good: o.good, count: o.count}
	if !w.holdResidentSupply(e, []supplyLine{line}, fmt.Sprintf("带练%s前补充耐久力回复药", pet.displayName()), nil, nil) {
		return false
	}
	r.nextCampSupply = w.now().Add(10 * time.Minute)
	return true
}

// Reserve the strongest usable cuts first. Weak drops can still be sold.
// A field dose is limited by the trainee's typical deficit. Medicines
// already carried reduce the need before reserving any meat.
func (w *World) campRationStock(e *entity, pet *Pet) (dose, need int, keep [data.ItemSlots]int) {
	dose = min(200, (w.petMaxHP(pet)+2)/3)
	need = campDoses * dose
	var meat []int
	var power [data.ItemSlots]int
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		if it == nil || it.QuestReward || it.Merged || w.protectedPersonalMaterial(e, slot) {
			continue
		}
		d := w.itemDef(it)
		if d == nil {
			continue
		}
		power[slot] = min(dose, argNum(d.Argument, "体", 0))
		if residentMeat(d) {
			meat = append(meat, slot)
		} else if it.ID == 1500 || it.ID == 1501 {
			need -= power[slot] * it.count()
		}
	}
	slices.SortStableFunc(meat, func(a, b int) int { return power[b] - power[a] })
	left := campDoses
	for _, slot := range meat {
		if need <= 0 {
			break
		}
		amount := power[slot]
		n := min(e.inv[slot].count(), (need+amount-1)/amount)
		keep[slot] = min(left, n)
		left -= keep[slot]
		need -= n * amount
	}
	return
}
