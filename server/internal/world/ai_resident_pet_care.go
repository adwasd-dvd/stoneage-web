package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/data"
)

const residentSafeBattleLoyalty = 20

func residentPetFoodLoyalty(def *data.ItemDef) int {
	if def == nil || def.UseFunc != "ITEM_useRecovery" || def.Field == 1 || def.Target == 0 {
		return 0
	}
	return argNum(def.Argument, "忠", 0)
}

// Prefer the pet already doing the fighting. Once it is reliable, feed a
// compatible mount or a healthy reserve with better long-term potential.
func (w *World) residentPetNeedingFood(e *entity) (*Pet, int) {
	active := w.petAt(e, e.pets.Battle)
	if active != nil && !active.Away && active.HP > 0 && w.petLoyalty(e, active) < 70 {
		return active, 70
	}
	var mount *Pet
	bestLoyalty := -1
	if w.game.Ride != nil && w.rideSprite(e) == 0 {
		for i, pet := range e.pets.Pets {
			if i == e.pets.Battle || !w.residentBattlePetAvailable(e, i) || w.rideRequirements(e, pet, false) != "ok" {
				continue
			}
			if loyalty := w.petLoyalty(e, pet); loyalty < 100 && loyalty > bestLoyalty {
				mount, bestLoyalty = pet, loyalty
			}
		}
	}
	if mount != nil {
		return mount, 100
	}
	var reserve *Pet
	best := 0
	if active != nil {
		best = w.residentPetRoleValue(e, active)
	}
	for i, pet := range e.pets.Pets {
		if i == e.pets.Battle || !w.residentBattlePetAvailable(e, i) ||
			pet.HP*2 < w.petMaxHP(pet) || w.petLoyalty(e, pet) >= 70 {
			continue
		}
		if value := w.residentPetRoleValue(e, pet); value > best {
			reserve, best = pet, value
		}
	}
	return reserve, 70
}

func (w *World) useResidentRideLicence(e *entity) bool {
	if w.game.Ride == nil || w.rideSprite(e) != 0 {
		return false
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		def := w.itemDef(e.inv[slot])
		if def == nil || def.UseFunc != "ITEM_useLearnRideCode" || def.Field == 1 {
			continue
		}
		args := strings.Split(def.Argument, "|")
		code, ok := strings.CutPrefix(args[0], "RIDE_PET")
		licence := data.Atoi(code)
		if !ok || code == "" || len(args) < 2 || args[1] == "" || licence < 0 || licence >= 96 ||
			len(args) > 2 && e.char.Trans < data.Atoi(args[2]) {
			continue
		}
		mask := uint32(1) << (licence % 32)
		if e.pets.Licence[licence/32]&mask != 0 {
			continue
		}
		bag := *e.pets
		bag.Licence[licence/32] |= mask
		probe := *e
		probe.pets = &bag
		for _, pet := range e.pets.Pets {
			if pet != nil && pet.Trans == 0 && !pet.Away &&
				w.mountSprite(e, pet.Sprite) == 0 && w.mountSprite(&probe, pet.Sprite) != 0 {
				w.learnRideItem(e, slot, def)
				return true
			}
		}
	}
	return false
}

