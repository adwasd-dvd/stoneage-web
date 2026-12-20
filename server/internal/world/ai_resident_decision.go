package world

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
)

// Decision point "no suitable training spot" (#523, #530 roadmap phases 4
// and 5). A resident that waits on one of the two training wait reasons gets
// a structured diagnosis of why no spot qualifies, a list of options built
// only from existing actions with measured or estimated gain per hour, and a
// choice: the rules pick when one option clearly dominates, otherwise the
// model picks through the existing planning budget. The choice is executed,
// its outcome measured after residentDecisionOutcomeAfter and kept per option
// kind, so later estimates use what actually happened.
//
// The decision point feeds the wait-cap ladder (#560): for these two reasons
// it takes the remedy, alternative and model rungs while it still has untried
// options, and hands the episode back to the ladder once they are exhausted.
// It also fires early, before the remedy rung, when the diagnosis shows one
// obvious fix.
const (
	// The obvious fix waits for a few of the gate layover's own rechecks.
	residentDecisionObviousAfter = 3 * time.Minute
	residentDecisionHold         = 10 * time.Minute
	residentDecisionOutcomeAfter = 20 * time.Minute
	residentDecisionModelTimeout = 30 * time.Second
	residentDecisionModelRetry   = 15 * time.Second
	// Before the remedy rung the diagnosis looks for an obvious fix at the
	// gate layover's recheck cadence.
	residentDecisionCheckGap = 45 * time.Second
	// One option dominates when it beats the runner-up by both margins.
	residentDecisionMarginRatio = 1.25
	residentDecisionMarginGain  = 30.0 // score points per hour
	// Without a measured sample, a spot's gain is estimated from its
	// encounter table at this many fights per hour, then discounted.
	residentDecisionFightsPerHour = 40
	residentDecisionEstimateShare = 0.7
	// The ranking's prior for untried training (residentLocalTrainingEstimate).
	residentDecisionTrainingPrior = 2.0
	residentDecisionSpotLimit     = 16
	residentDecisionLocalRange    = 140
	// An option that could not run is not offered to the same resident
	// again for this long, across wait episodes.
	residentDecisionUnavailableFor = 30 * time.Minute
	// A sample that gains this many levels, or this share of a level per
	// hour, did not come from the chosen option alone (a quest reward, or
	// ordinary training after the wait ended): it is not learned from.
	residentDecisionOutlierLevels  = 2
	residentDecisionOutlierPercent = 200.0
	// A danger report tied to a loadout never expires on its own: a
	// resident stuck away from the hub cannot improve the loadout without
	// fights, and waits for hours (#523). After this age, an area within the
	// resident's level may be retried once in full health; a new loss
	// records a fresh report.
	residentDecisionDangerRetryAge = 2 * time.Hour
	residentDecisionRetryShare     = 0.6
)

var residentDecisionReasons = map[string]bool{
	residentTrainingRouteStall: true,
	"在村内多次复查仍无安全练级路线":          true,
}

// Option kinds. Each reuses an existing action.
const (
	residentOptionTrainSpot  = "train_spot"
	residentOptionLowerSpot  = "lower_spot"
	residentOptionClinic     = "clinic"
	residentOptionPetClinic  = "pet_clinic"
	residentOptionPetLoyalty = "pet_loyalty"
	residentOptionPetTrain   = "pet_train"
	// retry_spot retries an area the resident's own old danger report still
	// closes, once it is fully ready.
	residentOptionRetrySpot = "retry_spot"
	residentOptionPetCatch  = "pet_catch"
	residentOptionBag       = "bag"
	residentOptionGear      = "gear"
	residentOptionParty     = "party"
	residentOptionHubTravel = "hub_travel"
	residentOptionActivity  = "activity"
	// pet_swap puts an owned pet that holds the area out to fight (#610).
	residentOptionPetSwap = "pet_swap"
)

// residentOptionPrior is how likely an option restores training, how long it
// takes, and which gap it fixes. The value of fixing a gap is the gain of the
// best spot that only that gap blocks.
var residentOptionPrior = map[string]struct {
	fixes   string
	success float64
	setup   int
	// also is a second gap the option fixes when the first is absent.
	also string
}{
	residentOptionClinic:     {residentGapSupplies, .9, 8, ""},
	residentOptionPetClinic:  {residentGapSupplies, .85, 8, ""},
	residentOptionPetLoyalty: {residentGapLoyalty, .6, 15, residentGapPet},
	residentOptionPetTrain:   {residentGapPet, .5, 30, ""},
	residentOptionPetCatch:   {residentGapPet, .4, 30, residentGapPetQuality},
	residentOptionPetSwap:    {residentGapPetQuality, .7, 3, ""},
	residentOptionBag:        {residentGapBag, .9, 6, ""},
	residentOptionGear:       {residentGapGear, .6, 10, ""},
	residentOptionParty:      {residentGapChar, .5, 5, ""},
	residentOptionHubTravel:  {residentGapRoute, .7, 10, ""},
}

// residentResumesTraining marks the options that go straight to a training
// area: a usable spot the diagnosis found, or the careful retry (#633).
func residentResumesTraining(o residentDecisionOption) bool {
	switch o.Kind {
	case residentOptionTrainSpot, residentOptionLowerSpot, residentOptionRetrySpot:
		return true
	}
	return false
}

// residentPreferTraining keeps a waiting resident on a usable training option
// (#633). In the #634 replays residents whose spots had just been freed took
// freight, quests or the trip back to the hub instead, and kept waiting. With
// a training option in the list the trip to the hub is left out, and other
// work that the best training option beats by the rule's dominance margins.
// Work of about equal worth stays, so the model can choose by personality;
// the fallback still takes training first. Remedies for other gaps compete
// as before.
func residentPreferTraining(opts []residentDecisionOption) []residentDecisionOption {
	best := -1
	for i, o := range opts {
		if residentResumesTraining(o) && (best < 0 || o.GainPerHour > opts[best].GainPerHour) {
			best = i
		}
	}
	if best < 0 {
		return opts
	}
	for i := range opts {
		opts[i].Training = residentResumesTraining(opts[i])
	}
	top := opts[best].GainPerHour
	return slices.DeleteFunc(opts, func(o residentDecisionOption) bool {
		switch o.Kind {
		case residentOptionHubTravel:
			return true
		case residentOptionActivity:
			return residentDominates(top, o.GainPerHour)
		}
		return false
	})
}

// residentDominatesTraining reports that option i is a training option, or
// that no training option is open, or that it beats the best one by the
// dominance margins.
func residentDominatesTraining(opts []residentDecisionOption, i int) bool {
	if residentResumesTraining(opts[i]) {
		return true
	}
	top, found := 0.0, false
	for _, o := range opts {
		if residentResumesTraining(o) {
			top, found = max(top, o.GainPerHour), true
		}
	}
	return !found || residentDominates(opts[i].GainPerHour, top)
}

// residentUrgentFix reports a remedy that comes before any fight: recovery
// when fighting is unsafe, or loyalty for a battle pet that would turn on its
// owner. The fallback ranks them first too.
func residentUrgentFix(d residentTrainingDiagnosis, o residentDecisionOption) bool {
	switch o.Kind {
	case residentOptionClinic, residentOptionPetClinic:
		return residentCombatUnsafe(d)
	case residentOptionPetLoyalty:
		return d.disobedient
	}
	return false
}

// residentUrgentChoice is the best urgent remedy among the options, or -1.
func residentUrgentChoice(d residentTrainingDiagnosis, opts []residentDecisionOption) int {
	best := -1
	for i, o := range opts {
		if residentUrgentFix(d, o) && (best < 0 || o.GainPerHour > opts[best].GainPerHour) {
			best = i
		}
	}
	return best
}

// residentDominates reports whether a gain beats another by both margins.
func residentDominates(gain, other float64) bool {
	if other <= 0 {
		return gain > 0
	}
	return gain >= other*residentDecisionMarginRatio && gain-other >= residentDecisionMarginGain
}

// Options that aim to resume training learn from realized outcomes.
var residentTrainingOptionKinds = map[string]bool{
	residentOptionTrainSpot: true, residentOptionRetrySpot: true, residentOptionLowerSpot: true, residentOptionClinic: true, residentOptionPetClinic: true,
	residentOptionPetLoyalty: true, residentOptionPetTrain: true, residentOptionPetCatch: true,
	residentOptionBag: true, residentOptionGear: true, residentOptionPetSwap: true, residentOptionParty: true, residentOptionHubTravel: true,
}

type residentDecisionOption struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Label       string  `json:"label"`
	Fixes       string  `json:"fixes,omitempty"`
	GainPerHour float64 `json:"gainPerHour"`
	XPPerHour   int     `json:"xpPerHour,omitempty"`
	Risk        string  `json:"risk"`
	Source      string  `json:"source"`
	Setup       int     `json:"setupMinutes,omitempty"`
	// Training marks an option that goes straight to a training area (#633).
	Training         bool `json:"training,omitempty"`
	experienceArea   int
	experienceTarget string
	activity         *residentBid // exact local selection, never taken from model text
	// run executes the option and reports whether it took effect.
	run func(w *World, e *entity, c *residentWaitCap, now time.Time) bool
}

