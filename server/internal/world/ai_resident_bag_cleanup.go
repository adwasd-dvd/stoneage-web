package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Bag cleanup the way an ordinary player does it (#646). Monster drops a
// resident has no use for are sold to the village shop whenever the
// resident is in town anyway, mostly on its resupply trip. In the field,
// with the bag nearly full, the drops that are not worth carrying home are
// dropped rather than cutting a training session short. A stall listing is
// only for spare gear that a player would pay clearly more for than the
// shop does, and only for a while: after the deadline the gear goes to the
// shop as well.
const (
	// A stall listing that has not sold by then goes to the NPC.
	residentListingDeadline = 2 * time.Hour
	// In the field, fewer free slots than this make the resident drop junk.
	residentFieldJunkFree = 3
	// Junk the home shops pay at least this much for (per slot) is carried
	// to the next resupply instead of being dropped in the field.
	residentFieldKeepValue = 40
	// A stall price must beat the shop by half, and by this much, to list.
	residentListingMinPremium = 30
)

// residentProtectedItem reports an item a reviewed program, plan or native
// route names: a quest item, a delivery or a route requirement. Those are
// never junk, even when the shop buys them.
func (w *World) residentProtectedItem(def *data.ItemDef) bool {
	if def == nil {
		return false
	}
	keep := w.residentProgramItems()
	return ranchItem(def.ID) || radishQuestItem(def.ID) || deliveryQuestItem(def.ID) || mouseQuestItem(def.ID) || keep.ids[def.ID] || keep.names[def.Name]
}

type residentItemKeep struct {
	scripts, activities int
	ids                 map[int]bool
	names               map[string]bool
	recipeInputs        map[int]bool
}

// residentProgramItems collects, once per loaded program set, every item a
// program requires, consumes or produces, every item name and recipe item ID its code uses,
// and every plan's quest items.
func (w *World) residentProgramItems() *residentItemKeep {
	a := w.aiActors
	if k := a.bagKeep; k != nil && k.scripts == len(a.scripts) && k.activities == len(a.activityScripts) {
		return k
	}
	k := &residentItemKeep{scripts: len(a.scripts), activities: len(a.activityScripts),
		ids: map[int]bool{}, names: map[string]bool{}, recipeInputs: map[int]bool{}}
	add := func(items []activities.ContractItem) {
		for _, item := range items {
			if item.ID > 0 {
				k.ids[item.ID] = true
			}
			if item.Name != "" {
				k.names[item.Name] = true
			}
		}
	}
	tokens := map[string]bool{}
	for _, set := range []map[string]*activities.Script{a.scripts, a.activityScripts} {
		for _, s := range set {
			add(s.Requirements().Items)
			if c := s.Contract; c != nil {
				add(c.Consumes.Items)
				add(c.Produces.Items)
			}
			for _, line := range s.Code {
				// Match prepareScriptCraft: output, eligible pet templates, materials.
				// Other numeric operands can be slots, quantities or coordinates.
				if len(line) >= 5 && (line[0] == "craft_ready" || line[0] == "craft_process") {
					for i, arg := range line[1:] {
						if i == 1 {
							continue
						}
						if id := scriptNumber(arg); id > 0 {
							k.ids[id] = true
							if i >= 2 {
								// prepareScriptCraft selects distinct physical slots.
								k.recipeInputs[id] = true
							}
						}
					}
				}
				for _, field := range line {
					for _, token := range strings.FieldsFunc(field, func(r rune) bool {
						return r == ' ' || r == ',' || r == '|' || r == '=' || r == ':' || r == '：' || r == '，'
					}) {
						tokens[token] = true
					}
				}
			}
		}
	}
	for _, plan := range residentActivities {
		for _, id := range []int{plan.Item, plan.CompletionItem} {
			if id > 0 {
				k.ids[id] = true
			}
		}
	}
	for _, d := range residentTrainingDestinations {
		if d.script != nil {
			for _, step := range d.script.Steps {
				if step.Item > 0 {
					k.ids[step.Item] = true
				}
			}
		}
	}
	if w.game != nil {
		for id, def := range w.game.Items {
			if def != nil && tokens[def.Name] {
				k.ids[id] = true
			}
		}
	}
	a.bagKeep = k
	return k
}

// residentJunk is a bag slot an ordinary player would sell or drop: an item
// without a use of its own (no use function) that is not equipment, a
// reserved supply, meat, a crafting material the resident uses, or anything
// a program or plan needs. A sellable one passes the script remedies' junk
// rule (bagJunk); the others are drops the shops do not take at all (no
// price, or gone when dropped, ITEM_VANISHATDROP), which an ordinary player
// throws away.
func (w *World) residentJunk(e *entity, slot int) *data.ItemDef {
	item := e.inv[slot]
	if item == nil || item.QuestReward || item.Merged || personalMaterial(item.ID) && w.residentLedgerMode() == residentLedgerOn || reservedZooItem(e, item.ID) || item.ID == 2603 || antelopeReserved(e, item.ID) || mengReserved(e, item.ID) || mineReserved(item.ID) || cedarReserved(item.ID) || dragonReserved(item.ID) || gemReserved(item.ID) || compassGem(item.ID) || sadonReserved(e, item.ID) || rexReserved(item.ID) || garunaReserved(e, item) {
		return nil
	}
	def := w.itemDef(item)
	if def == nil || def.UseFunc != "" || def.DropAtLogout || def.Type == data.ItemWares || data.EquipSlot(def.Type) >= 0 ||
		residentMeat(def) || residentSupplyReserve(def) > 0 || trainingMaterialBuyback(def) > 0 ||
		residentPetFoodLoyalty(def) > 0 || residentTravelFeather(def) || strings.HasPrefix(def.Name, "*") ||
		def.ID == 11881 || def.ID == 11841 || def.ID == 2414 || nativeRouteItem(def.ID) || w.residentProtectedItem(def) {
		return nil
	}
	var keep []activities.ContractItem
	if run := e.aiActor.resident.script; run != nil && run.script != nil {
		keep = run.script.Requirements().Items
	}
	if slices.ContainsFunc(keep, func(k activities.ContractItem) bool { return contractItemMatches(def, k) }) {
		return nil
	}
	if def.Cost <= 0 || def.VanishDrop {
		return def // worthless: no shop pays for it
	}
	return w.bagJunk(e, slot, keep)
}

// residentJunkBuyer is the shop on floor paying most for the junk slot.
func (w *World) residentJunkBuyer(e *entity, floor int, def *data.ItemDef, nearby bool) (*entity, int) {
	var best *entity
	bestPrice := 0
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) || nearby && !residentCounter(n).reached(e.x, e.y) {
			continue
		}
		price, ok := w.npcSellPrice(n, def)
		if !ok || price <= 0 {
			continue
		}
		if best == nil || price > bestPrice || price == bestPrice && n.id < best.id {
			best, bestPrice = n, price
		}
	}
	return best, bestPrice
}

