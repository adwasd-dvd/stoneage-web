package world

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const residentTrainingGateReturnSteps = 85

// Compare the usual encounters at this spot using the game's level-difference
// experience calculation. One rare strong spawn is not a training route.
func (w *World) residentTrainingAreaFits(e *entity, area *data.EncountArea) bool {
	if w.residentTrainingAreaFitsWithin(e, area, 12, 50) {
		return true
	}
	// The fixed leveling campaign may trade speed for any positive character
	// XP, but only below level 70 and only when no danger record blocks the spot.
	// A resident whose wait cap chose the lower-tier remedy uses the same rule.
	return w.residentLowYieldTrainingAllowed(e) && w.residentTrainingAreaFitsWithin(e, area, 20, 1)
}

// residentPetMonsterGap is how far the usual monsters of an encounter area may
// be above the battle pet's level. It is the same headroom the character
// estimate above allows over the character's own level (Lv+18), applied to the
// pet against the monsters it will fight, not to the character's level (#523).
const residentPetMonsterGap = 18

// residentPetFitsArea judges a battle pet against the area's actual monsters,
// weighted like the character estimate: most encounter groups must have most
// of their usual monster levels within the pet's headroom. A Lv5 pet is fine
// against Lv8 monsters and unfit against Lv70 ones, whatever the character's
// level; a low pet carried by a strong character in a pet-matched area is the
// normal way to raise it.
func (w *World) residentPetFitsArea(e *entity, pet *Pet, area *data.EncountArea) bool {
	if pet == nil || area == nil || area.ProbMax <= 0 || w.game.Battle == nil {
		return true
	}
	bd := w.game.Battle
	groups, fitGroups := 0, 0
	for i, gid := range area.Groups {
		group := bd.Groups[gid]
		weight := area.GroupProbs[i]
		if group == nil || weight <= 0 || group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) ||
			group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		total, fit := 0, 0
		for j, id := range group.Enemies {
			enemy := bd.Enemies[id]
			if enemy == nil || group.Probs[j] <= 0 {
				continue
			}
			total += group.Probs[j]
			if (enemy.LvMin+enemy.LvMax)/2 <= pet.Level+residentPetMonsterGap {
				fit += group.Probs[j]
			}
		}
		if total > 0 {
			groups += weight
			if fit*2 >= total {
				fitGroups += weight
			}
		}
	}
	return groups == 0 || fitGroups*2 >= groups
}

// residentBattlePetFitsArea applies residentPetFitsArea to the current battle
// pet. A resident without a usable battle pet is judged on the character alone.
func (w *World) residentBattlePetFitsArea(e *entity, area *data.EncountArea) bool {
	if !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return true
	}
	return w.residentPetFitsArea(e, w.petAt(e, e.pets.Battle), area)
}

func (w *World) residentTrainingAreaFitsStandard(e *entity, area *data.EncountArea) bool {
	return w.residentTrainingAreaFitsWithin(e, area, 12, 50)
}

func (w *World) residentTrainingAreaFitsWithin(e *entity, area *data.EncountArea, maxGap, minPercent int) bool {
	return w.residentTrainingAreaFitsWithExperience(e, area, maxGap, minPercent, 1)
}

func (w *World) residentTrainingAreaFitsWithExperience(e *entity, area *data.EncountArea, maxGap, minPercent, minEarned int) bool {
	if area == nil || area.ProbMax <= 0 {
		return false
	}
	if e.char.Level >= MaxLevel {
		return true // Level-capped residents may still train their pets.
	}
	return w.trainingYieldAtLevel(e, area, e.char.Level, maxGap, minPercent, minEarned)
}

// The lowest trainee has its own KillExp curve, even with a capped owner.
func (w *World) trainingYieldAtLevel(e *entity, area *data.EncountArea, trainee, maxGap, minPercent, minEarned int) bool {
	if area == nil || area.ProbMax <= 0 {
		return false
	}
	bd := w.game.Battle
	maxEnemyLevel := e.char.Level + 18
	minRaw := 2
	if residentIsNewcomer(e) {
		maxEnemyLevel, minRaw = e.char.Level+3, 1
	}
	groups, goodGroups := 0, 0
	for i, gid := range area.Groups {
		group := bd.Groups[gid]
		weight := area.GroupProbs[i]
		if group == nil || weight <= 0 || group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) ||
			group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		total, good := 0, 0
		for j, id := range group.Enemies {
			enemy := bd.Enemies[id]
			weight := group.Probs[j]
			if enemy == nil || weight <= 0 {
				continue
			}
			total += weight
			// Use the usual level in the group, not its strongest possible roll.
			level := (enemy.LvMin + enemy.LvMax) / 2
			template := bd.Temps[enemy.TempNo]
			if template == nil {
				continue
			}
			raw := data.EnemyExp(enemy, template, level)
			// KillExp floors the award at one. A one-XP opponent
			// must not pass the percentage test simply by hitting that floor.
			earned := battle.KillExp(raw, trainee, level)
			if raw >= minRaw && earned >= minEarned && level <= maxEnemyLevel && trainee <= level+maxGap &&
				earned*100 >= raw*minPercent {
				good += weight
			}
		}
		if total > 0 {
			groups += weight
			if good*2 >= total {
				goodGroups += weight
			}
		}
	}
	return groups > 0 && goodGroups*2 >= groups
}

type residentTrainingDestination struct {
	name         string
	level, floor int
	anchor       aiWaypoint
	script       *activities.NativeRoute
	craft        *assistCraftRecipe
	campaign     bool
	goals        *trainingGoals
	petPair      bool
	trio         bool
	stage        int
	verifiedWalk bool
	program      *activities.Script // an imported program with a contract (assist_script2.go)
}

func (w *World) takeResidentTrainingTransport(e *entity, route *residentDungeonRoute) bool {
	npc := w.fishingTrainingTransport()
	if npc == nil || e.isFollower() || route.floor == 31401 && !w.residentReadyForSea(e) {
		return false
	}
	for _, stop := range trainingTransportStops {
		if stop.floor != route.floor || stop.x != route.hunt.x || stop.y != route.hunt.y {
			continue
		}
		stop, available := w.trainingTransportLanding(stop)
		if !available || w.trainingTransportTeamBlock(e, stop) != "" || !w.residentTrainingSpotAllowed(e, w.trainingTransportArea(stop)) ||
			w.residentTrainingTransportBlocked(e, stop) {
			continue
		}
		return w.stepResidentTrainingTransport(e, npc, stop)
	}
	return false
}

func (w *World) residentTrainingTransportBlocked(e *entity, stop trainingTransportStop) bool {
	return w.residentWaterTransportBlocked(e, stop) || w.residentTrainingRideBlocked(e, stop)
}

func (w *World) stepResidentTrainingTransport(e, npc *entity, stop trainingTransportStop) bool {
	if w.residentWaterTransportBlocked(e, stop) {
		w.bumpSpotDiag("water_hold:transport")
		return false
	}
	if w.residentTrainingRideBlocked(e, stop) {
		return false
	}
	if trainingTransportNearby(e, npc) {
		if !w.takeTrainingTransport(e, npc, stop) {
			return false
		}
		w.noteResidentTrainingRide(e, stop)
		e.aiActor.goal = "搭乘练级传送前往" + stop.name
		w.recordResidentTravel(e, e.aiActor.goal)
		return true
	}
	goal := aiWaypoint{x: npc.x, y: npc.y, radius: 2}
	if len(w.searchAIResidentPath(e, e.x, e.y, goal, 60)) == 0 {
		return false
	}
	e.aiActor.goal = "前往渔村练级传送员"
	w.walkAIResident(e, goal)
	return true
}

func (w *World) takeResidentNativeTrainingTransport(e *entity) bool {
	npc := w.fishingTrainingTransport()
	if npc == nil || !w.residentTrainingTransportReady(e) {
		return false
	}
	var best *activities.NativeRoute
	var destination trainingTransportStop
	var direct bool
	bestUtility := -100.0
	for _, candidate := range residentTrainingDestinations {
		route := candidate.script
		if route == nil {
			if !residentKutaiTrainingFloor(candidate.floor) || candidate.level > e.char.Level {
				continue
			}
			area := w.game.Battle.AreaAt(candidate.floor, candidate.anchor.x, candidate.anchor.y)
			if !w.residentTrainingAreaFits(e, area) || !w.residentTrainingSpotAllowed(e, area) {
				continue
			}
			utility := 1 + float64(candidate.level)/60
			sample := e.aiActor.resident.training.known[area.Index]
			if w.now().Before(sample.Until) && abs(sample.Level-e.char.Level) < 3 && sample.Team == (e.party != nil) {
				utility = min(6, max(-5, sample.locationScore(w.residentIdleSpeed(w.now()))))
			}
			if utility <= bestUtility {
				continue
			}
			for _, stop := range trainingTransportStops {
				if stop.floor != candidate.floor || stop.encounter != area.Index {
					continue
				}
				landing, available := w.trainingTransportLanding(stop)
				if available && w.trainingTransportTeamBlock(e, landing) == "" &&
					w.residentTrainingSpotAllowed(e, w.trainingTransportArea(landing)) && !w.residentTrainingTransportBlocked(e, landing) {
					best, destination, direct, bestUtility = nil, landing, true, utility
					break
				}
			}
			continue
		}
		if route.Approach == "" && route.Destination.Floor != 10006 || route.Level > e.char.Level ||
			route.RequiredEvent != 0 && !e.eventDone(route.RequiredEvent) ||
			w.freeBagSlots(e) < route.MinFreeBag || residentRouteNeedsPet(route) && w.residentRoutePetSlot(e, route) < 0 {
			continue
		}
		utility, ok := w.residentNativeRouteUtility(e, candidate)
		if !ok || utility <= bestUtility {
			continue
		}
		for _, stop := range trainingTransportStops {
			if stop.floor != candidate.floor || stop.encounter != route.Destination.Encounter {
				continue
			}
			landing, available := w.trainingTransportLanding(stop)
			if available && w.trainingTransportTeamBlock(e, landing) == "" &&
				w.residentTrainingSpotAllowed(e, w.trainingTransportArea(landing)) && !w.residentTrainingTransportBlocked(e, landing) {
				best, destination, direct, bestUtility = route, landing, false, utility
				break
			}
		}
	}
	if (!direct && best == nil) || !w.stepResidentTrainingTransport(e, npc, destination) {
		return false
	}
	if e.floor == destination.floor {
		r := e.aiActor.resident
		r.training.gateLayover = false
		r.returning = false
		r.training.replacementFloor = destination.floor
		r.training.replacement = aiWaypoint{x: destination.x, y: destination.y}
		r.stall = residentStall{}
		if best != nil {
			if residentRouteNeedsPet(best) {
				w.equipResidentRoutePet(e, best)
			}
			w.startResidentNativeRoute(e, best, -1)
			w.saveAIActor(e)
		}
	}
	return true
}

