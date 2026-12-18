package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"

	"sa/server/internal/activities"
)

type residentQuestFare struct {
	offer         residentSupplyPurchase
	cost          int
	needsBagSpace bool
	goldGap       *scriptShortfall
}

func (w *World) residentTravelWorkingGold(e *entity, plan activities.Plan) int {
	return max(500, w.heroReturnSupplies(e, plan))
}

// Quote every missing feather before committing to the first purchase.
// The final feather takes the resident to the original quest giver.
func (w *World) residentQuestTravelQuote(e *entity, plan activities.Plan) (residentQuestFare, bool) {
	r := e.aiActor.resident
	step, stepOK := w.residentActivityStep(e, plan)
	// The Jaja leg needs two held tickets to the same village. A quote
	// for just the first flight cannot resolve a blocked departure.
	if plan.ID == foobaPlan && e.floor == 3000 && step.Blocked != "" {
		return residentQuestFare{}, false
	}
	featherRoute := stepOK && step.Target.Action == "feather"
	if plan.ID == "dark-cave-entry" && (!featherRoute || step.Lack == nil || step.Lack.Name != fordeFeather || w.residentBlessingCandidate(e, nil) == nil || w.freeBagSlots(e) < 3 || w.automaticWarpBlocked(e)) {
		return residentQuestFare{}, false
	}
	resuming := w.canResumeFiveBrothersByFeather(e, plan)
	atDeparture := e.floor == r.circuit.villageFloor || resuming && w.playerAtCaveDeparture(e)
	if plan.StartFeather <= 0 && !featherRoute || !atDeparture || e.char.Level < plan.Level ||
		e.eventNow(plan.Event) && !resuming && !featherRoute ||
		w.nativeActivityComplete(e, plan) || w.questFeatherWouldDiscardItems(e) || r.returning || e.party != nil || e.bus != nil ||
		residentHasFreight(e) || !r.livelihoodDue().IsZero() || !e.eventNow(plan.Event) && !plan.EntryReady(e.eventDone) {
		return residentQuestFare{}, false
	}
	hp, _ := w.maxHPMP(e)
	if decisionHP(e.char.HP, hp) < 80 || w.residentQuestTravelPet(e) < 0 {
		return residentQuestFare{}, false
	}
	if w.residentQuestTrialBlock(e, plan) != "" {
		return residentQuestFare{}, false
	}

	// Keep the character's clinic reserve, debt repayment and working
	// money aside for supplies during and after the trip.
	working := w.residentTravelWorkingGold(e, plan)
	budget := w.residentDiscretionaryGold(e) - working
	if plan.RepeatTripAfter > 0 && !w.residentQuestRecordInVillage(e) {
		return residentQuestFare{}, false
	}
	quote, missing := residentQuestFare{}, 0
	feathers := append(append([]int{}, plan.EntryFeathers...), plan.StartFeather)
	if plan.ID == "hekisei-cave" && !e.eventNow(plan.Event) && featherRoute && step.Target.To == plan.StartFeather {
		feathers = append([]int{}, plan.EntryFeathers...)
	}
	if plan.StartFeather <= 0 || (plan.ID == "hekisei-cave" || plan.ID == "genou-cave") && e.eventNow(plan.Event) && featherRoute {
		feathers = feathers[:0]
	}
	if plan.ID == "shinku-cave" && e.eventNow(plan.Event) && featherRoute {
		feathers = nil
		if step.Target.To == 3300 {
			feathers = append(feathers, 30502)
		}
	}
	if featherRoute {
		feathers = append(feathers, step.Target.To)
	}
	if plan.RepeatTripAfter > 0 && !e.eventNow(plan.RepeatTripAfter) && !e.eventDone(plan.RepeatTripAfter) {
		feathers = append(feathers, plan.StartFeather)
	}
	required := make(map[int]int, len(feathers))
	for _, floor := range feathers {
		wanted := fmt.Sprintf("feather:%d", floor)
		required[floor]++
		if w.residentQuestFeatherCount(e, wanted) >= required[floor] {
			continue
		}
		if w.holdHeroEntryFare(e, plan, wanted) {
			return residentQuestFare{}, false
		}
		// Price the whole itinerary even when the first ticket is beyond
		// today's budget. A later leg may be unsold or already in the bag.
		offer := w.residentFeatherOffer(e, e.floor, wanted, maxGold(e.char.Trans))
		if offer.shop == nil {
			return residentQuestFare{}, false
		}
		if quote.offer.shop == nil {
			quote.offer = offer
		}
		quote.cost += offer.good.price
		missing++
	}
	if missing > 0 && quote.cost > budget {
		// The spendable amount is clamped to zero. Include the protected
		// balance only once, and never offer a partial purchase.
		target := w.residentProtectedGold(e) + working + quote.cost
		return residentQuestFare{cost: quote.cost, goldGap: &scriptShortfall{
			Kind: shortfallGold, Have: e.char.Gold, Need: target, Detail: plan.Title + "：羽毛与路费不足",
		}}, false
	}
	bag := 2
	for _, step := range plan.Stage {
		bag = max(bag, step.FreeBag)
	}
	if plan.ID == "hekisei-cave" && !e.eventNow(plan.Event) && featherRoute && step.Target.To == plan.StartFeather {
		if w.hekiseiStackedFeather(e, plan.StartFeather) {
			if w.freeBagSlots(e) < missing+bag {
				// Do not trigger the spare-item disposal path for this new restriction.
				return residentQuestFare{}, false
			}
		} else {
			bag--
		}
	}
	// The first Genou feather is used before any quest items are collected.
	if plan.ID == "genou-cave" && (!e.eventNow(plan.Event) && !e.eventNow(plan.RepeatTripAfter) && !e.eventDone(plan.RepeatTripAfter) || featherRoute && step.Target.To == plan.StartFeather) {
		bag--
	}
	// The hero gate only checks the held shell. The purchased feather
	// is consumed before the gate and frees its own slot.
	if plan.ID == "hero-island-entry" && featherRoute && step.Target.To == 1000 && w.hasItem(e, 2414) && missing == 1 {
		bag = 0
	}
	// The stone takes one slot. The Forde feather is consumed before the hunt.
	if plan.ID == "hekisei-cave" && e.eventNow(plan.Event) && featherRoute && step.Target.To == 5000 && w.hasItem(e, 2768) && !w.hasItem(e, 2767) {
		bag = 1
	}
	// On the final Shinku trip the resident already holds the phoenix feather.
	// Using the transport feather frees its slot before the native exchange.
	if plan.ID == "shinku-cave" && featherRoute && step.Target.To == 30502 && w.hasItem(e, 2706) {
		bag = 0
	}
	if w.freeBagSlots(e) < missing+bag && e.pets.freeCount() >= plan.PetSlots {
		return residentQuestFare{needsBagSpace: true}, false
	}
	if e.pets.freeCount() < plan.PetSlots {
		return residentQuestFare{}, false
	}
	return quote, true
}