// residentDecisionOptions builds the options from existing actions only.
func (w *World) residentDecisionOptions(e *entity, d residentTrainingDiagnosis) []residentDecisionOption {
	r := e.aiActor.resident
	c := r.circuit
	var opts []residentDecisionOption
	free := !r.returning && e.party == nil && !residentHasFreight(e) && r.script == nil
	fix := func(kind, label string, run func(w *World, e *entity, c *residentWaitCap, now time.Time) bool) {
		prior := residentOptionPrior[kind]
		if !d.hasGap(prior.fixes) {
			if prior.also == "" || !d.hasGap(prior.also) {
				return
			}
			prior.fixes = prior.also
		}
		unlock, ok := d.unlock[prior.fixes]
		if !ok || unlock <= 0 {
			unlock = residentDecisionTrainingPrior
		}
		gain := 60 * unlock * prior.success * float64(60-prior.setup) / 60
		opt := residentDecisionOption{ID: kind, Kind: kind, Label: label, Fixes: prior.fixes, GainPerHour: gain,
			Risk: "low", Source: "estimate", Setup: prior.setup, run: run}
		w.applyResidentDecisionLearning(&opt)
		opts = append(opts, opt)
	}
	for _, lower := range []bool{false, true} {
		i := slices.IndexFunc(d.candidates, func(s residentLowerSpot) bool { return s.lower == lower })
		if i < 0 {
			continue
		}
		spot := d.candidates[i]
		kind, label := residentOptionTrainSpot, "去适级练级区「"+spot.name+"」"
		if lower {
			kind, label = residentOptionLowerSpot, "改去低一档练级区「"+spot.name+"」慢慢练"
		}
		if spot.transport != nil {
			label += "（找渔村练级传送员）"
		}
		opt := residentDecisionOption{ID: kind, Kind: kind, Label: label, GainPerHour: 60 * spot.rate,
			XPPerHour: int(spot.xph), Risk: spot.risk, Source: spot.source, experienceArea: spot.area,
			experienceTarget: fmt.Sprintf("%d/%d/%t", spot.floor, spot.area, spot.transport != nil),
			run: func(w *World, e *entity, c *residentWaitCap, now time.Time) bool {
				return w.runResidentTrainingCandidate(e, c, spot, now)
			}}
		w.applyResidentDecisionLearning(&opt)
		opts = append(opts, opt)
	}
	if !w.aiActors.dangerRetry {
		// off by default (#610): nothing on the retry path runs
	} else if retry, ok := w.residentStaleDangerRetry(e); ok && free {
		label := fmt.Sprintf("满状态谨慎重试「%s」（旧危险战报已过 %d 小时）", retry.name, int(retry.age.Hours()))
		opt := residentDecisionOption{ID: residentOptionRetrySpot, Kind: residentOptionRetrySpot, Label: label, Fixes: residentGapRoute,
			GainPerHour: 60 * retry.rate * residentDecisionRetryShare, XPPerHour: int(retry.xph * residentDecisionRetryShare),
			Risk: "medium", Source: "estimate", experienceArea: retry.area,
			experienceTarget: fmt.Sprintf("%d/%d", retry.floor, retry.area),
			run: func(w *World, e *entity, c *residentWaitCap, now time.Time) bool {
				return w.runResidentDangerRetry(e, retry, now)
			}}
		w.applyResidentDecisionLearning(&opt)
		opts = append(opts, opt)
	}
	hp, _ := w.maxHPMP(e)
	if free && e.char.HP >= 0 && e.char.HP*5 < hp*4 {
		if cost, found := w.residentHPTreatmentCost(e); found && e.char.Gold >= cost {
			fix(residentOptionClinic, "回村治疗补给", func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
				r := e.aiActor.resident
				r.returning, r.clinicVisited, r.training.gateLayover = true, false, false
				return true
			})
		}
	}
	if pet := w.petAt(e, e.pets.Battle); free && pet != nil && pet.HP*4 < w.petMaxHP(pet)*3 {
		fix(residentOptionPetClinic, "回医院治疗战宠", func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
			r := e.aiActor.resident
			r.returning, r.clinicVisited, r.training.gateLayover = true, false, false
			return true
		})
	}
	charm := func(label string) {
		fix(residentOptionPetLoyalty, label, func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
			e.aiActor.resident.nextCharmCare = time.Time{}
			return w.startResidentCharmScript(e)
		})
	}
	// Food first when there is some; otherwise the stylist, also for a
	// battle pet that would turn on its owner (#633: a resident without pet
	// food was offered no loyalty remedy at all).
	if pet, _ := w.residentPetNeedingFood(e); pet != nil && w.residentPetFoodReady(e) {
		fix(residentOptionPetLoyalty, "喂养或购买宠物食品提高忠诚", func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
			e.aiActor.resident.nextPetCare = time.Time{}
			return w.stepResidentPetCare(e)
		})
	} else if !w.residentCharmRecoveryReady(e) {
		// no stylist trip now
	} else if pet := w.residentLoyaltyCharmPet(e); pet != nil {
		charm(residentLoyaltyCharmPurpose(pet))
	} else if route := w.residentCharmTrainingRoute(e); route != "" {
		charm("恢复魅力提高宠物忠诚，再走" + route)
	}
	petBid := residentBid{Goal: "pet", Reason: "决策点：先培养或更换战宠"}
	if w.residentAbuPetPractice(e).target > 0 || w.residentPetPracticeOffer(e) >= 0 {
		fix(residentOptionPetTrain, "练宠：补练主力战宠", func(w *World, e *entity, _ *residentWaitCap, now time.Time) bool {
			if !w.runResidentScoredAction(e, petBid) {
				return false
			}
			w.commitResidentWaitIntent(e, petBid, now)
			return true
		})
	}
	for _, area := range d.qualityAreas {
		slot, ok := w.residentPetSwapFor(e, area)
		if !ok {
			continue
		}
		pet := e.pets.Pets[slot]
		fix(residentOptionPetSwap, "换上素质更合适的"+pet.displayName()+"出战", func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
			if e.pets.Pets[slot] != pet || !w.residentBattlePetAvailable(e, slot) {
				return false
			}
			if !w.requestPetState(e, slot, "battle") { // the ordinary swap request (#623)
				return false
			}
			e.aiActor.resident.petSwap = &residentPetSwapHold{pet: pet, area: area.Index, until: w.now().Add(residentPetSwapHoldFor)}
			w.recordAIProfile(e.aiActor, "战宠", residentPetQualityName+"，换上"+pet.displayName())
			return true
		})
		break
	}
	if w.residentPetCatchReady(e) {
		label := "抓宠或找替补战宠（只抓 1 级，没有 1 级就逃跑）"
		fix(residentOptionPetCatch, label, func(w *World, e *entity, _ *residentWaitCap, now time.Time) bool {
			if w.startResidentCaptureScript(e) {
				w.stepResidentScript(e)
				return true
			}
			if !w.runResidentScoredAction(e, petBid) {
				return false
			}
			w.commitResidentWaitIntent(e, petBid, now)
			return true
		})
	}
	if free && d.hasGap(residentGapBag) && w.freeBagSlots(e) < 3 {
		if w.residentOverflowSlot(e, false) >= 0 || !residentInTown(e) && len(w.residentFieldJunk(e, false)) > 0 {
			fix(residentOptionBag, "整理背包：清理多余杂物", func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
				return w.freeBagSlots(e) < 3 && (w.discardResidentOverflow(e, false) || w.dropResidentFieldJunk(e))
			})
		} else if _, ok := w.residentBagSaleDoor(e); ok {
			fix(residentOptionBag, "整理背包：回村出售闲置道具", func(w *World, e *entity, _ *residentWaitCap, now time.Time) bool {
				bid := residentBid{Goal: "market", Reason: residentBagSaleReason, bagOnly: true}
				if !w.runResidentScoredAction(e, bid) {
					return false
				}
				w.commitResidentWaitIntent(e, bid, now)
				return true
			})
		} else if e.floor == fishingVillage && r.stockTrip == nil {
			if plan, ok := w.planResidentStock(e, nil); ok {
				fix(residentOptionBag, fmt.Sprintf("整理背包：寄存闲置材料（%d 石币），出村打猎", plan.fee), func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
					return w.startResidentStock(e, nil)
				})
			}
		}
	}
	if offer := w.residentSupplyAt(e, c.gearShopFloor, false); free && offer.shop != nil &&
		offer.good.price <= w.residentDiscretionaryGold(e) {
		fix(residentOptionGear, fmt.Sprintf("买%s（%d 石币）", offer.good.def.Name, offer.good.price),
			func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
				r := e.aiActor.resident
				r.nextGearSupply = time.Time{}
				if e.floor == r.circuit.villageFloor || e.floor == r.circuit.gearShopFloor {
					return w.startResidentSupply(e, true, false)
				}
				r.returning, r.training.gateLayover = true, false
				return true
			})
	}
	// Party only when a matching pair of residents is in reach now.
	if free && r.supportAssembly == nil && w.residentSupportAssemblyJoinable(e) {
		fix(residentOptionParty, "召集同级队友带练", func(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
			r := e.aiActor.resident
			next := r.nextSocial
			r.nextSocial = time.Time{}
			if w.startResidentSupportAssembly(e, w.residentDecisionProbe(e)) {
				return true
			}
			r.nextSocial = next
			return false
		})
	}
	if d.Remote && w.residentHubTravelReady(e) {
		label := "回枢纽村（返回记录点）去适级练级区"
		if w.residentHubFeather(e) {
			label = "用羽毛回枢纽村去适级练级区"
		}
		hubGain := w.residentHubTrainingGain(e)
		prior := residentOptionPrior[residentOptionHubTravel]
		opt := residentDecisionOption{ID: residentOptionHubTravel, Kind: residentOptionHubTravel, Label: label,
			Fixes: residentGapRoute, GainPerHour: 60 * hubGain * prior.success * float64(60-prior.setup) / 60,
			Risk: "low", Source: "estimate", Setup: prior.setup, run: runResidentHubTravel}
		w.applyResidentDecisionLearning(&opt)
		opts = append(opts, opt)
	}
	for _, hook := range residentPetQualityHooks {
		if d.hasGap(residentGapPetQuality) {
			opts = append(opts, hook(w, e, d)...)
		}
	}
	for _, bid := range w.residentWaitAlternatives(e) {
		if bid.Goal == "pet" || bid.Goal == "market" {
			continue // offered above as pet and bag remedies
		}
		bid := bid
		opts = append(opts, residentDecisionOption{ID: residentOptionActivity + ":" + bid.Goal, Kind: residentOptionActivity,
			Label: residentIntentName(bid.Goal) + " · " + bid.Reason, GainPerHour: 60 * max(0, bid.Rate), Risk: "low",
			Source: "ranking", activity: &bid, run: func(w *World, e *entity, _ *residentWaitCap, now time.Time) bool {
				if w.residentWorkBlocked(e, bid) || !w.runResidentScoredAction(e, bid) {
					return false
				}
				w.commitResidentWaitIntent(e, bid, now)
				return true
			}})
	}
	return opts
}