func (w *World) residentTrainingTransportReady(e *entity) bool {
	if w.deferTrainingForMM(e) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	return (e.char.HP < 0 || e.char.HP*5 >= hp*4) && !residentHasFreight(e) &&
		!w.hasItemWhere(e, func(item *data.ItemDef) bool { return item.DropAtLogout || item.Type == data.ItemWares })
}

func (w *World) residentTrainingTransportFallback(e *entity) (trainingTransportStop, bool) {
	r := e.aiActor.resident
	home := w.elderPos(e)
	if home.Floor != r.circuit.homeFloor && home.Floor != r.circuit.villageFloor {
		return trainingTransportStop{}, false
	}
	return w.residentBestTransportLanding(e)
}

// residentBestTransportLanding is the training transport stop with the best
// expected yield for this resident: its own recent measurement first, then
// other residents' reports, then the native estimate (residentAreaGain).
// Equal yields keep the higher stop.
func (w *World) residentBestTransportLanding(e *entity) (trainingTransportStop, bool) {
	var best trainingTransportStop
	found, bestRate := false, 0.0
	for i := len(trainingTransportStops) - 1; i >= 0; i-- {
		landing, ok := w.residentTrainingFallbackLanding(e, trainingTransportStops[i])
		if !ok {
			continue
		}
		rate := 0.0
		if area := w.trainingTransportArea(landing); area != nil && w.game.Battle != nil {
			rate, _, _ = w.residentAreaGain(e, area)
		}
		if !found || rate > bestRate {
			best, bestRate, found = landing, rate, true
		}
	}
	return best, found
}

func (w *World) residentTrainingFallbackLanding(e *entity, stop trainingTransportStop) (trainingTransportStop, bool) {
	landing, ok := w.residentEligibleTrainingLanding(e, stop)
	if !ok || w.residentTrainingTransportBlocked(e, landing) {
		return trainingTransportStop{}, false
	}
	area := w.trainingTransportArea(landing)
	return landing, w.residentTrainingAreaFits(e, area) && w.residentTrainingSpotAllowed(e, area)
}

func (w *World) residentEligibleTrainingLanding(e *entity, stop trainingTransportStop) (trainingTransportStop, bool) {
	if stop.level > e.char.Level || noWarpFloors[stop.floor] || stop.floor == 31401 && !w.residentReadyForSea(e) {
		return trainingTransportStop{}, false
	}
	for _, destination := range residentTrainingDestinations {
		route := destination.script
		if route == nil || route.Destination.Floor != stop.floor || route.Destination.Encounter != stop.encounter {
			continue
		}
		if e.char.Level < route.Level || route.RequiredEvent != 0 && !e.eventDone(route.RequiredEvent) ||
			w.freeBagSlots(e) < route.MinFreeBag ||
			residentRouteNeedsPet(route) && !w.residentRoutePetReady(e, route, e.pets.Battle) {
			return trainingTransportStop{}, false
		}
		break
	}
	if route := residentDungeonAt(stop.floor); route != nil && w.residentDungeonDanger(e, route) {
		return trainingTransportStop{}, false
	}
	landing, available := w.trainingTransportLanding(stop)
	return landing, available && w.trainingTransportTeamBlock(e, landing) == ""
}

func (w *World) stepResidentGateTransport(e *entity, npc *entity) bool {
	r := e.aiActor.resident
	t := &r.training
	var stop trainingTransportStop
	var ok bool
	if t.abuTrial != nil {
		stop, ok = w.residentAbuTrialLanding(e, t.gateTransport, t.abuTrial)
	} else if w.residentTrainingTransportReady(e) {
		stop, ok = w.residentTrainingFallbackLanding(e, t.gateTransport)
	}
	if npc == nil || !ok || !w.stepResidentTrainingTransport(e, npc, stop) {
		t.gateTransport = trainingTransportStop{}
		t.abuTrial = nil
		return false
	}
	w.releaseIdleForage(e, w.now())
	if e.floor == stop.floor {
		t.gateTransport = trainingTransportStop{}
		t.gateLayover = false
		if t.abuTrial != nil {
			t.abuTrial.anchor = aiWaypoint{x: stop.x, y: stop.y}
			w.recordAIProfile(e.aiActor, "阿布六楼短试练", "常规路线已复查，开始最多三场原生遇敌")
		} else {
			t.replacementFloor, t.replacement = e.floor, aiWaypoint{x: stop.x, y: stop.y}
		}
		r.stall = residentStall{}
	}
	return true
}

func residentKutaiTrainingFloor(floor int) bool {
	return floor == 60049 || floor == 60050 || floor == 60051
}

var residentTrainingDestinations = func() []residentTrainingDestination {
	destinations := []residentTrainingDestination{
		{name: "柯奥山小洞窟", level: 12, floor: 11001, anchor: aiWaypoint{x: 20, y: 38, radius: 2}},
		{name: "阿布洞窟一楼", level: 21, floor: 10001, anchor: aiWaypoint{x: 34, y: 17, radius: 2}},
		{name: "奇努伊海底通路（海主人）", level: 36, floor: 31401, anchor: aiWaypoint{x: 48, y: 31, radius: 2}},
		{name: "波拉岛普通区", level: 80, floor: 500, anchor: aiWaypoint{x: 400, y: 400, radius: 2}},
		{name: "波拉岛涛石水雷区", level: 109, floor: 500, anchor: aiWaypoint{x: 218, y: 320, radius: 2}},
		{name: "库塔伊洞窟一楼", level: 120, floor: 60049, anchor: aiWaypoint{x: 35, y: 36, radius: 2}},
		{name: "库塔伊洞窟二楼雷龙区", level: 126, floor: 60050, anchor: aiWaypoint{x: 35, y: 36, radius: 2}},
		{name: "库塔伊洞窟三楼雷龙区", level: 131, floor: 60051, anchor: aiWaypoint{x: 35, y: 36, radius: 2}},
	}
	routes, err := activities.NativeRoutes()
	if err != nil {
		panic(err)
	}
	for i := range routes {
		script := &routes[i]
		at := script.Destination.At
		destinations = append(destinations, residentTrainingDestination{
			name: script.Title, level: script.Level, floor: script.Destination.Floor,
			anchor: aiWaypoint{x: at[0], y: at[1]}, script: script,
		})
	}
	slices.SortStableFunc(destinations, func(a, b residentTrainingDestination) int {
		return cmp.Compare(a.level, b.level)
	})
	return destinations
}()

func (w *World) residentTrainingSpotSafe(e *entity, area *data.EncountArea) bool {
	if area == nil {
		return false
	}
	sample := e.aiActor.resident.training.known[area.Index]
	if w.residentDownBlocked(e, area.Index) ||
		w.residentTrainingAreaDanger(e, area, sample) || w.residentSharedTrainingDanger(e, area.Index) ||
		sample.Avoid && sample.Team == (e.party != nil) &&
			abs(sample.Level-e.char.Level) < 3 && w.now().Before(sample.Until) {
		return false
	}
	return true
}

func (w *World) residentTrainingSpotAllowed(e *entity, area *data.EncountArea) bool {
	if !w.residentTrainingSpotSafe(e, area) {
		return false
	}
	sample := e.aiActor.resident.training.known[area.Index]
	if w.residentTrainingAreaFits(e, area) {
		return true
	}
	if area.Floor == 31401 && area.Index == 337 && e.char.Level >= 52 &&
		w.residentReadyForSea(e) && w.residentTrainingAreaFitsWithin(e, area, 16, 30) {
		// Sea masters still give useful reduced XP for a few levels
		// after Abu is exhausted, before a longer expedition is viable.
		// Losses and the observed low-yield checks above still rule out retries.
		return true
	}
	// A recent personal result can keep a borderline spot usable, such as
	// Abu B6 before the resident is ready to fight sea masters.
	if area.Floor == 10006 && sample.Floor == area.Floor {
		if proof := sample.abuSoloProof(); proof != nil && abs(proof.Level-e.char.Level) < 3 &&
			w.now().Before(proof.At.Add(6*time.Hour)) && w.residentTrainingAreaFitsWithin(e, area, 18, 15) {
			return true
		}
	}
	if w.residentAbuFallbackAllowed(e, area, sample) {
		return true
	}
	if sample.Spot == nil || sample.Spot.PartySize != 1 || sample.Floor != area.Floor ||
		abs(sample.Level-e.char.Level) >= 3 || sample.Score <= 0 {
		return false
	}
	earned := sample.rateOneXP(sample.Spot.XPPerMinute * sample.Minutes)
	return earned >= residentSoloRouteProofXP && w.now().Before(sample.MeasuredAt.Add(2*time.Hour)) &&
		w.residentTrainingAreaFitsWithin(e, area, 14, 40)
}

// Retry Abu when the next route is too dangerous. The usual training
// window still measures combat XP and rejects consistently weak returns.
func (w *World) residentAbuFallbackAllowed(e *entity, area *data.EncountArea, sample residentTrainingSample) bool {
	if area.Floor != 10006 || e.char.Level < 40 ||
		sample.Avoid &&
			abs(sample.Level-e.char.Level) < 3 && w.now().Before(sample.MeasuredAt.Add(time.Hour)) {
		return false
	}
	sea := &residentDungeons[2]
	if slot := w.residentSeaPetSlot(e); slot >= 0 && w.residentReadyForSea(e) {
		seaArea := w.game.Battle.AreaAt(sea.floor, sea.hunt.x, sea.hunt.y)
		if w.residentTrainingSpotAllowed(residentWithBattlePet(e, slot), seaArea) {
			return false
		}
	}
	if w.residentTrainingAreaFitsWithin(e, area, 18, 15) {
		return true
	}
	// Native XP starts to fall sharply here. An already measured solo route
	// can bridge the last levels before the resident is ready for the next
	// expedition, provided the typical fights still earn more than one XP.
	proof := sample.abuSoloProof()
	return proof != nil && abs(proof.Level-e.char.Level) <= 4 &&
		w.now().Before(proof.At.Add(6*time.Hour)) && w.residentTrainingAreaFitsWithin(e, area, 19, 6)
}

