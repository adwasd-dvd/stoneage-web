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
	return w.residentQuestTravelQuoteObserved(e, plan, nil)
}

func (w *World) residentQuestTravelQuoteObserved(e *entity, plan activities.Plan, row *quest615Row) (residentQuestFare, bool) {
	if w.genouDepartureBlock(e, plan) != "" {
		if row != nil {
			row.travelExit = 1
		}
		return residentQuestFare{}, false
	}
	r := e.aiActor.resident
	step, stepOK := w.residentActivityStep(e, plan)
	// The Jaja leg needs two held tickets to the same village. A quote
	// for just the first flight cannot resolve a blocked departure.
	if plan.ID == foobaPlan && e.floor == 3000 && step.Blocked != "" {
		if row != nil {
			row.travelExit = 2
		}
		return residentQuestFare{}, false
	}
	featherRoute := stepOK && step.Target.Action == "feather"
	if plan.ID == "dark-cave-entry" && (!featherRoute || step.Lack == nil || step.Lack.Name != fordeFeather || w.residentBlessingCandidate(e, nil) == nil || w.freeBagSlots(e) < 3 || w.automaticWarpBlocked(e)) {
		if row != nil {
			row.travelExit = 3
		}
		return residentQuestFare{}, false
	}
	resuming := w.canResumeFiveBrothersByFeather(e, plan)
	atDeparture := e.floor == r.circuit.villageFloor || resuming && w.playerAtCaveDeparture(e)
	if plan.StartFeather <= 0 && !featherRoute || !atDeparture || e.char.Level < plan.Level ||
		e.eventNow(plan.Event) && !resuming && !featherRoute ||
		w.nativeActivityComplete(e, plan) || w.questFeatherWouldDiscardItems(e) ||
		residentHasFreight(e) || !r.livelihoodDue().IsZero() || !e.eventNow(plan.Event) && !plan.EntryReady(e.eventDone) {
		if row != nil {
			row.travelExit = 4
		}
		return residentQuestFare{}, false
	}
	if w.residentQuestDepartureBlock(e) != "" {
		if row != nil {
			row.travelExit = 5
		}
		return residentQuestFare{}, false
	}
	if w.residentQuestTrialBlock(e, plan) != "" {
		if row != nil {
			row.travelExit = 6
		}
		return residentQuestFare{}, false
	}

	// Keep the character's clinic reserve, debt repayment and working
	// money aside for supplies during and after the trip.
	working := w.residentTravelWorkingGold(e, plan)
	budget := w.residentDiscretionaryGold(e) - working
	if plan.RepeatTripAfter > 0 && !w.residentQuestRecordInVillage(e) {
		if row != nil {
			row.travelExit = 7
		}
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
			if row != nil {
				row.travelExit = 8
			}
			return residentQuestFare{}, false
		}
		// Price the whole itinerary even when the first ticket is beyond
		// today's budget. A later leg may be unsold or already in the bag.
		offer := w.residentFeatherOffer(e, e.floor, wanted, maxGold(e.char.Trans))
		if offer.shop == nil || offer.good.price > 0 && plan.ID == "shinku-cave" && floor == 3300 &&
			step.Phase == "collect" && w.holdShinkuFare(e) {
			if row != nil {
				row.travelExit = 9
			}
			return residentQuestFare{}, false
		}
		if quote.offer.shop == nil {
			quote.offer = offer
		}
		quote.cost += offer.good.price
		missing++
	}
	if missing > 0 && quote.cost > 0 {
		fee := heroStorageReserve(e, plan)
		working += fee
		budget -= fee
	}
	if missing > 0 && quote.cost > budget {
		// The spendable amount is clamped to zero. Include the protected
		// balance only once, and never offer a partial purchase.
		target := w.residentProtectedGold(e) + working + quote.cost
		if row != nil {
			row.travelExit = 10
		}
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
				if row != nil {
					row.travelExit = 11
				}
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
		if row != nil {
			row.travelExit = 12
		}
		return residentQuestFare{needsBagSpace: true}, false
	}
	if e.pets.freeCount() < plan.PetSlots {
		if row != nil {
			row.travelExit = 13
		}
		return residentQuestFare{}, false
	}
	if row != nil {
		row.travelExit = 14
	}
	return quote, true
}

