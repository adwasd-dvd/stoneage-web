package world

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The village sells group tickets. An opted-in solo resident can spend one
// on itself, but never move a party or borrow another activity's supplies.
func (w *World) mmGroupTicket(e *entity, id int, arg string) int {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || e.inv == nil || e.party != nil || e.aiActor.owner != nil || w.kelFlightBlocked(e) || residentReservesQuestItem(e, id) {
		return -1
	}
	return w.exactMarefiaFeather(e, id, arg)
}

func (w *World) campaignFordSlot(e *entity) int {
	if slot := w.airportFeatherSlot(e); slot >= 0 {
		return slot
	}
	if !w.aiWalkable(5000, 45, 53) {
		return -1
	}
	return w.mmGroupTicket(e, 13045, "1 5000 45 53")
}

func (w *World) campaignDanaSlot(e *entity) int {
	if s := w.mmDanaTicket(e); s >= 0 {
		return s
	}
	if e.floor != fishingVillage || !w.aiWalkable(5106, 20, 36) {
		return -1
	}
	return w.mmGroupTicket(e, 13047, "1 5106 20 36")
}

// A larger bottle can prevent an extra paid trip when the hunter cannot
// carry more doses. Keep the original shop, slot count and entire order
// within the original budget. Never substitute a reserved or mixed item.
func (w *World) mmTravelBottles(e *entity, offer residentSupplyPurchase, budget, count int) residentSupplyPurchase {
	if offer.shop == nil || offer.good.def == nil || offer.good.def.ID != 1511 || count <= 0 || residentReservesQuestItem(e, 1512) {
		return offer
	}
	if _, mp := w.maxHPMP(e); mp < 80 {
		return offer
	}
	for _, good := range w.npcShopGoods(offer.shop) {
		def := good.def
		if def != nil && def.ID == 1512 && good.price > 0 && good.price <= 375 &&
			good.fame <= 0 && budget/good.price >= count && isEnergyRecovery(def) &&
			!def.DropAtLogout && argNum(def.Argument, "气", 0) == 60 && argNum(def.Argument, "体", 0) == 0 {
			offer.good = good
			break
		}
	}
	return offer
}

// The general camp order sizes medicine to the pet. One 100 HP
// ration can fill the last available slot without meeting the 200 HP
// travel unit. Only quote one complete unit from that same counter.
func (w *World) mmFourthDose(e *entity, offer residentSupplyPurchase) residentSupplyPurchase {
	if offer.shop != nil && offer.count == 1 && !residentReservesQuestItem(e, 1501) && w.residentDiscretionaryGold(e)/8 >= 50 {
		for _, good := range w.npcShopGoods(offer.shop) {
			d := good.def
			if d != nil && d.ID == 1501 && good.price == 50 && good.fame <= 0 && !d.DropAtLogout &&
				d.Field != 1 && isBattleRecovery(d) && argNum(d.Argument, "体", 0) == 200 && (e.char.Trans > 0 || e.char.Level >= d.Level) {
				offer.good = good
				return offer
			}
		}
	}
	return residentSupplyPurchase{}
}