// residentHomeJunkPrice is the best price the circuit's shops pay for one
// unit; zero when no home shop buys it.
func (w *World) residentHomeJunkPrice(e *entity, def *data.ItemDef) int {
	c := e.aiActor.resident.circuit
	best := 0
	for _, floor := range []int{c.marketFloor, c.gearShopFloor, c.accessoryShopFloor} {
		if _, price := w.residentJunkBuyer(e, floor, def, false); price > best {
			best = price
		}
	}
	return best
}

// residentJunkOffer is the best junk sale at one shop on floor; batchTotal is
// everything that shop takes.
func (w *World) residentJunkOffer(e *entity, floor int, nearby bool) residentShopOffer {
	var best residentShopOffer
	if !w.aiActors.adaptiveTraining || floor == 0 {
		return best
	}
	totals := map[*entity]int{}
	room := maxGold(e.char.Trans) - 1 - e.char.Gold
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		def := w.residentJunk(e, slot)
		if def == nil && w.spareGatheringMaterial(e, slot) {
			def = w.itemDef(e.inv[slot])
		}
		if def == nil {
			continue
		}
		shop, price := w.residentJunkBuyer(e, floor, def, nearby)
		count := e.inv[slot].count()
		if shop == nil || price <= 0 || price*count > room {
			continue
		}
		total := price * count
		totals[shop] += total
		if best.shop == nil || total > best.total || total == best.total && slot < best.slot {
			best = residentShopOffer{shop: shop, slot: slot, count: count, total: total}
		}
	}
	if best.shop != nil {
		best.batchTotal = totals[best.shop]
	}
	return best
}