// A ledger handback may outlive its quote. Only check a missing ticket
// on the current leg. Held tickets, the public road and the free gate
// have their own checks. A fresh bid can still start saving for the fare.
func (w *World) deferHeroFeatherDispatch(e *entity, bid residentBid) bool {
	if bid.Goal != "quest" || bid.Quest != "hero-island-entry" {
		return false
	}
	plan, found := playerAssistPlan(playerQuestPrefix + bid.Quest)
	if !found {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Lack == nil || step.Lack.Name != "feather:1000" {
		return false
	}
	q, ready := w.residentQuestTravelQuote(e, plan)
	return !ready && !q.needsBagSpace
}

// The Shinku hand-in and initial acceptance have their own fares. Only the
// missing Uru flight after acceptance can repeat this paid, fatal journey.
func (w *World) holdShinkuFare(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	loss := r.shinkuLoss
	if loss == nil || !now.Before(loss.at.Add(residentScriptFailMemory)) ||
		e.aiActor.owner != nil || e.assistTask != nil || e.floor != fishingVillage ||
		!e.eventNow(40) || e.eventDone(40) || w.hasItem(e, 2706) {
		return false
	}
	return now.Before(loss.at.Add(residentScriptDeathHold)) || !w.residentTrainingLoadout(e).saferForPaidRetry(loss.loadout)
}

func (w *World) residentQuestDepartureBlock(e *entity) string {
	if e.aiActor.resident.returning || e.party != nil || e.bus != nil {
		return "等待返程、队伍或载具行程结束"
	}
	hp, _ := w.maxHPMP(e)
	if decisionHP(e.char.HP, hp) < 80 {
		return "等待人物耐久恢复至八成"
	}
	if w.residentQuestTravelPet(e) < 0 {
		return "等待可出行战宠"
	}
	return ""
}

func (w *World) residentQuestTravelPet(e *entity) int {
	return w.pickQuestTravelPet(e, false)
}

func (w *World) pickQuestTravelPet(e *entity, escort bool) int {
	best, bestValue := -1, -1
	for slot, pet := range e.pets.Pets {
		if !w.residentBattlePetAvailable(e, slot) || pet.Level+12 < e.char.Level ||
			pet.HP*4 < w.petMaxHP(pet)*3 || w.petLoyalty(e, pet) < 45 {
			continue
		}
		if slot == e.pets.Battle {
			return slot
		}
		if escort && (w.kinzoPetReserved(e, slot) || w.residentLevelsPet(e, pet) || w.residentSeaReadinessBlocks(e, slot)) {
			continue
		}
		if value := w.residentBattlePetValue(e, pet); value > bestValue {
			best, bestValue = slot, value
		}
	}
	return best
}

// The Hero Island ticket is consumed by a route step, not useResidentStartFeather.
// Recheck the actual roster on landing. Quoting a fare must never switch pets.
func (w *World) equipHeroEscort(e *entity) {
	if !isResident(e) || e.aiActor.owner != nil || e.assistTask != nil || e.pets == nil ||
		e.party != nil || e.fight != nil || w.pendingCavePair(e) {
		return
	}
	r := e.aiActor.resident
	current := w.petAt(e, e.pets.Battle)
	if r.intent.Goal == "pet" || r.script != nil && r.script.battleChosen ||
		w.residentLevelsPet(e, current) || w.assistPetSwapHolds(e) || w.residentPetSwapHolds(e) ||
		current != nil && w.kinzoPetReserved(e, e.pets.Battle) {
		return
	}
	slot := w.pickQuestTravelPet(e, true)
	if slot < 0 || slot == e.pets.Battle {
		return
	}
	pet := w.petAt(e, slot)
	// A nominally higher level is not evidence of a stronger escort.
	// Apply the same upgrade margin as improveResidentBattlePet.
	before := 0
	if current != nil && current.HP > 0 {
		before = w.residentBattlePetValue(e, current)
	}
	if value := w.residentBattlePetValue(e, pet); value <= before || value*100 < before*115 {
		return
	}
	if w.requestPetState(e, slot, "battle") {
		w.recordAIProfile(e.aiActor, "战宠", "换上"+pet.displayName()+"护送英雄岛行程")
	}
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

// A paid trip can resume with a held ticket or a free walk. Only a
// confirmed flight clears the departure item. Neither step can buy.
type residentGenouTrip struct {
	DepartureItem int       `json:"departureItem,omitempty"`
	Script        string    `json:"script"`
	Until         time.Time `json:"until"`
}

func (i residentIntent) genouTrip() *residentGenouTrip {
	if a := i.genouReload; a != nil && i == (residentIntent{genouReload: a}) {
		return a
	}
	proof, bid := i.genou, residentSelectedBid(i)
	if proof == nil || proof.program == nil || !proof.until.Equal(i.Until) ||
		bid.Goal != "quest" || bid.Quest != "genou-cave" || (bid.Script != "" && bid.Script != proof.program.ID) {
		return nil
	}
	trip := &residentGenouTrip{Script: proof.program.ID, Until: proof.until}
	if proof.ticket != nil {
		trip.DepartureItem = proof.ticket.ID
	}
	return trip
}

type residentGenouEntry struct {
	landed  time.Time // Live flight only. Never restored or extended by a retry.
	program *activities.Script
	ticket  *Item
	until   time.Time
}

func (w *World) continuePaidGenou(e *entity) bool {
	const id = "genou-cave"
	r, now := e.aiActor.resident, w.now()
	proof := r.intent.genou
	r.intent.genou = nil
	bid := residentSelectedBid(r.intent)
	program := w.aiActors.activityScripts[id]
	if w.aiActors.activeScriptTrials >= 6 || proof == nil || proof.ticket != nil || !proof.until.Equal(r.intent.Until) || now.Before(proof.until) || !now.Before(proof.until.Add(residentStepGap)) ||
		bid.Goal != "quest" || bid.Quest != id || program == nil || proof.program != program || w.aiActors.scripts[program.ID] != program || (bid.Script != "" && bid.Script != program.ID) {
		return false
	}
	return w.stepPaidGenouTrip(e, program, bid, nil)
}

// A cold arrival can wait for a slot only until the original decision.
// It carries no ranking, purchase request or right to prepare supplies.
func (w *World) resumeReloadedGenou(e *entity, a *residentGenouTrip) bool {
	const id = "genou-cave"
	program := w.aiActors.activityScripts[id]
	if program == nil || program.ID != a.Script || w.aiActors.scripts[program.ID] != program ||
		len(program.Code) != 1 || scriptArg(program.Code[0], 0) != "activity" || scriptArg(program.Code[0], 1) != id ||
		!w.now().Before(a.Until.Add(residentStepGap)) {
		return false
	}
	return w.stepPaidGenouTrip(e, program, residentBid{Goal: "quest", Quest: id, Script: program.ID}, a)
}

// A short interaction cooldown must not hand a paid landing to the
// training fallback. Only wait for this dispatch, within two resident
// steps of the flight. The normal selector still owns the next action.
func (w *World) waitForFundedGenou(e *entity) bool {
	r := e.aiActor.resident
	proof, bid := r.intent.genou, residentSelectedBid(r.intent)
	res := bid.fundedDispatch
	if proof == nil || proof.ticket != nil || proof.landed.IsZero() || !proof.until.Equal(r.intent.Until) ||
		!w.now().Before(r.nextPetQuest) || r.nextPetQuest.After(proof.landed.Add(2*residentStepGap)) ||
		!r.nextPetQuest.Before(proof.until) || res == nil || !res.ticketPaid || !res.fundedActivity() ||
		!r.nextPetQuest.Before(res.Deadline) || bid.Quest != "genou-cave" || !w.validSupplyResume(e, res) ||
		proof.program != w.aiActors.activityScripts[bid.Quest] || w.residentActivityCoolingAfterDeath(e, proof.program) {
		return false
	}
	plan, onward := w.paidGenouLeg(e, proof.program, bid)
	return onward != nil && onward.ID == res.paidFeatherID && w.genouGateBlock(e) == "" && w.genouArrivalReady(e, plan)
}

func (w *World) paidGenouLeg(e *entity, program *activities.Script, bid residentBid) (activities.Plan, *Item) {
	const id = "genou-cave"
	r := e.aiActor.resident
	if r.returning || r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil || r.afterSupply != nil || r.dispatchReceipt != nil || e.assistTask != nil ||
		e.aiActor.owner != nil || e.aiActor.retiring || e.busy() || e.party != nil || e.window != nil || e.bus != nil || w.residentTripCommitment(e) != "" ||
		!r.livelihoodDue().IsZero() || w.fixedResidentReadyForRebirth(e) || w.residentWorkBlocked(e, bid) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: program.ID}) {
		return activities.Plan{}, nil
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + id)
	hp, _ := w.maxHPMP(e)
	if !ok || !plan.EntryReady(e.eventDone) || e.eventNow(plan.Event) || e.eventNow(plan.RepeatTripAfter) || e.eventDone(plan.RepeatTripAfter) ||
		!w.residentQuestRecordInVillage(e) || decisionHP(e.char.HP, hp) < 80 || w.residentQuestTravelPet(e) < 0 || w.residentDiscretionaryGold(e) < w.residentTravelWorkingGold(e, plan) {
		return activities.Plan{}, nil
	}
	name := fmt.Sprintf("feather:%d", plan.StartFeather)
	_, onward := w.residentScriptNamedItem(e, name)
	if onward == nil || onward.QuestReward {
		return activities.Plan{}, nil
	}
	return plan, onward
}