// After the mining route, each new training site is reached from Dana,
// whereas every scenery walk still starts in Ford. Price both before
// spending either. The final qualification uses the live departure logic.
func (w *World) prepareMMIsland(e *entity, m *Pet) bool {
	if m.LimitLevel != 55 && m.LimitLevel != 60 && m.LimitLevel < 65 || !residentCampaignProfile(e) || !w.aiActors.petFirstCampaign || w.kelFlightBlocked(e) || !e.eventDone(4) || !e.eventDone(69) || e.char.Level < 65 || w.needsCampaignStones(e, m) && m.Level >= 70 {
		return false
	}
	trip := practiceTripFor(m.LimitLevel)
	if trip == nil || !trip.allowed(e) {
		return false
	}
	capVisit := m.Level == m.LimitLevel && m.Level == 70
	if !capVisit && !fordStage(e, m) {
		return false
	}
	if m.LimitLevel >= 65 && e.floor == fishingVillage && w.stoneCampaignBow(e) {
		return true
	}
	c := w.fishingResidentCircuit()
	r := e.aiActor.resident
	_, mp := w.maxHPMP(e)
	needCare := w.belowEncounterHP(e, 75) || e.char.MP >= 0 && e.char.MP*2 < mp
	// The deep practice quote uses the trainee's current HP. The later
	// mine crossing also checks the escort before allowing either ticket.
	// Recover at home rather than waiting for an unrelated training trip.
	deep := m.LimitLevel == 70 && m.Level >= 65 && m.Level < 70 && w.aiActors.adaptiveTraining
	final := m.LimitLevel == 79 && m.Level >= 75 && m.Level < 79
	if (deep || final) &&
		(e.floor == fishingVillage || e.floor == fishingClinic) && w.residentDiscretionaryGold(e) > 19000 {
		hp, _ := w.maxHPMP(e)
		needCare = needCare || m.HP < w.petMaxHP(m) || e.char.HP >= 0 && e.char.HP < hp || deep && w.petsHurt(e)
	}
	// A shortage after real field progress can require a second outing.
	// Use the free recorded return, keep the scenery feather and verify the
	// next purchase against the new level. No progress means no ticket retry.
	if !capVisit && (e.floor == trip.site().floor || trip.cap == 79 && mmFourthFloor(e)) && m.LimitLevel >= 65 {
		short := m.LimitLevel >= 75 && w.residentRecoverySlot(e, false, false) < 0
		if final && (short || !w.finalMarefiaReady(e)) {
			short = !w.mmFinalSupplied(e)
		}
		if short || w.kelDoses(e) == 0 {
			if home, why := w.checkReturnHome(e); why == returnHomeAllowed && (home.Floor == fishingElderHouse || home.Floor == fishingVillage) {
				return w.returnHome(e)
			}
		}
	}
	var supply residentSupplyPurchase
	if (e.floor == fishingVillage || e.floor == fishingClinic) && !capVisit && m.LimitLevel >= 65 && w.residentDiscretionaryGold(e) > 19000 {
		// Keep space for both tickets and a spare. Prefer the missing type.
		reserve := 3
		if m.LimitLevel == 79 {
			if w.campaignFordSlot(e) >= 0 {
				reserve--
			}
			if w.campaignDanaSlot(e) >= 0 {
				reserve--
			}
		}
		// Keep the return ticket and four actual healing doses before
		// topping off optional MP bottles for the last leg.
		needHP := m.LimitLevel == 79 && w.kelDoses(e) < 4 && trainingBottles(w, e) > 0
		// One open slot is enough for Dana when Ford is already
		// aboard. The flight frees its slot and mmLandingRoom checks
		// both supplies again before allowing the actual ticket.
		lastDose := final && needHP && w.kelDoses(e) == 3 && w.freeBagSlots(e) == 2 &&
			w.campaignFordSlot(e) >= 0 && w.campaignDanaSlot(e) < 0 &&
			m.Alloc == [4]int{50, 50, 50, 50} && !e.aiActor.mmPracticeOnly &&
			(e.aiActor.mmCareOnly || e.aiActor.mmTarget != nil && e.aiActor.mmBinding.resolve(e) == e.aiActor.mmTarget)
		if lastDose {
			reserve = 1
		}
		bottles := 4
		if (final || m.LimitLevel == 75) && w.freeBagSlots(e) < 9 {
			// A second bottle still covers a field refill. Do not spend
			// both drop slots on MP before the next paid practice trip.
			bottles = 2
		}
		if !needHP && m.LimitLevel >= 75 && trainingBottles(w, e) < bottles && w.freeBagSlots(e) > reserve {
			keep := reserve
			if w.kelDoses(e) < 4 {
				keep += min(4-w.kelDoses(e), max(0, w.freeBagSlots(e)-reserve-1))
			}
			supply = w.energySupplyOffer(e, fishingClinic, 1500, mp, keep)
			if final {
				supply.count = min(supply.count, bottles-trainingBottles(w, e))
				if m.Alloc == [4]int{50, 50, 50, 50} && !e.aiActor.mmPracticeOnly &&
					(e.aiActor.mmCareOnly || e.aiActor.mmTarget != nil && e.aiActor.mmBinding.resolve(e) == e.aiActor.mmTarget) {
					supply = w.mmTravelBottles(e, supply, 1500, supply.count)
				}
			}
		}
		if supply.shop == nil && w.kelDoses(e) < 6 {
			supply = w.campSupplyReserve(e, m, reserve)
			supply.count = min(supply.count, 6-w.kelDoses(e))
			if lastDose {
				supply = w.mmFourthDose(e, supply)
			}
		}
	}
	switch e.floor {
	case fishingClinic:
		if !needCare && supply.shop != nil && supply.count > 0 {
			return w.stepSouthPurchase(e, supply)
		}
		if !needCare {
			w.walkAIResident(e, c.leaveClinic[r.doorOffset])
		} else if !c.nurse.reached(e.x, e.y) {
			w.walkAIResident(e, c.nurse)
		} else if n := w.careNurse(c); n != nil && w.residentDiscretionaryGold(e) >= healerCost(e, n, true, true) {
			w.residentClinicAt(e, n, true, true)
		} else {
			return false
		}
		return true
	case c.marketFloor:
		offer := w.residentMeatOffer(e, c.marketFloor, false)
		if offer.shop == nil || w.freeBagSlots(e) >= 10 {
			w.walkAIResident(e, c.leaveMarket[r.doorOffset])
			return true
		}
		if goal := residentCounter(offer.shop); !goal.reached(e.x, e.y) {
			w.walkAIResident(e, goal)
			return true
		}
		return w.sellResidentSupplyOffer(e, offer)
	case fishingVillage:
		if needCare {
			w.walkAIResident(e, c.enterClinic[r.doorOffset])
			return true
		}
		if w.freeBagSlots(e) < 6 && w.residentMeatOffer(e, c.marketFloor, false).shop != nil {
			w.walkAIResident(e, c.enterMarket[r.doorOffset])
			return true
		}
		if supply.shop != nil && supply.count > 0 {
			w.walkAIResident(e, c.enterClinic[r.doorOffset])
			return true
		}
	}
	if e.floor == fishingElderHouse {
		w.walkAIResident(e, c.leaveHome[r.doorOffset])
		return true
	}
	// After Qinui the normal route is a walk and a paid boat. Never
	// substitute a new flight for a viable crossing. At low MP try
	// supplies first. If forced home, quote only Ford, not Dana.
	if m.LimitLevel == 60 && e.floor == 6000 {
		if !needCare {
			return false
		}
		if w.recoverWithAssist(e, fieldRecovery{medicine: true, mp: 50, limitMedicineHP: true}) {
			return true
		}
		if home, why := w.checkReturnHome(e); why == returnHomeAllowed && (home.Floor == fishingVillage || home.Floor == fishingElderHouse) {
			return w.returnHome(e)
		}
		return false
	}
	twice := m.LimitLevel == 55
	if !capVisit && e.floor == trip.previous() && (trip.site().ticket(w, e) < 0 || w.campaignFordSlot(e) < 0 || twice && w.countItem(e, 13065) < 2 || m.LimitLevel >= 75 && w.residentRecoverySlot(e, false, false) < 0) {
		home, why := w.checkReturnHome(e)
		if why == returnHomeAllowed && (home.Floor == fishingVillage || home.Floor == fishingElderHouse) {
			return w.returnHome(e)
		}
	}
	tight := final && m.Alloc == [4]int{50, 50, 50, 50} && !e.aiActor.mmPracticeOnly &&
		(e.aiActor.mmCareOnly || e.aiActor.mmTarget != nil && e.aiActor.mmBinding.resolve(e) == e.aiActor.mmTarget)
	if e.floor != fishingVillage || w.freeBagSlots(e) < 2 && (!tight || w.freeBagSlots(e) == 0) {
		return false
	}
	at, bag := *e, *e.inv
	at.inv = &bag
	var first residentSupplyPurchase
	cost := 0
	for _, target := range []struct {
		floor, item int
		slot        func(*entity) int
	}{{5000, 13065, w.campaignFordSlot}, {5106, 13067, w.campaignDanaSlot}} {
		if m.LimitLevel == 60 && target.floor == 5106 {
			continue
		}
		if twice && target.floor == 5106 {
			target.floor, target.item, target.slot = 5000, 13065, w.campaignFordSlot
		}
		if twice && w.countItem(&at, 13065)+w.countItem(&at, 13045) >= 2 || !twice && (capVisit && target.floor == 5106 || target.slot(e) >= 0) {
			continue
		}
		for _, id := range []int{target.item, target.item - 20} {
			if (!twice && w.hasItem(e, id)) || residentReservesQuestItem(e, id) || w.poolItemCount(e, activities.ContractItem{ID: id}) > 0 {
				return false
			}
		}
		o := w.playerFeatherOffer(e, target.floor)
		if o.shop == nil || o.good.price <= 0 || o.good.price > 7500 || (o.good.def.ID != target.item && o.good.def.ID != target.item-20) {
			return false
		}
		for i := data.EquipSlots; i < len(bag); i++ {
			if bag[i] == nil {
				bag[i] = &Item{ID: o.good.def.ID}
				break
			}
		}
		if target.slot(&at) < 0 || w.freeBagSlots(&at) < 1 && (!tight || !w.mmLandingRoom(&at)) {
			return false
		}
		// Check the onward fare before paying for the first ticket too.
		if tight && target.floor == 5106 {
			key := fmt.Sprintf("travel:mm-%d-%d-%d", m.Level, m.LimitLevel, o.good.def.ID)
			if mmProgressFare(r.milestones, key, m.Exp) == "" {
				return false
			}
		}
		cost += o.good.price
		if first.shop == nil {
			first = o
		}
	}
	if first.shop == nil || cost+1000 > w.residentDiscretionaryGold(e) {
		return false
	}
	if m.LimitLevel == 60 {
		at.char.Gold -= cost
	}
	expected := mmFordTicket
	if capVisit {
		expected = trip.leg
	}
	if pet, leg := w.residentMarefiaLeg(&at); pet != m || leg != expected {
		// Do not switch to a different trainee on the way out of the
		// clinic just because the projected route is still cooling down.
		if w.now().Before(r.lastScriptUntil) && m.LimitLevel >= 60 {
			e.aiActor.goal = "MM 专训 · 等待核验下一段行程"
			e.aiActor.nextStep = w.now().Add(3 * time.Second)
			return true
		}
		return false
	}
	key := fmt.Sprintf("travel:mm-%d-%d-%d", m.Level, m.LimitLevel, first.good.def.ID)
	if twice {
		key += fmt.Sprintf("-%d", w.countItem(e, 13065)+w.countItem(e, 13045))
	}
	if m.LimitLevel == 79 && (first.good.def.ID == 13047 || first.good.def.ID == 13067) {
		key = mmProgressFare(r.milestones, key, m.Exp)
		if key == "" {
			return false
		}
	} else if _, paid := r.milestones[key]; paid {
		return false
	}
	before := w.countItem(e, first.good.def.ID)
	if !w.stepSouthPurchase(e, first) {
		return false
	}
	if w.countItem(e, first.good.def.ID) > before {
		w.awardResidentMilestone(e, key, 0)
	}
	return true
}

