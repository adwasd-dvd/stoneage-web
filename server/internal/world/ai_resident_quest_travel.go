package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"

	"sa/server/internal/activities"
)

const residentQuestTravelReserve = 500

type residentQuestFare struct {
	offer         residentSupplyPurchase
	cost          int
	needsBagSpace bool
}

// Quote every missing feather before committing to the first purchase.
// The final feather takes the resident to the original quest giver.
func (w *World) residentQuestTravelQuote(e *entity, plan activities.Plan) (residentQuestFare, bool) {
	r := e.aiActor.resident
	step, stepOK := w.residentActivityStep(e, plan)
	featherRoute := stepOK && step.Target.Action == "feather"
	resuming := w.canResumeFiveBrothersByFeather(e, plan)
	atDeparture := e.floor == r.circuit.villageFloor || resuming && w.playerAtCaveDeparture(e)
	if plan.StartFeather <= 0 && !featherRoute || !atDeparture || e.char.Level < plan.Level ||
		e.eventNow(plan.Event) && !resuming && !featherRoute ||
		w.nativeActivityComplete(e, plan) || w.questFeatherWouldDiscardItems(e) ||
		residentHasFreight(e) || !r.livelihoodDue().IsZero() || !e.eventNow(plan.Event) && !plan.EntryReady(e.eventDone) {
		return residentQuestFare{}, false
	}
	if w.residentQuestDepartureBlock(e) != "" {
		return residentQuestFare{}, false
	}
	if w.residentQuestTrialBlock(e, plan) != "" {
		return residentQuestFare{}, false
	}

	// Keep the character's clinic reserve, debt repayment and working
	// money aside for supplies during and after the trip.
	budget := w.residentDiscretionaryGold(e) - residentQuestTravelReserve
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
		offer := w.residentFeatherOffer(e, e.floor, wanted, budget-quote.cost)
		if offer.shop == nil {
			return residentQuestFare{}, false
		}
		if quote.offer.shop == nil {
			quote.offer = offer
		}
		quote.cost += offer.good.price
		missing++
	}
	bag := 2
	if plan.ID == "hero-island-entry" {
		// The free island gate checks the shell in place and awards no item.
		bag = 0
	}
	for _, step := range plan.Stage {
		bag = max(bag, step.FreeBag)
	}
	if plan.ID == "hekisei-cave" && !e.eventNow(plan.Event) && featherRoute && step.Target.To == plan.StartFeather {
		bag-- // The outbound feather is consumed before the quest giver needs two slots.
	}
	// The first Genou feather is used before any quest items are collected.
	if plan.ID == "genou-cave" && (!e.eventNow(plan.Event) && !e.eventNow(plan.RepeatTripAfter) && !e.eventDone(plan.RepeatTripAfter) || featherRoute && step.Target.To == plan.StartFeather) {
		bag--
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

// Fixed-campaign residents can continue the native gate task on the public
// road when the ordinary Samugir feather is outside their travel budget.
func (w *World) residentHeroEntryWalk(e *entity, plan activities.Plan, step activities.Step) (activities.Step, bool) {
	if (e.floor != fishingVillage && e.floor != fishingOutskirts) ||
		!w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) ||
		e.char.Level < plan.Level || w.exBagEntries(e, 2414) == 0 || residentHasFreight(e) {
		return activities.Step{}, false
	}
	var goal aiWaypoint
	var checkpoints []activities.Point
	if e.floor == fishingVillage {
		const feather = "feather:1000"
		budget := w.residentDiscretionaryGold(e) - residentQuestTravelReserve
		if step.Target.Action != "feather" || step.Target.To != samugirCircuit.villageFloor ||
			step.Blocked == "" || w.residentQuestFeatherCount(e, feather) != 0 ||
			w.residentFeatherOffer(e, e.floor, feather, budget).shop != nil {
			return activities.Step{}, false
		}
		goal = w.fishingResidentCircuit().leaveVillage[e.aiActor.resident.doorOffset]
	} else {
		// Only an active entry task can continue this route from the outskirts.
		run := e.aiActor.resident.script
		if run == nil || run.activityID != plan.ID {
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
		Plan: plan.Title, Phase: "travel", Task: "沿公共道路步行前往萨姆吉尔",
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
		e.aiActor.goal = "先去医院恢复，再走任务下一段"
		w.walkAIResident(e, goal)
	case circuit.clinicFloor:
		if r.clinicVisited {
			w.walkAIResident(e, circuit.leaveClinic[side])
		} else if circuit.nurse.reached(e.x, e.y) {
			w.residentClinic(e)
			r.clinicVisited = true
		} else {
			w.walkAIResident(e, circuit.nurse)
		}
	default:
		return false
	}
	return true
}
