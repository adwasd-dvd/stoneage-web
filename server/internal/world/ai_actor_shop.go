package world

import (
	"fmt"
	"strconv"
	"time"

	"sa/server/internal/data"
)

func (w *World) shopAIActor(e *entity) bool {
	var shops []*entity
	for _, n := range w.floors[e.floor] {
		if n.npc != nil && !n.hidden() && chebyshev(e, n) <= 1 && ordinaryAIShop(n) {
			shops = append(shops, n)
		}
	}
	if len(shops) == 0 {
		return false
	}
	if w.restockAIMedicine(e, shops) {
		return true
	}
	if e.aiActor.resident != nil && w.aiActors.adaptiveTraining {
		r := e.aiActor.resident
		if w.equipResidentLoot(e) {
			return true
		}
		if e.floor != r.circuit.gearShopFloor && !w.now().Before(r.nextGearSupply) && w.upgradeResidentEquipment(e, shops) {
			r.nextGearSupply = w.now().Add(10 * time.Minute)
			return true
		}
		return w.sellAILoot(e, shops)
	}
	return w.upgradeAIWeapon(e, shops) || w.sellAILoot(e, shops)
}

func residentGearValue(atk, def, quick, hp int, spirit bool) int {
	value := 5*atk + 5*def + 2*quick + hp
	if spirit {
		value += 10
	}
	return value
}

func (w *World) residentItemValue(item *Item) int {
	if item == nil {
		return 0
	}
	def := w.itemDef(item)
	return residentGearValue(item.Mods[data.ModAtk], item.Mods[data.ModDef], item.Mods[data.ModQuick],
		item.Mods[data.ModHP], def != nil && def.MagicID >= 0) + w.itemSpiritValue(def, item)
}

func (w *World) residentEquipmentOfferValue(def *data.ItemDef) int {
	return residentGearValue(def.Mods[data.ModAtk][0], def.Mods[data.ModDef][0], def.Mods[data.ModQuick][0],
		def.Mods[data.ModHP][0], def.MagicID >= 0) + w.itemSpiritValue(def, nil)
}

// A self-only heal cannot replace the last field spell usable on pets.
func residentFieldPetHeal(m *data.Magic) bool {
	return m != nil && m.Func == "MAGIC_OtherRecovery" && m.Field != 1
}

func (w *World) residentKeepsRecoverySpirit(e *entity, slot int, def *data.ItemDef, item *Item) bool {
	oldMagic, _ := w.equipMagic(e, slot)
	if !recoverySpirit(oldMagic) {
		return false
	}
	id := def.MagicID
	if item != nil && item.Magic != nil {
		id = item.Magic[0]
	}
	needsPetHeal := residentFieldPetHeal(oldMagic)
	replaces := func(m *data.Magic) bool {
		if needsPetHeal {
			return residentFieldPetHeal(m)
		}
		return recoverySpirit(m)
	}
	if !offhandWeapon(slot, def) && replaces(w.game.Battle.Magics[id]) {
		return false
	}
	for other := range data.EquipSlots {
		if other != slot {
			if m, _ := w.equipMagic(e, other); replaces(m) {
				return false
			}
		}
	}
	return true
}

func (w *World) residentRecoveryUpgrade(e *entity, slot int, def *data.ItemDef) bool {
	if def == nil || w.game.Battle == nil || offhandWeapon(slot, def) {
		return false
	}
	m := w.game.Battle.Magics[def.MagicID]
	if !recoverySpirit(m) {
		return false
	}
	value := residentRecoveryValue(m, w.magicMP(e, m, def.MagicMP))
	for i := range data.EquipSlots {
		old, cost := w.equipMagic(e, i)
		if residentRecoveryValue(old, cost) >= value {
			return false
		}
	}
	return true
}

func residentReservesQuestItem(e *entity, item int) bool {
	// Katan's second exchange reads the bag, not equipped rings.
	if item == 2607 && e.eventNow(35) && !e.eventDone(35) {
		return true
	}
	if item == 2603 || antelopeReserved(e, item) || mengReserved(e, item) || mineReserved(item) || cedarReserved(item) || dragonReserved(item) || gemReserved(item) || compassGem(item) || sadonReserved(e, item) {
		return true
	}
	if reservedZooItem(e, item) || deliveryQuestItem(item) || mouseQuestItem(item) {
		return true
	}
	for _, plan := range residentActivities {
		if plan.Item == item && plan.Quantity > 0 && e.eventNow(plan.Event) {
			return true
		}
	}
	return false
}