const residentBagSaleReason = "决策点：出售闲置货物腾出背包"

// Older builds persisted this temporary decision as a generic market bid.
func legacyBagSale(intent residentIntent) bool {
	return intent.Goal == "market" && intent.Reason == residentBagSaleReason
}

func residentSaleFreesSlot(e *entity, offer residentShopOffer) bool {
	return offer.shop != nil && offer.slot >= data.EquipSlots && offer.slot < data.ItemSlots && e.inv[offer.slot] != nil && offer.count == e.inv[offer.slot].count()
}

func ordinaryMarketTrip(i residentIntent) bool {
	return i.Goal == "market" && !residentSelectedBid(i).bagOnly && !legacyBagSale(i)
}

// Never set returning for an item-only errand: that flag survives logout
// and would let the ordinary homecoming routine choose a pet buyer.
func (w *World) residentBagSaleDoor(e *entity) (aiWaypoint, bool) {
	r := e.aiActor.resident
	c := r.circuit
	if c == nil || w.freeBagSlots(e) >= 3 || e.busy() || residentHasFreight(e) || e.party != nil || e.bus != nil || r.script != nil || r.returning || r.stockTrip != nil || r.sharedAssist != nil || e.assistTask != nil {
		return aiWaypoint{}, false
	}
	village := e
	gate := c.returnVillage[r.doorOffset]
	reachable := func(from *entity, to aiWaypoint) bool {
		return to.reached(from.x, from.y) || len(w.searchAIResidentPath(from, from.x, from.y, to, 85)) > 0
	}
	if e.floor != c.villageFloor {
		if e.floor != c.leaveVillage[r.doorOffset].exitFloor || gate.exitFloor != c.villageFloor || noWarpFloors[e.floor] || w.residentDeferProtectedSeaMarketReturn(e, w.residentCashShortfall(e)) || !reachable(e, gate) {
			return aiWaypoint{}, false
		}
		var ok bool
		village, ok = w.gateArrival(e, gate, c.villageFloor)
		if !ok {
			return aiWaypoint{}, false
		}
	}
	offer, door := w.residentTownItemSale(village, true)
	// Selling excess from a stack may leave the same number of occupied
	// slots. Keep the warehouse fallback available in that case.
	if !residentSaleFreesSlot(e, offer) || door.exitFloor == c.petShopFloor || !reachable(village, door) {
		return aiWaypoint{}, false
	}
	if _, ok := w.gateArrival(village, door, offer.shop.floor); !ok {
		return aiWaypoint{}, false
	}
	if village != e {
		return gate, true
	}
	return door, true
}

// Feasibility: options that cannot run now are left out when the list is
// built, so the choice is only among actions the resident can take.

func (w *World) residentSupportAssemblyJoinable(e *entity) bool {
	_, ok := w.planResidentSupportAssembly(e, w.residentDecisionProbe(e))
	return ok
}

// residentPetFoodReady mirrors stepResidentPetCare: food in the bag, or food
// the village pet shop stocks within budget while the resident is there.
func (w *World) residentPetFoodReady(e *entity) bool {
	r := e.aiActor.resident
	if r.script != nil || e.busy() || e.party != nil || r.returning {
		return false
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if residentPetFoodLoyalty(w.itemDef(e.inv[i])) > 0 {
			return true
		}
	}
	return (e.floor == r.circuit.villageFloor || e.floor == r.circuit.petShopFloor) && w.residentPetFoodOffer(e).shop != nil
}

// residentPetCatchReady requires an actual catch: a reachable Lv.1 spot the
// resident's fight setup passes on the way and at the target, a free pet
// slot (the offer checks charm and slots), and either the capture script or
// room for the plain baby hunt; or a backup it can recruit in the Abu cave.
func (w *World) residentPetCatchReady(e *entity) bool {
	if w.residentCanRecruitBackup(e) {
		return true
	}
	goal, name := w.residentBabyHuntOffer(e, 1)
	if name == "" || !w.residentCaptureTripReady(e, goal) {
		return false
	}
	return w.residentCaptureScriptReady(e) || e.pets.freeCount() >= 2
}

// residentCharmRecoveryReady mirrors the preconditions of
// startResidentCharmScript, apart from its own retry timer.
func (w *World) residentCharmRecoveryReady(e *entity) bool {
	r := e.aiActor.resident
	if e.char.Charm >= 100 || e.party != nil || e.busy() || r.returning || r.script != nil || r.nativeRouteID != "" ||
		residentHasFreight(e) || r.credit.FreightStake > 0 {
		return false
	}
	for _, npc := range w.floors[r.circuit.clinicFloor] {
		if npc.npc != nil && npc.npc.Function == "Charm" && !npc.hidden() {
			return true
		}
	}
	return false
}

// residentDecisionCandidates are the options still open to the resident: not
// tried in this episode, and not recently found unable to run. A training
// option still open keeps the hub trip and weaker work out of the list.
func (w *World) residentDecisionCandidates(e *entity, diag residentTrainingDiagnosis, now time.Time) []residentDecisionOption {
	dp := &e.aiActor.resident.decision
	opts := w.residentDecisionOptions(e, diag)
	open := opts[:0]
	// Keep one ranked activity in the model menu. Apply the episode and
	// cooldown filters first so a failed first choice cannot hide the next.
	haveActivity := false
	for _, o := range opts {
		if slices.Contains(dp.tried, o.ID) || now.Before(dp.unavailable[o.ID]) {
			continue
		}
		if o.Kind == residentOptionActivity {
			if haveActivity {
				continue
			}
			haveActivity = true
		}
		open = append(open, o)
	}
	return residentPreferTraining(open)
}

// residentDangerRetry is an area closed only by the resident's own old
// danger report.
type residentDangerRetry struct {
	area, floor, monster int
	name                 string
	anchor               aiWaypoint
	local                bool // on the resident's map; otherwise a native route destination
	rate, xph            float64
	age                  time.Duration
	// reportAt identifies the report the option was built on.
	reportAt time.Time
}

// residentStaleDangerRetry finds the safest area to retry (see
// residentDangerRetryAt), the lowest monsters first: the retry is about
// safety, not yield.
func (w *World) residentStaleDangerRetry(e *entity) (residentDangerRetry, bool) {
	var best residentDangerRetry
	bd := w.game.Battle
	if bd == nil || w.Rules.EncounterRate <= 0 || !w.residentReadyForDangerRetry(e) {
		return best, false
	}
	found := false
	for i := range bd.Areas {
		retry, ok := w.residentDangerRetryAt(e, &bd.Areas[i])
		if ok && (!found || retry.monster < best.monster || retry.monster == best.monster && retry.rate > best.rate) {
			best, found = retry, true
		}
	}
	return best, found
}

// residentReadyForDangerRetry requires the resident and its battle pet at
// full strength.
func (w *World) residentReadyForDangerRetry(e *entity) bool {
	hp, _ := w.maxHPMP(e)
	slot := e.pets.Battle
	if e.char.HP >= 0 && e.char.HP*10 < hp*9 || !w.residentBattlePetAvailable(e, slot) {
		return false
	}
	pet := w.petAt(e, slot)
	return pet != nil && pet.HP*10 >= w.petMaxHP(pet)*9 && w.petLoyalty(e, pet) >= residentSafeBattleLoyalty
}

