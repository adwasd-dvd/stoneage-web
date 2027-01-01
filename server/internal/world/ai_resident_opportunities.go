package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const residentForageMinHP = 55
const residentForageSlots = 2
const residentScriptStartRadius = 12

// Automatic trials need self-contained instructions. Keep scripts with
// unresolved client menu positions available for explicit playtesting.
func residentScriptTrialReady(p *activities.Script) bool {
	return residentTrialInstructions(p, false)
}

func residentTrialInstructions(p *activities.Script, allowPause bool) bool {
	// Imported capture directions remain available to players. Only offer a
	// resident an independent hunt when the arrival has a verified target.
	if p.Category == "抓宠" && strings.HasPrefix(p.Folder, "捕捉脚本 › ") {
		if _, ok := arrivalFor(p); !ok {
			return false
		}
	}
	if p.Unavailable != "" || p.Category == activities.SegmentCategory || p.Category == activities.StitchedCategory && p.Goal == nil {
		// A segment runs inside its composite, or when assigned or planned.
		// A stitched script is a choice for the human panel: residents
		// pick its parts on their own. A goal script is one choice for
		// both, when residents use goal segments.
		return false
	}
	for _, instruction := range p.Code {
		switch scriptArg(instruction, 0) {
		case "pause":
			if !allowPause {
				return false
			}
		case "review", "input", "petmail":
			// Pet mail needs a chosen correspondent and risks the pet.
			return false
		case "buy":
			if _, err := strconv.Atoi(scriptArg(instruction, 1)); err == nil {
				return false
			}
		case "set":
			if scriptArg(instruction, 1) == "锁定骑宠" {
				return false
			}
		}
	}
	return true
}

// A live interpreter frame alone does not grant a return trip. The
// planner, shop and resume queue must agree on the current script.
func (r *aiResident) canResumeScriptGap(key string, now time.Time) bool {
	return r.lastScript != "" && key == "script:"+r.lastScript && now.Before(r.lastScriptUntil)
}

// A replenished script may retry only during its original cooldown.
// A later failure installs a new cooldown, even for the same script.
func (w *World) residentGapScript(e *entity) *activities.Script {
	if w.residentLedgerMode() != residentLedgerOn {
		return nil
	}
	r, now := e.aiActor.resident, w.now()
	l := r.workLedger
	if l == nil || l.Resume == nil || l.fromPreviousLife(e) {
		return nil
	}
	res := l.Resume
	if !r.canResumeScriptGap(res.Key, now) || !res.gapCooldown.Equal(r.lastScriptUntil) ||
		!res.gapTrial.Equal(r.nextScriptTrial) || !now.Before(res.Deadline) || w.residentWorkBlocked(e, res.Bid) {
		return nil
	}
	return w.aiActors.scripts[r.lastScript]
}

// A booked item filler uses the script's preparation path during the
// interrupted run's cooldown. Once the item is held, only a queued resume
// can let that run start early.
func (w *World) residentScriptItemFiller(e *entity, program *activities.Script, now time.Time) bool {
	l := e.aiActor.resident.workLedger
	if w.residentLedgerMode() != residentLedgerOn || l == nil || l.fromPreviousLife(e) {
		return false
	}
	key := "script:" + program.ID
	b := l.block(key)
	return b != nil && b.Reason == residentBlockItem && b.NeedCount > 0 &&
		b.filling(now) && b.Filler.Key == key && !w.residentWorkGapClosed(e, b) &&
		len(w.scriptShortfalls(e, program)) != 0
}

func (w *World) residentItemContinuation(e *entity, p *activities.Script) *residentItemCheckpoint {
	if w.residentLedgerMode() != residentLedgerOn {
		return nil
	}
	l := e.aiActor.resident.workLedger
	if l == nil || l.fromPreviousLife(e) {
		return nil
	}
	now := w.now()
	if b := l.block("script:" + p.ID); b != nil && b.checkpoint.valid(e, p, now) && w.residentScriptItemFiller(e, p, now) {
		return b.checkpoint
	}
	if b := w.paidBagBlock(e, p); w.paidBagReady(e, p, b) {
		return b.paidBag.checkpoint
	}
	if w.residentGapScript(e) == p && l.Resume.checkpoint.valid(e, p, now) {
		return l.Resume.checkpoint
	}
	return nil
}