// A weak temporary substitute should not keep a resident hunting trivial
// encounters when the village clinic can restore its trained partner.
func (w *World) residentNeedsTrainingPetClinic(e *entity) bool {
	r := e.aiActor.resident
	nearHome := e.floor == r.circuit.villageFloor || e.floor == r.circuit.homeFloor || r.nativeRouteID != ""
	if residentIsNewcomer(e) && e.floor == fishingOutskirts {
		door := r.circuit.returnVillage[r.doorOffset]
		nearHome = max(abs(door.x-e.x), abs(door.y-e.y)) <= 24
	}
	abu := e.floor == 10006
	if r.returning || e.party != nil || r.script != nil || residentHasFreight(e) {
		return false
	}
	active := w.petAt(e, e.pets.Battle)
	if active != nil && active == r.practicePet && e.char.Level >= 43 && active.Level >= 6 && e.floor == fishingOutskirts {
		// Field food and spirits already had their chance in preparation.
		// Keep the growing pet as the clinic target when it can no longer
		// continue the supervised route or leave for Abu.
		minHealth := 50
		if active.Level >= 16 {
			minHealth = 75
		}
		if active.HP*100 < minHealth*w.petMaxHP(active) {
			_, found := w.residentHPTreatmentCost(e)
			return found
		}
	}
	if w.residentPetTreatmentOpensTraining(e) || w.residentAbuTrialNeedsPetTreatment(e, active) {
		return true
	}
	// A productive field session can pause before a trained pet falls
	// if the ordinary return preserves the resident's belongings.
	fieldReturn := !abu && r.training.assigned && r.training.floor == e.floor && r.training.spotXP > 0 &&
		!noWarpFloors[e.floor] && !w.hasItemWhere(e, func(item *data.ItemDef) bool { return item.DropAtLogout })
	needsPrimaryRecovery := active != nil && active.HP*5 < 2*w.petMaxHP(active)
	forde := needsPrimaryRecovery && e.floor == 5000 && w.residentTrainingSupportNeed(e) != nil && w.canReachFordeQuestClinic(e)
	if needsPrimaryRecovery && (nearHome || fieldReturn || forde) {
		for slot, spare := range e.pets.Pets {
			if slot != e.pets.Battle && w.residentBattlePetAvailable(e, slot) &&
				spare.HP*4 >= 3*w.petMaxHP(spare) && spare.Level >= active.Level &&
				w.residentBattlePetValue(e, spare) > w.residentBattlePetValue(e, active) {
				return false
			}
		}
		if forde {
			return true
		}
		_, found := w.residentHPTreatmentCost(e)
		return found
	}
	if !nearHome && !abu {
		return false
	}
	upgradeThreshold := 0
	if abu && active != nil && w.residentTrainingSupportNeed(e) != nil {
		upgradeThreshold = residentPetImprovementThreshold(w.scoreResidentPetRole(e, active, true))
	}
	for slot, pet := range e.pets.Pets {
		if !w.residentBattlePetAvailable(e, slot) || pet.HP*2 >= w.petMaxHP(pet) {
			continue
		}
		if abu && !nearHome && (pet.Level*2 < e.char.Level || w.petLoyalty(e, pet) < residentSafeBattleLoyalty) {
			continue
		}
		if (active == nil && pet.Level >= 15) || (active != nil && pet.Level >= active.Level+8) ||
			upgradeThreshold > 0 && slot != e.pets.Battle && w.residentBackupProspectFits(e, pet, upgradeThreshold) {
			_, found := w.residentHPTreatmentCost(e)
			return found
		}
	}
	return false
}

func (w *World) residentAbuTrialNeedsPetTreatment(e *entity, active *Pet) bool {
	r := e.aiActor.resident
	if e.floor != fishingVillage || !r.training.gateLayover || r.supportAssembly != nil ||
		!e.eventNow(28) || !w.hasItem(e, 2507) || !w.residentBattlePetAvailable(e, e.pets.Battle) ||
		active.HP*4 >= 3*w.petMaxHP(active) {
		return false
	}
	if _, found := w.residentHPTreatmentCost(e); !found {
		return false
	}
	probe, bag, healed := *e, *e.pets, *active
	healed.HP = w.petMaxHP(active)
	bag.Pets[bag.Battle], probe.pets = &healed, &bag
	_, trial := w.residentAbuTrialOffer(&probe)
	return trial != nil
}

// Don't strand a resident between the old hunting ground and the next one
// when a free veterinary visit alone would reopen an affordable route.
func (w *World) residentPetTreatmentOpensTraining(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	t := &r.training
	if w.game.Battle == nil || w.Rules.EncounterRate <= 0 || now.Before(r.retryTrainingRoute) ||
		t.noPracticeFloor != e.floor || !now.Before(t.noPracticeUntil) ||
		max(abs(e.x-t.noPracticeAt.x), abs(e.y-t.noPracticeAt.y)) >= 12 {
		return false
	}
	// The current fallback path can take these residents to their healer.
	if e.floor != fishingOutskirts && e.floor != 10006 {
		return false
	}
	if w.residentReadyForSea(e) || w.residentWalkingTrainingRoute(e, false, false) != nil {
		return false
	}
	if _, ready := w.residentNativeTrainingDestination(e); ready {
		return false
	}
	hp, _ := w.maxHPMP(e)
	if cost, found := w.residentHPTreatmentCost(e); !found || e.char.HP >= 0 && e.char.HP < hp && cost > e.char.Gold {
		return false
	}
	probe, bag := *e, *e.pets
	probe.pets = &bag
	door := r.circuit.returnVillage[r.doorOffset]
	probe.floor, probe.x, probe.y = fishingOutskirts, door.x, door.y
	for slot, pet := range e.pets.Pets {
		// Only the injury differs from a ready pet; the route checks below
		// decide everything else, with the same conditions as departure.
		if pet == nil || w.petLoyalty(e, pet) < residentSeaMinPetLoyalty || pet.HP*4 >= w.petMaxHP(pet)*3 {
			continue
		}
		healed := *pet
		healed.HP = w.petMaxHP(pet)
		bag.Pets[slot], bag.Battle = &healed, slot
		if !w.residentBattlePetAvailable(&probe, slot) {
			continue
		}
		if route := w.residentWalkingTrainingRoute(&probe, false, false); route != nil {
			return true
		}
		if _, ready := w.residentNativeTrainingDestination(&probe); ready {
			return true
		}
	}
	return false
}