// The outbound ticket can occupy the last slot only if its actual
// consumption frees a slot and leaves the return ticket and both kinds
// of treatment. residentMarefiaLeg still checks the route before payment.
func (w *World) mmLandingRoom(at *entity) bool {
	ticket := w.campaignDanaSlot(at)
	if ticket < 0 || at.inv[ticket].count() != 1 || residentReservesQuestItem(at, at.inv[ticket].ID) {
		return false
	}
	landing := afterPracticeFlight(at, ticket, 5106, 20, 36)
	return w.freeBagSlots(&landing) > 0 && w.mmFinalSupplied(&landing)
}

// Keep one whole pile of each kind. Only plain duplicate hunting materials
// eligible under the existing rite policy can give way to travel supplies.
func (w *World) mmSupplyRoom(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.mmDiscardSurplus {
		return false
	}
	if !residentCampaignProfile(e) || !w.aiActors.petFirstCampaign || e.aiActor.owner != nil || e.char.Trans != 0 || e.char.Level != MaxLevel || w.freeBagSlots(e) >= 10 || residentHasFreight(e) || e.busy() || e.party != nil || e.assistTask != nil {
		return false
	}
	seen := map[int]bool{}
	plain := map[int]int{}
	for i := data.EquipSlots; i < len(e.inv); i++ {
		it := e.inv[i]
		if it == nil || *it != (Item{ID: it.ID, Pile: it.Pile}) {
			continue
		}
		switch it.ID {
		case 1247, 1248:
			// These cure status effects and never count toward HP stock.
			// After merging, retain a full stack of each. A blue-cave
			// ticket and Kel's onward reservations require separate slots.
			d := w.itemDef(it)
			plain[it.ID] += it.count()
			if !seen[it.ID] {
				seen[it.ID] = true
				continue
			}
			if w.freeBagSlots(e) >= 4 || d == nil || d.Type != data.ItemDish || d.UseFunc != "ITEM_useStatusRecovery" || d.VanishDrop || d.DropAtLogout || plain[it.ID]-it.count() < w.inventoryPileLimit(e) {
				continue
			}
		case 1732, 2044:
			// Reserve the last of each type and five full doses. Only a
			// duplicate ordinary 10 HP snack can yield this departure slot.
			d := w.itemDef(it)
			if e.floor != fishingVillage || w.stoneCampaignPet(e) == nil || w.freeBagSlots(e) >= 4 || it.count() != 1 || !residentMeat(d) || d.Cost > 10 || argNum(d.Argument, "体", 0) != 10 || w.kelDoses(e) < 6 || w.residentMaterialNeeded(e, d) {
				continue
			}
		case 1238, 1239, 1246, 1249:
			if w.freeBagSlots(e) >= 6 || !residentMeat(w.itemDef(it)) || w.kelDoses(e)-it.count() < 5 {
				continue
			}
		case 2012, 21670, 21729, 21738:
		default:
			continue
		}
		if !seen[it.ID] {
			seen[it.ID] = true
			continue
		}
		d := w.itemDef(it)
		if d == nil || d.BlocksWalk || w.riteMaterialReserved(e, i) || w.protectedPersonalMaterial(e, i) || residentReservesQuestItem(e, it.ID) || !w.hasSpareMaterial(e, i) {
			continue
		}
		before := it.count()
		w.dropItem(e, i)
		if e.inv[i] == it && it.count() == before-1 {
			// Native drops remove one unit. Never issue a second disposal
			// or switch activities on the same decision tick.
			w.saveAIActor(e)
			return true
		}
		if e.inv[i] == nil {
			w.recordAIProfile(e.aiActor, "整理背包", "为 MM 后程票和补给腾出一格，保留同种材料")
			w.saveAIActor(e)
			return true
		}
	}
	return false
}