// residentDangerRetryAt reports whether one area may be retried: the
// resident's own loadout-tagged danger report there is older than the
// retry age and still applies, nobody as strong lost there within the hour,
// the monsters are no higher than the resident and still give experience,
// and the area is reachable now, on the map or by a native training route.
func (w *World) residentDangerRetryAt(e *entity, area *data.EncountArea) (residentDangerRetry, bool) {
	r, now := e.aiActor.resident, w.now()
	sample, known := r.training.known[area.Index]
	if !known || w.residentDownBlocked(e, area.Index) || sample.UnsafeLoadout == nil || now.Sub(sample.UnsafeUntil) < residentDecisionDangerRetryAge ||
		!w.residentTrainingAreaDanger(e, area, sample) || w.residentSharedTrainingDanger(e, area.Index) ||
		w.residentFreshOwnDownOnFloor(e, area.Floor) {
		// A floor where the resident itself just went down is no retry (#633).
		return residentDangerRetry{}, false
	}
	monster := w.residentAreaMonsterLevel(e, area)
	if monster <= 0 || monster > e.char.Level || !w.residentTrainingAreaFitsStandard(e, area) &&
		!w.residentTrainingAreaFitsWithin(e, area, 20, 1) {
		return residentDangerRetry{}, false
	}
	retry := residentDangerRetry{area: area.Index, floor: area.Floor, monster: monster,
		name: fmt.Sprintf("%s遇敌区 %d", w.floorName(area.Floor), area.Index), age: now.Sub(sample.UnsafeUntil),
		reportAt: sample.UnsafeUntil}
	if probe := w.residentDecisionProbe(e); area.Floor == probe.floor {
		anchor, ok := w.residentAreaAnchor(probe, area, residentDecisionLocalRange)
		if !ok {
			return residentDangerRetry{}, false
		}
		retry.anchor, retry.local = anchor, true
	} else if !w.residentNativeRouteReaches(e, area.Index) {
		return residentDangerRetry{}, false
	}
	retry.rate, retry.xph, _ = w.residentAreaGain(e, area)
	return retry, retry.rate > 0 && w.residentRetryPairFits(e, area)
}

// residentNativeRouteReaches reports a native training route from the
// resident's map to the area whose level and event gates it passes.
func (w *World) residentNativeRouteReaches(e *entity, area int) bool {
	for _, d := range residentTrainingDestinations {
		script := d.script
		if script != nil && script.Destination.Encounter == area && script.IncludesFloor(e.floor) &&
			e.char.Level >= d.level && (script.RequiredEvent == 0 || e.eventDone(script.RequiredEvent)) {
			return true
		}
	}
	return false
}

// runResidentDangerRetry clears the one stale report and lets the training
// logic take the area: on the map it walks there, otherwise the native
// route recheck finds it.
func (w *World) runResidentDangerRetry(e *entity, retry residentDangerRetry, now time.Time) bool {
	r := e.aiActor.resident
	// The choice may come well after the option was built (a model reply):
	// check again that the resident is at full strength and the same old
	// report still is the only thing closing the same area. A new loss
	// there, by the resident or anyone as strong, refuses the retry.
	area := slices.IndexFunc(w.game.Battle.Areas, func(a data.EncountArea) bool { return a.Index == retry.area })
	if area < 0 || !w.residentReadyForDangerRetry(e) {
		return false
	}
	current, ok := w.residentDangerRetryAt(e, &w.game.Battle.Areas[area])
	if !ok || !current.reportAt.Equal(retry.reportAt) ||
		current.local && current.floor == e.floor && !w.residentPathReaches(e, current.anchor, residentDecisionLocalRange) {
		return false // the report is kept
	}
	// Go by the entry checked now: the resident may have moved since, so
	// the anchor, or local versus native route, can differ.
	sample := r.training.known[current.area]
	r.downGuard.startRetry(r, current.area, current.floor, now)
	r.downGuard.setAsideReport(sample)
	sample.UnsafeLoadout, sample.UnsafeUntil = nil, time.Time{}
	r.training.known[current.area] = sample
	r.retryTrainingRoute, r.nextRouteCheck = time.Time{}, time.Time{}
	t := &r.training
	t.gateRecheck, t.noPracticeUntil, t.nextAdvice = time.Time{}, time.Time{}, time.Time{}
	w.recordAIProfile(e.aiActor, "路线恢复", fmt.Sprintf("「%s」的危险战报已过 %d 小时，满状态谨慎重试", current.name, int(current.age.Hours())))
	if current.local {
		t.replacement, t.replacementFloor = current.anchor, current.floor
		t.gateLayover = false
		e.aiActor.goal = "谨慎重试 · " + current.name
		w.walkResidentTrainingApproach(e, current.anchor)
	}
	return true
}

// residentHubTrainingGain is the best estimate among the training transport
// stops the resident qualifies for, used for the trip back to a hub.
func (w *World) residentHubTrainingGain(e *entity) float64 {
	best := 0.0
	if w.game.Battle == nil {
		return residentDecisionTrainingPrior
	}
	for _, stop := range trainingTransportStops {
		area := w.trainingTransportArea(stop)
		if area == nil || e.char.Level < stop.level || stop.event > 0 && !e.eventDone(stop.event) ||
			!w.residentTrainingAreaFitsStandard(e, area) {
			continue
		}
		rate, _, _ := w.residentAreaGain(e, area)
		best = max(best, rate)
	}
	if best <= 0 {
		return residentDecisionTrainingPrior / 2
	}
	return best
}

func runResidentHubTravel(w *World, e *entity, _ *residentWaitCap, _ time.Time) bool {
	r := e.aiActor.resident
	r.nextTravel = time.Time{}
	if w.residentHubFeather(e) && w.useResidentFeather(e, nil) {
		return true
	}
	if w.residentRecordPointHub(e) {
		floor := e.floor
		w.resetResidentAtRecordPoint(e, "决策点：外地没有适级练级区，返回记录点去枢纽村练级")
		return e.floor != floor
	}
	return false
}

// runResidentTrainingCandidate goes to a training candidate: through the
// training transport, as the gate layover does, or on foot on the current
// map. A lower-tier candidate reuses the wait cap's lower-tier rule.
func (w *World) runResidentTrainingCandidate(e *entity, c *residentWaitCap, spot residentLowerSpot, now time.Time) bool {
	r := e.aiActor.resident
	t := &r.training
	// The walk is checked again at execution: an area on the way may have
	// closed since the candidate was built (a model reply).
	if w.residentDownBlocked(e, spot.area) ||
		spot.transport == nil && e.floor == spot.floor && !w.residentPathReaches(e, spot.anchor, residentDecisionLocalRange) {
		return false
	}
	if spot.lower {
		c.lowerTierUntil = now.Add(residentWaitLowerTierHold)
	}
	r.retryTrainingRoute, r.nextRouteCheck = time.Time{}, time.Time{}
	t.gateRecheck, t.noPracticeUntil, t.nextAdvice = time.Time{}, time.Time{}, time.Time{}
	if spot.transport != nil {
		t.gateLayover, t.gateTransport = true, *spot.transport
		return w.stepResidentGateTransport(e, w.fishingTrainingTransport())
	}
	if e.floor != spot.floor {
		// From the village the gate recheck finds the area under the
		// lower-tier rule just enabled.
		return spot.lower
	}
	t.replacement, t.replacementFloor = spot.anchor, spot.floor
	t.gateLayover = false
	w.releaseIdleForage(e, now)
	e.aiActor.goal = "换点练级 · " + spot.name
	w.walkResidentTrainingApproach(e, spot.anchor)
	return true
}

// Learning: realized outcomes per option kind.

type ResidentDecisionOutcomeStat struct {
	Count               uint64  `json:"count"`
	XPPerHour           float64 `json:"xp_per_hour"`
	LevelPercentPerHour float64 `json:"level_percent_per_hour"`
	ScorePerHour        float64 `json:"score_per_hour"`
}

// residentMeteredReplies partitions ModelMetered by terminal disposition.
// The remainder is delivered but still awaiting a decision. A timeout before
// delivery retires the question, so its eventual callback is stale only.
type residentMeteredReplies struct {
	StaleAtCallback      uint64 `json:"stale_at_callback"`
	DroppedAfterDelivery uint64 `json:"dropped_after_delivery"`
	Invalid              uint64 `json:"invalid"`
	Late                 uint64 `json:"late"`
	Applied              uint64 `json:"applied"`
	NotApplied           uint64 `json:"not_applied"`
}

