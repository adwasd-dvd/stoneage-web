package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const residentMeatReserve = 4

// Keep two treatments' worth of cash on hand for the next hunting trip.
func (w *World) residentCashReserve(e *entity) int {
	cost, _ := w.residentHPTreatmentCost(e)
	return max(60, 2*cost)
}

func (w *World) residentProtectedGold(e *entity) int {
	return w.residentCashReserve(e) + e.aiActor.resident.credit.Principal
}

func (w *World) residentDiscretionaryGold(e *entity) int {
	return max(0, e.char.Gold-w.residentProtectedGold(e))
}

// Keep a working supply and sell what the market accepts before dropping
// excess ordinary drops. Quest rewards and special items are protected.
func (w *World) clearResidentFishingOverflow(e *entity) bool {
	if w.freeBagSlots(e) >= 8 || w.residentMeatOffer(e, e.aiActor.resident.circuit.marketFloor, false).shop != nil {
		return false
	}
	return w.discardResidentOverflow(e, false)
}

func (w *World) discardResidentOverflow(e *entity, onlyVanishing bool) bool {
	if slot := w.residentOverflowSlot(e, onlyVanishing); slot >= 0 {
		name := w.itemName(e.inv[slot])
		w.dropItem(e, slot)
		if e.inv[slot] == nil {
			e.aiActor.goal = "整理背包"
			w.recordAIProfile(e.aiActor, "整理背包", "清理多余的"+name+"，为练级留出道具栏")
			w.saveAIActor(e)
			return true
		}
	}
	return false
}

func residentSupplyReserve(def *data.ItemDef) int {
	if def == nil || def.DropAtLogout || strings.HasPrefix(def.Name, "*") {
		return 0
	}
	switch def.ID {
	case 1568, 1572:
		return 4 // Common gathering materials and field supplies.
	case 2572, 2573, 2574:
		if def.VanishDrop && !poolable(def) {
			return 2
		}
	}
	if def.UseFunc == "ITEM_useStatusRecovery" && !def.VanishDrop && def.Cost > 0 {
		return 4
	}
	if trainingMaterialBuyback(def) > 0 {
		return 2
	}
	return 0
}

func (w *World) residentOverflowSlot(e *entity, onlyVanishing bool) int {
	return w.residentOverflowMatching(e, onlyVanishing, nil)
}

func (w *World) residentOverflowMatching(e *entity, onlyVanishing bool, eligible func(int) bool) int {
	seen := map[int]int{}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		def := w.itemDef(item)
		if item == nil || def == nil || item.QuestReward || item.Merged || onlyVanishing && !def.VanishDrop || eligible != nil && !eligible(item.ID) {
			continue
		}
		if w.protectedPersonalMaterial(e, slot) {
			continue
		}
		if reserve := residentSupplyReserve(def); reserve > 0 {
			if seen[def.ID] >= reserve && item.count() == 1 {
				return slot
			}
			seen[def.ID] += item.count()
		}
	}
	return -1
}

// Ordinary meat is both a field ration and a commodity. Quest food, bound
// drops and medicines with another purpose stay out of the sale pool.
func residentMeat(def *data.ItemDef) bool {
	return def != nil && def.Type == data.ItemDish && def.UseFunc == "ITEM_useRecovery" &&
		strings.Contains(def.Name, "肉") && strings.HasPrefix(strings.TrimSpace(def.Argument), "体") &&
		argNum(def.Argument, "体", 0) > 0 && def.Field != 1 && def.Cost > 0 &&
		!def.DropAtLogout && !def.VanishDrop && !strings.HasPrefix(def.Name, "*")
}

// Use the same native item drop as the client's post-battle meat setting.
func (w *World) dropResidentTrainingMeat(e *entity) {
	if w.residentDiscretionaryGold(e) < w.residentCashReserve(e) || residentHasFreight(e) {
		return
	}
	_, cost, heal := w.residentHealingSpirit(e, 100, 0, false, false)
	if heal == nil || cost != 0 {
		return
	}
	var slots []int
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		def := w.itemDef(item)
		if residentMeat(def) && def.Image >= 24000 && def.Image <= 24044 && !item.QuestReward && !item.Merged {
			slots = append(slots, slot)
		}
	}
	w.dropResidentItems(e, slots)
}