func (w *World) residentRecentTrainingDanger(e *entity, sample residentTrainingSample) bool {
	if previous := sample.UnsafeLoadout; previous != nil {
		return !w.residentTrainingLoadout(e).improvesOn(*previous) &&
			!w.residentTrainingHasSupport(e, *previous)
	}
	if !w.now().Before(sample.UnsafeUntil) || e.char.Level >= sample.UnsafeLevel+3 {
		return false
	}
	return residentTrainingPartySize(e) <= sample.UnsafeParty
}

// residentDangerReportLifetime is how long a danger report tagged with the
// losing loadout closes a lower-level spot on its own (#633). Such a report
// used to close the spot until the loadout improved by an eighth in some
// stat. In the live save of 12-11 every unreborn Lv.50-70 resident carried
// such reports (632 still closing spots, median age about 60 hours) while
// its strength had mostly fallen since the loss (median 0.73 of the losing
// loadout), so the reports never lifted. They closed the transport stops and
// the lower-tier spots of that level band, and with the village fields
// giving almost no experience, the residents waited in the village. Only 5
// of 57 had any spot left; without reports older than six hours, 21 did.
const residentDangerReportLifetime = 6 * time.Hour

// residentStaleDangerReport reports a loadout-tagged danger report that no
// longer closes this area by itself: it is at least residentDangerReportLifetime
// old, the area's usual monsters are not above the character's level (an
// even or lower-tier spot, the fallback the owner asked for in #633: any
// steady experience is fine), and a battle pet in the slot is loyal enough
// to obey. A spot with stronger monsters keeps the loadout rule. A new loss
// writes a fresh report, so a spot is risked again at most once per
// lifetime; the character and pet down blocks and shared losses still apply.
//
// A fresh loss anywhere on the same floor keeps the floor's old reports in
// force: after a withdrawal the resident looks for a nearby area on the same
// floor, whose neighbours are usually as strong. In the first #633 replay a
// resident lost at one Ruri Cave area and then walked into the next one
// whose old report had lifted, 31 downs in an hour (#523 replay 9 saw the
// same pattern). An area clearly weaker than the one just lost at stays
// open (residentFreshLossNear): retreating to lower monsters on the same
// floor is the lower spot the owner asked for (#633).
func (w *World) residentStaleDangerReport(e *entity, area *data.EncountArea, sample residentTrainingSample) bool {
	if area == nil || sample.UnsafeLoadout == nil || sample.UnsafeUntil.IsZero() ||
		w.now().Sub(sample.UnsafeUntil) < residentDangerReportLifetime || w.game.Battle == nil ||
		w.residentFreshLossNear(e, area) {
		return false
	}
	if pet := w.petAt(e, e.pets.Battle); pet != nil && w.petLoyalty(e, pet) < residentSafeBattleLoyalty {
		return false
	}
	monster := w.residentAreaMonsterLevel(e, area)
	return monster > 0 && monster <= e.char.Level
}

// residentFreshLossWeakerMargin is how many levels below the monsters of a
// freshly lost area another area of the same floor must be to stay open.
const residentFreshLossWeakerMargin = 5

// residentFreshLossNear reports a loadout-tagged danger report younger than
// residentDangerReportLifetime at this area, at another area of its floor or
// at the floor's dungeon entrance, or an own character or battle-pet down on
// the floor within that lifetime. A fresh loss at another area of the floor
// keeps this one closed unless its usual
// monsters are at least residentFreshLossWeakerMargin levels weaker than
// there. A loss without a known area (a dungeon entrance report, an own down
// on the floor) still closes the whole floor.
func (w *World) residentFreshLossNear(e *entity, area *data.EncountArea) bool {
	if w.residentFreshOwnDownOnFloor(e, area.Floor) {
		return true
	}
	now, monster := w.now(), w.residentAreaMonsterLevel(e, area)
	for index, sample := range e.aiActor.resident.training.known {
		if sample.UnsafeLoadout == nil || sample.UnsafeUntil.IsZero() ||
			now.Sub(sample.UnsafeUntil) >= residentDangerReportLifetime {
			continue
		}
		var lost *data.EncountArea
		if index > 0 {
			lost = w.residentEncounterArea(index)
		}
		if index != -area.Floor && sample.Floor != area.Floor && (lost == nil || lost.Floor != area.Floor) {
			continue
		}
		if lost == nil || index == area.Index || monster <= 0 ||
			monster+residentFreshLossWeakerMargin > w.residentAreaMonsterLevel(e, lost) {
			return true
		}
	}
	return false
}

// residentTrainingAreaDanger is residentRecentTrainingDanger for a known
// area, with stale reports at lower-level spots lifted (#633). A party's
// support does not lift a report on a floor where this resident itself just
// went down: in the #633 replay a resident whose pet and character had gone
// down at the Namida undersea joined a party, went back to the same floor
// and went down twice more.
func (w *World) residentTrainingAreaDanger(e *entity, area *data.EncountArea, sample residentTrainingSample) bool {
	if w.residentRecentTrainingDanger(e, sample) {
		return !w.residentStaleDangerReport(e, area, sample)
	}
	previous := sample.UnsafeLoadout
	return area != nil && previous != nil && e.party != nil &&
		!w.residentTrainingLoadout(e).improvesOn(*previous) && w.residentFreshOwnDownOnFloor(e, area.Floor)
}

func (w *World) monitorResidentTraining(e *entity, area *data.EncountArea, anchor aiWaypoint) (aiWaypoint, bool) {
	trial := &e.aiActor.resident.training
	if !w.residentTrainingSpotAllowed(e, area) {
		return anchor, false
	}
	if trial.assigned && (trial.floor != e.floor || trial.area != area.Index) {
		w.pauseResidentTraining(e)
		trial.assigned = false
	}
	goal := w.residentTrainingGoal(e, anchor)
	return goal, w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(e.floor, goal.x, goal.y))
}

func (w *World) walkResidentTrainingApproach(e *entity, goal aiWaypoint) {
	markResidentActivity(e, activityTrainingTravel)
	floor, before := e.floor, e.fight
	w.walkAIResident(e, goal)
	// Carry intent only into a fight started by this step, even before
	// the next tick assigns the destination as the active training spot.
	if before == nil && e.fight != nil && e.floor == floor {
		e.fight.trainingApproach = w.game.Battle.AreaAt(floor, goal.x, goal.y)
	}
}

// Deliberate grinding respects monster suitability. Native battles along
// routes and actions with a separate objective (quests, capturing, pet practice)
// still use the regular world rules.
func (w *World) grindAIResident(e *entity, anchor aiWaypoint) bool {
	trial := &e.aiActor.resident.training
	bd := w.game.Battle
	if w.Rules.EncounterRate <= 0 || e.isFollower() || bd == nil {
		return false
	}
	if trial.assigned && (trial.floor != e.floor || max(abs(e.x-trial.anchor.x), abs(e.y-trial.anchor.y)) > 85) {
		w.pauseResidentTraining(e)
		trial.assigned = false
	}
	if trial.assigned && trial.floor == e.floor {
		anchor = trial.anchor
	}
	if trial.replacementFloor == e.floor {
		anchor = trial.replacement
	}
	area := bd.AreaAt(e.floor, anchor.x, anchor.y)
	if !w.residentTrainingSpotAllowed(e, area) {
		return w.seekResidentTraining(e)
	}
	if bd.AreaAt(e.floor, e.x, e.y) != area {
		w.pauseResidentTraining(e)
		anchor.radius = 0
		e.aiActor.goal = fmt.Sprintf("前往练级点 (%d,%d)", anchor.x, anchor.y)
		w.walkResidentTrainingApproach(e, anchor)
		return true
	}
	trial.replacementFloor = 0
	goal, allowed := w.monitorResidentTraining(e, area, anchor)
	if !allowed {
		return w.seekResidentTraining(e)
	}
	if bd.AreaAt(e.floor, e.x, e.y) != bd.AreaAt(e.floor, goal.x, goal.y) {
		if !trial.start.IsZero() {
			w.bumpSpotDiag("reset:outside_goal_area")
		}
		trial.start = time.Time{}
		goal.radius = 0
		e.aiActor.goal = fmt.Sprintf("前往练级点 (%d,%d)", goal.x, goal.y)
		w.walkResidentTrainingApproach(e, goal)
		return true
	}
	e.aiActor.goal = "train"
	markResidentActivity(e, activityTraining)
	w.residentTrain(e, goal)
	return true
}