func (w *World) genouArrivalReady(e *entity, plan activities.Plan) bool {
	if e.floor != plan.StartFeather {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Blocked != "" || step.Phase != "accept" || step.Target.Action != "walk" || step.Target.Floor != e.floor {
		return false
	}
	prep, gap := w.residentActivityStartCheck(e, plan, step)
	return gap == nil && len(prep) == 0
}

func (w *World) stepPaidGenouTrip(e *entity, program *activities.Script, bid residentBid, arrival *residentGenouTrip) bool {
	const id = "genou-cave"
	r := e.aiActor.resident
	plan, onward := w.paidGenouLeg(e, program, bid)
	if onward == nil {
		return false
	}
	if arrival != nil && arrival.DepartureItem != 0 {
		if !w.now().Before(arrival.Until) || e.floor != r.circuit.villageFloor || onward.ID != arrival.DepartureItem ||
			w.now().Before(r.nextPetQuest) || w.residentActivityCoolingAfterDeath(e, program) || w.automaticWarpBlocked(e) {
			return false
		}
		quote, ready := w.residentQuestTravelQuote(e, plan)
		if !ready || quote.offer.shop != nil || quote.cost != 0 {
			return false
		}
		// Both the departure and the next leg need ordinary tickets.
		available := 0
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			if item := e.inv[slot]; item != nil && item.ID == arrival.DepartureItem && !item.QuestReward {
				available += item.count()
			}
		}
		return available >= 2 && w.useResidentStartFeather(e, plan, arrival)
	}
	if !w.genouArrivalReady(e, plan) {
		return false
	}
	if w.aiActors.activeScriptTrials >= 6 {
		if arrival == nil || !w.now().Before(arrival.Until) || w.now().Before(r.nextPetQuest) || w.residentActivityCoolingAfterDeath(e, program) {
			return false
		}
		r.intent.genouReload = arrival
		return true
	}
	return w.tryResidentActivityScript(e, program, id, false)
}