func (w *World) freightFundedResume(e *entity, p *activities.Script) bool {
	r := e.aiActor.resident
	l := r.workLedger
	if w.residentLedgerMode() != residentLedgerOn || l == nil || l.Resume == nil || l.fromPreviousLife(e) {
		return false
	}
	res, now := l.Resume, w.now()
	return res.freightFunded && r.lastScript == residentFreightScript.ID &&
		res.Key == "script:"+p.ID && res.Bid.Goal == "script" && res.Bid.Script == p.ID && res.gapCooldown.Equal(r.lastScriptUntil) &&
		res.gapTrial.Equal(r.nextScriptTrial) && now.Before(res.Deadline) && now.Before(r.intent.Until) &&
		r.intent.Goal == "script" && residentSelectedBid(r.intent).Script == p.ID && r.freightAccount.Cargo == 0 && !residentHasFreight(e) &&
		!w.residentWorkBlocked(e, res.Bid)
}

func (w *World) residentScriptReady(e *entity, program *activities.Script) bool {
	if fordMountSource(program.ID) != "" {
		return w.residentScriptReadyWithSpace(e, program, max(w.fordMountBagNeed(e), program.Requirements().FreeBag)) && !w.holdFordMountFare(e, program)
	}
	return w.residentScriptReadyWithSpace(e, program, 2)
}
func (w *World) residentScriptReadyWithSpace(e *entity, program *activities.Script, free int) bool {
	return w.residentScriptReadyWithBagCheck(e, program, free, nil)
}

func (w *World) residentScriptReadyForPaidBagCheck(e *entity, program *activities.Script, c *residentItemCheckpoint) bool {
	return w.freeBagSlots(e) >= 2 && fordMountSource(program.ID) == "" &&
		w.residentScriptReadyWithBagCheck(e, program, 2, c)
}