func (w *World) residentQuestTravelPet(e *entity) int {
	best, bestValue := -1, -1
	for slot, pet := range e.pets.Pets {
		if !w.residentBattlePetAvailable(e, slot) || pet.Level+12 < e.char.Level ||
			pet.HP*4 < w.petMaxHP(pet)*3 || w.petLoyalty(e, pet) < 45 {
			continue
		}
		if slot == e.pets.Battle {
			return slot
		}
		if value := w.residentBattlePetValue(e, pet); value > bestValue {
			best, bestValue = slot, value
		}
	}
	return best
}

func (w *World) residentQuestRecordInVillage(e *entity) bool {
	r := e.aiActor.resident
	record := w.elderPos(e)
	return record.Floor == r.circuit.villageFloor || record.Floor == r.circuit.homeFloor
}

func (w *World) residentQuestFeatherCount(e *entity, wanted string) int {
	count := 0
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if item := e.inv[slot]; item != nil {
			def := w.itemDef(item)
			if scriptItemMatches(def, w.itemName(item), wanted) {
				count += item.count()
			}
		}
	}
	return count
}

func (w *World) stepResidentQuestTravel(e *entity, plan activities.Plan) bool {
	r := e.aiActor.resident
	if r.script != nil && r.script.activityID == plan.ID && plan.RepeatTripAfter > 0 &&
		e.eventNow(plan.RepeatTripAfter) && !e.eventNow(plan.Event) &&
		w.stepResidentQuestResupply(e) {
		return true
	}
	quote, ok := w.residentQuestTravelQuote(e, plan)
	if quote.goldGap != nil {
		w.commitResidentGoldGap(e, plan.Title, quote.goldGap)
		return false
	}
	if !ok && quote.needsBagSpace && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && (e.char.Trans > 0 || plan.ID == "genou-cave" && e.eventNow(plan.Event)) && e.floor == fishingVillage {
		slot := w.residentSpareRiteSupply(e)
		if slot < 0 {
			food := 0
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				item := e.inv[i]
				if item != nil && !item.QuestReward && !item.Merged && residentMeat(w.itemDef(item)) {
					food += item.count()
					if item.count() == 1 && food > residentMeatReserve {
						slot = i
						break
					}
				}
			}
		}
		if slot >= 0 {
			w.dropItem(e, slot)
			if e.inv[slot] == nil {
				return true
			}
		}
	}
	if !ok {
		return false
	}
	p := e.aiActor
	if shop := quote.offer.shop; shop != nil {
		goal := residentCounter(shop)
		p.goal = "采购羽毛，准备前往" + plan.Title
		if !goal.reached(e.x, e.y) {
			if len(w.aiResidentPath(e, goal)) == 0 {
				p.resident.nextPetQuest = w.now().Add(2 * time.Minute)
				return false
			}
			w.walkAIResident(e, goal)
			return true
		}
		good := quote.offer.good
		w.face(e, shop)
		if !w.shopBuyUnits(e, shop, good, 1, good.price, true) {
			return false
		}
		if res := residentSelectedBid(r.intent).fundedDispatch; good.price > 0 && res != nil && res.Bid.Quest == plan.ID && w.validSupplyResume(e, res) {
			res.ticketPaid = true
			res.paidFeatherID = good.def.ID
		}
		if res := r.dispatchReceipt; res != nil && res.Bid.Quest == plan.ID && w.freightReceipt(e, res.Bid.Script) == res {
			w.noteFreightPayment(e, res, good.price)
		}
		if plan.ID == "hero-island-entry" {
			p.resident.rememberHeroFare(w.now().Add(20 * time.Minute))
		}
		w.recordAIProfile(p, "任务补给", fmt.Sprintf("为%s向%s买羽毛，实付 %d 石币", plan.Title, shop.name, good.price))
		w.itemsChanged(e)
		return true
	}
	// A route feather is only a prerequisite for the ordinary activity step.
	// Let that step consume it so we do not mistake route.To for StartFeather.
	if step, ok := w.residentActivityStep(e, plan); ok && step.Target.Action == "feather" {
		return false
	}
	if plan.StartFeather <= 0 {
		return false
	}
	resuming := w.canResumeFiveBrothersByFeather(e, plan)
	name := fmt.Sprintf("feather:%d", plan.StartFeather)
	slot, feather := w.residentScriptNamedItem(e, name)
	step, ready := w.playerActivityStep(e, plan)
	entrance := workflowEntrance(step.Target)
	contact := assistRoutePoint{e.floor, e.x, e.y}
	before := 0
	if feather != nil {
		before = feather.count()
	}
	if !w.residentScriptUseItem(e, []string{name}) || e.floor != plan.StartFeather {
		return false
	}
	if ready && step.Blocked == "" && entrance.Action == caveDepartureFeather && feather != nil &&
		(e.inv[slot] != feather || feather.count() < before) && residentCanLearnWorkflowTravel(e, plan, step, entrance) {
		w.recordResidentWorkflowTravel(e, plan, step, learnedWorkflowTravel{Entrance: entrance, Contact: contact,
			Landing: assistRoutePoint{e.floor, e.x, e.y}, Feather: feather.ID})
	}
	if slot := w.residentQuestTravelPet(e); slot >= 0 && slot != e.pets.Battle {
		e.pets.Battle = slot
		w.recordAIProfile(p, "战宠", "换上"+e.pets.Pets[slot].displayName()+"，继续"+plan.Title)
		w.petsChanged(e)
	}
	p.goal = "到达任务入口，准备接取" + plan.Title
	if resuming {
		p.goal = "保留智慧晶石，回到福尔德继续" + plan.Title
	}
	w.recordResidentTravel(e, p.goal)
	w.saveAIActor(e)
	return true
}