// A paid flight to Uru can leave just three slots for corridor drops
// and the Phoenix feather. Pack one extra slot if possible, without
// changing the fare, delaying the trip or authorizing a later purchase.
func (w *World) packShinkuRations(e *entity, offer residentSupplyPurchase) {
	const smallMeat = 1234
	r := e.aiActor.resident
	b := residentSelectedBid(r.intent)
	if e.floor != fishingVillage || !e.eventNow(40) || w.hasItem(e, 2706) ||
		w.freeBagSlots(e) != 3 || b.Goal != "quest" || b.Quest != "shinku-cave" || !w.now().Before(r.intent.Until) ||
		w.residentLedgerMode() != residentLedgerOn || w.residentWorkBlocked(e, b) || w.residentTripCommitment(e) != "" ||
		offer.good.def == nil || !scriptItemMatches(offer.good.def, offer.good.def.Name, "feather:3300") {
		return
	}
	program := w.aiActors.activityScripts[b.Quest]
	if program == nil || b.Script != "" && b.Script != program.ID || w.now().Before(r.nextPetQuest) || w.residentActivityCoolingAfterDeath(e, program) {
		return
	}
	_, onward := w.residentScriptNamedItem(e, "feather:30502")
	if onward == nil || onward.QuestReward || !residentMeat(w.game.Items[smallMeat]) || w.residentMaterialNeeded(e, w.game.Items[smallMeat]) {
		return
	}
	w.stackResidentPiles(e, 4, smallMeat)
}

func (w *World) stepResidentQuestTravel(e *entity, plan activities.Plan) bool {
	r := e.aiActor.resident
	// The walking fallback may run without a loaded activity program.
	if plan.ID == "genou-cave" && w.now().Before(r.nativeRouteFees[genouDeathHoldKey]) {
		return false
	}
	if r.script != nil && r.script.activityID == plan.ID && plan.RepeatTripAfter > 0 &&
		e.eventNow(plan.RepeatTripAfter) && !e.eventNow(plan.Event) &&
		w.stepResidentQuestResupply(e) {
		return true
	}
	res := r.unpaidHeroBagReturn()
	if res != nil && plan.ID == heroBagReturnQuest {
		if clinic := res.heroBagReturn.clinic; clinic != nil && clinic.phase != heroBagClinicExited {
			return false // The visit holds the attempt, never the right to buy here.
		}
	}
	quote, ok := w.residentQuestTravelQuote(e, plan)
	if res != nil && plan.ID == heroBagReturnQuest {
		// Use the real counter, with its current full itinerary and reserve
		// checks. This handback cannot book another savings goal or buy
		// a changed offer, even before the next ledger observation.
		step, hasStep := w.residentActivityStep(e, plan)
		if !ok || !res.heroBagReturn.returned || e.floor != fishingVillage || r.returning || w.now().Before(r.nextPetQuest) ||
			!hasStep || step.Target.Action != "feather" || step.Target.To != 1000 || step.Lack == nil || step.Lack.Name != heroBagReturnFeather ||
			!w.canKeepHeroBagFare(e, r.workLedger, res) || quote.offer != res.heroBagFare.offer || quote.cost != quote.offer.good.price {
			return false
		}
	}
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
		atCounter := goal.reached(e.x, e.y)
		if !atCounter && len(w.aiResidentPath(e, goal)) == 0 {
			p.resident.nextPetQuest = w.now().Add(2 * time.Minute)
			return false
		}
		if plan.ID == "shinku-cave" {
			w.packShinkuRations(e, quote.offer)
		}
		if !atCounter {
			w.walkAIResident(e, goal)
			return true
		}
		good := quote.offer.good
		if plan.ID == "hero-island-entry" && good.price > 0 && needsHeroStorage(e) {
			p.goal = heroStorageBlocked
			// Do not keep bidding for a paid trip at a blocked counter.
			until := w.now().Add(2 * time.Minute)
			if r.nextPetQuest.Before(until) {
				r.nextPetQuest = until
			}
			return false
		}
		if t := r.intent.heroStorage; t != nil && plan.ID == "hero-island-entry" && good.price > 0 && !w.rescueStorageCheckout(e, t) {
			p.goal = "寄放后救援条件已变或来不及出发，暂不购票"
			return false
		}
		// Keep the quote available during selection and travel. Reject only
		// the actual repeat charge if the lost trip still has no slot.
		if plan.ID == "hero-island-entry" && good.price > 0 && w.heroEntrySlotBlocked(e) {
			p.goal = "上次入岛后任务名额已满，等有空位再买羽毛"
			// Give the current bid one alternative interval at the counter.
			// Requote normally on every step. This does not reserve a seat.
			now, bid := w.now(), residentSelectedBid(r.intent)
			if bid.Goal == "quest" && bid.Quest == plan.ID && bid.Script == residentHeroIslandEntryScript.ID && now.Before(r.intent.Until) {
				if r.intent.heroSlotWait == nil {
					until := now.Add(residentWaitAlternativeGap)
					r.intent.heroSlotWait = &until
				}
				return now.Before(*r.intent.heroSlotWait)
			}
			return false
		}
		w.face(e, shop)
		if !w.shopBuyUnits(e, shop, good, 1, good.price, true) {
			return false
		}
		if plan.ID == "shinku-cave" && good.price > 0 && e.floor == fishingVillage &&
			e.eventNow(40) && !e.eventDone(40) && !w.hasItem(e, 2706) && e.aiActor.owner == nil &&
			scriptItemMatches(good.def, good.def.Name, "feather:3300") {
			_, ticket := w.residentScriptNamedItem(e, "feather:3300")
			if ticket != nil && ticket.ID == good.def.ID && !ticket.QuestReward {
				r.shinkuTicket = ticket
			}
		}
		if plan.ID == "genou-cave" && good.price > 0 && !e.eventNow(plan.Event) && !e.eventNow(plan.RepeatTripAfter) && !e.eventDone(plan.RepeatTripAfter) {
			bid := residentSelectedBid(r.intent)
			program := w.aiActors.activityScripts[plan.ID]
			_, ticket := w.residentScriptNamedItem(e, fmt.Sprintf("feather:%d", plan.StartFeather))
			if ticket != nil && ticket.ID == good.def.ID && !ticket.QuestReward && program != nil && bid.Goal == "quest" && bid.Quest == plan.ID && (bid.Script == "" || bid.Script == program.ID) && w.now().Before(r.intent.Until) {
				r.intent.genou = &residentGenouEntry{program: program, ticket: ticket, until: r.intent.Until}
			}
		}
		if res := residentSelectedBid(r.intent).fundedDispatch; good.price > 0 && res != nil && res.Bid.Quest == plan.ID && w.validSupplyResume(e, res) {
			res.ticketPaid = true
			res.paidFeatherID = good.def.ID
		}
		if res := r.dispatchReceipt; res != nil && res.Bid.Quest == plan.ID && w.freightReceipt(e, res.Bid.Script) == res {
			w.noteFreightPayment(e, res, good.price)
		}
		if plan.ID == "hero-island-entry" {
			until := w.now().Add(20 * time.Minute)
			r.paidHeroFare(until)
			selected := residentSelectedBid(r.intent)
			primary := selected.Goal == "quest" && selected.Quest == plan.ID && selected.Script == residentHeroIslandEntryScript.ID
			fallback := r.intent.heroFallback
			if good.price > 0 && (primary || fallback != nil && fallback.until.IsZero()) {
				_, ticket := w.residentScriptNamedItem(e, "feather:1000")
				if ticket != nil && ticket.ID == good.def.ID && !ticket.QuestReward {
					r.intent.heroFeather = ticket
					if fallback != nil {
						fallback.until = until
					} else if res := selected.fundedDispatch; res != nil && res.ticketPaid && res.paidFeatherID == ticket.ID &&
						res.Deadline.Equal(r.intent.Until) && !w.now().Add(2*residentStepGap).Before(res.Deadline) && w.validSupplyResume(e, res) {
						r.intent.heroTakeoff = &residentHeroTakeoff{
							res: res, ticket: ticket, program: w.aiActors.activityScripts[plan.ID],
							deadline: res.Deadline, fare: until,
						}
					}
				}
			}
		}
		w.recordAIProfile(p, "任务补给", fmt.Sprintf("为%s向%s买羽毛，实付 %d 石币", plan.Title, shop.name, good.price))
		w.itemsChanged(e)
		return true
	}
	return w.useResidentStartFeather(e, plan, nil)
}