func (w *World) seekResidentTraining(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	t := &r.training
	w.pauseResidentTraining(e)
	t.assigned, t.replacementFloor = false, 0
	if now.Before(t.nextAdvice) {
		if t.lastAdvice != "" {
			e.aiActor.goal = t.lastAdvice
		} else {
			e.aiActor.goal = "正在换练级点"
		}
		e.aiActor.nextStep = t.nextAdvice
		return true
	}
	t.nextAdvice = now.Add(20 * time.Second)
	var suggested, nearby residentTrainingDestination
	var routeChecks []residentStallAttempt
	preferred, canTravel := w.inspectResidentNativeTraining(e, &routeChecks)
	for _, d := range residentTrainingDestinations {
		d.anchor.radius = 0
		if e.char.Level < d.level || d.floor == 31401 && e.floor != 31401 && !w.residentReadyForSea(e) ||
			d.name == "波拉岛涛石水雷区" && !w.hasItem(e, 18557) {
			continue
		}
		if d.script != nil && d.script.RequiredEvent != 0 && !e.eventDone(d.script.RequiredEvent) {
			continue
		}
		probe := e
		if d.floor == 31401 {
			if slot := w.residentSeaPetSlot(e); slot >= 0 {
				probe = residentWithBattlePet(e, slot)
			}
		}
		anchor, ok := w.residentTrainingAnchor(probe, d)
		if !ok {
			continue
		}
		d.anchor = anchor
		local := d.floor == e.floor && d.anchor.x == e.x && d.anchor.y == e.y
		if d.floor == e.floor && !local {
			path := w.searchAIResidentPath(e, e.x, e.y, d.anchor, 85)
			if w.residentPathCrossesDownBlock(e, e.x, e.y, path) {
				continue
			}
			local = len(path) != 0
		}
		if !local && d.script != nil && (!canTravel || preferred.script != d.script) {
			continue
		}
		suggested = d
		if local {
			nearby = d
		}
	}
	if nearby.floor == 0 {
		if anchor, ok := w.residentNearbyTrainingAnchor(e); ok {
			nearby = residentTrainingDestination{name: w.game.Floors[e.floor].Name + "的适级遇敌区", floor: e.floor, anchor: anchor}
		}
	}
	if e.floor == fishingOutskirts && nearby.floor == 0 {
		for _, clue := range residentPracticeSpots {
			d := residentTrainingDestination{name: clue.name, level: clue.level, floor: e.floor, anchor: aiWaypoint{x: clue.x, y: clue.y}}
			if e.char.Level >= d.level && w.aiWalkable(d.floor, d.anchor.x, d.anchor.y) &&
				w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y)) &&
				w.residentPathReaches(e, d.anchor, 85) {
				nearby = d
			}
		}
	}
	// Check farther along the same map once per stalled episode. This keeps
	// the native encounter and safety checks while trying a different path.
	var wider residentStallAttempt
	if nearby.floor == 0 && !canTravel && !r.returning && !r.stall.ongoing(e, now) {
		if anchor, ok := w.residentWiderTrainingAnchor(e, 140); ok {
			nearby = residentTrainingDestination{name: w.game.Floors[e.floor].Name + "较远的适级遇敌区", floor: e.floor, anchor: anchor}
		} else {
			wider = residentStallAttempt{Direction: "扩大同图搜索", Result: "140 步内仍找不到可达且符合战力与经验要求的遇敌点"}
		}
	}
	if nearby.floor == 0 && !canTravel && (w.startResidentFordePractice(e) || w.startResidentJiajiaCrystalRetreat(e)) {
		return true
	}
	if nearby.floor == 0 {
		firstMiss := e.floor != t.noPracticeFloor || !now.Before(t.noPracticeUntil) || max(abs(e.x-t.noPracticeAt.x), abs(e.y-t.noPracticeAt.y)) >= 12
		t.noPracticeFloor, t.noPracticeAt = e.floor, aiWaypoint{x: e.x, y: e.y}
		t.noPracticeUntil = now.Add(2 * time.Minute)
		// After a failed search for character XP, price the local pet activity
		// once before spending another flight. Respect the next winning bid.
		if firstMiss && !canTravel && (e.floor == 5542 || e.floor == 5540) && (r.intent.Goal == "explore" || r.intent.Goal == "train") && w.freeBagSlots(e) > 0 && w.residentRecoverySlotFor(e, true, false, 1) >= 0 {
			if slot := w.residentPetPracticeOffer(e); slot >= 0 && poruPracticeStage(e, e.pets.Pets[slot]) && !w.residentWorkBlocked(e, residentBid{Goal: "pet"}) {
				r.intent.Until, r.nextIntent = now, now
				return true
			}
		}
		if e.char.Gold < w.residentCashReserve(e)+r.credit.Principal && w.forageResidentMeat(e) {
			return true
		}
	} else {
		t.noPracticeUntil = time.Time{}
		r.stall = residentStall{}
	}
	if nearby.floor == 0 && !canTravel && e.floor == fishingOutskirts && !r.returning &&
		e.party == nil && !residentHasFreight(e) && w.startResidentSupportAssembly(e, e) {
		r.stall = residentStall{}
		return true
	}
	if nearby.floor != 0 {
		t.replacement, t.replacementFloor = nearby.anchor, nearby.floor
		e.aiActor.goal = "换点练级 · " + nearby.name
		w.recordAIProfile(e.aiActor, "换练级点", fmt.Sprintf("去%s (%d,%d) 练级", nearby.name, nearby.anchor.x, nearby.anchor.y))
		w.walkResidentTrainingApproach(e, nearby.anchor)
	} else if suggested.floor != 0 {
		e.aiActor.goal = fmt.Sprintf("建议去%s (%d,%d)", suggested.name, suggested.anchor.x, suggested.anchor.y)
		if !canTravel && suggested.floor != e.floor {
			e.aiActor.goal = "尚未找到可行路线 · " + e.aiActor.goal
		}
		if e.aiActor.goal != t.lastAdvice {
			t.lastAdvice = e.aiActor.goal
			w.recordAIProfile(e.aiActor, "练级建议", fmt.Sprintf("Lv.%d · %s", e.char.Level, e.aiActor.goal))
		}
		if residentDungeonAt(e.floor) != nil && suggested.floor != e.floor {
			r.returning = true
		}
	} else {
		t.lastAdvice = "附近暂无适级练级点"
		e.aiActor.goal = t.lastAdvice
		sea := &residentDungeons[2]
		if e.party == nil && !canTravel && e.floor == sea.floor &&
			w.walkPublicResidentExit(e, sea.exit, "海洞没有合适的练级点，沿原生出口撤离") {
			r.returning = true
			r.stall = residentStall{}
			w.recordAIProfile(e.aiActor, "换练级点", "奇努伊海洞没有适级路线，步行撤回萨伊那斯重新安排")
			w.saveAIActor(e)
			return true
		}
		if e.party == nil && residentDungeonAt(e.floor) == &residentDungeons[1] {
			// Neither the character nor its pet has a viable practice route.
			// A quest item may prevent recall, but the stairs remain usable.
			r.returning = true
			w.recordAIProfile(e.aiActor, "补给", "阿布没有合适的经验，沿原生出口重新选路线")
		}
	}
	if nearby.floor == 0 && !r.returning {
		// A distant training suggestion is not a route. Let the same
		// village supply and recheck flow run with or without that hint.
		door := r.circuit.returnVillage[r.doorOffset]
		if e.floor == fishingOutskirts && e.char.Level >= 20 && e.party == nil &&
			!canTravel && !residentHasFreight(e) &&
			max(abs(e.x-door.x), abs(e.y-door.y)) <= residentTrainingGateReturnSteps {
			t.gateLayover = true
			if w.stepResidentGateLayover(e) {
				r.stall = residentStall{}
				return true
			}
		}
		if !canTravel {
			w.noteResidentStall(e, residentTrainingRouteStall,
				append([]residentStallAttempt{
					{Direction: "就近找练级点", Result: "以 85 步为上限，未找到同时通过可达、经验和安全检查的点"},
					wider,
				}, routeChecks...)...)
		}
		e.aiActor.nextStep = t.nextAdvice
		if e.party != nil && residentOwnTeam(e) {
			w.leaveParty(e, true)
			r.residentTeamUntil, r.residentTeamTravelUntil = time.Time{}, time.Time{}
			w.recordAIProfile(e.aiActor, "散队", "附近没有可达的适级练级点，先各自补给")
			w.saveAIActor(e)
			return true
		}
		if e.floor == fishingOutskirts {
			if !canTravel && w.walkResidentFishingRetreat(e) {
				r.returning = true
				r.stall = residentStall{}
				w.saveAIActor(e)
				return true
			}
			door := r.circuit.returnVillage[r.doorOffset]
			if max(abs(e.x-door.x), abs(e.y-door.y)) > 85 && !now.Before(r.nextTravel) {
				r.nextTravel = now.Add(12 * time.Minute)
				w.resetResidentAtRecordPoint(e, "远离村口且没有可达的适级练级区，返回记录点")
			}
		} else {
			w.returnResidentForTraining(e)
		}
	}
	w.saveAIActor(e)
	return true
}

// Village gate hysteresis (#647). The layover walks a resident back into the
// village when the map outside has nothing for it; the first recheck comes
// after residentGateRecheck. A return within residentGateBounceWindow after
// the previous wait ended is a bounce: the resident was sent out again,
// found nothing again and came back. Each bounce doubles the wait, up to
// 45s<<4 = 12 minutes, and holds the resident inside for that time, unless
// its own state changes (residentGateState).
const (
	residentGateRecheck        = 45 * time.Second
	residentGateBounceWindow   = 5 * time.Minute
	residentGateBounceMaxShift = 4
)

// residentGateState is what can change the outcome of the next route check
// without a trip outside.
type residentGateState struct {
	level, trans, battle, petLevel, petLimit int
	events, active                           string
}

func residentGateStateOf(e *entity) residentGateState {
	s := residentGateState{level: e.char.Level, trans: e.char.Trans, battle: e.pets.Battle, events: e.char.EndEvents, active: e.char.NowEvents}
	if e.pets.Battle >= 0 && e.pets.Battle < len(e.pets.Pets) {
		if pet := e.pets.Pets[e.pets.Battle]; pet != nil {
			s.petLevel, s.petLimit = pet.Level, pet.LimitLevel
		}
	}
	return s
}

// noteResidentGateReturn runs when the layover brings the resident inside.
func (t *residentTrainingTrial) noteResidentGateReturn(e *entity, now time.Time) {
	previousEnd := t.gateEnteredAt.Add(residentGateRecheck << t.gateBounces)
	if !now.Before(t.gateRecheck) {
		t.gateScriptID = ""
	}
	if !t.gateEnteredAt.IsZero() && now.Sub(previousEnd) < residentGateBounceWindow {
		t.gateBounces = min(t.gateBounces+1, residentGateBounceMaxShift)
	} else {
		t.gateBounces = 0
	}
	if state := residentGateStateOf(e); state != t.gateHoldState {
		// The trip out changed something, quest flags included: it was
		// not a bounce off an empty map.
		t.gateBounces, t.gateScriptID = 0, ""
	}
	t.gateEnteredAt = now
	t.gateRecheck = now.Add(residentGateRecheck << t.gateBounces)
	t.gateHoldState = residentGateStateOf(e)
}

// residentGateHeld reports a resident that bounced through the village gate
// and must wait inside until the recheck, or until its state changes.
func (w *World) residentGateHeld(e *entity) bool {
	r := e.aiActor.resident
	t, now := &r.training, w.now()
	if t.gateBounces == 0 || r.circuit.villageFloor != fishingVillage {
		return false
	}
	if !now.Before(t.gateRecheck) {
		t.gateScriptID = ""
		return false
	}
	if e.floor != fishingVillage {
		return false
	}
	if r.returning || e.party != nil || r.trainingRoute != nil || r.nativeRouteID != "" ||
		residentHasFreight(e) || residentGateStateOf(e) != t.gateHoldState {
		t.gateBounces, t.gateRecheck, t.gateScriptID = 0, time.Time{}, ""
		return false
	}
	// A restarted entry can repeat the same trip, but a different quest
	// must remain free to use the village during the hold.
	if r.script != nil && r.script.resumed == nil && !r.script.crossedHeldGate && t.gateScriptID != "" && r.script.entryID == t.gateScriptID {
		r.script.gateRetryPaused = true
		w.finishResidentScript(e, "出村后没有任务进展，村口等待结束前先暂停", false)
	}
	// An active script, a committed pet practice, or an accepted capture
	// commission whose meadow offers the target runs through the hold, so
	// the quest, practice or commission keeps moving, but does not end it:
	// the wait resumes when that work stops. Quest progress changes the
	// quest flags and ends the hold above.
	if r.script != nil || r.abuPracticeTarget > 0 || r.supportAssembly != nil || w.commissionHuntAdvances(e) {
		return false
	}
	return true
}