// ResidentDecisionStats is the aggregate marker for the dashboard. Counts only.
type ResidentDecisionStats struct {
	TrainingBySource residentTrainingSources `json:"training_by_source,omitzero"`
	Decisions        uint64                  `json:"decisions"`
	Obvious          uint64                  `json:"obvious"`
	Rule             uint64                  `json:"rule"`
	Model            uint64                  `json:"model"`
	Fallback         uint64                  `json:"fallback"`
	ModelCalls       uint64                  `json:"model_calls"`
	ModelInvalid     uint64                  `json:"model_invalid"`
	ModelBudget      uint64                  `json:"model_budget"`
	ModelUnavailable uint64                  `json:"model_unavailable"`
	ModelTimeout     uint64                  `json:"model_timeout"`
	ModelMetered     uint64                  `json:"model_metered"`
	MeteredReplies   residentMeteredReplies  `json:"metered_replies,omitzero"`
	InputTokens      uint64                  `json:"input_tokens"`
	OutputTokens     uint64                  `json:"output_tokens"`
	Exhausted        uint64                  `json:"exhausted"`
	NotApplied       uint64                  `json:"not_applied"`
	PartialOutcomes  uint64                  `json:"partial_outcomes"`
	OutlierOutcomes  uint64                  `json:"outlier_outcomes"`
	Experience       residentExperienceStats `json:"experience,omitzero"`
	// DownBlocks counts areas closed to a resident by repeated downs.
	DownBlocks uint64 `json:"down_blocks"`
	// PetDownBlocks counts areas closed by repeated battle-pet downs (#610).
	PetDownBlocks uint64                                 `json:"pet_down_blocks"`
	ByKind        map[string]uint64                      `json:"by_kind,omitempty"`
	Gaps          map[string]uint64                      `json:"gaps,omitempty"`
	Outcomes      map[string]ResidentDecisionOutcomeStat `json:"outcomes,omitempty"`
}

func (s ResidentDecisionStats) clone() ResidentDecisionStats {
	s.ByKind, s.Gaps, s.Outcomes = maps.Clone(s.ByKind), maps.Clone(s.Gaps), maps.Clone(s.Outcomes)
	return s
}

// EnableResidentDecisionPoint turns on the decision point. Call before Run.
func (w *World) EnableResidentDecisionPoint() {
	if w.aiActors != nil {
		w.aiActors.decisionPoint = true
	}
}

// EnableResidentDangerRetry offers the careful retry of an old danger
// report. Off by default: in the #570 replays it sent a waiting resident to
// Jiru Island, where its pets kept going down (the probe counts only
// character downs).
func (w *World) EnableResidentDangerRetry() {
	if w.aiActors != nil {
		w.aiActors.dangerRetry = true
	}
}

func (w *World) residentDecisionStats() *ResidentDecisionStats {
	return &w.aiActors.decisions
}

// Outcomes reports what characters received. Only comparable practice
// windows contribute to shared estimates used by rules and model options.
type trainingReturnKey struct {
	kind string
	pace int
}
type trainingReturn struct {
	count                   int
	xpPerHour, scorePerHour float64
}

func (w *World) trainingReturnFor(kind string) trainingReturn {
	if w.aiActors == nil || len(w.aiActors.trainingReturns) == 0 {
		return trainingReturn{}
	}
	return w.aiActors.trainingReturns[trainingReturnKey{kind, w.residentIdleSpeed(w.now())}]
}

func (a *residentDecisionActive) observePractice(area int, start, end time.Time, base *residentPracticeBase) {
	if a == nil || base == nil || a.pace <= 0 || base.Pace != a.pace || base.XPPerMinute <= 0 ||
		area <= 0 || a.area != 0 && area != a.area || start.Before(a.at) || end.After(a.measureAt) ||
		start.Before(a.practiceEnd) || end.Sub(start) < time.Minute {
		return
	}
	a.practiceEnd = end
	minutes := end.Sub(start).Minutes()
	a.baseXP += base.XPPerMinute * minutes
	a.baseScore += base.Score * minutes
}

func (w *World) learnTrainingReturn(a *residentDecisionActive, now time.Time) {
	if a.baseXP <= 0 || !residentTrainingOptionKinds[a.kind] || w.stableBBSPace(a.at, now, a.pace) == 0 {
		return
	}
	if w.aiActors.trainingReturns == nil {
		w.aiActors.trainingReturns = make(map[trainingReturnKey]trainingReturn)
	}
	key := trainingReturnKey{a.kind, a.pace}
	r := w.aiActors.trainingReturns[key]
	r.count++
	// Busy residents may settle late. Only time inside the receipt window counts.
	hours := a.measureAt.Sub(a.at).Hours()
	r.xpPerHour += (a.baseXP/hours - r.xpPerHour) / float64(r.count)
	r.scorePerHour += (a.baseScore/hours - r.scorePerHour) / float64(r.count)
	w.aiActors.trainingReturns[key] = r
}

// applyResidentDecisionLearning blends the prior with realized outcomes of
// the same kind, weighting each outcome like one prior.
func (w *World) applyResidentDecisionLearning(opt *residentDecisionOption) {
	if !residentTrainingOptionKinds[opt.Kind] {
		return
	}
	stat := w.trainingReturnFor(opt.Kind)
	if stat.count == 0 {
		return
	}
	n := float64(stat.count)
	opt.GainPerHour = (opt.GainPerHour + n*stat.scorePerHour) / (1 + n)
	if stat.xpPerHour > 0 && opt.XPPerHour == 0 {
		opt.XPPerHour = int(stat.xpPerHour)
	}
	opt.Source = "learned"
}

// Choice.

// residentRuleChoice orders options by gain and reports whether the best one
// dominates the runner-up by both margins.
func residentRuleChoice(opts []residentDecisionOption) (best int, dominant bool) {
	if len(opts) == 0 {
		return -1, false
	}
	order := make([]int, len(opts))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(opts[b].GainPerHour, opts[a].GainPerHour) })
	best = order[0]
	if len(opts) == 1 {
		return best, true
	}
	return best, residentDominates(opts[best].GainPerHour, opts[order[1]].GainPerHour)
}

// residentCombatOption reports whether an option keeps the resident in fights.
func residentCombatOption(o residentDecisionOption) bool {
	switch o.Kind {
	case residentOptionTrainSpot, residentOptionLowerSpot, residentOptionRetrySpot, residentOptionHubTravel, residentOptionParty,
		residentOptionPetTrain, residentOptionPetCatch:
		return true
	}
	return o.ID == residentOptionActivity+":forage"
}

// residentCombatUnsafe reports that the diagnosis rules out fighting until the
// resident or its pet recovers.
func residentCombatUnsafe(d residentTrainingDiagnosis) bool {
	return d.hasGap(residentGapSupplies)
}

// residentExpectedXP is an option's XP per hour, blended with the realized
// XP of its kind like applyResidentDecisionLearning blends the gain.
func (w *World) residentExpectedXP(o residentDecisionOption) float64 {
	xp := float64(o.XPPerHour)
	if stat := w.trainingReturnFor(o.Kind); stat.count > 0 {
		n := float64(stat.count)
		if xp <= 0 {
			return stat.xpPerHour
		}
		return (xp + n*stat.xpPerHour) / (1 + n)
	}
	return xp
}

// residentFallbackChoice picks without the model. A usable training option
// goes first, then other options that keep the resident fighting, unless an
// urgent remedy is open (residentUrgentFix), which goes before all; within a
// tier, the higher learned or expected XP per hour wins, and the gain breaks
// ties.
func (w *World) residentFallbackChoice(opts []residentDecisionOption, d residentTrainingDiagnosis) int {
	tier := func(o residentDecisionOption) int {
		if residentUrgentFix(d, o) {
			return 3
		}
		if residentResumesTraining(o) {
			return 2 // a usable training option before other fights (#633)
		}
		if residentCombatOption(o) {
			return 1
		}
		return 0
	}
	best := -1
	for i, o := range opts {
		if best < 0 {
			best = i
			continue
		}
		b := opts[best]
		if c := cmp.Or(cmp.Compare(tier(o), tier(b)), cmp.Compare(w.residentExpectedXP(o), w.residentExpectedXP(b)),
			cmp.Compare(o.GainPerHour, b.GainPerHour)); c > 0 {
			best = i
		}
	}
	return best
}

// residentObviousFix reports the single fix when every meaningful failure
// points at one gap. Spots above the resident's level and spots that are only
// too easy do not count: they are not what keeps it from training.
func residentObviousFix(d residentTrainingDiagnosis, opts []residentDecisionOption) int {
	gaps := map[string]bool{}
	for _, f := range d.Resident {
		gaps[f.Gap] = true
	}
	for _, spot := range d.Spots {
		if spot.Level > d.Level || slices.ContainsFunc(spot.Failures, func(f residentCheckFailure) bool {
			return f.Check == residentCheckXP && f.Gap == residentGapRoute
		}) {
			continue
		}
		for _, f := range spot.Failures {
			if f.Check != residentCheckOK {
				gaps[f.Gap] = true
			}
		}
	}
	if d.Remote {
		gaps[residentGapRoute] = true
	}
	if len(gaps) != 1 {
		return -1
	}
	for gap := range gaps {
		found := -1
		for i, opt := range opts {
			if opt.Fixes == gap && (found < 0 || opt.GainPerHour > opts[found].GainPerHour) {
				found = i
			}
		}
		return found
	}
	return -1
}

// Records.

type residentDecisionOptionBrief struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	GainPerHour float64 `json:"gainPerHour"`
	XPPerHour   int     `json:"xpPerHour,omitempty"`
	Risk        string  `json:"risk,omitempty"`
	Source      string  `json:"source,omitempty"`
}