// This leg can use a held feather only. Keep shopping and making space in
// stepResidentQuestTravel, where the resident chose to prepare the trip.
func (w *World) useResidentStartFeather(e *entity, plan activities.Plan, trip *residentGenouTrip) bool {
	p := e.aiActor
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
	if plan.ID == "genou-cave" && feather != nil && !feather.QuestReward && (e.inv[slot] != feather || feather.count() < before) {
		if proof := p.resident.intent.genou; proof != nil && proof.ticket == feather && w.now().Before(proof.until) {
			proof.ticket = nil
			proof.landed = w.now()
		} else if trip != nil && feather.ID == trip.DepartureItem && w.now().Before(trip.Until) {
			p.resident.intent.genouReload = &residentGenouTrip{Script: trip.Script, Until: trip.Until}
		}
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

// Fixed-campaign residents can continue the native gate task on the public
// road when the ordinary Samugir feather is outside their travel budget.
func (w *World) residentHeroEntryWalk(e *entity, plan activities.Plan, step activities.Step, previewExit bool) (activities.Step, bool) {
	if (e.floor != fishingVillage && e.floor != fishingOutskirts) ||
		w.aiActors == nil || !w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) ||
		e.char.Level < plan.Level || w.exBagEntries(e, 2414) == 0 || residentHasFreight(e) {
		return activities.Step{}, false
	}
	var goal aiWaypoint
	var checkpoints []activities.Point
	if e.floor == fishingVillage {
		const feather = "feather:1000"
		budget := w.residentDiscretionaryGold(e) - w.residentTravelWorkingGold(e, plan)
		if step.Target.Action != "feather" || step.Target.To != samugirCircuit.villageFloor ||
			step.Blocked == "" || w.residentQuestFeatherCount(e, feather) != 0 ||
			w.residentFeatherOffer(e, e.floor, feather, budget).shop != nil {
			return activities.Step{}, false
		}
		goal = w.fishingResidentCircuit().leaveVillage[e.aiActor.resident.doorOffset]
	} else {
		// Only an active entry task or its village departure preview may
		// continue the road. Don't offer this walk to a trainee already outside.
		run := e.aiActor.resident.script
		if !previewExit && (run == nil || run.activityID != plan.ID) {
			return activities.Step{}, false
		}
		goal = freightToSamugir[len(freightToSamugir)-1]
		checkpoints = make([]activities.Point, 0, len(freightToSamugir)-1)
		for _, waypoint := range freightToSamugir[:len(freightToSamugir)-1] {
			checkpoints = append(checkpoints, activities.Point{waypoint.x, waypoint.y})
		}
	}
	warp, ok := w.game.WarpAt(e.floor, goal.x, goal.y)
	if !ok || warp.ToFloor != goal.exitFloor || warp.Free != "" {
		return activities.Step{}, false
	}
	return activities.Step{
		PlanID: plan.ID, Plan: plan.Title, Phase: "travel", Task: "沿公共道路步行前往萨姆吉尔",
		Blocked: w.residentQuestDepartureBlock(e),
		Target: activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y},
			To: goal.exitFloor, Action: "walk", Checkpoints: checkpoints, ExactCheckpoints: true},
	}, true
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