// Between paid legs use the same public hospital a resident visits on return
// from training. The second departure is still subject to the normal quote.
func (w *World) stepResidentQuestResupply(e *entity) bool {
	r := e.aiActor.resident
	circuit, side := r.circuit, r.doorOffset
	hp, _ := w.maxHPMP(e)
	switch e.floor {
	case circuit.villageFloor:
		petNeedsCare := w.residentQuestTravelPet(e) < 0 && w.petsHurt(e)
		if !petNeedsCare && decisionHP(e.char.HP, hp) >= 80 {
			return false
		}
		if r.clinicVisited || e.char.Gold < w.residentCashReserve(e) {
			return false
		}
		goal := circuit.enterClinic[side]
		if len(w.aiResidentPath(e, goal)) == 0 && !goal.reached(e.x, e.y) {
			return false
		}
		if !w.startResidentClinicScript(e) {
			return false
		}
		e.aiActor.goal = "先去医院恢复，再走任务下一段"
	case circuit.clinicFloor:
		if r.clinicVisited || !w.startResidentClinicScript(e) {
			w.walkAIResident(e, circuit.leaveClinic[side])
		}
	default:
		return false
	}
	return true
}

// A transfer can close the gap without dispatching a hunt or a sale.
// Only wait for the selected trip while its complete quote still fits.
// Do not renew either deadline or give the transfer a funding source.
func (w *World) waitForTransferredFare(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if e.floor != fishingVillage || !now.Before(r.nextPetQuest) || !w.fundedQuestInVillage(e) ||
		r.returning || r.script != nil || r.sharedAssist != nil || r.trainingRoute != nil || r.nativeRouteID != "" ||
		e.party != nil || residentHasFreight(e) || e.busy() || r.defeats != 0 || w.residentClinicBeforeMarket(e) {
		return false
	}
	res := r.workLedger.Resume
	if res.modelHunt != nil || res.marketFare != nil || res.freightFunded ||
		residentSelectedBid(r.intent).fundedDispatch != res || !r.nextPetQuest.Before(res.Deadline) ||
		!r.nextPetQuest.Before(r.intent.Until) || !w.validSupplyResume(e, res) {
		return false
	}
	for _, plan := range residentActivities {
		if plan.ID == res.Bid.Quest {
			q, ok := w.residentQuestTravelQuote(e, plan)
			if !ok || q.cost <= 0 {
				return false
			}
			e.aiActor.goal = "路费已足，在渔村等候原任务冷却"
			return true
		}
	}
	return false
}