func (w *World) packResidentQuestEquipment(e *entity) bool {
	for slot := range data.EquipSlots {
		item := e.inv[slot]
		if item == nil || !residentReservesQuestItem(e, item.ID) {
			continue
		}
		for bag := data.EquipSlots; bag < data.ItemSlots; bag++ {
			if e.inv[bag] == nil {
				e.inv[slot], e.inv[bag] = nil, item
				w.equipChanged(e, item, nil)
				w.recordAIProfile(e.aiActor, "任务补给", "把"+w.itemName(item)+"放回道具栏，准备交付")
				w.itemsChanged(e)
				return true
			}
		}
	}
	return false
}

// Preview the same swap for spending decisions without equipping or drawing new gear.
func (w *World) residentLootUpgrade(e *entity, item *Item) (int, int, bool) {
	def := w.itemDef(item)
	if def == nil || def.DropAtLogout || residentReservesQuestItem(e, def.ID) {
		return -1, 0, false
	}
	target := residentGearSlot(e, def, w.residentItemValue)
	if target < 0 {
		return -1, 0, false
	}
	old := e.inv[target]
	gain := w.residentItemValue(item) - w.residentItemValue(old)
	if w.canEquip(e, item, target) != nil || w.residentKeepsRecoverySpirit(e, target, def, item) {
		return -1, 0, false
	}
	opens, closes := w.residentAbuEquipmentImpact(e, target, item)
	if closes || gain < 5 && !opens {
		return -1, 0, false
	}
	return target, gain, opens
}

func (w *World) equipResidentLoot(e *entity) bool {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		target, gain, opens := w.residentLootUpgrade(e, item)
		if target < 0 {
			continue
		}
		old := e.inv[target]
		def := w.itemDef(item)
		e.inv[target], e.inv[slot] = item, old
		w.equipChanged(e, old, item)
		text := fmt.Sprintf("从背包换上%s，实装评分提高 %d", def.Name, gain)
		if item.Merged {
			text = fmt.Sprintf("换上合成的%s，实装评分提高 %d", def.Name, gain)
			if w.awardResidentMilestone(e, fmt.Sprintf("crafted:%d", def.ID), 6) {
				text += " · 培养 +6 分"
			}
		}
		if opens {
			text = "换上" + w.itemName(item) + "，实装可重新通过阿布练级的战力检查"
		}
		w.recordAIProfile(e.aiActor, "装备", text)
		w.itemsChanged(e)
		return true
	}
	return false
}

func (w *World) upgradeResidentEquipment(e *entity, shops []*entity) bool {
	empty := -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			empty = i
			break
		}
	}
	if empty < 0 {
		return false
	}
	offer := w.residentEquipmentPurchase(e, shops)
	if offer.shop == nil || !w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
		return false
	}
	chosen := offer.good
	slot := residentGearSlot(e, chosen.def, w.residentItemValue)
	old, item := e.inv[slot], e.inv[empty]
	e.inv[slot], e.inv[empty] = item, old
	w.face(e, offer.shop)
	w.equipChanged(e, old, item)
	w.recordAIProfile(e.aiActor, "装备", fmt.Sprintf("花 %d 石币装备 %s，攻防敏、耐久和精灵综合评分 %d → %d",
		chosen.price, chosen.def.Name, w.residentItemValue(old), w.residentItemValue(item)))
	w.itemsChanged(e)
	return true
}