// Shop windows accept facing the NPC two tiles away, including across a counter.
func residentCounter(n *entity) aiWaypoint {
	return aiWaypoint{x: n.x, y: n.y, radius: 2, counter: true}
}

type residentShopOffer struct {
	shop       *entity
	slot       int
	count      int
	total      int
	batchTotal int
}

func (o residentShopOffer) cashValue(shortfall int) int {
	if shortfall > 0 {
		return max(o.total, o.batchTotal)
	}
	return o.total
}

func (w *World) residentTownItemSale(e *entity, whole bool) (residentShopOffer, aiWaypoint) {
	r := e.aiActor.resident
	c, side := r.circuit, r.doorOffset
	best, door := w.residentSupplyOffer(e, c.marketFloor, false, whole), c.enterMarket[side]
	shortfall := w.residentCashShortfall(e)
	for _, entry := range []aiWaypoint{c.enterGearShop, c.enterAccessoryShop} {
		if offer := w.residentGearOffer(e, entry.exitFloor, false); offer.total > best.cashValue(shortfall) {
			best, door = offer, entry
		}
	}
	// Junk rides along on a trip to town; on its own it justifies a trip
	// only when the bag is nearly full or cash is short (#646).
	if residentInTown(e) || r.returning || shortfall > 0 || w.freeBagSlots(e) < 5 {
		if offer, entry := w.residentHomeJunkOffer(e); offer.total > best.cashValue(shortfall) {
			best, door = offer, entry
		}
	}
	return best, door
}

func (w *World) residentBestTownSale(e *entity) (residentShopOffer, aiWaypoint) {
	best, door := w.residentTownItemSale(e, false)
	r := e.aiActor.resident
	c, side := r.circuit, r.doorOffset
	shortfall := w.residentCashShortfall(e)
	slot := w.residentSalePetSlot(e)
	if shop := w.residentPetBuyer(e, c.petShopFloor, slot, false); shop != nil {
		if price := w.petSellCost(e, shop, e.pets.Pets[slot]); price > best.cashValue(shortfall) {
			best, door = residentShopOffer{shop: shop, slot: slot, count: 1, total: price}, c.enterPetShop[side]
		}
	}
	return best, door
}

// A clinic exit along the sea corridor does not lead to the distant home buyer.
// Defer optional sales when protected quest items rule out the available return.
func (w *World) residentDeferProtectedSeaMarketReturn(e *entity, shortfall int) bool {
	switch e.floor {
	case 40, 6000, 6005, 31301, 5000, 5005:
	default:
		return false
	}
	if shortfall > 0 {
		return false
	}
	c := e.aiActor.resident.circuit
	return e.floor != c.villageFloor && e.floor != c.homeFloor && e.floor != c.clinicFloor &&
		w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout }) &&
		(noWarpFloors[e.floor] || !w.residentSeaReturnReady(e))
}