func (w *World) stepResidentPetCare(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if r.script != nil || e.busy() || e.party != nil || r.returning || now.Before(r.nextPetCare) {
		return false
	}
	if w.useResidentRideLicence(e) {
		return true
	}
	pet, target := w.residentPetNeedingFood(e)
	if pet == nil {
		return false
	}
	gap := target - w.petLoyalty(e, pet)
	slot, best := -1, 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if loyalty := residentPetFoodLoyalty(w.itemDef(e.inv[i])); loyalty > 0 {
			value := 3*min(loyalty, gap) - max(0, loyalty-gap)
			if value > best || slot < 0 {
				slot, best = i, value
			}
		}
	}
	if slot >= 0 {
		def, before := w.itemDef(e.inv[slot]), w.petLoyalty(e, pet)
		w.useRecoveryField(e, e, slot, def, pet)
		e.aiActor.goal = "喂养宠物"
		w.recordAIProfile(e.aiActor, "养宠", fmt.Sprintf("给%s用了%s，忠诚 %d → %d", pet.displayName(), def.Name, before, w.petLoyalty(e, pet)))
		w.saveAIActor(e)
		return true
	}
	r.nextPetCare = now.Add(30 * time.Second)
	// Purchase only existing stock in the resident's village, within the
	// normal shop rules and after reserving the character's treatment funds.
	if e.floor != r.circuit.villageFloor && e.floor != r.circuit.petShopFloor {
		return false
	}
	offer := w.residentPetFoodOffer(e)
	if offer.shop == nil {
		return false
	}
	e.aiActor.goal = "购买宠物食品"
	if e.floor == r.circuit.villageFloor {
		r.nextPetCare = now
		w.walkAIResident(e, r.circuit.enterPetShop[r.doorOffset])
	} else if counter := residentCounter(offer.shop); !counter.reached(e.x, e.y) {
		r.nextPetCare = now
		w.walkAIResident(e, counter)
	} else if w.shopBuyUnits(e, offer.shop, offer.good, offer.count, offer.good.price, true) {
		r.nextPetCare = now
		w.recordAIProfile(e.aiActor, "养宠", "购买"+offer.good.def.Name)
		w.saveAIActor(e)
	}
	return true
}

// residentPetFoodOffer is the best pet food the village pet shop stocks within
// the resident's food budget, or no shop when there is none it can buy.
func (w *World) residentPetFoodOffer(e *entity) residentSupplyPurchase {
	var offer residentSupplyPurchase
	budget := w.residentDiscretionaryGold(e) / 6
	if budget <= 0 || w.freeBagSlots(e) < 3 {
		return offer
	}
	best := 0
	for _, shop := range w.floors[e.aiActor.resident.circuit.petShopFloor] {
		if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			boost := residentPetFoodLoyalty(good.def)
			if boost <= 0 || good.price <= 0 || good.price > budget || good.fame > e.char.Fame {
				continue
			}
			score := 100 * boost / good.price
			if offer.shop == nil || score > best {
				offer = residentSupplyPurchase{shop, good, 1}
				best = score
			}
		}
	}
	return offer
}

// Restore enough charm to make replacement captures and weaker reserve pets
// practical. Once the roster has a reliable pet, stop spending on charm.
func (w *World) residentNeedsReplacementPet(e *entity) bool {
	if e.char.Level < 30 {
		return false
	}
	for i, pet := range e.pets.Pets {
		if w.residentBattlePetAvailable(e, i) && pet.Level*2 >= e.char.Level && w.petLoyalty(e, pet) >= 45 {
			return false
		}
	}
	return true
}

func (w *World) residentCanRecruitBackup(e *entity) bool {
	r := e.aiActor.resident
	c := r.circuit
	if e.char.Level < 30 || e.char.Level > 60 || e.char.Charm < residentBackupCaptureMinCharm || e.pets.free() < 0 ||
		e.party != nil || r.returning || residentHasFreight(e) {
		return false
	}
	if e.floor != c.homeFloor && e.floor != c.villageFloor && e.floor != fishingOutskirts &&
		residentDungeonAt(e.floor) != &residentDungeons[1] {
		return false
	}
	if w.residentRecentTrainingDanger(e, r.training.known[78]) || w.residentRecentTrainingDanger(e, r.training.known[-10001]) {
		return false
	}
	threshold, eligible := w.residentBackupRecruitmentThreshold(e)
	return eligible && (threshold == 0 || w.residentAbuOffersUpgrade(e, threshold))
}