func (w *World) residentEquipmentPurchase(e *entity, shops []*entity) residentSupplyPurchase {
	// Both routine resupply and opportunistic upgrades use this quote.
	if w.shinzoClaimPending(e) && w.freeBagSlots(e) <= 1 {
		return residentSupplyPurchase{}
	}
	available := w.residentDiscretionaryGold(e)
	budget := min(available, max(120, available/3))
	if budget <= 0 {
		return residentSupplyPurchase{}
	}
	// Keep more cash for supplies or a different route once the resident
	// already has working equipment. A first purchase fills a different need.
	upgradeBudget := min(budget, max(120, available/8))
	need := w.residentTrainingSupportNeed(e)
	var best residentSupplyPurchase
	bestScore := 0.0
	needsSpirit := !w.residentHasHealingSpirit(e)
	bestBasic, bestReopensAbu := false, false
	for _, shop := range shops {
		if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			def := good.def
			to := residentGearSlot(e, def, w.residentItemValue)
			if to < 0 || good.price <= 0 || good.price > budget || good.fame > 0 || def.DropAtLogout ||
				def.CanPile || w.canEquip(e, &Item{ID: def.ID}, to) != nil ||
				w.residentKeepsRecoverySpirit(e, to, def, nil) {
				continue
			}
			gain := w.residentEquipmentOfferValue(def) - w.residentItemValue(e.inv[to])
			firstWeapon := e.inv[to] == nil && to == data.SlotArm && def.Mods[data.ModAtk][0] > 0
			firstSpirit := needsSpirit && w.itemSpiritValue(def, nil) > 0
			recoveryUpgrade := gain >= 5 && !needsSpirit && w.residentRecoveryUpgrade(e, to, def)
			fundedRecoveryUpgrade := recoveryUpgrade && good.price <= available/4
			fillsBasic := fillsResidentBasicGear(e, def)
			investment := need != nil && good.price <= available/4 && w.residentGearBuildInvestment(e, def, to, *need)
			opens, closes := w.residentAbuEquipmentImpact(e, to, residentEquipmentQuote(def))
			reopensAbu := opens && good.price <= available/4
			if closes {
				continue
			}
			if !fillsBasic && !firstSpirit && !fundedRecoveryUpgrade && good.price > upgradeBudget && !investment && !reopensAbu {
				continue
			}
			if !reopensAbu && !fundedRecoveryUpgrade && (gain < 5 || !firstWeapon && !firstSpirit && good.price > gain*500) {
				continue
			}
			// The spending cap keeps the next expedition affordable. Within
			// that cap, price should not make a small upgrade dominate a
			// weapon or armour that improves combat substantially.
			score := float64(gain) / (1 + float64(good.price)/500)
			if firstWeapon {
				score += 40
			}
			if firstSpirit {
				score += 100
			}
			if fundedRecoveryUpgrade {
				score += 80
			}
			if investment {
				score += 15
			}
			basic := e.char.Level >= residentGearPreparationLevel && fillsBasic
			switch {
			case reopensAbu:
				if bestReopensAbu && (best.good.price < good.price || best.good.price == good.price && best.shop.id <= shop.id) {
					continue
				}
			case bestReopensAbu || bestBasic && !basic:
				continue
			case basic == bestBasic && (score < bestScore || score == bestScore && (best.shop == nil || best.shop.id <= shop.id)):
				continue
			}
			best = residentSupplyPurchase{shop: shop, good: good, count: 1}
			bestScore, bestBasic, bestReopensAbu = score, basic, reopensAbu
		}
	}
	return best
}

func residentEquipmentQuote(def *data.ItemDef) *Item {
	item := &Item{ID: def.ID}
	for i, stats := range def.Mods {
		item.Mods[i] = stats[0]
	}
	return item
}

func (w *World) residentGearBuildInvestment(e *entity, def *data.ItemDef, slot int, previous residentTrainingLoadout) bool {
	probe, inv := *e, *e.inv
	inv[slot], probe.inv = residentEquipmentQuote(def), &inv
	return w.residentTrainingLoadout(&probe).improvesOn(previous)
}

func (w *World) residentAbuEquipmentImpact(e *entity, slot int, item *Item) (opens, closes bool) {
	route := &residentDungeons[1]
	r := e.aiActor.resident
	prior := r.training.known[-route.floor]
	if prior.UnsafeLoadout == nil || e.party != nil || w.game.Battle == nil || w.Rules.EncounterRate <= 0 ||
		e.char.Level < route.level || len(route.waypoints(r.circuit)) == 0 {
		return false, false
	}
	probe, inv := *e, *e.inv
	inv[slot], probe.inv = item, &inv
	wasDangerous, wouldBeDangerous := w.residentRecentTrainingDanger(e, prior), w.residentRecentTrainingDanger(&probe, prior)
	switch {
	case wasDangerous && !wouldBeDangerous && w.residentTrainingLoadout(&probe).improvesOn(w.residentTrainingLoadout(e)):
		return w.residentDungeonTrainingFits(&probe, route), false
	case !wasDangerous && wouldBeDangerous:
		return false, w.residentDungeonTrainingFits(e, route)
	}
	return false, false
}

func fillsResidentBasicGear(e *entity, def *data.ItemDef) bool {
	switch data.EquipSlot(def.Type) {
	case data.SlotArm:
		return e.inv[data.SlotArm] == nil && def.Mods[data.ModAtk][0] > 0
	case data.SlotBody:
		return e.inv[data.SlotBody] == nil && def.Mods[data.ModDef][0] > 0
	default:
		return false
	}
}