func (w *World) residentClinicBeforeMarket(e *entity) bool {
	r := e.aiActor.resident
	if !w.aiActors.adaptiveTraining || !r.returning || r.clinicVisited || e.char.HP < 0 {
		return false
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP*2 >= hp {
		return false
	}
	cost, found := w.residentHPTreatmentCost(e)
	return found && e.char.Gold >= cost
}

func (w *World) stepResidentTreatmentSale(e *entity) bool {
	r := e.aiActor.resident
	c, side := r.circuit, r.doorOffset
	alreadyGoing := r.fundingTreatment
	r.fundingTreatment = false
	if !w.aiActors.adaptiveTraining || e.busy() || e.party != nil || e.bus != nil || r.script != nil ||
		residentHasFreight(e) || !w.strandedResident(e) {
		return false
	}
	// Use a buyer on the home circuit rather than wait at the clinic when
	// the resident can already pay by selling ordinary items it owns.
	if e.floor != c.homeFloor && e.floor != c.clinicFloor && e.floor != c.villageFloor &&
		e.floor != fishingOutskirts && !residentShopInterior(e) {
		return false
	}
	cost, _ := w.residentHPTreatmentCost(e)
	offer, door := w.residentBestTownSale(e)
	if offer.shop == nil || e.char.Gold+max(offer.total, offer.batchTotal) < cost {
		return false
	}
	if !alreadyGoing {
		w.recordAIProfile(e.aiActor, "生计应对", fmt.Sprintf("治疗还差 %d 石币，先卖闲置物品凑诊费", cost-e.char.Gold))
	}
	r.fundingTreatment, r.returning, r.clinicVisited = true, true, false
	e.aiActor.goal = "出售闲置物品凑诊费"
	switch e.floor {
	case c.homeFloor:
		w.walkAIResident(e, c.leaveHome[side])
	case c.clinicFloor:
		w.walkAIResident(e, c.leaveClinic[side])
	case c.villageFloor:
		w.walkAIResident(e, door)
	case fishingOutskirts:
		if !w.travelAIResident(e) {
			w.walkAIResident(e, c.returnVillage[side])
		}
	default:
		if offer.shop.floor == e.floor {
			w.walkAIResident(e, residentCounter(offer.shop))
		} else {
			// Let the regular shop exit return us to the village.
			return false
		}
	}
	return true
}

// A partial fare is not an emergency. Keep the ordinary ration reserve
// even when the general market would allow a last-slot or cash exception.
func (w *World) wholeSurplusRation(e *entity, offer residentShopOffer) bool {
	if offer.shop == nil || offer.total <= 0 || offer.count != e.inv[offer.slot].count() ||
		!residentMeat(w.itemDef(e.inv[offer.slot])) {
		return false
	}
	stock := 0
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		if it != nil && !it.QuestReward && !it.Merged && !w.protectedPersonalMaterial(e, slot) && residentMeat(w.itemDef(it)) {
			stock += it.count()
		}
	}
	return stock-offer.count >= residentMeatReserve
}

func (w *World) residentMeatOffer(e *entity, floor int, nearby bool) residentShopOffer {
	return w.residentSupplyOffer(e, floor, nearby, false)
}

