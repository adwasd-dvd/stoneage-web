package world

import (
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The same purpose follows a candidate from selection to the pickup record.
// These are tie-breakers for nearby offers, never permissions to dispose.
type residentIntakeOffer struct {
	score int
	use   string
}

const residentResaleRoom = 8
const residentRecoveryStockLimit = 4 // per ordinary medicine, excluding required task inputs

// Optional pickups and untargeted captures spend the same two budgets.
// Recompute on each decision: no ownership, sale or discard rights survive
// a change of plan. A box needs room for both the item and its occupant.
type residentIntake struct {
	bag, pets int // free slots after commitments
	inputs    []activities.ContractItem
}

func (w *World) residentIntakeRoom(e *entity) residentIntake {
	r, now := e.aiActor.resident, w.now()
	var req activities.ContractRequires
	var program *activities.Script
	if run := r.script; run != nil {
		if run.expires.IsZero() || now.Before(run.expires) {
			program = run.script
		}
	} else if now.Before(r.intent.Until) {
		bid := residentSelectedBid(r.intent)
		program = w.aiActors.scripts[bid.Script]
		if program == nil {
			program = w.aiActors.activityScripts[bid.Quest]
		}
	}
	if program != nil {
		req = program.Requirements()
	}
	if r.intent.Goal == "forage" && now.Before(r.intent.Until) {
		req.FreeBag = max(req.FreeBag, residentForageSlots)
	}
	room := residentIntake{
		bag:    w.freeBagSlots(e) - max(0, req.FreeBag),
		pets:   e.pets.freeCount() - max(0, req.FreePetSlots),
		inputs: req.Items,
	}
	if e.pets.Following != nil {
		room.pets--
	}
	return room
}

// A selected contract can be waiting for its script to start. A pickup
// made for that contract must not be opened or consumed in the meantime.
func (room residentIntake) reserves(def *data.ItemDef) bool {
	for _, need := range room.inputs {
		if contractItemMatches(def, need) {
			return true
		}
	}
	return false
}

func (w *World) residentOptionalPetRoom(e *entity, room residentIntake) bool {
	return room.pets > 0 && !w.reserveMilestonePetSlot(e) && !w.shinzoNeedsLastSlot(e) && !w.rescueNeedsLastSlot(e)
}

// Only fill a missing role or improve it. Compare the recruit as an
// addition, without changing any equipped pet or the original trainee.
func (w *World) residentAdoptionOffer(e *entity, p *Pet, room residentIntake) residentIntakeOffer {
	if !w.residentOptionalPetRoom(e, room) || p.HP <= 0 || p.incubating() || p.CommissionID != 0 {
		return residentIntakeOffer{}
	}
	best, heal, fighters := 0, 0, 0
	for i, owned := range e.pets.Pets {
		if !w.residentBattlePetAvailable(e, i) || w.residentPetQuestReserved(e, i) {
			continue
		}
		heal = max(heal, w.residentPetHealPower(owned))
		best = max(best, w.residentPetRoleUsable(e, owned))
		if w.residentReserveWorthy(e, owned) {
			fighters++
		}
	}
	if w.residentPetHealPower(p) > heal {
		return residentIntakeOffer{100, "补强治疗"}
	}
	if w.residentNeedsReplacementPet(e) && p.Level >= residentBackupMinLevel(e.char.Level, true) && w.residentBackupProspectFits(e, p, 0) {
		return residentIntakeOffer{100, "补足战宠"}
	}
	// Keep the last uncommitted slot for an actual deficit.
	if room.pets >= 2 {
		if w.residentPetRoleUsable(e, p) >= residentPetImprovementThreshold(best) {
			return residentIntakeOffer{100, "提升战力"}
		}
		if fighters < 2 && w.residentPetBufferAllows(e) && w.residentReserveWorthy(e, p) {
			return residentIntakeOffer{100, "补充候补宠"}
		}
	}
	return residentIntakeOffer{}
}

// Do not treat quest food or an item with a separate investment as ordinary
// provisions. Different cuts of meat cover the same ration requirement.
func (w *World) residentRationsOnHand(e *entity) int {
	n := 0
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && !it.QuestReward && !it.Merged && residentMeat(w.itemDef(it)) {
			n += it.count()
		}
	}
	return n
}

