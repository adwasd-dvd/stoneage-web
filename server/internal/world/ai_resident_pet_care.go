package world

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
)

const residentSafeBattleLoyalty = 20
const residentReliableBackupLoyalty = 45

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
	bestUseful := false
	if w.game.Ride != nil && w.rideSprite(e) == 0 {
		for i, pet := range e.pets.Pets {
			if i == e.pets.Battle || !w.residentBattlePetAvailable(e, i) || w.rideRequirements(e, pet, false) != "ok" {
				continue
			}
			loyalty := w.petLoyalty(e, pet)
			if loyalty >= 100 {
				continue
			}
			useful := !doctorRecruit(e, pet) && pet.HP*10 >= w.petMaxHP(pet)*3 && w.residentMountValue(e, pet) > w.residentMountValue(e, nil)
			if useful && !bestUseful || useful == bestUseful && loyalty > bestLoyalty {
				mount, bestLoyalty, bestUseful = pet, loyalty, useful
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
		if w.residentRideLicencePet(e, def) != nil {
			w.learnRideItem(e, slot, def)
			return true
		}
	}
	return false
}

// residentRideLicenceItem reports the licence bit a riding permit teaches.
func residentRideLicenceItem(def *data.ItemDef) (licence int, ok bool) {
	if def == nil || def.UseFunc != "ITEM_useLearnRideCode" || def.Field == 1 {
		return 0, false
	}
	args := strings.Split(def.Argument, "|")
	code, ok := strings.CutPrefix(args[0], "RIDE_PET")
	licence = data.Atoi(code)
	if !ok || code == "" || len(args) < 2 || args[1] == "" || licence < 0 || licence >= 96 {
		return 0, false
	}
	return licence, true
}

// residentRideLicencePet returns a held pet that this permit would make
// mountable, or nil when the resident could not use the permit now.
func (w *World) residentRideLicencePet(e *entity, def *data.ItemDef) *Pet {
	licence, ok := residentRideLicenceItem(def)
	if !ok || w.game.Ride == nil {
		return nil
	}
	if args := strings.Split(def.Argument, "|"); len(args) > 2 && e.char.Trans < data.Atoi(args[2]) {
		return nil
	}
	mask := uint32(1) << (licence % 32)
	if e.pets.Licence[licence/32]&mask != 0 {
		return nil
	}
	bag := *e.pets
	bag.Licence[licence/32] |= mask
	probe := *e
	probe.pets = &bag
	for _, pet := range e.pets.Pets {
		if pet != nil && pet.Trans == 0 && !pet.Away &&
			w.mountSprite(e, w.petSprite(pet)) == 0 && w.mountSprite(&probe, w.petSprite(pet)) != 0 {
			return pet
		}
	}
	return nil
}

// After the rescue, a hungry escort can still fight at 40% HP but cannot
// qualify for the next quest. Only take the normal clinic detour if healing
// that pet alone would restore eligibility. Never start the next quest here.
func (w *World) samugirEscortNeedsClinic(e *entity, active *Pet) bool {
	r := e.aiActor.resident
	if active == nil || r.lastScript != residentHeroIslandRescueScript.ID || !w.now().Before(r.lastScriptUntil) ||
		r.circuit != &samugirCircuit || e.floor != r.circuit.homeFloor && e.floor != r.circuit.villageFloor ||
		!e.eventDone(63) || e.eventDone(64) || e.aiActor.owner != nil || e.assistTask != nil ||
		r.sharedAssist != nil || r.scriptCheckpoint != nil || r.practicePet != nil || r.clinicVisited ||
		e.inv == nil || w.residentTripCommitment(e) != "" || !w.hasItem(e, 2414) || w.residentQuestTravelPet(e) >= 0 {
		return false
	}
	// Event 64 can already be active when the resident first gets home.
	// Only honor that handoff while the original stone trip is selected.
	selected := r.intent.Goal != "" && w.now().Before(r.intent.Until)
	if selected && residentSelectedBid(r.intent).Quest != heroWaterStonePlan {
		return false
	}
	if e.eventNow(64) && (!selected || r.intent.Goal != "quest" || e.eventNow(55) || e.eventDone(55)) {
		return false
	}
	full := w.petMaxHP(active)
	if w.residentRecoverySlotFor(e, true, false, full-active.HP) >= 0 {
		return false
	}
	if slot, _, _ := w.residentHealingSpirit(e, full-active.HP, e.char.MP, false, true); slot >= 0 {
		return false
	}
	cost, found := w.residentHPTreatmentCost(e)
	if !found || w.residentDiscretionaryGold(e) < cost {
		return false
	}
	probe, bag, healed := *e, *e.pets, *active
	healed.HP = full
	probe.pets, bag.Pets[bag.Battle] = &bag, &healed
	return w.residentQuestTravelPet(&probe) == bag.Battle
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
	if w.residentPetTreatmentOpensTraining(e) || w.residentAbuTrialNeedsPetTreatment(e, active) || w.samugirEscortNeedsClinic(e, active) {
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
	if w.feedResidentPet(e, pet, target) {
		return true
	}
	r.nextPetCare = now.Add(30 * time.Second)
	// Purchase only existing stock in the resident's village, within the
	// normal shop rules and after reserving the character's treatment funds.
	// The trip to the pet shop is the shared resupply script.
	if e.floor != r.circuit.villageFloor && e.floor != r.circuit.petShopFloor {
		return false
	}
	offer := w.residentPetFoodOffer(e)
	if offer.shop == nil {
		return false
	}
	line := supplyLine{category: supplyPetFood, shop: offer.shop, good: offer.good, count: offer.count}
	if !w.holdResidentSupply(e, []supplyLine{line}, "购买宠物食品", nil, nil) {
		return false
	}
	r.nextPetCare = now
	return true
}

// residentPetFoodOffer is the best pet food the village pet shop stocks within
// the resident's food budget, or no shop when there is none it can buy.
func (w *World) residentPetFoodOffer(e *entity) residentSupplyPurchase {
	budget := w.residentDiscretionaryGold(e) / 6
	if budget <= 0 || w.freeBagSlots(e) < 3 {
		return residentSupplyPurchase{}
	}
	return w.petFoodOfferAt(e, e.aiActor.resident.circuit.petShopFloor, budget)
}

// Restore enough charm to make replacement captures and weaker reserve pets
// practical. Once the roster has a reliable pet, stop spending on charm.

func (w *World) residentNeedsReplacementPet(e *entity) bool {
	return e.char.Level >= 30 && !w.residentHasBackup(e, residentReliableBackupLoyalty)
}

func (w *World) residentHasBackup(e *entity, loyalty int) bool {
	for i, pet := range e.pets.Pets {
		if w.residentBattlePetAvailable(e, i) && pet.Level*2 >= e.char.Level && w.petLoyalty(e, pet) >= loyalty {
			return true
		}
	}
	return false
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
	return eligible && (threshold == 0 && !w.residentHasBackup(e, residentSafeBattleLoyalty) ||
		w.residentAbuOffersUpgrade(e, threshold))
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
		if w.residentPetSaleProtected(e, i) || w.residentKeepForPractice(e, pet) || pet.Rare > 0 || pet.Trans > 0 || pet.Level*2 >= e.char.Level {
			continue
		}
		if fit := w.residentPetFit(e, pet); chosen < 0 || fit < weakest {
			chosen, weakest = i, fit
		}
	}
	if chosen >= 0 && w.residentHasBackup(e, residentSafeBattleLoyalty) {
		// Test the proposed free slot before paying to store a pet.
		probe, bag := *e, *e.pets
		bag.Pets[chosen], probe.pets = nil, &bag
		if !w.residentAbuOffersUpgrade(&probe, 0) {
			return -1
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
				w.petLoyalty(&probe, pet) >= residentReliableBackupLoyalty {
				return true
			}
		}
	}
	return false
}

// residentLoyaltyCharmPet is the pet a charm treatment would make obey
// (#633, #610 phase 2): the battle pet, or another carried pet in order of
// its combat role, whose loyalty is below the safe line of 20 and reaches it
// once the stylist has raised the resident's charm within a quarter of its
// discretionary cash, as residentCharmTrainingRoute budgets. Loyalty follows
// the native formula (CHAR_complianceParameter): it rises with the owner's
// charm. Below 20 a pet attacks its owner or runs away in most turns
// (BATTLE_PetLoyalCheck), so the danger rules and the sea routes stop it. It
// returns nil when a carried pet already obeys (the ordinary pet choice puts
// it out) or when no affordable treatment helps. No level ratio is involved.
func (w *World) residentLoyaltyCharmPet(e *entity) *Pet {
	if e.char.Charm >= 100 || e.pets == nil {
		return nil
	}
	var pets []*Pet
	for slot, pet := range e.pets.Pets {
		if !w.residentBattlePetAvailable(e, slot) {
			continue
		}
		if w.petLoyalty(e, pet) >= residentSafeBattleLoyalty {
			return nil
		}
		pets = append(pets, pet)
	}
	battle := w.petAt(e, e.pets.Battle)
	slices.SortStableFunc(pets, func(a, b *Pet) int {
		return cmp.Or(cmp.Compare(b2i(b == battle), b2i(a == battle)),
			cmp.Compare(w.scoreResidentPetRole(e, b, true), w.scoreResidentPetRole(e, a, true)))
	})
	budget := w.residentDiscretionaryGold(e) / 4
	for _, pet := range pets {
		probe, spent := *e, 0
		for probe.char.Charm < 100 {
			cost := charmCost(&probe.char)
			if spent+cost > budget {
				break
			}
			spent += cost
			probe.char.Charm = min(100, probe.char.Charm+5)
			if w.petLoyalty(&probe, pet) >= residentSafeBattleLoyalty {
				return pet
			}
		}
	}
	return nil
}

// residentLoyaltyCharmPurpose names the charm treatment for that pet.
func residentLoyaltyCharmPurpose(pet *Pet) string {
	return fmt.Sprintf("恢复魅力，让%s的忠诚回到 %d 以上", pet.displayName(), residentSafeBattleLoyalty)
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

func (w *World) feedResidentPet(e *entity, pet *Pet, target int) bool {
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
	return false
}