func (w *World) residentScriptReadyWithBagCheck(e *entity, program *activities.Script, free int, bagCheck *residentItemCheckpoint) bool {
	if s, ok := mmHunts[program.ID]; ok && (!s.wanted(w, e) || s.keeper(w) == nil) {
		return false
	}
	// These legs require the quest bid's stone, location and battle checks.
	if doctorWalk(program.ID) || mmPracticeWalk(program.ID) || sotCDetourRoute(program.ID) || sotDWalkStep(program.ID) != 0 {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	if level := sceneryLevel(program.ID); level != 0 && !w.residentSceneryReady(e, program, level) {
		return false
	}
	if t, ok := arrivalFor(program); ok && !w.arrivalSpace(e, t) && w.captureStorageSlot(e, program) < 0 {
		return false
	}
	if program == &residentRebirthScript && w.residentRebirthNPC(e) == nil {
		return false
	}
	if residentDepositSpecies(program) != "" && e.pets.freeCount() > 1 {
		return false
	}
	outcome := r.scriptExperience[program.ID]
	if now.Before(outcome.Until) && !outcome.Useful {
		return false
	}
	if program.Goal != nil && (!w.aiActors.goalSegments || !w.residentSharedAssistProgram(program)) {
		return false
	}
	if r.script != nil || r.returning || e.party != nil || e.char.Level < max(10, program.AutoMinLevel) ||
		w.aiActors.activeScriptTrials >= 6 ||
		program.Unavailable != "" {
		return false
	}
	bag := w.paidBagBlock(e, program)
	if bag != nil && !w.paidBagReady(e, program, bag) {
		return false
	}
	same := program.ID == r.lastScript && now.Before(r.lastScriptUntil)
	// A paid flight books one specific follow-up, not another trial.
	booked := program.ID == jiajiaMountHunt && e.floor == 3000 && r.lastScript == jiajiaMountFlight && now.Before(r.mountHuntUntil)
	// Only the verified camp landing can offer the connecting walk immediately.
	if program.ID == mmKatanFromCamp && r.lastScript == mmKatanApproach && now.Before(r.followUpUntil) && e.floor == fishingOutskirts && residentPetTrailAnchor.reached(e.x, e.y) {
		booked = true
	}
	// The forest ticket stays in the bag. Only the checked 40-level
	// bridge approach continues the successful purchase at Jaja.
	if kinzoCrossing(program.ID) == 40 && e.floor == 3000 && r.lastScript == mmKelStock && now.Before(r.followUpUntil) && w.jajaFeather(e) >= 0 && w.airportFeatherSlot(e) >= 0 {
		booked = true
	}
	// The transfer ended at the entrance to the free local walk.
	if w.aiActors.petFirstCampaign && residentCampaignProfile(e) && program.ID == mmKaluWalk && r.lastScript == mmKaluTransfer && now.Before(r.lastScriptUntil) && e.floor == 4000 && e.x == 66 && e.y == 55 {
		booked = true
	}
	// Keep the free walk after an already paid Miranda flight even if
	// the bus landed before the previous walk's trial cooldown expired.
	if program.ID == mmAirportWalk && e.floor == 5543 && r.lastScript == flightStop && now.Before(r.nativeRouteFees[mmAirportFare]) && w.marefiaRouteReady(e, mmAirportWalk, 5543, 5542) {
		booked = true
	}
	if program.ID == airlineFishSam && w.katanConnectionReady(e) {
		booked = true
	}
	if same || !booked && now.Before(r.nextScriptTrial) {
		if !same {
			if !w.freightFundedResume(e, program) && (!w.materialResume(e, program) || len(w.scriptShortfalls(e, program)) != 0) {
				return false
			}
		} else if c := w.residentItemContinuation(e, program); c != nil {
			if c != bagCheck && w.residentGapScript(e) == program && len(w.contractShortfalls(e, program.Requirements())) != 0 {
				return false
			}
		} else if bag == nil && !w.residentScriptItemFiller(e, program, now) &&
			(w.residentGapScript(e) != program || len(w.scriptShortfalls(e, program)) != 0) {
			return false
		}
	}
	if w.residentScriptOnHold(program.ID, e.floor) || !w.residentScriptTripReady(e, program) {
		return false
	}
	// Once the requested fish is already owned, do not pay for another
	// preparation or send a resident back into the cave without a goal.
	if w.katanWalks[program] && e.eventNow(35) && !residentScriptIsTransport(program) && w.katanTarget(e, program) == nil {
		return false
	}
	// The Qika walk keeps its feather. Reserve its slot before checkout
	// so that the normal two-slot departure check still passes afterwards.
	if program.ID == airlineFishPrepared && w.contractItemCount(e, activities.ContractItem{Name: "feather:3400"}) == 0 {
		free++
	}
	hp, mp := w.maxHPMP(e)
	if program != &residentRebirthScript && (e.char.HP >= 0 && e.char.HP*4 < hp*3 || e.char.MP*2 < mp) {
		return false
	}
	if program != &residentRebirthScript && w.freeBagSlots(e) < free {
		if free != 2 || e.floor != fishingVillage || (program.Requirements().FreeBag == 0 && e.char.Pool == "") {
			return false
		}
		_, ok := w.planResidentStock(e, program)
		return ok
	}
	return true
}

func (w *World) residentScriptStart(e *entity, program *activities.Script) (aiWaypoint, bool) {
	best, distance := aiWaypoint{}, -1
	if !w.residentScriptReady(e, program) {
		return best, false
	}
	if w.residentItemContinuation(e, program) != nil {
		return aiWaypoint{x: e.x, y: e.y}, true
	}
	for _, entry := range w.aiActors.scriptStarts[e.floor] {
		if entry.program != program || !(entry.trial || w.residentEquipmentRoute(e, entry.program) || w.canStartVillageWalk(e, entry.program)) {
			continue
		}
		at := aiWaypoint{x: entry.anchor[0], y: entry.anchor[1], radius: residentScriptStartRadius}
		d := w.residentScriptStartDistance(e, at)
		// The usual 44-tile offer filter can exclude a village entrance even
		// when the actual walk back to the booked script fits the 50-step limit.
		if d < 0 && w.materialResume(e, program) && max(abs(e.x-at.x), abs(e.y-at.y)) > 44 {
			if path := w.searchAIResidentPath(e, e.x, e.y, at, 50); len(path) > 0 {
				d = at.radius + len(path)
			}
		}
		if d >= 0 && (distance < 0 || d < distance) {
			best, distance = at, d
		}
	}
	return best, distance >= 0
}

func (w *World) residentScriptStartDistance(e *entity, at aiWaypoint) int {
	if distance := max(abs(e.x-at.x), abs(e.y-at.y)); at.reached(e.x, e.y) {
		return distance
	} else if distance > 44 {
		return -1
	}
	path := w.searchAIResidentPath(e, e.x, e.y, at, 50)
	if len(path) == 0 {
		return -1
	}
	return at.radius + len(path)
}

func (w *World) residentScriptOffer(e *entity, state residentDecisionState) (*activities.Script, float64) {
	var best *activities.Script
	var score float64
	var distances map[activities.Point]int
	// A program whose requirements cannot be prepared is skipped. When it
	// would have been the best choice, the resident keeps why.
	var skipped *activities.Script
	var skippedScore float64
	var skippedWhy *scriptShortfall
	rebirthReady := w.fixedResidentReadyForRebirth(e)
	starts := w.aiActors.scriptStarts[e.floor]
	if l := e.aiActor.resident.workLedger; l != nil && w.residentLedgerMode() == residentLedgerOn {
		for i := range l.Blocked {
			b := &l.Blocked[i]
			if b.paidBag == nil {
				continue
			}
			p := b.paidBag.checkpoint.run.script
			if w.paidBagReady(e, p, b) {
				starts = append(slices.Clip(starts), residentScriptEntry{program: p, anchor: activities.Point{e.x, e.y}, trial: true})
			}
		}
	}
	for _, entry := range starts {
		if !(entry.trial || w.residentEquipmentRoute(e, entry.program) || w.canStartVillageWalk(e, entry.program)) || (rebirthReady && residentUnrelatedActivityScript(entry.program)) || max(abs(entry.anchor[0]-e.x), abs(entry.anchor[1]-e.y)) > 44 ||
			!w.residentScriptReady(e, entry.program) {
			continue
		}
		p := entry.program
		if w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
			continue // #615: blocked, waiting for its retry time
		}
		value := 0.0
		fish := w.katanTarget(e, p)
		transport := fish == nil && residentScriptIsTransport(p)
		if transport {
			value, _, _ = w.residentTransportOpportunity(e, p, state)
		}
		switch {
		case mmHunts[p.ID].Item != 0:
			value = 4
		case fish != nil:
			value = 3.5
			if receipt, valid := w.katanReceipt(e); valid && (receipt != nil || p.ID == airlineFishSam && w.katanConnectionReady(e)) {
				value = katanSecondValue
			}
		case campScenery(p.ID):
			value = 6
		case sceneryLevel(p.ID) != 0:
			// A capped MM cannot gain another level until this specific stop.
			// Prefer it to optional hunts, below a ready rebirth.
			value = 3
		case p == &residentRebirthScript:
			value = 4.5
			if e.char.Level >= residentRebirthTarget(e) {
				value = 8
			}
		case transport:
			// Transport has already been scored against its objective.
		case residentDepositSpecies(p) != "":
			value = 1.4 - float64(petPoolCost(e))/float64(max(1, state.Spendable))
			if e.aiActor.resident.disposition.Style == "养宠" {
				value += .4
			}
		case p.Category == "任务" || p.Category == "声望":
			value = 1.5
		case p.Category == "练级":
			if sample := e.aiActor.resident.training.latest; sample != nil && !sample.Baseline && sample.PerMinute < 1 {
				value = 1.7
			}
		case p.Category == "抓宠":
			if target, verified := arrivalFor(p); verified && w.residentFirstMountRoute(e, target) {
				value = residentFirstMountValue
			} else if (verified || e.pets.freeCount() > 1) && (state.PetLevel < state.Level-5 || e.aiActor.resident.disposition.Style == "养宠") {
				value = 1.6
			}
		case p.Category == "料理":
			if state.Recovery < 4 {
				value = 1.5
			}
		case p.Category == "合成":
			if estimate, _, checked := w.residentKnownScriptCraft(e, p, state); checked {
				value = estimate
			} else if state.Gear < 4 && state.Spendable >= state.Reserve {
				value = 1.5
			}
		case p.Category == "宠物转生":
			if hasMatureMarefia(e) && w.petBlessingAdvice(e) == "" {
				value = 1.7
			}
		case p.Category == "日常" || p.Category == "跑环":
			value = 1.15
		default:
			value = .65
		}
		if value == 0 {
			continue
		}
		distance, measured := distances[entry.anchor]
		if !measured {
			distance = w.residentScriptStartDistance(e, aiWaypoint{x: entry.anchor[0], y: entry.anchor[1], radius: residentScriptStartRadius})
			if distances == nil {
				distances = make(map[activities.Point]int)
			}
			distances[entry.anchor] = distance
		}
		if distance < 0 {
			continue
		}
		style := e.aiActor.resident.disposition.Style
		if outcome := e.aiActor.resident.scriptExperience[p.ID]; outcome.Useful && w.now().Before(outcome.Until) {
			value += w.residentObservedScriptAdjustment(e, state, outcome)
		}
		if style == "做任务" && p.Category == "任务" && !transport || style == "养宠" && p.Category == "抓宠" ||
			style == "冲级" && p.Category == "练级" {
			value += .6
		}
		value -= float64(min(distance, residentScriptStartRadius))/20 +
			float64(max(0, distance-residentScriptStartRadius))/40 + .04*float64(max(0, p.RunMinutes-5))
		prepare := w.residentScriptPreparation
		if b := w.paidBagBlock(e, p); b != nil {
			prepare = w.residentInterruptedPreparation
		}
		if _, blocked := prepare(e, p); blocked != nil && !(blocked.Kind == shortfallPetSlot && w.captureStorageSlot(e, p) >= 0) {
			if blocked.Kind == shortfallGold {
				if !w.canBidToEarn(e) {
					continue
				}
			} else {
				if skipped == nil || value > skippedScore {
					skipped, skippedScore, skippedWhy = p, value, blocked
				}
				continue
			}
		}
		if value > score || value == score && best != nil && p.ID < best.ID {
			best, score = p, value
		}
	}
	if skipped != nil && (best == nil || skippedScore > score) {
		if optionalTrainingDeparture(e.aiActor.resident, skipped, skippedWhy) {
			// No trip has been selected. Leave the diagnostic, but don't
			// evict actual work or put a newly acquired ticket on cooldown.
			w.recordResidentScriptSkip(e, skipped, skippedWhy)
		} else {
			w.noteResidentScriptSkip(e, skipped, skippedWhy)
		}
	}
	return best, score
}