// A cold load keeps the interrupted quest but loses its intent. Recheck the
// original dispatch before ranking new work, then once more at the destination.
// Neither check restores permission to spend.
func (w *World) resumeReloadedShinku(e *entity, arrival *residentWorkResume) bool {
	r := e.aiActor.resident
	l := r.workLedger
	if l == nil || l.Resume == nil || l.observed && arrival != l.Resume || w.residentLedgerMode() != residentLedgerOn ||
		l.fromPreviousLife(e) || len(l.Stack) != 0 {
		return false
	}
	res, now := l.Resume, w.now()
	const id = "shinku-cave"
	if res.Bid.Quest != id || !res.fundedActivity() || res.Tries != 1 || now.Before(res.Since) ||
		!now.Before(res.NextTry) || w.staleFundedActivity(res, now) || w.residentWorkBlocked(e, res.Bid) ||
		res.ticketPaid || res.paidFeatherID != 0 || res.ticketReturn || res.marketFare != nil || res.Bid.fundedDispatch != nil {
		return false
	}
	if x := l.entry(res.Entry); x != nil && (x.Key != res.Key || residentWorkClosed(x.Status)) {
		return false
	}
	if r.intent.Goal != "" || r.script != nil || r.scriptCheckpoint != nil || r.afterSupply != nil ||
		r.returning || r.sharedAssist != nil || e.assistTask != nil || e.busy() || e.party != nil || e.bus != nil ||
		e.aiActor.owner != nil || e.aiActor.retiring || w.aiActors.activeScriptTrials >= 6 ||
		w.residentTripCommitment(e) != "" || !r.livelihoodDue().IsZero() {
		return false
	}
	for _, plan := range residentActivities {
		if plan.ID != id {
			continue
		}
		hp, _ := w.maxHPMP(e)
		depart := !l.observed && arrival == nil && e.floor == fishingVillage
		if !depart && e.floor != plan.StartFeather {
			return false
		}
		if e.eventNow(plan.Event) || w.nativeActivityComplete(e, plan) ||
			!plan.EntryReady(e.eventDone) || e.char.Level < plan.Level || w.questFeatherWouldDiscardItems(e) ||
			decisionHP(e.char.HP, hp) < 80 || w.residentQuestTravelPet(e) < 0 ||
			w.residentDiscretionaryGold(e) < w.residentTravelWorkingGold(e, plan) {
			return false
		}
		// Check the same slot the script will use, including the onward legs.
		for _, leg := range plan.EntryFeathers {
			_, ticket := w.residentScriptNamedItem(e, fmt.Sprintf("feather:%d", leg))
			if ticket == nil || ticket.QuestReward {
				return false
			}
		}
		if depart {
			return w.departReloadedShinku(e, plan, res)
		}
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Blocked != "" || step.Phase != "accept" || step.Target.Floor != e.floor {
			return false
		}
		if remedies, gap := w.residentActivityStartCheck(e, plan, step); gap != nil || len(remedies) != 0 {
			return false
		}
		if !w.now().Before(res.Deadline) || !w.tryResidentActivityScript(e, w.aiActors.activityScripts[id], id, false) {
			return false
		}
		// The first observation only primes the ledger. Settle the actual
		// start now, even if the next observation is past the deadline.
		if run := r.script; run != nil && run.activityID == id && run.entryID == res.Bid.Script && l.Resume == res {
			w.recordResidentWorkResume(e, l, w.residentCurrentWork(e))
		}
		return true
	}
	return false
}

func (w *World) departReloadedShinku(e *entity, plan activities.Plan, res *residentWorkResume) bool {
	r := e.aiActor.resident
	if w.automaticWarpBlocked(e) || w.now().Before(r.nextPetQuest) || w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[plan.ID]) {
		return false
	}
	name := fmt.Sprintf("feather:%d", plan.StartFeather)
	_, ticket := w.residentScriptNamedItem(e, name)
	if ticket == nil || ticket.QuestReward {
		return false
	}
	quote, ready := w.residentQuestTravelQuote(e, plan)
	if !ready || quote.cost != 0 || quote.offer.shop != nil || quote.goldGap != nil || quote.needsBagSpace {
		return false
	}
	before := w.residentQuestFeatherCount(e, name)
	if !w.now().Before(res.Deadline) || !w.useResidentStartFeather(e, plan, nil) {
		return false
	}
	if w.residentQuestFeatherCount(e, name) == before-1 {
		r.shinkuArrival = res
	}
	return true
}

// Keep the shorter dispatch deadline for takeoff. Once landed the fare
// deadline bounds the free walk, just as on an uninterrupted trip.
type residentHeroDeparture struct {
	Item      int       `json:"item"`
	Until     time.Time `json:"until"`
	FareUntil time.Time `json:"fareUntil"`
}

func (d *residentHeroDeparture) valid(now, fare time.Time) bool {
	return d.Item > 0 && now.Before(d.Until) && now.Before(fare) && d.FareUntil.Equal(fare)
}

func (w *World) heroDepartureTicket(e *entity, d *residentHeroDeparture) *Item {
	r := e.aiActor.resident
	if e.floor != r.circuit.villageFloor || !d.valid(w.now(), r.nativeRouteFees[heroEntryFareKey]) {
		return nil
	}
	_, ticket := w.residentScriptNamedItem(e, "feather:1000")
	if ticket == nil || ticket.ID != d.Item || ticket.QuestReward {
		return nil
	}
	return ticket
}