type residentDecisionOutcome struct {
	Minutes             int     `json:"minutes"`
	XPPerHour           int     `json:"xpPerHour"`
	LevelPercentPerHour float64 `json:"levelPercentPerHour"`
	ScorePerHour        float64 `json:"scorePerHour"`
	// Partial marks a sample a replacement decision ended before its
	// window; it is recorded but not learned from.
	Partial bool `json:"partial,omitempty"`
	// Outlier marks a sample whose XP cannot be the option's (several
	// levels, or a quest reward); it is recorded but not learned from.
	Outlier bool `json:"outlier,omitempty"`
}

// residentDecisionMarker is the structured part of a "练级决策" history event.
type residentDecisionMarker struct {
	Reason   string                        `json:"reason"`
	Minutes  int                           `json:"minutes,omitempty"`
	Gaps     []residentGapCount            `json:"gaps,omitempty"`
	Options  []residentDecisionOptionBrief `json:"options,omitempty"`
	Chosen   string                        `json:"chosen"`
	Kind     string                        `json:"kind"`
	Source   string                        `json:"source"`
	Fallback string                        `json:"fallback,omitempty"`
	// NotApplied marks a choice that could not take effect when chosen.
	NotApplied bool                     `json:"notApplied,omitempty"`
	Outcome    *residentDecisionOutcome `json:"outcome,omitempty"`
}

// residentDecisionFacts is what the model sees.
type residentDecisionFacts struct {
	WaitMinutes int                       `json:"waitMinutes"`
	Diagnosis   residentTrainingDiagnosis `json:"diagnosis"`
	Options     []residentDecisionOption  `json:"options"`
	Tried       []string                  `json:"tried,omitempty"`
}

const residentDecisionPrompt = "居民在等待练级路线，规则已经诊断原因并准备好选项。decision.diagnosis 是逐个练级点未通过的检查（route_level 等级、pet_level 战宠、loyalty 忠诚、hp_supplies 耐久补给、danger 危险战报、reachability 可达、bag_full 背包、gear 装备、xp 经验过低）和汇总缺口 gaps。decision.options 是可执行的选项：gainPerHour 是预计每小时居民评分，xpPerHour 是每小时经验，risk 是风险，source 说明数字来自自己实测、他人实测、估算、以往决策结果还是行动打分；training 为 true 的选项直接去能用的练级区，用来提升等级，其他选项带来石币、任务进度等，这只是说明，不代表优先。只能从 options 的 id 中选一个填入 goal，不要编造新动作。到这一步的选项收益接近，按 personality、playStyle 和 career 中的当前目标选更合这个居民的一项。reason 用一句简短中文说明。输出 JSON 对象，包含 goal 和 reason。"

type residentDecisionPending struct {
	pace    int
	started time.Time
	nextTry time.Time
	asked   bool
	replied bool
	metered bool
	// repliedAt is the game time the reply was delivered to the world.
	repliedAt         time.Time
	reply             actorDecision
	options           []residentDecisionOption
	diag              residentTrainingDiagnosis
	obvious           bool
	minutes           int
	sequence          uint64
	experienceLife    residentExperienceLife
	experienceContext residentExperienceContext
	executed          bool
}

type residentDecisionActive struct {
	pace, area        int
	practiceEnd       time.Time
	baseXP, baseScore float64
	kind, id          string
	at, measureAt     time.Time
	trans, level, exp int
	score             float64
	experience        *residentExperienceAttempt
}

// residentDecisionPoint is the per-resident state.
type residentDecisionPoint struct {
	episode time.Time
	tried   []string
	next    time.Time
	// nextCheck spaces the early checks for an obvious fix.
	nextCheck time.Time
	pending   *residentDecisionPending
	active    *residentDecisionActive
	sequence  uint64
	done      bool
	// unavailable holds option IDs that could not run, until the time they
	// may be offered again.
	unavailable map[string]time.Time
	experience  *residentDecisionExperience
}

// markUnavailable keeps an option that could not run out of the list for a
// while.
func (dp *residentDecisionPoint) markUnavailable(id string, now time.Time) {
	if dp.unavailable == nil {
		dp.unavailable = make(map[string]time.Time)
	}
	maps.DeleteFunc(dp.unavailable, func(_ string, until time.Time) bool { return !now.Before(until) })
	dp.unavailable[id] = now.Add(residentDecisionUnavailableFor)
}

func residentScoreTotal(r *aiResident) float64 {
	total := r.training.points + float64(r.helpPoints+r.tradeMerit.Points)
	for _, points := range r.milestones {
		total += float64(points)
	}
	return total
}

// residentLevelProgress returns raw XP and level percent gained between two
// (level, exp) points, counting full levels in between.
func (w *World) residentLevelProgress(fromLevel, fromExp, toLevel, toExp int) (xp, percent float64) {
	need := func(level int) float64 {
		if w.game.Battle != nil {
			if next := w.game.Battle.NextLevelExp(level); next > 0 {
				return float64(next)
			}
		}
		return 100
	}
	if toLevel < fromLevel {
		return 0, 0
	}
	if toLevel == fromLevel {
		gained := float64(max(0, toExp-fromExp))
		return gained, 100 * gained / need(fromLevel)
	}
	xp = need(fromLevel) - float64(fromExp)
	percent = 100 * xp / need(fromLevel)
	for level := fromLevel + 1; level < toLevel; level++ {
		xp += need(level)
		percent += 100
	}
	xp += float64(toExp)
	percent += 100 * float64(toExp) / need(toLevel)
	return xp, percent
}

// settleResidentDecision measures an executed choice once its window ends, or
// early when a new decision replaces it.
func (w *World) settleResidentDecision(e *entity, now time.Time, early bool) {
	dp := &e.aiActor.resident.decision
	a := dp.active
	if a == nil || !early && now.Before(a.measureAt) {
		return
	}
	dp.active = nil
	w.finishResidentExperience(e, a.experience, now, true, !now.Before(a.measureAt))
	elapsed := now.Sub(a.at)
	if elapsed < time.Minute {
		return
	}
	hours := elapsed.Hours()
	level, exp := e.char.Level, e.char.Exp
	if e.char.Trans != a.trans {
		level, exp = a.level, a.exp // a rebirth resets levels; count it as no measured XP
	}
	xp, percent := w.residentLevelProgress(a.level, a.exp, level, exp)
	score := residentScoreTotal(e.aiActor.resident) - a.score
	outcome := residentDecisionOutcome{Minutes: int(elapsed / time.Minute), XPPerHour: int(xp / hours),
		LevelPercentPerHour: percent / hours, ScorePerHour: score / hours, Partial: now.Before(a.measureAt)}
	outcome.Outlier = level-a.level >= residentDecisionOutlierLevels || outcome.LevelPercentPerHour > residentDecisionOutlierPercent
	stats := w.residentDecisionStats()
	if outcome.Outlier {
		stats.OutlierOutcomes++
	} else if outcome.Partial {
		// Only full windows enter the learning mean: a replacement chosen
		// after the hold would otherwise feed it 10-minute samples.
		stats.PartialOutcomes++
	} else {
		if stats.Outcomes == nil {
			stats.Outcomes = make(map[string]ResidentDecisionOutcomeStat)
		}
		stat := stats.Outcomes[a.kind]
		n := float64(stat.Count)
		stat.XPPerHour = (stat.XPPerHour*n + float64(outcome.XPPerHour)) / (n + 1)
		stat.LevelPercentPerHour = (stat.LevelPercentPerHour*n + outcome.LevelPercentPerHour) / (n + 1)
		stat.ScorePerHour = (stat.ScorePerHour*n + outcome.ScorePerHour) / (n + 1)
		stat.Count++
		stats.Outcomes[a.kind] = stat
	}
	// Outlier describes the character payout only. The battle receipts were
	// collected independently, before temporary bonuses and quest rewards.
	if !outcome.Partial && e.char.Trans == a.trans {
		w.learnTrainingReturn(a, now)
	}
	if p := e.aiActor; p != nil && w.RecordAIHistory {
		text := fmt.Sprintf("%s · %d 分钟 · 经验 %d/小时 · 等级进度 %.1f%%/小时 · 评分 %.1f/小时",
			a.id, outcome.Minutes, outcome.XPPerHour, outcome.LevelPercentPerHour, outcome.ScorePerHour)
		switch {
		case outcome.Outlier:
			text += " · 跨级或疑似任务奖励，实得不计入均值"
		case outcome.Partial:
			text += " · 被新决策提前结束，不计入学习"
		}
		p.history = appendAIMilestone(p.history, aiActorMilestone{
			At: now.Unix(), Kind: "练级决策结果",
			Text:     text,
			Decision: &residentDecisionMarker{Chosen: a.id, Kind: a.kind, Outcome: &outcome},
		})
		w.saveAIActor(e)
	}
}

func (w *World) residentGateCheckpointPending(e *entity) bool {
	r := e.aiActor.resident
	return r.scriptCheckpoint != nil && r.script == nil && e.floor == fishingVillage &&
		r.training.gateBounces > 0 && w.now().Before(r.training.gateRecheck)
}