// Only applies to an unselected training route with a named departure
// item and no preparation option. ID-based gaps can fund a gathering trip.
func optionalTrainingDeparture(r *aiResident, p *activities.Script, s *scriptShortfall) bool {
	if p.Category != "练级" || p.StartItem == "" || s.Kind != shortfallItem || s.Item.ID != 0 || s.Item.Name != p.StartItem || residentSelectedBid(r.intent).Script == p.ID {
		return false
	}
	l := r.workLedger
	if l == nil {
		return true
	}
	key := "script:" + p.ID
	if l.Resume != nil && l.Resume.Key == key {
		return false
	}
	if b := l.block(key); b != nil && (b.checkpoint != nil || b.Filler != nil) {
		return false
	}
	x := l.find(residentTierShort, key)
	return x == nil || residentWorkClosed(x.Status)
}

func (w *World) residentMarketValue(e *entity, state residentDecisionState) (float64, string) {
	r := e.aiActor.resident
	if e.party != nil {
		return 0, ""
	}
	offer, door := w.residentBestTownSale(e)
	if offer.shop == nil {
		if w.canResidentOpenVendor(e) && len(w.residentVendorStock(e)) > 0 {
			return 1.7, "在村里用原生摊位出售多余宠物或装备"
		}
		return 0, ""
	}
	shortfall := w.residentCashShortfall(e)
	if w.residentDeferProtectedSeaMarketReturn(e, shortfall) {
		return 0, ""
	}
	sale := max(offer.total, offer.batchTotal)
	if w.residentDeferTrainingSale(e, sale) {
		return 0, ""
	}
	// Batch small sales into the next visit when there is room for more
	// drops and enough cash to keep training.
	c := r.circuit
	if e.floor != c.villageFloor && e.floor != c.homeFloor && e.floor != c.clinicFloor &&
		!residentShopInterior(e) && state.FreeBag >= 5 && state.Spendable >= state.Reserve && sale < 2*state.Reserve {
		return 0, ""
	}
	value := .7 + min(3, float64(sale)/float64(max(100, state.Reserve)))
	if state.FreeBag < 5 {
		value += 2
	}
	if shortfall > 0 {
		value += 3 * min(1., float64(sale)/float64(shortfall))
	}
	reason := fmt.Sprintf("去%s出售闲置货物，这趟预计可收 %d 石币", offer.shop.name, sale)
	if state.ReviewShortfall >= residentCashMaterialShortfall && !state.ProbationDue.IsZero() {
		if eta, ok := w.residentTownSaleETA(e, offer.shop, door); ok && eta <= state.ProbationDue.Sub(w.now()) {
			coverage := float64(min(sale, state.ReviewShortfall)) / float64(state.ReviewShortfall)
			value += (2.5 - min(2, eta.Seconds()/120)) * coverage
			reason += fmt.Sprintf("，预计 %.1f 分钟可回款，复审前可补 %d/%d 石币",
				eta.Minutes(), min(sale, state.ReviewShortfall), state.ReviewShortfall)
		}
	}
	if offer.shop.floor == c.marketFloor {
		if points := w.residentSupplyRecoveryPoints(e, shortfall, offer.total, true); points > 0 {
			value += .5 * float64(points)
			reason += fmt.Sprintf("，预计补齐储备并获 %d 行为分", points)
		}
	}
	return value, reason
}