// Finishing practice in Kel is not an outbound flight. There is no
// Miranda vendor in the mine. Return on the resident's own record before
// pricing the next ticket, instead of picking up the same overflow again.
func (w *World) mmMirandaRecall(e *entity, m *Pet) bool {
	if !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || !w.aiActors.adaptiveTraining || w.kelFlightBlocked(e) || e.aiActor.owner != nil || e.window != nil || e.bus != nil || e.follow != nil || e.busy() || e.assistTask != nil || w.residentTripCommitment(e) != "" {
		return false
	}
	r := e.aiActor.resident
	c := w.fishingResidentCircuit()
	switch e.floor {
	case 10103:
		if home, why := w.checkReturnHome(e); why == returnHomeAllowed && (home.Floor == fishingVillage || home.Floor == fishingElderHouse) {
			return w.returnHome(e)
		}
	case fishingElderHouse:
		w.walkAIResident(e, c.leaveHome[r.doorOffset])
		return true
	case fishingClinic, fishingVillage:
		_, mp := w.maxHPMP(e)
		need := w.belowEncounterHP(e, 75) || m.HP*4 < w.petMaxHP(m)*3 || e.char.MP >= 0 && e.char.MP*2 < mp
		if e.floor == fishingVillage {
			if need {
				w.walkAIResident(e, c.enterClinic[r.doorOffset])
				return true
			}
			if w.petAt(e, e.pets.Battle) == m && !w.residentPetSwapHolds(e) && !w.assistPetSwapHolds(e) && r.petChoiceRoom == nil {
				if veteran := w.fordVeteran(e, m); veteran != nil {
					for i, p := range e.pets.Pets {
						if p == veteran {
							return w.requestPetState(e, i, "battle")
						}
					}
				}
			}
			return false
		}
		if !need {
			w.walkAIResident(e, c.leaveClinic[r.doorOffset])
			return true
		}
		if !c.nurse.reached(e.x, e.y) {
			w.walkAIResident(e, c.nurse)
			return true
		}
		if n := w.careNurse(c); n != nil && w.residentDiscretionaryGold(e) >= healerCost(e, n, true, true) {
			w.residentClinicAt(e, n, true, true)
			return true
		}
	}
	return false
}