func (w *World) residentBackupStorageSlot(e *entity) int {
	r, now := e.aiActor.resident, w.now()
	c := r.circuit
	if e.char.Level < 30 || e.char.Level > 60 || e.char.Charm < residentBackupCaptureMinCharm || e.pets.free() >= 0 ||
		e.party != nil || e.busy() || r.returning || r.script != nil || residentHasFreight(e) ||
		now.Before(r.nextBackupStorage) || poolFree(e) < 0 || w.residentDiscretionaryGold(e) < petPoolCost(e) ||
		w.residentRecentTrainingDanger(e, r.training.known[78]) || w.residentRecentTrainingDanger(e, r.training.known[-10001]) ||
		!w.residentNeedsReplacementPet(e) {
		return -1
	}
	if e.floor == fishingOutskirts {
		door := c.returnVillage[r.doorOffset]
		if max(abs(e.x-door.x), abs(e.y-door.y)) > 18 {
			return -1
		}
	} else if e.floor != c.homeFloor && e.floor != c.villageFloor && e.floor != c.petShopFloor {
		return -1
	}
	if w.residentPetStorageClerk(e) == nil {
		return -1
	}
	chosen, weakest := -1, 0
	for i, pet := range e.pets.Pets {
		if w.residentPetSaleProtected(e, i) || pet.Rare > 0 || pet.Trans > 0 || pet.Level*2 >= e.char.Level {
			continue
		}
		if fit := w.residentPetFit(e, pet); chosen < 0 || fit < weakest {
			chosen, weakest = i, fit
		}
	}
	return chosen
}

func (w *World) stepResidentBackupStorage(e *entity) bool {
	slot := w.residentBackupStorageSlot(e)
	if slot < 0 {
		return false
	}
	r := e.aiActor.resident
	c, side := r.circuit, r.doorOffset
	e.aiActor.goal = "寄放闲置宠物，准备寻找战宠替补"
	switch e.floor {
	case c.homeFloor:
		w.walkAIResident(e, c.leaveHome[side])
	case fishingOutskirts:
		w.walkAIResident(e, c.returnVillage[side])
	default:
		pet := e.pets.Pets[slot]
		gold := e.char.Gold
		stored, reason := w.residentPetPoolStep(e, slot)
		if reason != "" {
			r.nextBackupStorage = w.now().Add(5 * time.Minute)
			e.aiActor.goal = reason
			return false
		}
		if stored {
			r.nextBackupStorage = w.now().Add(2 * time.Hour)
			w.recordAIProfile(e.aiActor, "养宠准备", fmt.Sprintf("实付 %d 石币寄放闲置的%s，腾出一格寻找战宠替补",
				gold-e.char.Gold, pet.displayName()))
			w.saveAIActor(e)
		}
	}
	return true
}

// Budget all treatments needed for one useful outcome. A visit at very low
// charm cannot make a deeply disloyal veteran reliable on its own.
func (w *World) residentUsefulCharmTreatment(e *entity) bool {
	probe := *e
	probe.floor = e.aiActor.resident.circuit.villageFloor
	probe.char.Charm = max(probe.char.Charm, residentBackupCaptureMinCharm)
	target, storageCost := 0, 0
	if e.char.Level <= 60 {
		if e.pets.free() >= 0 {
			target = residentBackupCaptureMinCharm
		} else if w.residentBackupStorageSlot(&probe) >= 0 {
			target, storageCost = residentBackupCaptureMinCharm, petPoolCost(e)
		}
	}
	probe.char.Charm = e.char.Charm
	cost, budget := 0, w.residentDiscretionaryGold(e)
	for probe.char.Charm < 25 {
		cost += charmCost(&probe.char)
		if cost > budget {
			return false
		}
		probe.char.Charm += 5
		if target > e.char.Charm && probe.char.Charm >= target && cost+storageCost <= budget {
			return true
		}
		for i, pet := range e.pets.Pets {
			if w.residentBattlePetAvailable(e, i) && pet.Level*2 >= e.char.Level &&
				w.petLoyalty(&probe, pet) >= 45 {
				return true
			}
		}
	}
	return false
}