func (w *World) residentDeferTrainingSale(e *entity, sale int) bool {
	r := e.aiActor.resident
	if sale <= 0 || w.residentCashShortfall(e) > 0 || w.freeBagSlots(e) < 5 || w.game.Battle == nil {
		return false
	}
	threshold := 2 * w.residentCashReserve(e)
	abu := &residentDungeons[1]
	if sale < threshold && r.intent.Goal == "pet" &&
		(r.trainingRoute == abu || residentDungeonAt(e.floor) == abu) &&
		w.residentAbuPetPractice(e).target > 0 {
		// The walk and stairs are part of the investment, even before
		// the active pet reaches the encounter where it earns XP.
		return true
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || !w.residentTrainingSpotAllowed(e, area) {
		return false
	}
	// Give a training session time to establish itself. Keep a recent
	// productive measurement if an unrelated action interrupted its window.
	trial, now := &r.training, w.now()
	sample := trial.known[area.Index]
	training := trial.assigned && trial.floor == e.floor && trial.area == area.Index &&
		!trial.start.IsZero() && (trial.exp > w.Rules.scaleExp(1) || now.Sub(trial.start) < 90*time.Second)
	known := sample.Floor == e.floor && sample.Spot != nil && sample.Spot.XPPerMinute > 0 && sample.Score > 0 &&
		sample.Team == (e.party != nil) && abs(sample.Level-e.char.Level) < 3 && now.Before(sample.Until)
	if !training && !known {
		return false
	}
	for _, spot := range residentTrainingDestinations {
		if spot.script != nil && spot.floor == e.floor && spot.script.Destination.Encounter == area.Index {
			threshold = max(threshold, spot.script.TravelBudget)
		}
	}
	return sale < threshold
}

func (w *World) residentTownSaleETA(e *entity, shop *entity, entrance aiWaypoint) (time.Duration, bool) {
	r := e.aiActor.resident
	goal, handling := residentCounter(shop), 20*time.Second
	switch {
	case e.floor == shop.floor:
	case e.floor == r.circuit.villageFloor:
		goal, handling = entrance, 45*time.Second
	case e.floor == fishingOutskirts:
		// The gate leg is checked directly. Leave a margin for crossing
		// the village and reaching the buyer on the other side.
		goal, handling = r.circuit.returnVillage[r.doorOffset], 3*time.Minute
	default:
		return 0, false
	}
	if goal.reached(e.x, e.y) {
		return handling, true
	}
	steps := len(w.searchAIResidentPath(e, e.x, e.y, goal, 85))
	if steps == 0 {
		return 0, false
	}
	return handling + time.Duration(steps)*residentStepGap, true
}

func (s residentDecisionState) livelihoodAdjustment(goal string, readyToTrain bool) float64 {
	// Liquidity is distinct from score. Spending the clinic reserve cannot
	// be made acceptable by a high lifetime balance.
	shortfall := 1 - float64(s.Spendable)/float64(max(1, s.Reserve))
	shortfall = max(0, shortfall)
	switch goal {
	case "market", "freight":
		if readyToTrain {
			return 0
		}
		return 4 * shortfall
	case "forage":
		if s.Gold < s.Reserve+s.Debt {
			return 4.8
		}
		return 1.6 * shortfall
	case "explore":
		if readyToTrain {
			return 0
		}
		return -2.5 * shortfall
	case "craft", "script":
		return -2.5 * shortfall
	case "help":
		if s.Recovery < 4 {
			return -2 * shortfall
		}
	}
	return 0
}

func (w *World) residentForageAvailable(e *entity, hp int) bool {
	r := e.aiActor.resident
	if w.game.Battle == nil || w.Rules.EncounterRate <= 0 || r.returning || e.party != nil ||
		w.freeBagSlots(e) < residentForageSlots || hp < residentForageMinHP || r.defeats > 0 || residentHasFreight(e) {
		return false
	}
	c := r.circuit
	if e.floor != c.villageFloor && e.floor != c.homeFloor && e.floor != fishingOutskirts {
		return false
	}
	_, ok := w.residentForageSpot(e)
	return ok
}

func (w *World) residentForageSpot(e *entity) (aiWaypoint, bool) {
	r := e.aiActor.resident
	training := r.circuit.training
	// Expeditions replace their exploration anchor as they progress. An
	// emergency food run still starts by the resident's own village gate.
	switch r.circuit.villageFloor {
	case fishingVillage:
		training = fishingCircuit.training
	case samugirCircuit.villageFloor:
		training = samugirCircuit.training
	}
	floor := w.game.Floors[fishingOutskirts]
	if floor == nil {
		return aiWaypoint{}, false
	}
	if r.circuit.villageFloor == samugirCircuit.villageFloor &&
		e.char.Level >= 24 && w.residentCashShortfall(e) >= residentCashMaterialShortfall {
		// All groups here drop ordinary meat, unlike the village gate
		// where a common group has no saleable meat at all.
		spot := aiWaypoint{x: 581, y: 538}
		area := w.residentForageArea(e, spot.x, spot.y)
		if area != nil && area.Index == 65 && w.game.Tiles.Walkable(floor, spot.x, spot.y) {
			if e.floor != fishingOutskirts || spot.reached(e.x, e.y) ||
				max(abs(e.x-spot.x), abs(e.y-spot.y)) <= 72 &&
					(r.destination == spot && r.pathFloor == e.floor && len(r.path) > 0 ||
						len(w.searchAIResidentPath(e, e.x, e.y, spot, 84)) > 0) {
				return spot, true
			}
		}
	}
	for _, side := range []int{r.doorOffset, 1 - r.doorOffset} {
		spot := training[side]
		spot.radius = 0
		if e.floor == fishingOutskirts {
			distance := max(abs(e.x-spot.x), abs(e.y-spot.y))
			if distance > 38 {
				if distance > 64 || w.residentCashShortfall(e) <= 0 {
					continue
				}
				if len(w.searchAIResidentPath(e, e.x, e.y, spot, 80)) == 0 {
					// A shore can split a single encounter area. Stay on this
					// bank and hunt the same safe groups, without crossing a warp.
					area := w.residentForageArea(e, spot.x, spot.y)
					if area == nil {
						continue
					}
					var bank aiWaypoint
					match := func(x, y int) bool {
						if max(abs(x-spot.x), abs(y-spot.y)) > 10 || w.game.Battle.AreaAt(e.floor, x, y) != area {
							return false
						}
						bank = aiWaypoint{x: x, y: y}
						return true
					}
					if len(w.findAIPath(e, e.x, e.y, spot, 80, true, match)) == 0 {
						continue
					}
					spot = bank
				}
			}
		}
		// Evaluate the terrain like the resident movement planner. Other
		// residents do not invalidate the route every time they cross it.
		_, warp := w.game.WarpAt(fishingOutskirts, spot.x, spot.y)
		if !warp && w.game.Tiles.Walkable(floor, spot.x, spot.y) &&
			(e.floor != fishingOutskirts || w.residentWalkable(e, spot.x, spot.y)) &&
			w.residentForageArea(e, spot.x, spot.y) != nil {
			return spot, true
		}
	}
	return aiWaypoint{}, false
}

func (w *World) residentForageArea(e *entity, x, y int) *data.EncountArea {
	return w.residentForageAreaWithin(e, x, y, min(12, e.char.Level+3))
}

func (w *World) residentForageAreaWithin(e *entity, x, y, maxLevel int) *data.EncountArea {
	bd := w.game.Battle
	area := bd.AreaAt(fishingOutskirts, x, y)
	if area == nil || area.ProbMax <= 0 || w.residentRecentTrainingDanger(e, e.aiActor.resident.training.known[area.Index]) {
		return nil
	}
	weak, total, meat := 0, 0, false
	for i, id := range area.Groups {
		group := bd.Groups[id]
		if group == nil || area.GroupProbs[i] <= 0 ||
			group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) ||
			group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, enemyID := range group.Enemies {
			enemy, weight := bd.Enemies[enemyID], group.Probs[j]
			if enemy == nil || weight <= 0 {
				continue
			}
			total += weight
			if enemy.LvMax <= maxLevel {
				weak += weight
			}
			for k, itemID := range enemy.Items {
				if enemy.ItemProbs[k] > 0 && residentMeat(w.game.Items[itemID]) {
					meat = true
				}
			}
		}
	}
	if total > 0 && weak == total && meat {
		return area
	}
	return nil
}