// residentGateLanding is the resident as it would stand outside the village
// gate it would leave by.
func (w *World) residentGateLanding(e *entity) (*entity, bool) {
	r := e.aiActor.resident
	exit := r.circuit.leaveVillage[r.doorOffset]
	landing, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
	if !ok || landing.ToFloor != fishingOutskirts {
		return nil, false
	}
	probe := *e
	probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
	return &probe, true
}

// residentGateRouteOpen reports a native or walking training route from
// the gate landing.
func (w *World) residentGateRouteOpen(e, probe *entity, checks *[]residentStallAttempt) bool {
	r := e.aiActor.resident
	_, native := w.inspectResidentNativeTraining(probe, checks)
	return native || !w.now().Before(r.retryTrainingRoute) && w.residentWalkingTrainingRoute(probe, false, false) != nil
}

// The next route check can precede the end of the gate hold.
func (t *residentTrainingTrial) nextGateCheck() time.Time {
	if t.gateBounces > 0 && t.gateProbe.Before(t.gateRecheck) {
		return t.gateProbe
	}
	return t.gateRecheck
}

// stepResidentGateHold keeps a held resident on the village layover (#647).
func (w *World) stepResidentGateHold(e *entity) bool {
	if !w.residentGateHeld(e) {
		return false
	}
	// Restore a roster pause before the layover can walk the resident
	// out of the checkpoint radius. Use the normal validation and retry cap.
	if w.resumeResidentScript(e) {
		return true
	}
	r := e.aiActor.resident
	if cp := r.scriptCheckpoint; cp != nil {
		// A positional checkpoint would be lost on departure. Leave the
		// probe due until the slot opens or normal validation drops it.
		if w.aiActors.activeScriptTrials >= 6 || cp.Resident == nil || cp.Resident.ActivityID == "" || e.busy() ||
			e.assistTask != nil || r.sharedAssist != nil {
			return true
		}
		// Even flag-based quests may have no step on a training map.
		// Only travel for the missing supplies of this paused quest.
		id := cp.Resident.ActivityID
		if !w.now().Before(r.nextPetQuest) &&
			!w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[id]) {
			for _, plan := range residentActivities {
				if plan.ID == id {
					w.stepResidentQuestTravel(e, plan)
					break
				}
			}
		}
		return true
	}
	r.training.gateLayover = true
	return w.stepResidentGateLayover(e)
}

// residentJunkSaleOpensRoute reports that a native training route opens for
// probe once the town trip has cleared its junk (#633): the sale frees enough
// slots and the route has no other block. It plays the trip on a copy with
// the real rules: piles a home shop buys go one at a time while the gold
// stays under the cap (residentJunkOffer), then the town drop clears the
// worthless junk no shop takes (dropResidentTownJunk). A pile no shop can buy
// under the cap stays in the bag.
func (w *World) residentJunkSaleOpensRoute(probe *entity) bool {
	sold, bag := *probe, *probe.inv
	sold.inv = &bag
	cleared := false
	for range data.ItemSlots {
		offer, _ := w.residentHomeJunkOffer(&sold)
		if offer.shop == nil {
			break
		}
		sold.inv[offer.slot] = nil
		sold.char.Gold += offer.total
		cleared = true
	}
	if free := w.freeBagSlots(&sold); free < residentTownJunkFree {
		slots := w.residentFieldJunk(&sold, true)
		for _, slot := range slots[:min(len(slots), residentTownJunkFree-free)] {
			sold.inv[slot] = nil
			cleared = true
		}
	}
	if !cleared {
		return false
	}
	_, ok := w.inspectResidentNativeTraining(&sold, nil)
	return ok
}

// Keep the supply reserve intact. Only whole piles free a slot, so
// check the same market's ordinary surplus if food cannot free one.
func (w *World) gateForageOffer(e *entity, floor int, nearby bool) (residentShopOffer, bool) {
	offer := w.residentMeatOffer(e, floor, nearby)
	if offer.shop != nil && offer.count == e.inv[offer.slot].count() && offer.total > 0 {
		return offer, false
	}
	return w.residentJunkOffer(e, floor, nearby), true
}

// Only a pinned hunt may turn back early from the field. An ordinary
// forage filler can start a partial sale at an existing village stop.
func (w *World) gateSaleDue(e *entity) bool {
	if e.aiActor.resident.gateBatch != nil {
		return w.fareBatchDue(e, w.residentFareBlock(e))
	}
	if w.freeBagSlots(e) < 2 {
		return true
	}
	r := e.aiActor.resident
	if r.gateFare != nil && r.workLedger != nil && e.char.Gold < r.gateFare.Target {
		for i := range r.workLedger.Blocked {
			if b := &r.workLedger.Blocked[i]; b.modelFare == r.gateFare && !b.modelFunded && b.NeedGold == r.gateFare.Target {
				// Once at the market, clear a town-sized batch instead of
				// walking back after each drop. Never start a trip for a
				// partial payment, or use this exception for non-food items.
				if e.floor == r.circuit.marketFloor && w.freeBagSlots(e) < residentTownJunkFree &&
					w.now().Before(r.gateForageUntil) && w.residentFareBlock(e) == b &&
					w.wholeSurplusRation(e, w.residentMeatOffer(e, e.floor, false)) {
					return true
				}
				return w.surplusCoveringFare(e, r.gateFare.Target) > 0
			}
		}
	}
	// Do not divert an ordinary field trip or an unrelated savings goal.
	if e.floor != fishingVillage && e.floor != r.circuit.marketFloor {
		return false
	}
	if r.gateFare == nil {
		if !r.training.gateLayover || e.floor != fishingVillage {
			return false
		}
	} else if !w.gateFareMatches(e, r.gateFare) {
		return false
	}
	b := w.residentFareBlock(e)
	return b != nil && (w.surplusCoveringFare(e, b.NeedGold) > 0 || w.fareBatchDue(e, b))
}

// Quote only the whole stacks needed to cover the fare, without selling them.
func (w *World) surplusCoveringFare(e *entity, target int) int {
	r := e.aiActor.resident
	offer, junk := w.gateForageOffer(e, r.circuit.marketFloor, false)
	if offer.shop == nil {
		return 0
	}
	// The seller checks supplies first, then ordinary surplus.
	// Include both in the prefilter. Only the per-slot replay
	// below can confirm the fare, even if two quotes overlap.
	gap := target - e.char.Gold
	estimate := max(offer.total, offer.batchTotal)
	if estimate < gap && !junk {
		extra := w.residentJunkOffer(e, r.circuit.marketFloor, false)
		estimate += max(extra.total, extra.batchTotal)
	}
	if estimate < gap {
		return 0
	}
	probe, bag := *e, *e.inv
	probe.inv = &bag
	for offer.shop != nil && offer.total > 0 && offer.count == bag[offer.slot].count() {
		probe.char.Gold += offer.total
		if probe.char.Gold >= target {
			return probe.char.Gold - e.char.Gold
		}
		bag[offer.slot] = nil
		offer, _ = w.gateForageOffer(&probe, r.circuit.marketFloor, false)
	}
	return 0
}

// A resident waiting for a route can also be short of the cash for a
// quest. Hunting needs two slots. Check the ordinary market's surplus
// offers on a copy first; a failed travel check alone never permits a sale.
func (w *World) gateForageMarket(e *entity) (aiWaypoint, bool) {
	r := e.aiActor.resident
	c := r.circuit
	if w.residentLedgerMode() != residentLedgerOn || c.villageFloor != fishingVillage || (e.floor != fishingVillage && e.floor != c.marketFloor) || !w.gateFareNeeded(e) || !w.gateSaleDue(e) ||
		r.returning || r.script != nil || r.sharedAssist != nil || e.party != nil || residentHasFreight(e) || e.busy() ||
		w.Rules.EncounterRate <= 0 || w.Rules.DropRate <= 0 && w.Rules.BattleGold <= 0 {
		return aiWaypoint{}, false
	}
	hp, _ := w.maxHPMP(e)
	state := residentDecisionState{HP: decisionHP(e.char.HP, hp)}
	if w.fixedResidentLeveling(e) {
		state = w.residentDecisionState(e)
	}
	if !w.residentCampaignGoalAllowed(e, state, "market", "", false) || !w.residentCampaignGoalAllowed(e, state, "forage", "", false) {
		return aiWaypoint{}, false
	}
	probe, bag := *e, *e.inv
	probe.inv = &bag
	door := c.enterMarket[r.doorOffset]
	arrival := *e
	inside := &arrival
	if e.floor == fishingVillage {
		var ok bool
		inside, ok = w.gateArrival(e, door, c.marketFloor)
		if !ok || (!door.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, door, 85)) == 0) {
			return aiWaypoint{}, false
		}
	}
	fare := w.residentFareBlock(e)
	batch := r.gateBatch != nil && !r.gateBatch.makeRoom || w.partialFareStop(e, fare)
	for batch || w.gateSaleDue(&probe) {
		offer, _ := w.gateForageOffer(&probe, c.marketFloor, false)
		if batch && !w.wholeSurplusRation(&probe, offer) {
			break
		}
		if offer.shop == nil || offer.count != bag[offer.slot].count() || offer.total <= 0 {
			return aiWaypoint{}, false
		}
		counter := residentCounter(offer.shop)
		if !counter.reached(inside.x, inside.y) {
			path := w.searchAIResidentPath(inside, inside.x, inside.y, counter, 85)
			if len(path) == 0 {
				return aiWaypoint{}, false
			}
			for _, dir := range path {
				inside.x += MOVE[dir][0]
				inside.y += MOVE[dir][1]
			}
		}
		if len(w.searchAIResidentPath(inside, inside.x, inside.y, c.leaveMarket[r.doorOffset], 85)) == 0 {
			return aiWaypoint{}, false
		}
		probe.char.Gold += offer.total
		bag[offer.slot] = nil
		// The real seller stops as soon as the fare is funded. Do not
		// assume a second sale to make room for a hunt that won't happen.
		if fare != nil && probe.char.Gold >= fare.NeedGold {
			break
		}
	}
	probe.floor = inside.floor
	exit, ok := w.gateArrival(&probe, c.leaveMarket[r.doorOffset], c.villageFloor)
	if !ok {
		return aiWaypoint{}, false
	}
	// If the sale covers the whole fare, check the original departure,
	// not a hunting trip the resident no longer needs.
	if fare != nil && exit.char.Gold >= fare.NeedGold {
		for _, plan := range residentActivities {
			if plan.ID == fare.earnQuest {
				q, ready := w.residentQuestTravelQuote(exit, plan)
				return door, ready && q.cost > 0
			}
		}
		return aiWaypoint{}, false
	}
	if w.freeBagSlots(exit) < 2 {
		return aiWaypoint{}, false
	}
	gate := c.leaveVillage[r.doorOffset]
	if !gate.reached(exit.x, exit.y) && len(w.searchAIResidentPath(exit, exit.x, exit.y, gate, 85)) == 0 {
		return aiWaypoint{}, false
	}
	outside, ok := w.gateArrival(exit, gate, fishingOutskirts)
	if !ok || !w.residentLedgerForageAvailable(outside, state) {
		return aiWaypoint{}, false
	}
	spot, ok := w.residentForageSpot(outside)
	return door, ok && (spot.reached(outside.x, outside.y) || len(w.searchAIResidentPath(outside, outside.x, outside.y, spot, 80)) > 0)
}