// residentHomeJunkOffer is the best junk sale on the home circuit and the
// door that leads to it from the village.
func (w *World) residentHomeJunkOffer(e *entity) (residentShopOffer, aiWaypoint) {
	r := e.aiActor.resident
	c, side := r.circuit, r.doorOffset
	var best residentShopOffer
	var door aiWaypoint
	for _, entry := range []aiWaypoint{c.enterMarket[side], c.enterGearShop, c.enterAccessoryShop} {
		if entry.exitFloor == 0 {
			continue
		}
		if offer := w.residentJunkOffer(e, entry.exitFloor, false); offer.shop != nil &&
			(best.shop == nil || max(offer.total, offer.batchTotal) > max(best.total, best.batchTotal)) {
			best, door = offer, entry
		}
	}
	return best, door
}

// sellResidentJunk sells one junk pile at the counter the resident stands at.
func (w *World) sellResidentJunk(e *entity) bool {
	if e.aiActor.resident.script != nil {
		return false
	}
	offer := w.residentJunkOffer(e, e.floor, true)
	if offer.shop == nil {
		return false
	}
	name, gold := w.itemName(e.inv[offer.slot]), e.char.Gold
	w.face(e, offer.shop)
	if !w.shopSell(e, offer.shop, fmt.Sprintf("%d|%d", offer.slot, offer.count)) {
		return false
	}
	sale := fmt.Sprintf("向%s卖出杂物%s ×%d，收入%d石币。", offer.shop.name, name, offer.count, e.char.Gold-gold)
	w.recordAIProfile(e.aiActor, "出售", sale)
	w.saveAIActor(e)
	return true
}

// dropResidentItems drops the slots through the native item drop, one
// item at a time, and stops when the ground around the resident is full
// (the rule #619 sets for the client's batch drop). It returns the names
// dropped.
func (w *World) dropResidentItems(e *entity, slots []int) []string {
	var dropped []string
	for _, slot := range slots {
		item := e.inv[slot]
		if item == nil {
			continue
		}
		name := w.itemName(item)
		before := item.count()
		w.dropItem(e, slot)
		if e.inv[slot] == item && item.count() == before {
			break // the ground is full or the resident is busy
		}
		dropped = append(dropped, name)
	}
	return dropped
}

// residentFieldJunk lists the junk not worth carrying to the next resupply,
// cheapest first: cheap goods (list price below residentFieldKeepValue) that
// the home shops pay less than that for. Costly goods no home shop buys stay:
// they are worth something elsewhere. With unsold set, only the junk no home
// shop buys at all.
// Town cleanup and its resupply forecast must leave paths open.
func (w *World) residentFieldJunk(e *entity, unsold bool) []int {
	type pile struct{ slot, value int }
	var piles []pile
	// Exchange drops have a personal reserve even with no catalog loaded.
	for _, slot := range w.surplusExchangeSlots(e) {
		piles = append(piles, pile{slot, 0})
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if it := e.inv[slot]; it != nil && residentExchangeDrop(it.ID) {
			continue
		}
		def := w.residentJunk(e, slot)
		if def == nil && w.spareGatheringMaterial(e, slot) {
			d := w.itemDef(e.inv[slot])
			if w.canReplaceMaterial(e, d.ID) && d.Cost < residentFieldKeepValue && w.residentHomeJunkPrice(e, d) == 0 && !d.BlocksWalk && len(piles) < residentFieldJunkFree-w.freeBagSlots(e) {
				piles = append(piles, pile{slot, 0})
			}
			continue
		}
		if def == nil || def.Cost >= residentFieldKeepValue || (unsold && def.BlocksWalk && !def.VanishDrop) {
			continue
		}
		value := w.residentHomeJunkPrice(e, def) * e.inv[slot].count()
		if value < residentFieldKeepValue && (!unsold || value == 0) {
			piles = append(piles, pile{slot, value})
		}
	}
	slices.SortStableFunc(piles, func(a, b pile) int { return a.value - b.value })
	slots := make([]int, len(piles))
	for i, p := range piles {
		slots[i] = p.slot
	}
	return slots
}