func (w *World) forageResidentMeat(e *entity) bool {
	hp, _ := w.maxHPMP(e)
	if !w.residentForageAvailable(e, decisionHP(e.char.HP, hp)) {
		return false
	}
	spot, _ := w.residentForageSpot(e)
	return w.walkResidentForage(e, spot)
}

func (w *World) stepResidentEmergencyForage(e *entity) bool {
	r := e.aiActor.resident
	c := r.circuit
	if !w.aiActors.adaptiveTraining || w.game.Battle == nil || w.Rules.EncounterRate <= 0 ||
		e.char.Level < 30 || e.char.HP < 60 || r.defeats >= 2 || e.party != nil ||
		r.script != nil || residentHasFreight(e) || !w.strandedResident(e) || w.freeBagSlots(e) < residentForageSlots {
		return false
	}
	if e.floor != c.villageFloor && e.floor != c.homeFloor && e.floor != c.clinicFloor && e.floor != fishingOutskirts {
		return false
	}
	spot, ok := w.residentForageSpot(e)
	if !ok || w.residentForageAreaWithin(e, spot.x, spot.y, 6) == nil {
		return false
	}
	if r.returning || e.aiActor.goal != "打猎攒口粮和补给钱" {
		w.recordAIProfile(e.aiActor, "生计应对", "暂时付不起治疗费用，先在村口打低级怪找口粮")
	}
	r.returning = false
	r.nativeRouteID, r.trainingRoute = "", nil
	return w.walkResidentForage(e, spot)
}

