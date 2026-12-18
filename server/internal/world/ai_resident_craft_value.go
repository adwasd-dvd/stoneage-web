package world

import (
	"fmt"

	"sa/server/internal/data"
)

const residentClothingRecipe = 0

type residentCraftExperience struct {
	Attempts, Successes                  int
	PricedAttempts, SaleValue            int
	RecoveredValue, PricedRecoveredValue int
}

func residentCraftKey(recipe, species int) string {
	return fmt.Sprintf("%d:%d", recipe, species)
}

func (w *World) craftMaterialValue(ids []int) int {
	value := 0
	for _, id := range ids {
		if d := w.game.Items[id]; d != nil {
			value += d.Cost
		}
	}
	return value
}

func (sample residentCraftExperience) netQuote(cost int) (net, recovery float64) {
	if sample.PricedAttempts > 0 {
		recovery = float64(sample.PricedRecoveredValue) / float64(sample.PricedAttempts)
		return recovery + float64(sample.SaleValue)/float64(sample.PricedAttempts) - float64(cost), recovery
	}
	if sample.Attempts > 0 {
		recovery = float64(sample.RecoveredValue) / float64(sample.Attempts)
	}
	return recovery - float64(cost), recovery
}

func (w *World) residentCraftOpportunity(e *entity, pet *Pet, state residentDecisionState, recipe int, ids []int) (float64, string) {
	if pet == nil {
		return .6, "需先学加工，现成装备更快时优先买现成"
	}
	cost := w.craftMaterialValue(ids)
	sample := e.aiActor.resident.craftExperience[residentCraftKey(recipe, pet.TempNo)]
	if sample.Attempts == 0 {
		return .85, fmt.Sprintf("试做一次，材料目录估值 %d 石币，成品率待实测", cost) + w.materialNote(e, ids)
	}
	net, recovery := sample.netQuote(cost)
	rate := 1.2 + min(2.5, max(-1.1, net/float64(max(80, state.Reserve))))
	if state.Gear >= 4 {
		rate -= .35
	}
	note := fmt.Sprintf("%s 实测目标成品 %d/%d，按收购报价和材料返还估算净值 %.0f 石币/次",
		pet.displayName(), sample.Successes, sample.Attempts, net)
	if quote := w.residentCraftPurchaseAlternative(e, recipe); quote > 0 {
		// A failure that returns a material only offsets that attempt's
		// losses. It does not buy another attempt for free.
		successRate := float64(sample.Successes+1) / float64(sample.Attempts+2)
		unitCost := max(0, float64(cost)-recovery) / successRate
		note += fmt.Sprintf("，预计做出一件约 %.0f，对比现成报价 %d", unitCost, quote)
		if unitCost > float64(quote) {
			rate = min(rate, .6)
		}
	}
	return max(0, rate), note + w.materialNote(e, ids)
}

func (w *World) residentCraftPurchaseAlternative(e *entity, recipe int) int {
	r := e.aiActor.resident
	best := 0
	for _, shop := range w.floors[r.circuit.gearShopFloor] {
		if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			def := good.def
			if recipe != residentClothingRecipe && def.ID != recipe ||
				recipe == residentClothingRecipe && data.EquipSlot(def.Type) != data.SlotBody ||
				good.price <= 0 || good.price > w.residentDiscretionaryGold(e) || good.fame > e.char.Fame {
				continue
			}
			target := residentGearSlot(e, def, w.residentItemValue)
			if target >= 0 && w.canEquip(e, &Item{ID: def.ID}, target) == nil &&
				w.residentEquipmentOfferValue(def) >= w.residentItemValue(e.inv[target])+5 &&
				(best == 0 || good.price < best) {
				best = good.price
			}
		}
	}
	return best
}

// Run the real crafting operation and learn from what actually entered or
// left the bag. Returning an ingredient is recovery, not a successful recipe.
func (w *World) tryResidentCraft(e *entity, pet *Pet, slots []int, recipe int) {
	r := e.aiActor.resident
	materials, before := map[int]int{}, map[int]int{}
	for _, slot := range slots {
		materials[e.inv[slot].ID]++
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if it := e.inv[i]; it != nil {
			before[it.ID] += it.count()
		}
	}
	w.petMerge(e, pet, slots)
	consumed, recovered := false, 0
	for id, count := range materials {
		left := w.countItem(e, id)
		consumed = consumed || left < before[id]
		if d := w.game.Items[id]; d != nil {
			recovered += max(0, min(count, left-before[id]+count)) * d.Cost
		}
	}
	if !consumed {
		return
	}
	gain, success := 0, false
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || !it.Merged || materials[it.ID] > 0 || w.countItem(e, it.ID) <= before[it.ID] {
			continue
		}
		def := w.itemDef(it)
		if def == nil {
			continue
		}
		success = recipe != 0 && it.ID == recipe || recipe == 0 && data.EquipSlot(def.Type) >= 0
		gain = w.residentBuybackQuote(e, def)
		break
	}
	if r.craftExperience == nil {
		r.craftExperience = make(map[string]residentCraftExperience)
	}
	key := residentCraftKey(recipe, pet.TempNo)
	sample := r.craftExperience[key]
	if sample.Attempts >= 30 {
		sample.Attempts /= 2
		sample.Successes /= 2
		sample.PricedAttempts /= 2
		sample.SaleValue /= 2
		sample.RecoveredValue /= 2
		sample.PricedRecoveredValue /= 2
	}
	sample.Attempts++
	if success {
		sample.Successes++
	}
	sample.PricedAttempts++
	sample.SaleValue += gain
	sample.RecoveredValue += recovered
	sample.PricedRecoveredValue += recovered
	r.craftExperience[key] = sample
}