// residentInTown reports the village and its buildings, where the shops
// buy junk and a drop is never needed.
func residentInTown(e *entity) bool {
	c := e.aiActor.resident.circuit
	return e.floor == c.villageFloor || e.floor == c.homeFloor || e.floor == c.clinicFloor || residentShopInterior(e)
}

// dropResidentFieldJunk clears cheap junk in the field when the bag is
// nearly full, so the resident keeps training and sells the rest on its
// next resupply.
func (w *World) dropResidentFieldJunk(e *entity) bool {
	if !w.aiActors.adaptiveTraining || e.busy() || residentInTown(e) || residentHasFreight(e) ||
		w.freeBagSlots(e) >= residentFieldJunkFree {
		return false
	}
	slots := w.residentFieldJunk(e, false)
	if len(slots) == 0 {
		return false
	}
	slots = slots[:min(len(slots), residentFieldJunkFree-w.freeBagSlots(e))]
	return w.recordResidentJunkDrop(e, slots, "丢掉不值得带回村的%s，继续练级")
}

// residentTownJunkFree is the free space a resident in town keeps by
// throwing away the junk no home shop buys.
const residentTownJunkFree = 10

// dropResidentTownJunk throws away, while the resident is in town anyway,
// the cheap junk no home shop buys, a few at a time, until the bag has
// residentTownJunkFree free slots.
func (w *World) dropResidentTownJunk(e *entity) bool {
	if !w.aiActors.adaptiveTraining || e.busy() || !residentInTown(e) || residentHasFreight(e) ||
		e.aiActor.resident.script != nil || w.freeBagSlots(e) >= residentTownJunkFree {
		return false
	}
	slots := w.residentFieldJunk(e, true)
	if len(slots) == 0 {
		return false
	}
	slots = slots[:min(len(slots), 3, residentTownJunkFree-w.freeBagSlots(e))]
	return w.recordResidentJunkDrop(e, slots, "丢掉商店不收的%s，空出背包")
}

func (w *World) recordResidentJunkDrop(e *entity, slots []int, format string) bool {
	dropped := w.dropResidentItems(e, slots)
	if len(dropped) == 0 {
		return false
	}
	e.aiActor.goal = "整理背包"
	w.recordAIProfile(e.aiActor, "整理背包", fmt.Sprintf(format, strings.Join(dropped, "、")))
	w.saveAIActor(e)
	return true
}

// residentListingNPCPrice is the best home-shop price for spare gear.
func (w *World) residentListingNPCPrice(e *entity, def *data.ItemDef) int {
	c := e.aiActor.resident.circuit
	best := 0
	for _, floor := range []int{c.gearShopFloor, c.accessoryShopFloor, c.marketFloor} {
		for _, n := range w.floors[floor] {
			if n.npc == nil || n.hidden() || !ordinaryAIShop(n) {
				continue
			}
			if price, ok := w.npcSellPrice(n, def); ok && price > best {
				best = price
			}
		}
	}
	return best
}

// residentListingPrice is the stall price of spare gear.
func (w *World) residentListingPrice(e *entity, slot int, def *data.ItemDef) int {
	return clamp(max(def.Cost/2, 25+4*w.residentItemValue(e.inv[slot])), 30, vendorPriceMax)
}

// residentListable reports spare gear with a real market value: a stall
// price clearly above what the home shops pay.
func (w *World) residentListable(e *entity, slot int) (*data.ItemDef, int, bool) {
	def := w.residentSpareGear(e, slot)
	if def == nil || def.VanishDrop || e.inv[slot].QuestReward {
		return nil, 0, false
	}
	price := w.residentListingPrice(e, slot, def)
	npc := w.residentListingNPCPrice(e, def)
	return def, price, price*2 >= npc*3 && price-npc >= residentListingMinPremium
}

// residentListingOpen reports a listable item still inside its deadline.
// Stock previews and shop evaluations do not count as listings.
func (w *World) residentListingOpen(e *entity, slot int) bool {
	if _, _, ok := w.residentListable(e, slot); !ok {
		return false
	}
	since, listed := e.aiActor.resident.listedSince[e.inv[slot]]
	return !listed || w.now().Sub(since) < residentListingDeadline
}