func (w *World) residentSupplyOffer(e *entity, floor int, nearby, whole bool) residentShopOffer {
	stock, supply := 0, map[int]int{}
	shortfall := w.residentCashShortfall(e)
	meatReserve := w.residentMarketRationReserve(e, shortfall)
	life := e.aiActor.resident.livelihood
	emergencyDannaSale := floor == dannaMarketFloor && life != nil && life.CashWarning &&
		shortfall >= residentCashMaterialShortfall
	canSellSupplies := w.aiActors.adaptiveTraining && (w.freeBagSlots(e) < 8 ||
		e.char.Gold < w.residentCashReserve(e)+e.aiActor.resident.credit.Principal)
	treatmentShortfall := 0
	if canSellSupplies && w.strandedResident(e) {
		cost, _ := w.residentHPTreatmentCost(e)
		treatmentShortfall = cost - e.char.Gold
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		if item == nil || item.QuestReward || item.Merged || w.protectedPersonalMaterial(e, slot) {
			continue
		}
		def := w.itemDef(item)
		if residentMeat(def) {
			stock += item.count()
		} else if def != nil && !def.VanishDrop && w.aiActors.adaptiveTraining &&
			(trainingMaterialBuyback(def) > 0 || canSellSupplies && residentSupplyReserve(def) > 0) {
			supply[def.ID] += item.count()
		}
	}
	var keep [data.ItemSlots]int
	if stock > residentMeatReserve && shortfall <= 0 && w.freeBagSlots(e) >= 8 && floor == e.aiActor.resident.circuit.marketFloor {
		if pet := w.campSupplyPet(e, true); pet != nil {
			_, _, keep = w.campRationStock(e, pet)
		}
	}
	var best residentShopOffer
	spaceSlot := -1
	if meatReserve == residentMeatReserve && floor == e.aiActor.resident.circuit.marketFloor {
		spaceSlot = w.marketSpaceRation(e, stock)
	}
	if stock <= meatReserve && len(supply) == 0 && spaceSlot < 0 {
		return best
	}
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.hidden() || (!ordinaryAIShop(n) &&
			!((n.floor == chikakaMeatFloor && n.npc.Source == "genout/shop_m2.create" ||
				n.floor == dannaMarketFloor && n.npc.Source == "genout/shop_m3.create") && n.npc.Function == "ItemShop")) ||
			(nearby && !residentCounter(n).reached(e.x, e.y)) {
			continue
		}
		prices := map[int]int{}
		soldSupply := map[int]int{}
		soldMeat := 0
		var offer residentShopOffer
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			item := e.inv[slot]
			def := w.itemDef(item)
			if item == nil || item.QuestReward || item.Merged || w.protectedPersonalMaterial(e, slot) || def == nil {
				continue
			}
			reserve := residentSupplyReserve(def)
			excess := supply[def.ID] - reserve
			meat := residentMeat(def)
			if meat {
				excess = stock - meatReserve
				if slot == spaceSlot {
					excess = 1
				}
			}
			emergency := excess <= 0 && treatmentShortfall > 0 && trainingMaterialBuyback(def) > 0
			sellOneCure := emergencyDannaSale && excess == 0 && reserve >= 4 &&
				def.UseFunc == "ITEM_useStatusRecovery"
			if excess <= 0 && !emergency && !sellOneCure {
				continue
			}
			price, known := prices[def.ID]
			if !known {
				var accepted bool
				price, accepted = w.npcSellPrice(n, def)
				if !accepted {
					price = 0
				}
				prices[def.ID] = price
			}
			if price <= 0 {
				continue
			}
			if emergency {
				excess = min(supply[def.ID]-1, (treatmentShortfall+price-1)/price)
			}
			if sellOneCure && price >= shortfall {
				excess = 1
			}
			count := min(item.count()-keep[slot], excess, (maxGold(e.char.Trans)-1-e.char.Gold)/price)
			if meat && meatReserve < residentMeatReserve {
				count = min(count, max(stock-residentMeatReserve, (shortfall+price-1)/price))
			}
			if count <= 0 || whole && count != item.count() {
				continue
			}
			total := count * price
			if total > offer.total {
				offer.shop, offer.slot, offer.count, offer.total = n, slot, count, total
			}
			already := soldSupply[def.ID]
			if meat {
				already = soldMeat
			}
			batchCount := min(count, max(0, excess-already), (maxGold(e.char.Trans)-1-e.char.Gold-offer.batchTotal)/price)
			if meat {
				if meatReserve < residentMeatReserve {
					needed := max(0, shortfall-offer.batchTotal)
					batchCount = min(batchCount, max(stock-residentMeatReserve-soldMeat, (needed+price-1)/price))
				}
				soldMeat += batchCount
			} else {
				soldSupply[def.ID] += batchCount
			}
			offer.batchTotal += batchCount * price
		}
		if offer.total > best.total || offer.total > 0 && offer.total == best.total && n.id < best.shop.id {
			best = offer
		}
	}
	return best
}

func (w *World) residentMarketRationReserve(e *entity, shortfall int) int {
	r := e.aiActor.resident
	if r.livelihood == nil || !r.livelihood.CashWarning || r.livelihood.CashWatch == nil ||
		shortfall < residentCashMaterialShortfall || e.char.Level < 15 {
		return residentMeatReserve
	}
	hp, _ := w.maxHPMP(e)
	if decisionHP(e.char.HP, hp) < 85 {
		return residentMeatReserve
	}
	for _, slot := range []int{e.pets.Battle, e.pets.Ride} {
		if pet := w.petAt(e, slot); pet != nil && pet.HP*4 < w.petMaxHP(pet)*3 {
			return residentMeatReserve
		}
	}
	if slot, cost, _ := w.residentHealingSpirit(e, max(20, hp/4), e.char.MP, false, true); slot >= 0 && e.char.MP >= 3*cost {
		return 1
	}
	return 2
}

// Prefer a whole stack at the counter too. A partial sale can consume
// the entire surplus and leave no free slot for the interrupted task.
func (w *World) residentCounterSupply(e *entity, nearby bool) residentShopOffer {
	if w.freeBagSlots(e) < 3 && e.floor == e.aiActor.resident.circuit.marketFloor && !w.residentCashSaleTrip(e) {
		whole := w.residentSupplyOffer(e, e.floor, nearby, true)
		if whole.shop != nil {
			return whole
		}
	}
	return w.residentMeatOffer(e, e.floor, nearby)
}