func (w *World) restockAIMedicine(e *entity, shops []*entity) bool {
	if !e.aiActor.medic || w.recoveryItemSlot(e) >= 0 {
		return false
	}
	seller, best := w.aiMedicineOffer(e, shops)
	if seller == nil || !w.shopBuyUnits(e, seller, best, 1, best.price, true) {
		return false
	}
	if r := e.aiActor.resident; r != nil && r.recruitmentLeader != nil {
		// After payment, a balance below the gift means the dose
		// could not have been paid from the resident's free cash alone.
		if best.price > 0 && (r.recruitmentAidBudget >= best.price || r.recruitmentAidBudget > 0 && w.recruitmentMedicineFunds(e) < r.recruitmentAidBudget) {
			w.noteRecruitmentAid(r.recruitmentLeader, e, aidStocked)
		}
		r.recruitmentAidBudget = max(0, r.recruitmentAidBudget-best.price)
	}
	w.face(e, seller)
	w.itemsChanged(e)
	return true
}

func (w *World) aiMedicineOffer(e *entity, shops []*entity) (*entity, shopGood) {
	budget := e.char.Gold
	if r := e.aiActor.resident; r != nil && w.aiActors.adaptiveTraining {
		budget = w.residentDiscretionaryGold(e)
		if r.recruitmentLeader != nil {
			budget = max(budget, min(r.recruitmentAidBudget, e.char.Gold))
		}
	}
	return w.aiMedicineOfferWithin(e, shops, budget)
}

func (w *World) aiMedicineOfferWithin(e *entity, shops []*entity, budget int) (*entity, shopGood) {
	var seller *entity
	var best shopGood
	for _, shop := range shops {
		for _, good := range w.npcShopGoods(shop) {
			if !isBattleRecovery(good.def) || good.def.DropAtLogout || good.price <= 0 || good.fame > 0 ||
				good.price > budget || (e.char.Trans == 0 && e.char.Level < good.def.Level) {
				continue
			}
			if seller == nil || good.price < best.price || (good.price == best.price && shop.id < seller.id) {
				seller, best = shop, good
			}
		}
	}
	return seller, best
}

// upgradeAIWeapon takes a shopping turn when the actor is beside a shop with an affordable upgrade.
func (w *World) upgradeAIWeapon(e *entity, shops []*entity) bool {
	if e.char.Gold <= 0 {
		return false
	}
	emptySlot := -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			emptySlot = i
			break
		}
	}
	if emptySlot < 0 {
		return false
	}
	budget := e.char.Gold
	if e.aiActor.resident != nil {
		budget = w.residentDiscretionaryGold(e)
	}
	old := e.inv[data.SlotArm]
	currentAttack := 0
	if old != nil {
		currentAttack = old.Mods[data.ModAtk]
	}
	var bestShop *entity
	var bestGood shopGood
	bestAttack := currentAttack
	for _, n := range shops {
		for _, good := range w.npcShopGoods(n) {
			attack := good.def.Mods[data.ModAtk][0]
			if attack <= currentAttack || good.price <= 0 || good.price > budget || good.fame > 0 ||
				good.def.CanPile || w.canEquip(e, &Item{ID: good.def.ID}, data.SlotArm) != nil {
				continue
			}
			if bestShop == nil || attack > bestAttack || (attack == bestAttack &&
				(good.price < bestGood.price || good.price == bestGood.price && n.id < bestShop.id)) {
				bestShop, bestGood, bestAttack = n, good, attack
			}
		}
	}
	if bestShop == nil || !w.shopBuyUnits(e, bestShop, bestGood, 1, bestGood.price, true) {
		return false
	}
	weapon := e.inv[emptySlot]
	e.inv[data.SlotArm], e.inv[emptySlot] = weapon, old
	w.face(e, bestShop)
	w.equipChanged(e, old, weapon)
	w.itemsChanged(e)
	return true
}

func (w *World) sellAILoot(e *entity, shops []*entity) bool {
	var buyer *entity
	var slot, bestPrice int
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		def := w.aiTradeItem(e, i)
		if def == nil || def.Type == data.ItemWares || isBattleRecovery(def) || (e.aiActor.resident != nil && def.UseFunc == "ITEM_useRecovery") {
			continue
		}
		if e.aiActor.resident != nil && w.aiActors.adaptiveTraining && (data.EquipSlot(def.Type) >= 0 ||
			def.ID == 11881 || def.ID == 11841 || def.ID == 2414 || residentTravelFeather(def)) {
			continue
		}
		for _, shop := range shops {
			price, accepted := w.npcSellPrice(shop, def)
			if !accepted || price <= 0 || price >= maxGold(e.char.Trans)-e.char.Gold {
				continue
			}
			if buyer == nil || price > bestPrice || (price == bestPrice && shop.id < buyer.id) {
				buyer, slot, bestPrice = shop, i, price
			}
		}
	}
	if buyer == nil || !w.shopSell(e, buyer, strconv.Itoa(slot)+"|1") {
		return false
	}
	w.face(e, buyer)
	return true
}