// Only accepted gear entries start a clock. Reopening a stall keeps it.
func (w *World) recordResidentListings(e *entity) {
	r := e.aiActor.resident
	for item := range r.listedSince {
		if !slices.Contains(e.inv[data.EquipSlots:], item) {
			delete(r.listedSince, item)
		}
	}
	now := w.now()
	for _, v := range e.stall.entries {
		if v.kind != 0 {
			continue
		}
		item := e.inv[v.slot]
		if r.listedSince == nil {
			r.listedSince = make(map[*Item]time.Time)
		}
		if _, listed := r.listedSince[item]; !listed {
			r.listedSince[item] = now
		}
	}
}

// residentListingHeld keeps gear inside its listing window away from the
// shop, unless the resident needs the cash or the room now.
func (w *World) residentListingHeld(e *entity, slot int) bool {
	if w.residentCashShortfall(e) > 0 || w.freeBagSlots(e) < residentFieldJunkFree {
		return false
	}
	return w.residentListingOpen(e, slot)
}

// residentHasHomeJunkSale reports junk a home shop buys.
func (w *World) residentHasHomeJunkSale(e *entity) bool {
	offer, _ := w.residentHomeJunkOffer(e)
	return offer.shop != nil
}

// clonedListingTimes follows retained items across a transaction copy.
// Call after removing outgoing gear and before filling vacated slots.
func clonedListingTimes(e *entity, inv *inventory) map[*Item]time.Time {
	if !isResidentVendorActor(e) || len(e.aiActor.resident.listedSince) == 0 {
		return nil
	}
	clocks := make(map[*Item]time.Time)
	for slot, old := range e.inv {
		if since, ok := e.aiActor.resident.listedSince[old]; ok && inv[slot] != nil {
			clocks[inv[slot]] = since
		}
	}
	return clocks
}

// stackResidentMaterials frees space before resorting to sales or field drops.
// Leave partial stacks alone unless the entire source fits. This also avoids
// cycling between the same two slots on subsequent decisions.
func (w *World) stackResidentMaterials(e *entity) bool {
	return w.stackResidentBag(e, false)
}

// The MM flower stop packs plain practice meat instead of materials.
func (w *World) stackResidentBag(e *entity, packMeat bool) bool {
	meatID := 0
	if packMeat {
		meatID = 1238
	}
	return w.stackResidentPiles(e, 0, meatID)
}

// Include the plain status meats that drop in the training areas. They
// cannot restore HP, but each unstacked one crowds out a medicine dose.
func (w *World) packMarefiaSupplies(e *entity, target int) bool {
	if e.aiActor.owner != nil || e.follow != nil || e.window != nil || e.bus != nil || w.freeBagSlots(e) >= target {
		return false
	}
	for _, id := range []int{1234, 1238, 1246, 1247, 1248, 1249, 0} {
		if w.stackResidentPiles(e, target, id) {
			return true
		}
	}
	return false
}

// A non-zero meatID limits packing to that one type of plain ration.
func (w *World) stackResidentPiles(e *entity, target, meatID int) bool {
	return w.stackPilesDuringTask(e, target, meatID, nil)
}

func (w *World) packMiningSupplies(e *entity, target int) bool {
	p := e.aiActor
	r := p.resident
	if p.entity != e || p.owner != nil || e.follow != nil || e.window != nil || e.bus != nil {
		return false
	}
	if run := r.script; run != nil {
		if run.activityID != heroWaterStonePlan {
			return false
		}
	} else {
		// Funding can finish with fewer free slots than the quest needs.
		// The bag gate prevents startup, so require the selected, live
		// dispatch instead of treating a bare quest bid as authorization.
		res := residentSelectedBid(r.intent).fundedDispatch
		if res == nil || !res.fundedActivity() || res.Bid.Quest != heroWaterStonePlan ||
			r.returning || !w.validSupplyResume(e, res) {
			return false
		}
	}
	// Only plain rations. Never sell, discard or merge materials during a quest.
	for _, id := range []int{1234, 1238, 1246, 1247, 1248, 1249} {
		if w.stackPilesForRun(e, target, id, nil, true) {
			return true
		}
	}
	return false
}

func (w *World) stackPilesDuringTask(e *entity, target, meatID int, task *playerAssistTask) bool {
	return w.stackPilesForRun(e, target, meatID, task, false)
}