func (w *World) sellResidentMeat(e *entity) bool {
	return w.sellResidentSupplyOffer(e, w.residentMeatOffer(e, e.floor, true))
}

func (w *World) sellResidentHomeSupply(e *entity) bool {
	return w.sellResidentSupplyOffer(e, w.residentCounterSupply(e, true))
}

func (w *World) sellResidentSupplyOffer(e *entity, offer residentShopOffer) bool {
	if offer.shop == nil {
		return false
	}
	name := w.itemName(e.inv[offer.slot])
	gold := e.char.Gold
	shortfall := w.residentCashShortfall(e)
	w.face(e, offer.shop)
	if !w.shopSell(e, offer.shop, strconv.Itoa(offer.slot)+"|"+strconv.Itoa(offer.count)) {
		return false
	}
	sale := fmt.Sprintf("向%s卖出%s ×%d，收入%d石币。", offer.shop.name, name, offer.count, e.char.Gold-gold)
	points := w.residentSupplyRecoveryPoints(e, shortfall, e.char.Gold-gold, false)
	if points > 0 {
		sale += fmt.Sprintf("已补齐诊费和还款储备 · 行为分 +%d", points)
	}
	w.recordAIProfile(e.aiActor, "出售", sale)
	w.sysMsg(e, "经济："+sale, colorWhite)
	if points > 0 {
		w.saveAIActor(e)
	}
	return true
}

// Reward clearing a material deficit through the native sale once per
// rolling hour. Ordinary turnover and repeated small sales earn no points.
func (w *World) residentSupplyRecoveryPoints(e *entity, shortfallBefore, proceeds int, preview bool) int {
	if !w.aiActors.adaptiveTraining || e.aiActor.owner != nil || shortfallBefore < residentCashMaterialShortfall ||
		proceeds < shortfallBefore {
		return 0
	}
	r, now := e.aiActor.resident, w.now()
	for _, event := range r.contributions {
		if event.Kind == "物资周转" && now.Sub(event.At) < time.Hour {
			return 0
		}
	}
	points := 1
	if shortfallBefore >= w.residentCashReserve(e)/2 {
		points = 2
	}
	state := aiActorSave{Contributions: r.contributions}
	if preview {
		state.Contributions = slices.Clone(state.Contributions)
	}
	points = state.settleContribution("物资周转", strconv.FormatInt(now.UnixNano(), 10), points, now)
	if !preview {
		r.contributions = state.Contributions
		r.tradeMerit.Points += points
	}
	return points
}

// NPC sales and deposits for a quest reward must agree on which pets
// are still in use. Re-evaluate live assignments at the counter too.
func (w *World) residentPetReservedForUse(e *entity, slot int) bool {
	if w.residentPetSaleProtected(e, slot) {
		return true
	}
	p := e.pets.Pets[slot]
	return p.AutoSwap || p.Fused != 0 || p.KatanCatch || p.Trans != 0 ||
		p.NameKey != nil && *p.NameKey != 0 || w.residentKeepForPractice(e, p)
}

// A resident only sells a low-level duplicate it owns and keeps its
// starter, the stronger copy and every assigned or special pet.
func (w *World) residentSalePetSlot(e *entity) int {
	// A trip to retrieve a follower must never fall back to a sale.
	if e.pets.Following != nil {
		return -1
	}
	for i := 1; i < len(e.pets.Pets); i++ {
		p := e.pets.Pets[i]
		if p == nil || p.Level > 5 || p.GetLevel > 5 || p.Rare != 0 || p.LimitLevel != 0 ||
			w.residentPetReservedForUse(e, i) {
			continue
		}
		if p.GetLevel == 1 && p.Born != nil && w.aiActors.adaptiveTraining {
			continue
		}
		for j, keep := range e.pets.Pets {
			if j != i && keep != nil && !keep.Away && keep.TempNo == p.TempNo &&
				(keep.Level > p.Level || (keep.Level == p.Level && j < i)) {
				if w.aiActors.adaptiveTraining && w.residentPetFit(e, p) > w.residentPetFit(e, keep) {
					continue
				}
				return i
			}
		}
	}
	return -1
}