func (w *World) gateArrival(e *entity, door aiWaypoint, floor int) (*entity, bool) {
	warp, ok := w.game.WarpAt(e.floor, door.x, door.y)
	if !ok || warp.ToFloor != floor || !w.waypointExit(e, warp, door) || w.warpClosedReason(warp) != "" {
		return nil, false
	}
	probe := *e
	probe.floor, probe.x, probe.y = floor, warp.ToX, warp.ToY
	return &probe, true
}

// Take priority over ordinary shop auto-sales. Recheck the remaining
// itinerary on every step and leave on a failed sale or changed demand.
func (w *World) stepGateSale(e *entity) bool {
	w.noteExpiredHunt(e)
	r := e.aiActor.resident
	if r.returning || r.script != nil || r.sharedAssist != nil || r.trainingRoute != nil || r.nativeRouteID != "" || e.party != nil || residentHasFreight(e) || e.busy() || w.residentClinicBeforeMarket(e) {
		if r.gateBatch != nil {
			r.gateSaleStopped = true
			w.finishFareBatch(e)
		}
		r.gateForageUntil = time.Time{}
		r.gateFare, r.gateBatch = nil, nil
		return false
	}
	if !r.gateSaleStopped && w.now().Before(r.gateForageUntil) && w.gateSaleDue(e) {
		if _, ok := w.gateForageMarket(e); ok {
			offer, junk := w.gateForageOffer(e, e.floor, false)
			counter := residentCounter(offer.shop)
			if !counter.reached(e.x, e.y) {
				e.aiActor.goal = "去柜台出售多余物资"
				w.walkAIResident(e, counter)
				return true
			}
			if nearby, other := w.gateForageOffer(e, e.floor, true); nearby == offer && other == junk {
				// Inspect the original shortfall before the sale closes it.
				before := e.char.Gold
				b := w.residentFareBlock(e)
				if junk && w.sellResidentJunk(e) || !junk && w.sellResidentMeat(e) {
					if t := r.gateBatch; t != nil {
						t.proceeds += e.char.Gold - before
						if e.char.Gold <= before {
							r.gateSaleStopped = true
						} else if t.direct != nil && b != nil && e.char.Gold >= b.NeedGold && e.char.Gold > t.balance {
							if b.freightSale == t {
								b.freightSale = nil // allow the existing late-funding resume
							} else {
								b.Filler.Frame.Resumable = true
							}
						}
					} else {
						w.noteHuntFunding(e, b, before, false)
						w.allowQuestHunt(e)
					}
					return true
				}
			}
		}
		r.gateSaleStopped = true
	}
	trip := r.gateBatch
	if trip == nil || !trip.makeRoom {
		w.finishFareBatch(e)
	}
	e.aiActor.goal = "结束市场行程，返回村内"
	w.walkAIResident(e, r.circuit.leaveMarket[r.doorOffset])
	if trip != nil && trip.makeRoom {
		w.finishFreightSpaceSale(e, trip)
	}
	// Expiry cancels sales, not the walk out. Keep ordinary selling
	// suppressed until the resident has actually left the shop.
	if e.floor != r.circuit.marketFloor && (!w.now().Before(r.gateForageUntil) || r.gateSaleStopped) {
		r.gateForageUntil = time.Time{}
		r.gateFare, r.gateBatch = nil, nil
	}
	return true
}

// A completed deposit or sale starts a bounded field leg, not another
// three-minute walk to the counter. Walking alone never resets the clock.
func (w *World) allowQuestHunt(e *entity) {
	if !w.gateFareMatches(e, e.aiActor.resident.gateFare) {
		return
	}
	r := e.aiActor.resident
	r.gateForageUntil = w.now().Add(residentForagePartialWait)
	if r.earnGoal.Until.Before(r.gateForageUntil) {
		r.gateForageUntil = r.earnGoal.Until
	}
}

// The short block may expire on the way to the shop. The selected
// quest retains its own deadline; never extend or recreate the block.
func (w *World) gateFareNeeded(e *entity) bool {
	r := e.aiActor.resident
	if r.gateBatch != nil {
		return w.fareBatchCurrent(e, w.residentFareBlock(e))
	}
	if r.gateFare != nil && !r.gateForageUntil.IsZero() {
		return w.now().Before(r.gateForageUntil) && w.gateFareMatches(e, r.gateFare)
	}
	return w.residentLedgerActiveBlock(e, residentBlockGold)
}

func (w *World) gateFareSnapshot(e *entity) *residentEarnGoal {
	if !w.savingResidentQuestFare(e) {
		return nil
	}
	g := *e.aiActor.resident.earnGoal
	return &g
}

func (w *World) gateFareMatches(e *entity, original *residentEarnGoal) bool {
	g := e.aiActor.resident.earnGoal
	return original != nil && g != nil && original.For == g.For && original.Target == g.Target && original.Until.Equal(g.Until) && w.savingResidentQuestFare(e)
}

// If only the escort blocks the last sale, visit the public nurse first.
// A hypothetical heal may justify the detour, never a sale or departure.
func (w *World) gateCatchNeedsClinic(village *entity) bool {
	r := village.aiActor.resident
	if village.pets == nil || r.clinicVisited || !w.aiActors.adaptiveTraining || w.residentQuestTravelPet(village) >= 0 || !w.now().Before(r.gateForageUntil) {
		return false
	}
	b := w.residentFareBlock(village)
	if b == nil || w.surplusCoveringFare(village, b.NeedGold) == 0 || village.char.Gold < w.residentCashReserve(village) {
		return false
	}
	probe, pets := *village, *village.pets
	probe.pets = &pets
	for slot, pet := range pets.Pets {
		if !w.residentBattlePetAvailable(village, slot) {
			continue
		}
		full := *pet
		full.HP = w.petMaxHP(pet)
		pets.Pets[slot] = &full
	}
	if w.residentQuestTravelPet(&probe) < 0 {
		return false
	}
	_, ok := w.gateForageMarket(&probe)
	return ok
}

// After a drop the two-slot hunt can no longer run. Finish the
// existing market trip instead of abandoning it at the village gate.
func (w *World) returnGateCatch(e *entity) bool {
	r := e.aiActor.resident
	if !w.gateSaleDue(e) || r.circuit.villageFloor != fishingVillage || r.gateSaleStopped || w.residentClinicBeforeMarket(e) {
		return false
	}
	door := r.circuit.returnVillage[r.doorOffset]
	village := e
	if e.floor == fishingOutskirts {
		if !w.residentPathReaches(e, door, 85) {
			return false
		}
		var ok bool
		village, ok = w.gateArrival(e, door, fishingVillage)
		if !ok {
			return false
		}
	} else if e.floor != fishingVillage {
		return false
	}
	market, ok := w.gateForageMarket(village)
	if !ok {
		if !w.gateCatchNeedsClinic(village) {
			return false
		}
		if e.floor == fishingVillage {
			return w.stepResidentQuestResupply(e)
		}
		e.aiActor.goal = "护送宠受伤，先回渔村治疗再卖猎物筹路费"
		w.walkAIResident(e, door)
		return true
	}
	if e.floor == fishingVillage {
		door = market
	}
	e.aiActor.goal = "带猎物回渔村市场筹路费"
	w.walkAIResident(e, door)
	return true
}