// A nearly full bag on returning from the last visit can strand both
// tickets. Treat actual damage with a spare ration before buying anything.
// Retain four doses, and one slot beyond the still-missing tickets.
func (w *World) mmFinalRation(e *entity, m *Pet) bool {
	if w.aiActors == nil || !w.aiActors.mmDiscardSurplus || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) ||
		e.floor != fishingVillage || e.inv == nil || e.pets == nil || e.party != nil || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.assistTask != nil || e.busy() || w.kelFlightBlocked(e) ||
		m == nil || m.Level < 75 || m.Level >= 79 || m.LimitLevel != 79 || m.TempNo != transPetRebel || m.Owner != e.char.ID || m.Away || w.needsCampaignStones(e, m) || w.kelDoses(e) < 5 {
		return false
	}
	if !e.aiActor.mmCareOnly && (e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget) {
		return false
	}
	if _, pet, why := journeyPet(e); why != "" || pet != m {
		return false
	}
	tickets := 0
	if w.campaignFordSlot(e) < 0 {
		tickets++
	}
	if w.campaignDanaSlot(e) < 0 {
		tickets++
	}
	if tickets == 0 || w.freeBagSlots(e) > tickets {
		return false
	}
	// Choose one recipient before using an item. A failed heal never
	// falls through to a second recipient in the same decision.
	if hp, _ := w.maxHPMP(e); e.char.HP > 0 && e.char.HP*100 < hp*95 {
		return w.mmTravelRation(e)
	}
	if m.HP <= 0 || m.HP*100 >= w.petMaxHP(m)*95 {
		return false
	}
	return w.useMMRation(e, m)
}