func (w *World) residentPetBuyer(e *entity, floor, slot int, nearby bool) *entity {
	if slot < 0 {
		return nil
	}
	var best *entity
	bestPrice := 0
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.hidden() || n.npc.Function != "PetShop" ||
			(nearby && !residentCounter(n).reached(e.x, e.y)) {
			continue
		}
		price := w.petSellCost(e, n, e.pets.Pets[slot])
		if price <= 0 || price > maxGold(e.char.Trans)-e.char.Gold {
			continue
		}
		if best == nil || price > bestPrice || (price == bestPrice && n.id < best.id) {
			best, bestPrice = n, price
		}
	}
	return best
}

func (w *World) sellResidentPet(e *entity) bool {
	slot := w.residentSalePetSlot(e)
	buyer := w.residentPetBuyer(e, e.floor, slot, true)
	if buyer == nil {
		return false
	}
	name, gold := e.pets.Pets[slot].displayName(), e.char.Gold
	w.face(e, buyer)
	w.petSell(e, buyer, slot)
	if e.pets.Pets[slot] != nil || e.char.Gold <= gold {
		return false
	}
	sale := fmt.Sprintf("向%s卖出备用宠物%s，收入%d石币。", buyer.name, name, e.char.Gold-gold)
	w.recordAIProfile(e.aiActor, "出售", sale)
	w.sysMsg(e, "经济："+sale, colorWhite)
	return true
}

// Reserve one matching wild opponent while the resident clears the other enemies.
func (w *World) residentCommissionCaptureTarget(e *entity, player *battle.Fighter) int {
	order, ft := e.aiActor.commission, e.fight
	if order.ID == 0 || order.Kind != "capture" || order.State != "accepted" ||
		e.aiActor.resident.returning || e.pets.hasCommissionPet(order.ID) ||
		e.pets.freeCount() < residentCaptureMinimumSlots(e.aiActor.resident) ||
		ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 ||
		player.HP*2 < player.MaxHP || ft.babyCaptureAttempts >= 4 {
		return -1
	}
	for _, foe := range ft.b.F {
		if foe.Alive() && foe.Enemy() && foe.Seed != nil && foe.Seed.TempNo == order.Target &&
			w.canCapture(e, foe) && battle.CaptureRate(player, foe) > 0 {
			return foe.Slot
		}
	}
	return -1
}