func (w *World) heroDepartureCheckpoint(e *entity, i residentIntent, fare time.Time) *residentHeroDeparture {
	if d := i.heroDeparture; d != nil && i == (residentIntent{heroDeparture: d}) && w.heroDepartureTicket(e, d) != nil {
		return d
	}
	if i.heroFallback == nil || i.heroFeather == nil || !i.paidHeroWalk(fare) {
		return nil
	}
	d := &residentHeroDeparture{Item: i.heroFeather.ID, Until: i.Until, FareUntil: fare}
	if w.heroDepartureTicket(e, d) != i.heroFeather {
		return nil
	}
	return d
}

func (intent residentIntent) paidHeroWalk(until time.Time) bool {
	if fallback := intent.heroFallback; fallback != nil {
		return fallback.ranking == intent.Ranking && fallback.goal == intent.Goal && fallback.until.Equal(until)
	}
	if intent.heroReload != nil {
		return intent.Goal == "" && intent.Ranking == nil && intent.heroReload.Equal(until)
	}
	selected := residentSelectedBid(intent)
	return selected.Goal == "quest" && selected.Quest == "hero-island-entry" && selected.Script == residentHeroIslandEntryScript.ID
}

// A purchase uses up the decision that made it. If the very next turn
// crosses the funding deadline, use only the free flight, never the old bid.
func (w *World) takePaidHeroFlight(e *entity, proof *residentHeroTakeoff) bool {
	r, now := e.aiActor.resident, w.now()
	l, res, bid := r.workLedger, proof.res, residentSelectedBid(r.intent)
	if now.Before(proof.deadline) || !now.Before(proof.deadline.Add(residentStepGap)) ||
		!r.intent.Until.Equal(proof.deadline) || !res.Deadline.Equal(proof.deadline) ||
		l == nil || w.residentLedgerMode() != residentLedgerOn || l.fromPreviousLife(e) || l.Resume != res ||
		!res.fundedActivity() || !res.ticketPaid || res.paidFeatherID != proof.ticket.ID ||
		bid.fundedDispatch != res || bid.Quest != res.Bid.Quest || bid.Script != res.Bid.Script ||
		w.aiActors.activityScripts[bid.Quest] != proof.program || !r.intent.paidHeroWalk(proof.fare) ||
		r.intent.heroFallback != nil || r.intent.heroReload != nil || r.intent.heroFeather != proof.ticket ||
		r.defeats > 0 || r.circuit == nil || needsHeroStorage(e) || residentHasFreight(e) {
		return false
	}
	if entry := l.entry(res.Entry); entry != nil && residentWorkClosed(entry.Status) {
		return false
	}
	d := &residentHeroDeparture{Item: proof.ticket.ID, Until: proof.deadline.Add(residentStepGap), FareUntil: proof.fare}
	if w.heroDepartureTicket(e, d) != proof.ticket || !w.continuePaidHeroTrip(e, d) {
		return false
	}
	if r.intent.heroGate && e.floor == 1000 && l.Resume == res {
		// Consumption resumed the live quest. Settle it before the ledger
		// expires the funding frame at the end of this turn.
		w.recordResidentWorkResume(e, l, residentWorkItem{Key: res.Key, Title: res.Title})
	}
	return true
}