// residentDecisionHasPlan reports that the resident has an active plan of its
// own: a script, a trip home or to the clinic, a native route, a party or a
// gathering, freight, an assist workflow, or pet practice.
func (w *World) residentDecisionHasPlan(e *entity) bool {
	r := e.aiActor.resident
	return r.script != nil || w.residentGateCheckpointPending(e) || r.returning || r.nativeRouteID != "" || e.party != nil || r.supportAssembly != nil ||
		residentHasFreight(e) || len(r.assistWorkflow.legs) > 0 || e.assistTask != nil ||
		r.practicePet != nil || r.abuPracticePet != nil || w.residentWorkResumePending(e)
}

// dropResidentDecisionQuestion discards a question still out to the model,
// so its reply cannot run after the resident turned to something else, such
// as an assist task. The reply is ignored when it arrives.
func (w *World) dropResidentDecisionQuestion(e *entity) {
	if e.aiActor != nil && e.aiActor.resident != nil {
		dp := &e.aiActor.resident.decision
		if dp.pending != nil && dp.pending.metered {
			w.residentDecisionStats().MeteredReplies.DroppedAfterDelivery++
		}
		dp.pending = nil
	}
}

// stepResidentTrainingDecision runs the decision point inside the wait-cap
// ladder. handled reports that the decision point owns this step of the
// ladder; acted that it used the resident's step.
func (w *World) stepResidentTrainingDecision(e *entity, c *residentWaitCap, now time.Time) (handled, acted bool) {
	if !w.aiActors.decisionPoint || !residentDecisionReasons[c.reason] {
		return false, false
	}
	dp := &e.aiActor.resident.decision
	if w.residentDecisionHasPlan(e) {
		// The resident is already doing something: the decision point only
		// helps a resident that is idle in the wait. A question still out to
		// the model is dropped; its reply would be stale.
		w.dropResidentDecisionQuestion(e)
		return false, false
	}
	if !dp.episode.Equal(c.since) {
		w.dropResidentDecisionQuestion(e)
		*dp = residentDecisionPoint{episode: c.since, active: dp.active, sequence: dp.sequence, unavailable: dp.unavailable, experience: dp.experience}
	}
	if dp.pending != nil {
		return true, w.continueResidentDecision(e, c, now)
	}
	if dp.done {
		return false, false
	}
	if now.Before(dp.next) {
		return true, false
	}
	remedyAfter, _, _ := w.aiActors.waitCap.thresholds()
	elapsed := now.Sub(c.since)
	if elapsed < residentDecisionObviousAfter || elapsed < remedyAfter && now.Before(dp.nextCheck) {
		return false, false
	}
	dp.nextCheck = now.Add(residentDecisionCheckGap)
	diag := w.diagnoseResidentTraining(e, c.reason)
	opts := w.residentDecisionCandidates(e, diag, now)
	obvious := residentObviousFix(diag, opts)
	// A usable standard training spot is taken as early as an obvious fix
	// (#633): a resident whose spot has just opened should not sit out the
	// remedy threshold first. Lower-tier spots keep waiting for the remedy
	// rung, where the ladder enables them.
	if elapsed < remedyAfter && obvious < 0 && !slices.ContainsFunc(opts, func(o residentDecisionOption) bool {
		return o.Kind == residentOptionTrainSpot
	}) {
		return false, false
	}
	if len(opts) == 0 {
		// Nothing left to try: hand the episode back to the ladder.
		dp.done = true
		w.residentDecisionStats().Exhausted++
		return false, false
	}
	return true, w.decideResidentTraining(e, c, now, diag, opts, obvious)
}

// decideResidentTraining chooses among the options: the obvious fix, an
// urgent remedy, a dominant option, or the model when the options are close,
// including a usable training option against other work of about equal worth
// (#633).
func (w *World) decideResidentTraining(e *entity, c *residentWaitCap, now time.Time, diag residentTrainingDiagnosis,
	opts []residentDecisionOption, obvious int) bool {
	dp := &e.aiActor.resident.decision
	w.keepResidentLowerTier(e, c, now)
	pending := &residentDecisionPending{pace: w.residentIdleSpeed(now), started: now, options: opts, diag: diag, minutes: int(now.Sub(c.since) / time.Minute)}
	if obvious >= 0 && !residentUrgentFix(diag, opts[obvious]) && !residentDominatesTraining(opts, obvious) {
		// A fix of about equal worth to a usable training option is not
		// obvious: the rule or the model weighs the two (#633).
		obvious = -1
	}
	if obvious >= 0 {
		pending.obvious = true
		return w.executeResidentDecision(e, c, now, pending, obvious, "obvious", "")
	}
	if u := residentUrgentChoice(diag, opts); u >= 0 {
		return w.executeResidentDecision(e, c, now, pending, u, "rule", "")
	}
	best, dominant := residentRuleChoice(opts)
	if dominant {
		return w.executeResidentDecision(e, c, now, pending, best, "rule", "")
	}
	if w.residentLedgerExperienceEnabled() {
		pending.experienceLife = residentExperienceLifeOf(e)
		pending.experienceContext = w.residentExperienceContext(e, pending)
		if choice := w.reuseResidentExperience(e, pending, pending.experienceContext); choice >= 0 {
			return w.executeResidentDecision(e, c, now, pending, choice, "experience", "")
		}
	}
	dp.sequence++
	pending.sequence = dp.sequence
	dp.pending = pending
	return w.continueResidentDecision(e, c, now)
}

// keepResidentLowerTier keeps the ladder's first remedy when the decision
// point takes its rung: from the remedy threshold on, the route recheck also
// accepts lower-yield training areas. This is how most stuck residents got
// back to fighting under the ladder alone; it stays on whatever is chosen.
func (w *World) keepResidentLowerTier(e *entity, c *residentWaitCap, now time.Time) {
	remedyAfter, _, _ := w.aiActors.waitCap.thresholds()
	if now.Sub(c.since) < remedyAfter || now.Before(c.lowerTierUntil) {
		return
	}
	r := e.aiActor.resident
	c.lowerTierUntil = now.Add(residentWaitLowerTierHold)
	r.retryTrainingRoute, r.nextRouteCheck = time.Time{}, time.Time{}
	r.training.gateRecheck, r.training.noPracticeUntil, r.training.nextAdvice = time.Time{}, time.Time{}, time.Time{}
	const name = "改用低一档练级区"
	if !slices.Contains(c.remedies, name) {
		c.remedies = append(c.remedies, name)
		w.residentWaitEscalations().Remedies++
		w.recordResidentWaitEscalation(e, c, now, residentWaitRemedy.String(), name)
	}
}

// continueResidentDecision asks the model, waits for its reply, or falls back.
func (w *World) continueResidentDecision(e *entity, c *residentWaitCap, now time.Time) bool {
	dp := &e.aiActor.resident.decision
	pending := dp.pending
	if pending.pace > 0 && pending.pace != w.residentIdleSpeed(now) {
		w.dropResidentDecisionQuestion(e)
		return false
	}
	// A queued answer is tied to its original life and candidate conditions.
	if pending.experienceContext.goal != "" && (pending.replied || !now.Equal(pending.started) &&
		(now.Sub(pending.started) >= residentDecisionModelTimeout || !pending.asked && !now.Before(pending.nextTry))) {
		if !w.residentLedgerExperienceEnabled() || pending.experienceLife != residentExperienceLifeOf(e) {
			w.dropResidentDecisionQuestion(e)
			return false
		}
		fresh := *pending
		fresh.diag = w.diagnoseResidentTraining(e, c.reason)
		fresh.options = w.residentDecisionCandidates(e, fresh.diag, now)
		if len(fresh.options) == 0 || w.residentExperienceContext(e, &fresh) != pending.experienceContext {
			w.dropResidentDecisionQuestion(e)
			return false
		}
		// Preserve the model's choice by ID but run the current closure.
		pending.diag, pending.options = fresh.diag, fresh.options
	}
	best := w.residentFallbackChoice(pending.options, pending.diag)
	fallback := func(cause string) bool {
		dp.pending = nil
		stats := w.residentDecisionStats()
		switch cause {
		case "no_model":
			stats.ModelUnavailable++
		case "budget":
			stats.ModelBudget++
		case "invalid":
			stats.ModelInvalid++
			if pending.metered {
				stats.MeteredReplies.Invalid++
			}
		case "timeout":
			stats.ModelTimeout++
			if pending.metered {
				stats.MeteredReplies.Late++
			}
		}
		return w.executeResidentDecision(e, c, now, pending, best, "fallback", cause)
	}
	// The deadline is judged on the game clock when the reply arrived, not
	// when the resident next runs: the ladder pauses while the resident is
	// busy or on an assist task, and a reply that came in late must not run
	// a stale option on resume.
	if pending.replied && pending.repliedAt.Sub(pending.started) >= residentDecisionModelTimeout {
		return fallback("timeout")
	}
	if pending.replied {
		i := slices.IndexFunc(pending.options, func(o residentDecisionOption) bool {
			return o.ID == strings.TrimSpace(pending.reply.Goal)
		})
		if i < 0 {
			return fallback("invalid")
		}
		dp.pending = nil
		return w.executeResidentDecision(e, c, now, pending, i, "model", pending.reply.Reason)
	}
	if !pending.replied && now.Sub(pending.started) >= residentDecisionModelTimeout {
		return fallback("timeout")
	}
	if pending.asked || now.Before(pending.nextTry) {
		return false
	}
	switch w.askResidentDecisionModel(e, pending, now) {
	case "":
		pending.asked = true
	case "busy":
		pending.nextTry = now.Add(residentDecisionModelRetry)
	default:
		cause := "budget"
		if w.aiActors.brain == nil {
			cause = "no_model"
		}
		return fallback(cause)
	}
	return false
}