func (w *World) residentCaptureCommand(e *entity, player *battle.Fighter) *battle.Command {
	ft, r := e.fight, e.aiActor.resident
	if r.script != nil && r.script.arrival != nil {
		// Material runs never opportunistically capture a drop source.
		// Directed catches use commandArrivalCapture exclusively.
		return nil
	}
	if e.assistTask != nil && e.assistTask.ranch != nil {
		i := w.ranchEnemy(e)
		if i < 0 || player.HP*2 < player.MaxHP || ft.b.F[i].HP > 1 {
			return nil
		}
		for j, f := range ft.b.F {
			if j != i && f.Alive() && f.Enemy() {
				return nil
			}
		}
		ft.babyCaptureAttempts++
		return &battle.Command{Kind: battle.Capture, Target: i}
	}
	if _, template := e.assistTask.assistCaptureTarget(ft); template != 0 {
		// A shared-assist goal segment names its target (#532).
		if e.pets.freeCount() == 0 || player.HP*2 < player.MaxHP {
			return nil
		}
		for i, enemy := range ft.b.F {
			if enemy.Alive() && enemy.Enemy() {
				if command := w.residentGoalCaptureCommand(e, enemy, i); command != nil {
					return command
				}
			}
		}
		return nil
	}
	replacing := w.aiActors.adaptiveTraining && r.script == nil && w.residentNeedsReplacementPet(e)
	if ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 ||
		(e.floor != fishingOutskirts && !w.aiActors.adaptiveTraining) || r.returning ||
		player.HP*2 < player.MaxHP || e.pets.freeCount() == 0 ||
		!replacing && e.pets.freeCount() < residentDirectedCaptureMinimumSlots(r) {
		return nil
	}
	target := -1
	for i, enemy := range ft.b.F {
		if !enemy.Alive() || !enemy.Enemy() {
			continue
		}
		// The native capture command retargets when the chosen enemy dies.
		// Wait until only one enemy remains to keep the choice intentional.
		if target >= 0 {
			return nil
		}
		target = i
	}
	if target < 0 {
		return nil
	}
	enemy := ft.b.F[target]
	if enemy.Seed == nil || !w.canCapture(e, enemy) || battle.CaptureRate(player, enemy) <= 0 {
		return nil
	}
	if w.residentCommissionCaptureTarget(e, player) == target {
		ft.babyCaptureAttempts++
		return &battle.Command{Kind: battle.Capture, Target: target}
	}
	if w.reserveMilestonePetSlot(e) {
		return nil
	}
	if replacing && e.pets.freeCount() == 1 && w.now().Before(r.nextBackupStorage) &&
		(enemy.Level < residentBackupMinLevel(e.char.Level, true) || enemy.Level > e.char.Level) {
		return nil
	}
	if w.residentBabyTarget(e, player) == target {
		if run := r.script; run != nil && run.catchHP > 0 && enemy.HP > run.catchHP {
			return nil
		}
		ft.babyCaptureAttempts++
		return &battle.Command{Kind: battle.Capture, Target: target}
	}
	if r.marlon != nil || r.doctorFirst != nil {
		return nil
	}
	// A generic catch on the way to Abu can take the slot reserved for
	// a reliable backup. Directed targets and babies were handled above.
	if replacing && enemy.Level > 5 && (e.floor == 10006 || w.residentHasBackup(e, residentSafeBattleLoyalty)) {
		if enemy.Level < residentBackupMinLevel(e.char.Level, true) ||
			!w.residentBackupProspectFits(e, petFromFighter(enemy, e.char.ID), 0) {
			return nil
		}
	}
	if replacing && e.char.Charm >= residentBackupCaptureMinCharm && enemy.Level >= residentBackupMinLevel(e.char.Level, true) &&
		enemy.Level <= e.char.Level && ft.backupCaptureAttempts < 3 &&
		battle.CaptureRate(player, enemy) >= 25 && !w.now().Before(r.nextCapture) {
		ft.backupCaptureAttempts++
		r.nextCapture = w.now().Add(30 * time.Second)
		return &battle.Command{Kind: battle.Capture, Target: target}
	}
	if w.now().Before(r.nextCapture) || ft.pet < 0 {
		return nil
	}
	if w.aiActors.adaptiveTraining && enemy.Level > 1 &&
		(residentHumanDragon(enemy.Seed.TempNo) || w.game.Ride != nil && w.mountSprite(e, enemy.Sprite) != 0) {
		return nil
	}
	if run := r.script; run != nil && run.catch && run.catchNames != "" && run.catchNames != "0" {
		if !slices.Contains(strings.Split(run.catchNames, "|"), enemy.Name) ||
			run.catchLevel > 0 && enemy.Level != run.catchLevel || run.catchHP > 0 && enemy.HP > run.catchHP {
			return nil
		}
		r.nextCapture = w.now().Add(15 * time.Second)
		return &battle.Command{Kind: battle.Capture, Target: target}
	}
	// The two-slot organizer runs with the active work ledger. Off and
	// shadow worlds retain their existing incidental captures and battle order.
	if w.aiActors.adaptiveTraining && w.residentLedgerMode() == residentLedgerOn && !w.residentPetBufferAllows(e) {
		return nil
	}
	useful := false
	if w.aiActors.adaptiveTraining {
		// Before a capture, residents know the displayed name and level,
		// not the individual pet's rolled stats or exact catch probability.
		useful = enemy.Level <= e.char.Level+2 && enemy.Level >= e.pets.Pets[ft.pet].Level-2
		for _, owned := range e.pets.Pets {
			if owned != nil && owned.Name == enemy.Name && owned.Level >= enemy.Level {
				useful = false
				break
			}
		}
	} else if enemy.Seed.LimitLevel != 0 || len(captureNeeds[enemy.Seed.TempNo]) != 0 ||
		battle.CaptureRate(player, enemy) < 25 {
		return nil
	}
	if !useful && (enemy.Level > 5 || e.char.Gold >= 300) {
		return nil
	}
	r.nextCapture = w.now().Add(8 * time.Minute)
	return &battle.Command{Kind: battle.Capture, Target: target}
}