func (w *World) residentItemIntake(e *entity, item *Item, room residentIntake) residentIntakeOffer {
	if item == nil || room.bag < 1 || w.reserveAdultRiteBag(e) || w.shinzoClaimPending(e) && w.freeBagSlots(e) == 1 {
		return residentIntakeOffer{}
	}
	def := w.itemDef(item)
	if def == nil || def.DropAtLogout || def.VanishDrop || strings.HasPrefix(def.Name, "*") || def.Type == data.ItemWares {
		return residentIntakeOffer{}
	}
	for _, need := range room.inputs {
		if contractItemMatches(def, need) && w.contractItemCount(e, need) < need.Need() {
			return residentIntakeOffer{110, "补齐任务材料"}
		}
	}
	if w.residentPetBoxUsable(def) {
		// Do not pick up a box that cannot be opened without using a
		// reserved pet slot. Contract inputs were handled above.
		if w.residentLedgerMode() == residentLedgerOn && (room.bag <= residentBagBufferSlots || room.pets <= residentPetBufferSlots) {
			return residentIntakeOffer{}
		}
		if room.pets >= 2 && w.residentOptionalPetRoom(e, room) && w.countItem(e, def.ID) == 0 {
			return residentIntakeOffer{110, "可开宠物盒"}
		}
		return residentIntakeOffer{}
	}
	if w.residentPetHealingManual(def) > 0 || residentRedeemableItem(def) || def.UseFunc == "ITEM_useLearnRideCode" {
		if w.countItem(e, def.ID) < 2 {
			return residentIntakeOffer{110, "功能道具"}
		}
		return residentIntakeOffer{}
	}
	if slot := residentGearSlot(e, def, w.residentItemValue); slot >= 0 {
		value := w.residentItemValue(item)
		if value <= w.residentItemValue(e.inv[slot]) || w.canEquip(e, item, slot) != nil {
			return residentIntakeOffer{}
		}
		// A pending upgrade already in the bag also fills this need.
		for _, held := range e.inv[data.EquipSlots:] {
			d := w.itemDef(held)
			if d != nil && residentGearSlot(e, d, w.residentItemValue) == slot &&
				!room.reserves(d) && w.residentItemValue(held) >= value && w.canEquip(e, held, slot) == nil {
				return residentIntakeOffer{}
			}
		}
		return residentIntakeOffer{70, "装备提升"}
	}
	// A price in the catalog alone is not a reason to occupy a slot.
	// A resident keeping the work ledger must not refill freshly cleared
	// space with optional merchandise. Required inputs and supplies above
	// still take precedence. Keep the legacy resale floor for simple actors.
	resaleRoom := residentResaleRoom
	if w.residentLedgerMode() == residentLedgerOn {
		resaleRoom = residentBagBufferSlots
	}
	switch {
	case residentMeat(def):
		if w.residentRationsOnHand(e) < residentMeatReserve {
			return residentIntakeOffer{90, "补口粮"}
		}
	case isBattleRecovery(def) || isEnergyRecovery(def):
		if w.countItem(e, def.ID) < residentRecoveryStockLimit {
			return residentIntakeOffer{90, "补恢复药"}
		}
		return residentIntakeOffer{}
	case residentSupplyReserve(def) > 0:
		if w.countItem(e, def.ID) < residentSupplyReserve(def) {
			return residentIntakeOffer{10, "补常用物资"}
		}
	default:
		if room.bag <= resaleRoom || def.Cost <= 0 {
			return residentIntakeOffer{}
		}
		// Quote the actual item as it would land in the first free slot.
		// A protected or unsellable item must not enter as merchandise.
		probe, bag := *e, *e.inv
		probe.inv = &bag
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			if bag[slot] == nil {
				bag[slot] = item
				if w.residentJunk(&probe, slot) == nil {
					return residentIntakeOffer{}
				}
				break
			}
		}
	}
	if room.bag <= resaleRoom || item.QuestReward || item.Merged || e.aiActor.resident.circuit == nil {
		return residentIntakeOffer{}
	}
	price := w.residentBuybackQuote(e, def)
	// Only remembered paying trades justify carrying an otherwise useless drop.
	// A zero-value disposal does not create demand.
	if r := e.aiActor.resident; r.circuit.villageFloor == fishingVillage && price == 0 {
		if bid, known := r.usedRecall(def.ID, false, w.now()); known && bid > 0 && w.usedAllowed(e, item) {
			price = bid
		}
	}
	if price > 0 && item.count() <= (maxGold(e.char.Trans)-e.char.Gold-1)/price {
		return residentIntakeOffer{10, "商店可回收"}
	}
	return residentIntakeOffer{}
}