func (w *World) stackPilesForRun(e *entity, target, meatID int, task *playerAssistTask, mining bool) bool {
	if !isResident(e) || e.busy() || e.party != nil ||
		e.assistTask != task || e.assistOffer != nil {
		return false
	}
	r := e.aiActor.resident
	// A paused native training step may use the same non-destructive
	// consolidation as a campaign. Never apply it to a crafting order.
	bagPause := task != nil && task.state == "paused" && task.reason == assistReasonBagFull &&
		task.resume.bag == target && target > 0 && meatID == 0 && task.training != nil && task.training.destination.craft == nil
	if task != nil && (!bagPause && e.soloTraining() == nil || r.sharedAssist == nil || r.sharedAssist.task != task || e.aiActor.owner != nil) {
		return false
	}
	if !mining && r.script != nil || task == nil && r.sharedAssist != nil || r.scriptCheckpoint != nil || r.captureStorage != nil ||
		r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil ||
		r.freightAccount.ShuttleLegs > 0 || residentHasFreight(e) {
		return false
	}
	if target == 0 {
		target = residentFieldJunkFree
		if residentInTown(e) {
			target = residentTownJunkFree
		}
	}
	needed := target - w.freeBagSlots(e)
	if needed <= 0 {
		return false
	}
	limit := w.inventoryPileLimit(e)
	if limit < 2 {
		return false
	}
	// A catalog mention (including a discard policy) protects against
	// disposal. Only a recipe or this resident's plans require separate slots.
	keepSeparate := make(map[int]bool)
	freed := 0
	for from := data.EquipSlots; from < data.ItemSlots && freed < needed; from++ {
		it := e.inv[from]
		if it == nil || it.count() >= limit || *it != (Item{ID: it.ID, Pile: it.Pile, Dur: it.Dur}) {
			continue
		}
		def := w.itemDef(it)
		if def == nil || !def.CanPile || def.DropAtLogout || strings.HasPrefix(def.Name, "*") {
			continue
		}
		if meatID != 0 {
			statusMeat := (meatID >= 1246 && meatID <= 1249) && def.Type == data.ItemDish && def.UseFunc == "ITEM_useStatusRecovery"
			if it.ID != meatID || !residentMeat(def) && !statusMeat {
				continue
			}
		} else if def.UseFunc != "" || (def.Type != data.ItemDish && def.Type != data.ItemOther) {
			continue
		} else if w.residentProtectedItem(def) || eggIngredientID(it.ID) && w.residentLedgerMode() == residentLedgerOn {
			if !personalMaterial(it.ID) || residentExchangeDrop(it.ID) || w.residentLedgerMode() != residentLedgerOn ||
				it.Dur != 0 || def.VanishDrop || w.residentProgramItems().recipeInputs[it.ID] {
				continue
			}
			if _, ok := keepSeparate[it.ID]; !ok {
				// The surplus market can only quote single units. Preserve
				// that option even before the next cash shortage.
				keepSeparate[it.ID] = w.residentMaterialNeeded(e, def) || w.residentHomeJunkPrice(e, def) > 0
			}
			if keepSeparate[it.ID] {
				continue
			}
		}
		// Only mining preparation can divide a plain ration among earlier
		// stacks. Verify that the entire source will fit before moving
		// anything, so a failed retry cannot keep shuffling the same pile.
		var partial []int
		left := it.count()
		for to := data.EquipSlots; to < from; to++ {
			dst := e.inv[to]
			if dst == nil || dst == it || dst.ID != it.ID || dst.count() >= limit {
				continue
			}
			other := *dst
			other.Pile = it.Pile
			if other != *it {
				continue
			}
			if room := limit - dst.count(); room < left {
				if mining {
					partial = append(partial, to)
					left -= room
				}
				continue
			}
			for _, slot := range partial {
				e.inv.mergePile(from, slot, limit)
			}
			if e.inv.mergePile(from, to, limit) {
				freed++
				break
			}
		}
	}
	if freed == 0 {
		return false
	}
	w.itemsChanged(e)
	w.recordAIProfile(e.aiActor, "整理背包", fmt.Sprintf("合并相同材料，腾出 %d 格", freed))
	w.saveAIActor(e)
	return true
}