// Only keep the handoff while the original cash gap remains. A new
// assignment, failed sale or expired window returns control to the planner.
func (w *World) resumeGateForage(e *entity) bool {
	w.noteExpiredHunt(e)
	r := e.aiActor.resident
	available := w.residentLedgerMode() == residentLedgerOn && w.now().Before(r.gateForageUntil) && !r.returning && r.script == nil && r.sharedAssist == nil && r.trainingRoute == nil && r.nativeRouteID == "" && e.party == nil && !residentHasFreight(e) && !e.busy()
	// A field payout can close the gap before unloading. Keep the original
	// deadline and travel only for the resume funded by this exact hunt.
	// A quick field payout may beat the failed preparation's cooldown.
	// Wait for the normal dispatcher instead of stepping back out of town.
	if available && e.floor == fishingVillage && r.gateFare != nil && w.now().Before(r.nextPetQuest) && w.fundedQuestInVillage(e) {
		res := r.workLedger.Resume
		if (res.modelHunt == r.gateFare || res.marketFare == r.gateFare) && residentSelectedBid(r.intent).fundedDispatch == res && w.validSupplyResume(e, res) && !w.residentClinicBeforeMarket(e) &&
			r.nextPetQuest.Before(res.Deadline) && r.nextPetQuest.Before(r.gateForageUntil) && r.nextPetQuest.Before(r.intent.Until) {
			e.aiActor.goal = "路费已足，在渔村等候原任务冷却"
			return true
		}
	}
	if available && r.defeats == 0 && w.fundedHuntReturn(e) &&
		w.walkPublicResidentExitWithin(e, r.circuit.returnVillage[r.doorOffset], "路费已足，回渔村接回原任务", 85) {
		return true
	}
	if available && w.gateFareNeeded(e) && (w.Rules.DropRate > 0 || w.Rules.BattleGold > 0) && w.Rules.EncounterRate > 0 {
		if r.gateFare != nil && e.fight == nil {
			defer func() {
				if e.fight != nil {
					e.fight.residentHunt = r.gateFare
				}
			}()
		}
		// The clinic script stops at the counter. Keep the existing fare
		// deadline through the public exit and reprice in the village.
		if e.floor == fishingClinic && r.clinicVisited && r.gateFare != nil && w.residentFareBlock(e) != nil &&
			w.walkPublicResidentExit(e, r.circuit.leaveClinic[r.doorOffset], "护送宠就诊结束，回村重新核算路费") {
			return true
		}
		if w.returnGateCatch(e) {
			return true
		}
		if t := r.gateBatch; t != nil && t.direct != nil {
			r.gateForageUntil = time.Time{}
			r.gateFare, r.gateBatch = nil, nil
			return false
		}
		fromHome := e.floor == fishingCircuit.homeFloor && r.gateFare != nil
		if (fromHome || e.floor == fishingVillage || e.floor == fishingOutskirts) && (!w.fixedResidentLeveling(e) || w.residentCampaignGoalAllowed(e, w.residentDecisionState(e), "forage", "", false)) && w.forageResidentMeat(e) {
			return true
		}
	}
	r.gateForageUntil = time.Time{}
	r.gateFare, r.gateBatch = nil, nil
	return false
}

func (w *World) stepResidentGateLayover(e *entity) bool {
	r := e.aiActor.resident
	t, c, now := &r.training, r.circuit, w.now()
	if !t.gateLayover {
		return false
	}
	if r.returning || e.party != nil || r.script != nil || r.trainingRoute != nil ||
		r.nativeRouteID != "" || residentHasFreight(e) ||
		e.floor != fishingOutskirts && e.floor != c.villageFloor {
		t.gateLayover = false
		t.gateTransport = trainingTransportStop{}
		t.abuTrial = nil
		return false
	}
	// A training diversion must not invalidate a roster checkpoint on
	// either side of the door, even when the gate recheck is already due.
	if cp := r.scriptCheckpoint; cp != nil && w.aiActors.activeScriptTrials >= 6 &&
		!cp.expired(now, residentCheckpointMaxAge) && !cp.stalled() {
		return true
	}
	door := c.returnVillage[r.doorOffset]
	if e.floor == fishingOutskirts {
		before := e.fight
		if !w.walkPublicResidentExitWithin(e, door, "没有安全练级路线，先步行回村准备", residentTrainingGateReturnSteps) {
			t.gateLayover = false
			return false
		}
		// The destination can outlive the return leg. Bind travel intent
		// only to a fight created synchronously by this particular step.
		if before == nil && e.fight != nil && e.floor == fishingOutskirts {
			e.fight.residentGateReturn = true
		}
		if e.floor == c.villageFloor {
			// A return soon after the previous wait means the village
			// check sent the resident out to a map that had nothing for
			// it. Wait longer each time, so the two checks cannot trade
			// the resident through the gate every step (#647).
			t.noteResidentGateReturn(e, now)
			t.gateRest = aiWaypoint{}
			w.recordAIProfileState(e.aiActor, "补给", "村外没有适级且安全的练级点，先回村准备")
		}
		return true
	}
	warp, ok := w.game.WarpAt(fishingOutskirts, door.x, door.y)
	if !ok || warp.ToFloor != e.floor {
		t.gateLayover = false
		t.gateTransport = trainingTransportStop{}
		t.abuTrial = nil
		return false
	}
	if t.gateTransport.floor != 0 && w.stepResidentGateTransport(e, w.fishingTrainingTransport()) {
		return true
	}
	if door, ok := w.gateForageMarket(e); ok {
		e.aiActor.goal = "任务缺钱，先去市场卖多余物资，腾出打猎空位"
		// Pin the savings goal before moving. Subsequent steps use
		// resumeGateForage even while still on the village side.
		fare := w.gateFareSnapshot(e)
		if fare != nil {
			if b := w.residentFareBlock(e); w.partialFareStop(e, b) {
				r.gateBatch = &residentFareBatch{fare: fare, goal: r.earnGoal, key: b.Key, at: b.At, balance: b.Filler.startGold}
			}
			r.gateFare = fare
			r.gateForageUntil = now.Add(3 * time.Minute)
			r.gateSaleStopped = false
		}
		w.walkAIResident(e, door)
		if fare != nil || e.floor == c.marketFloor {
			if fare == nil {
				r.gateFare, r.gateBatch = nil, nil
				r.gateSaleStopped = false
				r.gateForageUntil = now.Add(3 * time.Minute)
			}
			t.gateLayover = false
			t.gateRest = aiWaypoint{}
			r.stall = residentStall{}
		}
		return true
	}
	if w.freeBagSlots(e) < 2 && w.startResidentStock(e, nil) {
		return true
	}
	var checks []residentStallAttempt
	optionsExhausted, trialAvailable, saleOpensRoute := false, false, false
	// Back off repeated exits, not the search for alternatives. In particular
	// a transport needs two minutes of continuous failed checks in this village.
	held := t.gateBounces > 0 && now.Before(t.gateRecheck)
	if !now.Before(t.nextGateCheck()) {
		t.gateProbe = now.Add(residentGateRecheck)
		if probe, ok := w.residentGateLanding(e); ok {
			if w.residentGateRouteOpen(e, probe, &checks) {
				t.gateRecheck = now
				t.gateLayover = false
				r.stall = residentStall{}
				return false
			}
			if slices.ContainsFunc(checks, func(c residentStallAttempt) bool { return c.Result == residentRouteBagRejection }) {
				saleOpensRoute = w.residentJunkSaleOpensRoute(probe)
			}
			if w.Rules.EncounterRate > 0 && w.game.Battle != nil {
				if anchor, ok := w.residentNearbyTrainingAnchor(probe); ok {
					t.replacement, t.replacementFloor = anchor, probe.floor
					t.noPracticeUntil = time.Time{}
					t.gateRecheck = now
					t.gateLayover = false
					r.stall = residentStall{}
					return false
				}
				checks = append(checks, residentStallAttempt{
					Direction: "从村外落点找练级区", Result: "已核实村口落点，附近没有可达且符合安全与经验条件的遇敌区",
				})
			}
			if w.stepResidentBuyTrainingReturn(e, probe) || w.startResidentSupportAssembly(e, probe) {
				return true
			}
			walkingReady := !now.Before(r.retryTrainingRoute)
			teamReady := !now.Before(r.nextSocial)
			npc := w.fishingTrainingTransport()
			transportApplies := e.floor == fishingVillage && npc != nil
			optionsExhausted = walkingReady && teamReady && !transportApplies
			if transportApplies &&
				r.stall.ongoing(e, now) && now.Sub(r.stall.firstAttempt) >= residentStallConfirm &&
				!now.Before(r.retryTrainingRoute) && !now.Before(r.nextTravel) {
				if stop, ok := w.residentTrainingTransportFallback(e); ok && w.residentTrainingTransportReady(e) {
					t.gateTransport = stop
					if w.stepResidentGateTransport(e, npc) {
						return true
					}
				}
				optionsExhausted, trialAvailable = teamReady, true
				checks = append(checks, residentStallAttempt{
					Direction: "询问渔村练级传送员", Result: "没有可用落点或无法安全往返",
				})
			}
			if walkingReady {
				checks = append(checks, residentStallAttempt{
					Direction: "从主村步行前往练级洞窟", Result: "没有符合当前状态的步行练级路线",
				})
			}
		}
		if !held {
			t.gateRecheck = now.Add(residentGateRecheck)
		}
		practice, reason := w.inspectResidentAbuPetPractice(e, false)
		if practice.recovery {
			w.commitResidentAbuPractice(e, practice)
			r.stall = residentStall{}
			return w.travelAIResident(e)
		}
		if reason == "" {
			optionsExhausted, trialAvailable = false, false
			reason = "有常规补练方案，等待安排该行程"
		}
		checks = append(checks, residentStallAttempt{
			Direction: "准备安全补练战宠", Result: reason,
		})
	}
	// A route turned down for bag space is a preparation gap, not a reason to
	// wait (#633): when selling the junk alone would open a route, the
	// resupply round sells it at the village shop (#646) and the resident
	// leaves again. Otherwise the lower tier below is checked instead, so a
	// sale that cannot open the route does not send the resident round again.
	if saleOpensRoute && w.residentHasHomeJunkSale(e) {
		r.returning, r.clinicVisited = true, false
		t.gateLayover, t.gateTransport, t.abuTrial = false, trainingTransportStop{}, nil
		r.stall = residentStall{}
		w.recordAIProfile(e.aiActor, "补给", "练级路线需要背包空位，先回商店卖掉杂物")
		w.saveAIActor(e)
		return true
	}
	// Lower spot fallback (#633): when the recheck finds no level-appropriate
	// spot, widen the yield rule at once to the lower tier the wait cap would
	// grant after ten minutes (any steady character XP within 20 levels, the
	// GMSV experience falloff) and check again. Danger reports, down blocks
	// and the route checks are unchanged.
	if len(checks) > 0 && w.Rules.EncounterRate > 0 && !w.residentLowYieldTrainingAllowed(e) {
		r.waitCap.lowerTierUntil = now.Add(residentWaitLowerTierHold)
		if held {
			t.gateProbe = now
		} else {
			t.gateRecheck = now
		}
		w.recordAIProfile(e.aiActor, "换练级点", "没有适级且安全的练级点，放宽到经验较少但稳定的低一档练级区再查一次")
		return true
	}
	if w.residentSocialStep(e) {
		r.stall = residentStall{}
		return true
	}
	// Active recruitment takes priority. Its cooldown does not prevent a
	// checked solo trial, and still does not count as exhausted for escalation.
	if trialAvailable && r.supportAssembly == nil && w.startResidentAbuTrial(e) {
		return true
	}
	if len(checks) > 0 && w.Rules.EncounterRate > 0 {
		w.noteResidentStall(e, "在村内多次复查仍无安全练级路线", checks...)
		if w.aiActors.adaptiveTraining {
			r.stall.exhausted = optionsExhausted
		}
	}
	waiting := "在村内准备，等待合适的练级路线"
	if free := w.freeBagSlots(e); free < 2 && w.residentLedgerMode() == residentLedgerOn && w.residentLedgerActiveBlock(e, residentBlockGold) {
		waiting = fmt.Sprintf("任务缺钱，打猎需留2格，背包现有%d格空位", free)
	}
	if t.gateRest == (aiWaypoint{}) {
		// Use validated walking tiles away from the door. Vary the target
		// per resident so an idle crowd does not move to a new choke point.
		for attempt := range 16 {
			i := (r.index + attempt) % 16
			at := aiWaypoint{x: warp.ToX - 12 - i/4, y: warp.ToY - 7 + i%4*4}
			if w.residentWalkable(e, at.x, at.y) && len(w.searchAIResidentPath(e, e.x, e.y, at, 45)) > 0 {
				t.gateRest = at
				break
			}
		}
	}
	e.aiActor.goal = waiting
	if t.gateRest != (aiWaypoint{}) && !t.gateRest.reached(e.x, e.y) {
		w.walkAIResident(e, t.gateRest)
		return true
	}
	e.aiActor.nextStep = now.Add(time.Duration(12+r.index%7) * time.Second)
	return true
}