// askResidentDecisionModel uses the shared planning budget of
// planAIActorWithStall: one call in flight, six per ten minutes for the whole
// server and three per resident. It returns "" when the call started, "busy"
// when another call is in flight, or "budget" when the budget is spent.
func (w *World) askResidentDecisionModel(e *entity, pending *residentDecisionPending, now time.Time) string {
	p, brain := e.aiActor, w.aiActors.brain
	if brain == nil {
		return "budget"
	}
	if p.planning {
		return "busy"
	}
	select {
	case brain.decisions <- struct{}{}:
	default:
		return "busy"
	}
	if _, full := brain.modelBudgetFull(now, aiModelPoolStall); full || !p.takeModelCall(now) {
		<-brain.decisions
		return "budget"
	}
	brain.spendModelBudget(now, aiModelPoolStall)
	w.aiActors.modelUsage.call(now, aiModelKindDecision)
	w.residentDecisionStats().ModelCalls++
	p.planning = true
	input := w.actorObservation(e)
	input.Reason = "练级决策｜" + pending.diag.Reason
	for _, opt := range pending.options {
		input.Options = append(input.Options, opt.ID)
	}
	input.Decision = &residentDecisionFacts{WaitMinutes: pending.minutes, Diagnosis: pending.diag,
		Options: pending.options, Tried: slices.Clone(e.aiActor.resident.decision.tried)}
	prompt := residentDecisionPrompt
	if w.residentLedgerMode() == residentLedgerOn {
		if input.Ledger = w.residentWorkLedgerBrief(e); input.Ledger != nil {
			prompt += residentLedgerPromptNote
			if len(input.Ledger.Blocked) > 0 {
				prompt += residentLedgerBlockedPromptNote
			}
		}
	}
	sequence := pending.sequence
	go func() {
		defer func() { <-brain.decisions }()
		ctx, usage := WithDialogueTokenUsage(w.aiContext)
		d := w.askAIActor(ctx, brain, prompt, input)
		if w.aiContext.Err() != nil {
			return
		}
		w.post(func() {
			stats := w.residentDecisionStats()
			w.aiActors.modelUsage.tokens(w.now(), aiModelKindDecision, usage)
			if usage.Reported {
				stats.ModelMetered++
				stats.InputTokens += usage.Input
				stats.OutputTokens += usage.Output
			}
			if p.entity == e {
				p.planning = false
				if current := e.aiActor.resident.decision.pending; current != nil && current.sequence == sequence {
					current.replied, current.reply, current.repliedAt = true, d, w.now()
					current.metered = usage.Reported
					return
				}
			}
			if usage.Reported {
				stats.MeteredReplies.StaleAtCallback++
			}
		})
	}()
	return ""
}

// executeResidentDecision runs the chosen option and records the decision.
func (w *World) executeResidentDecision(e *entity, c *residentWaitCap, now time.Time, pending *residentDecisionPending,
	chosen int, source, detail string) bool {
	dp := &e.aiActor.resident.decision
	opt := pending.options[chosen]
	var experience *residentExperienceAttempt
	if w.residentLedgerExperienceEnabled() {
		if pending.executed || slices.Contains(dp.tried, opt.ID) {
			if source == "model" && pending.metered && !pending.executed {
				w.residentDecisionStats().MeteredReplies.DroppedAfterDelivery++
			}
			return false
		}
		pending.executed = true
		// Settle an expired window before the new action changes state.
		// An open window ends only if the replacement actually starts.
		w.settleResidentDecision(e, now, false)
		experience = w.beginResidentExperience(e, pending, opt, source, now)
	}
	previous := dp.active
	before := e.aiActor.resident.earnGoal
	applied := opt.run != nil && opt.run(w, e, c, now)
	// A failed dispatch cannot commit a wait intent. Keep the fare from
	// this synchronous rule choice without claiming the quest started.
	if !applied && source == "rule" && pending.started.Equal(now) && opt.activity != nil {
		w.rememberShinkuDecisionFare(e, *opt.activity, before)
	}
	if experience != nil && previous != nil && dp.active == previous {
		// The new attempt owns its synchronous costs even on rejection.
		// Shift the older baseline so neither attempt charges them twice.
		if prior := previous.experience; prior != nil && prior.bank == experience.bank {
			prior.gold += e.char.Gold - experience.gold
			prior.spent += e.aiActor.resident.ledger.Spent - experience.spent
		}
	}
	dp.tried = append(dp.tried, opt.ID)
	r := e.aiActor.resident
	if applied {
		// A replacement that took effect ends the previous measurement early.
		// That short sample is recorded but kept out of the learning mean; a
		// replacement that could not run leaves it to its full window.
		w.settleResidentDecision(e, now, true)
		dp.next = now.Add(residentDecisionHold)
		dp.active = &residentDecisionActive{pace: w.residentIdleSpeed(now), area: opt.experienceArea, kind: opt.Kind, id: opt.ID, at: now, measureAt: now.Add(residentDecisionOutcomeAfter),
			trans: e.char.Trans, level: e.char.Level, exp: e.char.Exp, score: residentScoreTotal(r), experience: experience}
	} else {
		// The option did not take effect now; decide again soon without it,
		// and do not offer it to this resident again for a while.
		dp.next = now.Add(residentWaitRemedyGap)
		dp.markUnavailable(opt.ID, now)
	}
	// Feed the ladder: the episode is escalated and the option counts as tried.
	if c.stage < residentWaitRemedy {
		c.stage = residentWaitRemedy
		counts := w.residentWaitEscalations()
		counts.Episodes++
		if counts.ByReason == nil {
			counts.ByReason = make(map[string]uint64)
		}
		counts.ByReason[c.reason]++
	}
	c.remedies = append(c.remedies, "决策："+opt.Label)
	stats := w.residentDecisionStats()
	stats.Decisions++
	if !applied {
		stats.NotApplied++
		w.finishResidentExperience(e, experience, now, false, true)
	} else if experience != nil {
		stats.Experience.Started++
		stats.TrainingBySource.forChoice(source).Started++
	}
	if applied && experience != nil && source == "experience" {
		stats.Experience.Reused++
	}
	switch source {
	case "obvious":
		stats.Obvious++
	case "rule":
		stats.Rule++
	case "model":
		stats.Model++
		if pending.metered {
			if applied {
				stats.MeteredReplies.Applied++
			} else {
				stats.MeteredReplies.NotApplied++
			}
		}
	case "experience":
	default:
		stats.Fallback++
	}
	if stats.ByKind == nil {
		stats.ByKind = make(map[string]uint64)
	}
	stats.ByKind[opt.Kind]++
	if stats.Gaps == nil {
		stats.Gaps = make(map[string]uint64)
	}
	for _, gap := range pending.diag.Gaps {
		stats.Gaps[gap.Gap]++
	}
	if p := e.aiActor; p != nil && w.RecordAIHistory {
		briefs := make([]residentDecisionOptionBrief, 0, len(pending.options))
		for _, o := range pending.options {
			briefs = append(briefs, residentDecisionOptionBrief{ID: o.ID, Kind: o.Kind, GainPerHour: float64(int(o.GainPerHour*10)) / 10,
				XPPerHour: o.XPPerHour, Risk: o.Risk, Source: o.Source})
		}
		marker := &residentDecisionMarker{Reason: c.reason, Minutes: pending.minutes, Gaps: pending.diag.Gaps,
			Options: briefs, Chosen: opt.ID, Kind: opt.Kind, Source: source}
		text := fmt.Sprintf("%s · 已等 %d 分钟 · 缺口：%s · 选择：%s（%s）", c.reason, pending.minutes,
			strings.Join(pending.diag.gapNames(), "、"), opt.Label, residentDecisionSourceName(source))
		if !applied {
			marker.NotApplied = true
			text += " · 暂时无法执行，改选其他项"
		}
		switch {
		case source == "fallback":
			marker.Fallback = detail
			text += " · 模型未用：" + detail
		case detail != "":
			reason := []rune(strings.Join(strings.Fields(detail), " "))
			text += " · " + string(reason[:min(80, len(reason))])
		}
		p.history = appendAIMilestone(p.history, aiActorMilestone{At: now.Unix(), Kind: "练级决策", Text: text, Decision: marker})
		w.saveAIActor(e)
	}
	return applied
}

func residentDecisionSourceName(source string) string {
	switch source {
	case "experience":
		return "台账经验"
	case "obvious":
		return "唯一明显的补救"
	case "rule":
		return "规则：收益明显领先"
	case "model":
		return "模型选择"
	}
	return "规则兜底"
}