// Door Cave requires three slots after the Ford flight. At the
// practice cap, heal a real wound with a spare before casting a spell
// or going back to generic training. Never spend the ticket here.
func (w *World) mmDoorRation(e *entity, m *Pet) bool {
	if e.floor != 31701 || m == nil || m.Level != 65 || m.LimitLevel != 65 || w.mmBetweenTrips(e) != m ||
		!w.aiActors.mmDiscardSurplus || !w.aiActors.adaptiveTraining || e.aiActor.mmPracticeOnly || e.busy() ||
		e.window != nil || e.follow != nil || e.bus != nil || e.assistOffer != nil || !e.eventDone(70) ||
		!w.hasItem(e, 19624) || w.kelFlightBlocked(e) || w.kelDoses(e) <= 6 || w.freeBagSlots(e) >= 3 {
		return false
	}
	ticket := w.campaignFordSlot(e)
	if ticket < 0 || residentReservesQuestItem(e, e.inv[ticket].ID) {
		return false
	}
	at := afterPracticeFlight(e, ticket, 5000, 45, 53)
	if w.freeBagSlots(&at) >= 3 {
		return false
	}
	if hp, _ := w.maxHPMP(e); e.char.HP > 0 && e.char.HP*100 < hp*95 {
		return w.mmTravelRation(e)
	}
	return m.HP > 0 && m.HP*100 < w.petMaxHP(m)*95 && w.useMMRation(e, m)
}