// Check the actual destination tile, including overlapping areas and native
// walkability. An intermediate step can still be outside the desired area.
func (w *World) residentNearbyTrainingAnchor(e *entity) (aiWaypoint, bool) {
	return w.residentNearbyTrainingAnchorWithin(e, 85)
}

func (w *World) residentNearbyTrainingAnchorWithin(e *entity, maxSteps int) (aiWaypoint, bool) {
	bd := w.game.Battle
	campaign := w.residentLowYieldTrainingAllowed(e)
	passes := 1
	if campaign {
		passes = 2
	}
	for pass := range passes {
		best, distance := aiWaypoint{}, maxSteps+1
		for _, area := range w.aiActors.training[e.floor] {
			lowYieldFallback := campaign && !w.residentTrainingAreaFitsStandard(e, &area) &&
				w.residentTrainingAreaFitsWithin(e, &area, 20, 1)
			if !w.residentTrainingSpotAllowed(e, &area) ||
				(pass == 0 && lowYieldFallback) || (pass == 1 && !lowYieldFallback) {
				continue
			}
			x, y := clamp(e.x, area.X1, area.X2), clamp(e.y, area.Y1, area.Y2)
			if max(abs(e.x-x), abs(e.y-y)) >= distance {
				continue
			}
			for dx := -2; dx <= 2; dx++ {
				for dy := -2; dy <= 2; dy++ {
					at := aiWaypoint{x: x + dx, y: y + dy}
					d := max(abs(e.x-at.x), abs(e.y-at.y))
					if d >= distance || !w.residentWalkable(e, at.x, at.y) {
						continue
					}
					actual := bd.AreaAt(e.floor, at.x, at.y)
					if actual == nil || actual.Index != area.Index {
						continue
					}
					if w.residentPathReaches(e, at, maxSteps) {
						best, distance = at, d
					}
				}
			}
		}
		if distance <= maxSteps {
			return best, true
		}
	}
	return aiWaypoint{}, false
}

// Use the normal route search for a one-time fallback after sampling the
// closest edge of each encounter rectangle yielded no usable tile.
func (w *World) residentWiderTrainingAnchor(e *entity, maxSteps int) (aiWaypoint, bool) {
	if at, ok := w.residentNearbyTrainingAnchorWithin(e, maxSteps); ok {
		return at, true
	}
	var standard, reserve []data.EncountArea
	for _, area := range w.aiActors.training[e.floor] {
		x, y := clamp(e.x, area.X1, area.X2), clamp(e.y, area.Y1, area.Y2)
		if max(abs(e.x-x), abs(e.y-y)) > maxSteps || area.ProbMax <= 0 || !w.residentTrainingSpotAllowed(e, &area) {
			continue
		}
		if w.residentLowYieldTrainingAllowed(e) && !w.residentTrainingAreaFitsStandard(e, &area) &&
			w.residentTrainingAreaFitsWithin(e, &area, 20, 1) {
			reserve = append(reserve, area)
		} else {
			standard = append(standard, area)
		}
	}
	for _, areas := range [][]data.EncountArea{standard, reserve} {
		if len(areas) == 0 {
			continue
		}
		var found bool
		var at aiWaypoint
		w.findAIPath(e, e.x, e.y, aiWaypoint{}, maxSteps, true, func(x, y int) bool {
			for _, area := range areas {
				if x < area.X1 || x > area.X2 || y < area.Y1 || y > area.Y2 {
					continue
				}
				actual := w.game.Battle.AreaAt(e.floor, x, y)
				if actual != nil && actual.Index == area.Index && w.residentWalkable(e, x, y) {
					found, at = true, aiWaypoint{x: x, y: y}
					return true
				}
			}
			return false
		})
		if found && w.residentPathReaches(e, at, maxSteps) {
			return at, true
		}
	}
	return aiWaypoint{}, false
}

func (w *World) returnResidentForTraining(e *entity) {
	r, now := e.aiActor.resident, w.now()
	c := r.circuit
	if e.floor == c.villageFloor || e.floor == c.homeFloor || e.floor == c.clinicFloor || residentShopInterior(e) ||
		e.bus != nil || e.busy() || e.party != nil || noWarpFloors[e.floor] || now.Before(r.nextTravel) {
		return
	}
	// Do not turn a wait for a cave script slot into a guardian hunt or a recall.
	if w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && w.residentOnPetCaveTrip(e) {
		return
	}
	// A training fallback can be invoked while the fixed resident is still
	// following the native rebirth route. Try that step before buying another trip.
	if w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && e.floor >= 32001 && e.floor <= 32020 &&
		w.residentTrainingTransportReady(e) {
		x, y := e.x, e.y
		if w.approachResidentRebirth(e) || e.x != x || e.y != y {
			return
		}
	}
	r.nextTravel = now.Add(2 * time.Minute)
	if w.useResidentFeather(e, nil) {
		return
	}
	switch e.floor {
	case 300:
		if e.y < 168 && w.residentFiveBrothersRetreat(e) {
			if pass := r.training.dannaPass; pass != nil && e.char.Trans == pass.rebirth &&
				e.char.Level == pass.level && e.char.Exp == pass.exp && !w.residentTrainingLoadout(e).improvesOn(pass.loadout) {
				w.noteResidentStall(e, residentTrainingRouteStall,
					residentStallAttempt{Direction: "穿过达那村", Result: "已从原生出口离村，当前角色经验与战力未提高，暂不重复同一趟穿村"})
				return
			}
			if w.walkPublicResidentExit(e, aiWaypoint{x: 498, y: 167, exitFloor: dannaVillageFloor}, "穿过达那村，从另一道门继续找练级点") {
				r.returning = true
				return
			}
		}
	case 10201, 10202, 10203, 1100, 1105:
		if w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout }) {
			wasReturning := r.returning
			r.returning = true
			if w.walkResidentKoaoRetreat(e) || w.stepResidentTearSeaRetreat(e) {
				return
			}
			r.returning = wasReturning
		}
	}
	home := w.elderPos(e)
	if e.floor != home.Floor {
		if w.startResidentFreightWalkHome(e) {
			return
		}
		// An active Dream delivery forbids recall. Record the actual
		// last failed option, without abandoning the light or the quest.
		if r.stall.key.Kind == residentTrainingRouteStall && r.stall.ongoing(e, now) && w.dreamRecallBlocked(e) {
			w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "保留先见之光回记录点", Result: "任务物品禁止回记录点，未找到可执行的练级路线"})
			r.stall.exhausted, r.stall.dreamRecall = true, true
			r.training.lastAdvice = "保留先见之光，当前没有可走的练级路线"
			e.aiActor.goal = r.training.lastAdvice
			return
		}
		island := e.floor == 500
		w.resetResidentAtRecordPoint(e, "外地没有可就近练级的区域，返回记录点重新出发")
		if island && e.floor != 500 {
			w.noteSamugirRecall(e)
		}
	}
}

func (w *World) residentTrainingAnchor(e *entity, d residentTrainingDestination) (aiWaypoint, bool) {
	anchor, blocked := w.inspectResidentTrainingAnchor(e, d)
	return anchor, blocked == ""
}

const residentTrainingDangerReason = "当前配置在这个遇敌区有近期危险战报"

func (w *World) inspectResidentTrainingAnchor(e *entity, d residentTrainingDestination) (aiWaypoint, string) {
	// A map pack can put a wall, warp, NPC or resident on a guide coordinate.
	// A nearby ordinary tile in the same encounter area is equivalent.
	area := w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y)
	if area == nil || d.script != nil && area.Index != d.script.Destination.Encounter {
		return aiWaypoint{}, "路线落点和本服原生遇敌区不对应"
	}
	if !w.residentTrainingSpotAllowed(e, area) {
		sample := e.aiActor.resident.training.known[area.Index]
		if w.residentTrainingAreaDanger(e, area, sample) {
			return aiWaypoint{}, residentTrainingDangerReason
		}
		if w.residentSharedTrainingDanger(e, area.Index) {
			return aiWaypoint{}, "近一小时有战力不弱于当前配置的居民在这个遇敌区战败"
		}
		if sample.Avoid && sample.Team == (e.party != nil) && abs(sample.Level-e.char.Level) < 3 && w.now().Before(sample.Until) {
			return aiWaypoint{}, "近期实测收益不足，暂缓重试这个遇敌区"
		}
		return aiWaypoint{}, "原生遇敌区未通过当前配置的风险与经验预估"
	}
	if e.floor == d.floor && e.x == d.anchor.x && e.y == d.anchor.y || w.aiWalkable(d.floor, d.anchor.x, d.anchor.y) {
		return d.anchor, ""
	}
	for _, move := range MOVE {
		at := aiWaypoint{x: d.anchor.x + move[0], y: d.anchor.y + move[1]}
		if w.game.Battle.AreaAt(d.floor, at.x, at.y) == area && w.aiWalkable(d.floor, at.x, at.y) {
			return at, ""
		}
	}
	return aiWaypoint{}, "原生遇敌区内的落点和相邻地块都不能作为行走目标"
}