// Neither a fare cooldown nor a saved ranking alone can start a trip.
func (w *World) continuePaidHeroTrip(e *entity, departure *residentHeroDeparture) bool {
	const id = "hero-island-entry"
	r, now := e.aiActor.resident, w.now()
	if departure == nil && !r.intent.paidHeroWalk(r.nativeRouteFees[heroEntryFareKey]) {
		return false
	}
	// This key only checks the ledger. Never dispatch it as a scored action.
	bid := residentBid{Goal: "quest", Quest: id, Script: residentHeroIslandEntryScript.ID}
	program := w.aiActors.activityScripts[id]
	if program == nil || program.ID != bid.Script || w.aiActors.scripts[program.ID] != program ||
		!now.Before(r.nativeRouteFees[heroEntryFareKey]) || now.Before(r.nextPetQuest) || r.returning ||
		r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil || e.assistTask != nil || e.aiActor.owner != nil || e.aiActor.retiring ||
		e.busy() || e.party != nil || e.window != nil || e.bus != nil || w.residentTripCommitment(e) != "" ||
		!r.livelihoodDue().IsZero() || w.fixedResidentReadyForRebirth(e) || w.residentWorkBlocked(e, bid) || w.residentActivityCoolingAfterDeath(e, program) {
		return false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + id)
	hp, _ := w.maxHPMP(e)
	if !ok || w.nativeActivityComplete(e, plan) || decisionHP(e.char.HP, hp) < 80 || w.residentQuestTravelPet(e) < 0 ||
		w.residentDiscretionaryGold(e) < w.residentTravelWorkingGold(e, plan) {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Blocked != "" || step.Target.Floor != e.floor {
		return false
	}
	if prep, gap := w.residentActivityStartCheck(e, plan, step); gap != nil || len(prep) != 0 {
		return false
	}
	if departure != nil {
		ticket := w.heroDepartureTicket(e, departure)
		if step.Target.Action != "feather" || step.Target.To != 1000 || w.automaticWarpBlocked(e) || r.afterSupply != nil || ticket == nil {
			return false
		}
		quote, ready := w.residentQuestTravelQuote(e, plan)
		if !ready || quote.cost != 0 || quote.offer.shop != nil {
			return false
		}
		// Use the ordinary flight's identity and actual consumption checks.
		// A restored flight has no live ticket pointer or rescue dispatch.
		reloaded := r.intent.heroFeather == nil
		r.intent.heroFeather = ticket
		acted := w.executeResidentActivity(e, plan, step)
		r.intent.heroFeather = nil
		if reloaded && r.intent.heroGate {
			r.intent.heroReload = &departure.FareUntil
		}
		return acted
	}
	if step.Target.Action != "gate" || step.Target.To != plan.CompletionFloor {
		return false
	}
	n := w.residentActivityNPC(step.Target)
	if n == nil {
		return false
	}
	free, ok := data.ArgField(n.npc.Arg, "FREE")
	if !ok || !w.passCheck(e, free) {
		return false
	}
	// Only a live primary selection may hand off to a script that can
	// replan later steps. Reloads and paid fallbacks get the free gate only.
	handoff := r.intent.heroFallback == nil && r.intent.heroReload == nil && w.aiActors.activeScriptTrials < 6
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	// The native walker validates its next step. Reuse a current path on
	// the full-roster walk, but recheck the route before script handoff.
	cached := len(r.path) > 0 && r.destination == goal && r.pathFloor == e.floor && r.pathX == e.x && r.pathY == e.y
	if handoff || !cached {
		if !w.residentPathReaches(e, goal, 0) {
			return false
		}
	} else if w.residentPathCrossesDownBlock(e, e.x, e.y, r.path) {
		return false
	}
	if handoff {
		return w.tryResidentActivityScript(e, program, id, false)
	}
	// Do not keep a blocked walk alive, or renew an expired spending intent.
	x, y := e.x, e.y
	if !w.executeResidentActivity(e, plan, step) {
		return false
	}
	r.intent.heroGate = e.floor == step.Target.Floor && (e.x != x || e.y != y)
	return true
}

// A paid dispatch may finish the free walk even after its bid expires.
// Bind the wait to the existing gate delay. Do not renew the bid, the
// receipt, or the full-roster retry window.
func (r *aiResident) fundedHeroGate() bool {
	bid := residentSelectedBid(r.intent)
	res := bid.fundedDispatch
	return r.intent.heroReload == nil && r.intent.heroFallback == nil &&
		res != nil && res.fundedActivity() && res.ticketPaid && res.paidFeatherID > 0 &&
		bid.Quest == res.Bid.Quest && bid.Script == res.Bid.Script && r.intent.Until.Equal(res.Deadline)
}

func (wait *residentHeroGateWait) valid(e *entity, now time.Time) bool {
	r := e.aiActor.resident
	return e.floor == 500 && r.script == wait.run && r.intent.Ranking == wait.ranking &&
		r.nextPetQuest.Equal(wait.ready) && now.Before(wait.ready.Add(2*residentStepGap)) && r.fundedHeroGate()
}

// The gate can finish in the same step that a failed training search would
// recall the resident. Offer the free local rescue walk before ranking
// or retrying the completed entry. Only a full roster allows one recheck.
func (w *World) startPaidIslandRescue(e *entity, rescue *residentHeroRescue) (started, full bool) {
	fare := rescue.fare
	r, now := e.aiActor.resident, w.now()
	program := w.aiActors.activityScripts[heroIslandRescuePlan]
	if program == nil || program.ID != residentHeroIslandRescueScript.ID || w.aiActors.scripts[program.ID] != program ||
		!now.Before(fare) || !now.Before(r.nativeRouteFees[heroEntryFareKey]) || !r.intent.paidHeroWalk(fare) ||
		r.intent.heroReload != nil || r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil || r.afterSupply != nil ||
		e.aiActor.owner != nil || e.aiActor.retiring || e.assistTask != nil ||
		e.busy() || e.bus != nil || e.party != nil || e.window != nil || r.returning || !r.livelihoodDue().IsZero() ||
		w.residentTripCommitment(e) != "" || w.fixedResidentReadyForRebirth(e) || e.eventDone(63) ||
		e.pets == nil || e.pets.freeCount() == 0 || !w.hasItem(e, 2414) || w.residentQuestTravelPet(e) < 0 {
		return false, false
	}
	hp, _ := w.maxHPMP(e)
	bid := residentBid{Goal: "quest", Quest: heroIslandRescuePlan, Script: program.ID}
	outcome := r.scriptExperience[program.ID]
	if decisionHP(e.char.HP, hp) < 80 || w.residentWorkBlocked(e, bid) || !outcome.Useful && now.Before(outcome.Until) {
		return false, false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + heroIslandRescuePlan)
	if !ok || w.residentDiscretionaryGold(e) < w.residentTravelWorkingGold(e, plan) {
		return false, false
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Blocked != "" || step.Target.Floor != e.floor || step.Target.Action != "walk" {
		return false, false
	}
	if w.aiActors.activeScriptTrials >= 6 {
		return false, !e.eventNow(63)
	}
	// A late decision can still explain a full-roster recall above,
	// but a newly open slot must not revive the expired walk.
	if !rescue.recheckUntil.IsZero() && !now.Before(rescue.recheckUntil) {
		return false, false
	}
	if !w.tryResidentActivityScript(e, program, plan.ID, false) {
		return false, false
	}
	w.setResidentIntentRanking(e, bid.Goal, plan.Title, &[13]residentBid{bid}, nil)
	return true, false
}