func (w *World) mmTravelRation(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.mmDiscardSurplus {
		return false
	}
	hp, _ := w.maxHPMP(e)
	reserve := 2
	// With a single missing ticket slot in Kalu, a real heal can
	// unlock both legs. Retain a field dose and check the clinic on arrival.
	if e.floor == 4000 && w.freeBagSlots(e) == 2 && w.kelDoses(e) == 2 {
		if q, ok := w.kelOrderForTrip(e); !ok && q.pet != nil && w.mmKelCampaign(e, q.pet) && q.slots() == 3 && w.residentDiscretionaryGold(e) >= q.cost()+1000 {
			reserve = 1
		}
	}
	if e.char.HP <= 0 || e.char.HP*100 >= hp*95 || w.kelDoses(e) <= reserve {
		return false
	}
	return w.useMMRation(e, nil)
}

func (w *World) useMMRation(e *entity, pet *Pet) bool {
	for i := data.EquipSlots; i < len(e.inv); i++ {
		it := e.inv[i]
		if it == nil || it.count() != 1 || *it != (Item{ID: it.ID, Pile: it.Pile}) || (it.ID != 1501 && !residentMeat(w.itemDef(it))) || w.riteMaterialReserved(e, i) || w.protectedPersonalMaterial(e, i) || residentReservesQuestItem(e, it.ID) {
			continue
		}
		if _, listed := e.aiActor.resident.listedSince[it]; listed {
			continue
		}
		d := w.itemDef(it)
		if d == nil || d.Field == 1 || !isBattleRecovery(d) || argNum(d.Argument, "体", 0) <= 0 {
			continue
		}
		before := e.char.HP
		if pet != nil {
			before = pet.HP
		}
		w.useRecoveryField(e, e, i, d, pet)
		after := e.char.HP
		if pet != nil {
			after = pet.HP
		} else if after == -1 {
			// Players store full health as a sentinel, pets store actual HP.
			after, _ = w.maxHPMP(e)
		}
		if after > before && e.inv[i] == nil {
			w.recordAIProfile(e.aiActor, "补给", "使用一份普通口粮恢复耐久并为下一程留位")
			return true
		}
		return false
	}
	return false
}

// EnableMMSurplusCleanup opts dedicated autonomous trainees into dropping
// duplicate plain supplies. It does not enable necklace cleanup.
func (w *World) EnableMMSurplusCleanup() {
	if a := w.aiActors; a != nil && a.fixedLevelingCampaign && a.petFirstCampaign {
		a.mmDiscardSurplus = true
	}
}