// Price the full course at native rates. This optional investment may use
// up to a quarter of discretionary cash. The route must remain affordable.
func (w *World) residentCharmTrainingRoute(e *entity) string {
	r := e.aiActor.resident
	c := r.circuit
	if e.char.Level < 43 || e.char.Charm >= 100 || w.game.Battle == nil || w.Rules.EncounterRate <= 0 {
		return ""
	}
	door := c.returnVillage[r.doorOffset]
	probe := *e
	switch e.floor {
	case c.villageFloor, c.homeFloor, c.clinicFloor:
		probe.floor, probe.x, probe.y = fishingOutskirts, door.x, door.y
	case fishingOutskirts:
		if max(abs(e.x-door.x), abs(e.y-door.y)) > 18 {
			return ""
		}
	default:
		return ""
	}
	if _, ready := w.residentNativeTrainingDestination(&probe); ready ||
		w.residentWalkingTrainingRoute(&probe, false, false) != nil {
		return ""
	}
	budget := w.residentDiscretionaryGold(e) / 4
	for probe.char.Charm < 100 {
		cost := charmCost(&probe.char)
		if cost > budget {
			break
		}
		budget -= cost
		probe.char.Gold -= cost
		probe.char.Charm = min(100, probe.char.Charm+5)
		if route := w.residentWalkingTrainingRoute(&probe, false, false); route != nil {
			return route.name
		}
		if destination, ready := w.residentNativeTrainingDestination(&probe); ready {
			return destination.name
		}
	}
	return ""
}

func (w *World) stepResidentCharmRecovery(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	c, side := r.circuit, r.doorOffset
	if e.char.Charm >= 100 || e.party != nil || e.busy() ||
		r.returning || r.script != nil || r.nativeRouteID != "" || now.Before(r.nextCharmCare) ||
		residentHasFreight(e) || r.credit.FreightStake > 0 {
		return false
	}
	purpose := "恢复魅力准备捕宠"
	if e.char.Charm >= 25 || !w.residentNeedsReplacementPet(e) || !w.residentUsefulCharmTreatment(e) {
		route := w.residentCharmTrainingRoute(e)
		if route == "" {
			r.nextCharmCare = now.Add(30 * time.Second)
			return false
		}
		purpose = "恢复魅力准备走" + route
	}
	var stylist *entity
	for _, npc := range w.floors[c.clinicFloor] {
		if npc.npc != nil && npc.npc.Function == "Charm" && !npc.hidden() && (stylist == nil || npc.id < stylist.id) {
			stylist = npc
		}
	}
	if stylist == nil {
		r.nextCharmCare = now.Add(10 * time.Minute)
		return false
	}
	var goal aiWaypoint
	switch e.floor {
	case c.homeFloor:
		goal = c.leaveHome[side]
	case c.villageFloor:
		goal = c.enterClinic[side]
	case fishingOutskirts:
		goal = c.returnVillage[side]
		if max(abs(e.x-goal.x), abs(e.y-goal.y)) > 18 {
			return false
		}
	case c.clinicFloor:
		goal = aiWaypoint{x: stylist.x, y: stylist.y, radius: 1}
		if goal.reached(e.x, e.y) {
			w.face(e, stylist)
			e.window = nil
			w.talkNPC(e, stylist)
			if win := e.window; win != nil && win.npc == stylist.id && win.seq == seqCharmStart {
				w.npcWindowReply(e.id, stylist.id, win.seq, 0, "2")
			}
			if win := e.window; win != nil && win.npc == stylist.id && win.seq == seqCharmEnd && win.buttons&BtnYes != 0 {
				gold, charm := e.char.Gold, e.char.Charm
				w.npcWindowReply(e.id, stylist.id, win.seq, BtnYes, "")
				e.window = nil
				if e.char.Charm > charm {
					e.aiActor.goal = purpose
					w.recordAIProfile(e.aiActor, "养宠准备", fmt.Sprintf("%s · 在%s实付%d石币，魅力 %d → %d", purpose, stylist.name, gold-e.char.Gold, charm, e.char.Charm))
					w.saveAIActor(e)
					return true
				}
			}
			// The stylist may face a different tile. Approach from the
			// NPC's public interaction side before opening the window.
			e.window = nil
			goal = aiWaypoint{x: stylist.x + MOVE[stylist.dir][0], y: stylist.y + MOVE[stylist.dir][1]}
		}
	default:
		return false
	}
	if goal.reached(e.x, e.y) || ((r.destination != goal || len(r.path) == 0) && len(w.aiResidentPath(e, goal)) == 0) {
		r.nextCharmCare = now.Add(3 * time.Minute)
		return false
	}
	e.aiActor.goal = "找美容师" + purpose
	w.walkAIResident(e, goal)
	return true
}