func (w *World) walkResidentForage(e *entity, spot aiWaypoint) bool {
	r := e.aiActor.resident
	w.pauseResidentTraining(e)
	e.aiActor.goal = "打猎攒口粮和补给钱"
	markResidentActivity(e, activityForage)
	switch e.floor {
	case r.circuit.homeFloor:
		w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
	case r.circuit.villageFloor:
		w.walkAIResident(e, r.circuit.leaveVillage[r.doorOffset])
	case r.circuit.clinicFloor:
		w.walkAIResident(e, r.circuit.leaveClinic[r.doorOffset])
	default:
		area := w.residentForageArea(e, spot.x, spot.y)
		if w.game.Battle.AreaAt(e.floor, e.x, e.y) == area {
			w.walkResidentPracticeArea(e, spot, area.Index)
		} else {
			w.walkAIResident(e, spot)
		}
	}
	return true
}

// A strong battle pet does not fill the riding slot. Check the exact target
// at the destination: another species in the same group won't be caught.
func (w *World) residentFirstMountRoute(e *entity, t arrivalTarget) bool {
	if t.pet == "" || e.char.Level < 18 || e.pets.Ride >= 0 || w.game.Ride == nil || w.game.Battle == nil {
		return false
	}
	area := w.game.Battle.AreaAt(t.floor, t.x, t.y)
	if area == nil || w.residentMountInArea(e, w.game.Battle, *area, t.pet) == nil {
		return false
	}
	for _, group := range [][]*Pet{e.pets.Pets[:], e.pets.Pool} {
		for _, pet := range group {
			if pet != nil && w.rideRequirements(e, pet, false) == "ok" {
				return false
			}
		}
	}
	return true
}