// A partial level can consume all rations. Only a strictly larger XP total
// permits another ticket on the last leg. Unknown legacy receipts block it.
func mmProgressFare(paid map[string]int, key string, exp int) string {
	if _, old := paid[key]; old || exp < 0 {
		return ""
	}
	prefix := key + ":xp:"
	attempts := 0
	for k := range paid {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(k, prefix))
		attempts++
		if err != nil || n < 0 || n >= exp || attempts >= 4 {
			return ""
		}
	}
	return prefix + strconv.Itoa(exp)
}

// A failed departure after the level-40 visit can send the resident to
// the village clinic instead of leaving it in Uli. Reach the same native
// blue ticket counter once. Neither the Ford nor the Jaja ticket is spent.
func (w *World) mmBlueReturn(e *entity, m *Pet) bool {
	const key = "travel:mm-blue-return-40"
	if w.aiActors == nil || !w.aiActors.fixedLevelingCampaign || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) ||
		e.floor != fishingVillage || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.char.Level != MaxLevel || e.char.Trans != 0 ||
		m == nil || m.Level != 40 || m.LimitLevel != 45 || m.Owner != e.char.ID || m.TempNo != transPetRebel ||
		e.pets == nil || e.inv == nil || e.assistTask != nil || e.assistOffer != nil || e.busy() || e.window != nil || e.bus != nil || e.follow != nil ||
		w.kelFlightBlocked(e) || !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || e.eventNow(71) || !w.hasItem(e, 19624) ||
		!e.aiActor.mmCareOnly && (e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget) {
		return false
	}
	r := e.aiActor.resident
	if r.returning || r.script != nil || r.sharedAssist != nil || r.scriptCheckpoint != nil || r.defeats != 0 || r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil || r.petChoiceRoom != nil || r.stockTrip != nil || w.residentTripCommitment(e) != "" || w.residentWorkResumePending(e) || w.belowEncounterHP(e, 75) || w.freeBagSlots(e) < 2 || !w.aiWalkable(3400, 63, 48) {
		return false
	}
	if _, flown := r.milestones[key+":arrived"]; flown {
		return false
	}
	slot := w.mmGroupTicket(e, 13046, "1 3400 63 48")
	at := *e
	at.floor, at.x, at.y = 3400, 63, 48
	var offer residentSupplyPurchase
	if slot >= 0 {
		at = afterPracticeFlight(e, slot, 3400, 63, 48)
	} else {
		if _, paid := r.milestones[key]; paid || w.hasItem(e, 13046) || w.poolItemCount(e, activities.ContractItem{ID: 13046}) > 0 || residentReservesQuestItem(e, 13046) || w.freeBagSlots(e) < 3 {
			return false
		}
		offer = w.playerFeatherOffer(e, 3400)
		if offer.shop == nil || offer.good.price <= 0 || offer.good.price > 7500 || offer.good.def.ID != 13046 || offer.good.def.Argument != "1 3400 63 48" || w.residentDiscretionaryGold(e) < offer.good.price+17000 {
			return false
		}
		preview := e.char
		preview.Gold -= offer.good.price
		at.char = preview
	}
	if pet, leg := w.residentMarefiaLeg(&at); pet != m || leg != mmBlueStock || w.residentDiscretionaryGold(&at) < 17000 {
		return false
	}
	if slot < 0 {
		offer.count = 1
		e.aiActor.goal = "MM 专训 · 回诊后备奇喀喀接续票"
		if !w.stepSouthPurchase(e, offer) {
			return false
		}
		if w.hasItem(e, 13046) {
			w.awardResidentMilestone(e, key, 0)
			w.saveAIActor(e)
		}
		return true
	}
	w.itemUse(e, slot, 0)
	if e.floor != 3400 {
		return false
	}
	w.awardResidentMilestone(e, key+":arrived", 0)
	w.recordResidentTravel(e, "MM 专训 · 回诊后接续蓝洞备票")
	w.saveAIActor(e)
	return true
}
