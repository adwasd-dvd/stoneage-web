package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// The resident planner decides when a clinic visit or a charm treatment is
// worth it; the visit itself runs the shared care scripts (care_scripts.go)
// through the assist executor's internal entry, as a player's would.

// residentCharmPurpose is why more charm is worth buying now, or "".
// Charm makes replacement captures and weaker reserve pets practical, or
// lifts the loyalty a training route requires, or brings a pet that would
// turn on its owner back to the safe line (#633). Once the roster has a
// reliable pet, stop spending on charm.
func (w *World) residentCharmPurpose(e *entity) string {
	if e.char.Charm < 25 && w.residentNeedsReplacementPet(e) && w.residentUsefulCharmTreatment(e) {
		return "恢复魅力准备捕宠"
	}
	if route := w.residentCharmTrainingRoute(e); route != "" {
		return "恢复魅力准备走" + route
	}
	if pet := w.residentLoyaltyCharmPet(e); pet != nil {
		return residentLoyaltyCharmPurpose(pet)
	}
	return ""
}

func (w *World) startResidentCharmScript(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	c := r.circuit
	if r.sharedAssist != nil || e.char.Charm >= 100 || e.party != nil || e.busy() ||
		r.returning || r.script != nil || r.nativeRouteID != "" || now.Before(r.nextCharmCare) ||
		residentHasFreight(e) || r.credit.FreightStake > 0 {
		return false
	}
	purpose := w.residentCharmPurpose(e)
	if purpose == "" {
		r.nextCharmCare = now.Add(30 * time.Second)
		return false
	}
	if w.careStylist(c) == nil {
		r.nextCharmCare = now.Add(10 * time.Minute)
		return false
	}
	if e.floor != c.clinicFloor {
		if _, reason := careApproach(e, c, r.doorOffset); reason != "" {
			return false
		}
	}
	run, _ := w.holdResidentAssist(e, proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: e.char.Gold}, charmCareScript.Title)
	if run == nil {
		r.nextCharmCare = now.Add(3 * time.Minute)
		return false
	}
	run.task.care.purpose = purpose
	e.aiActor.goal = "找美容师" + purpose
	return true
}

// startResidentClinicScript runs the clinic visit of a resident returning
// to town. A resident with nothing to treat skips the visit.
func (w *World) startResidentClinicScript(e *entity) bool {
	r := e.aiActor.resident
	if r.sharedAssist != nil {
		// Another task holds the resident; the trip is not used up.
		return false
	}
	if !w.residentNeedsClinic(e) {
		r.clinicVisited = true
		return false
	}
	run, result := w.holdResidentAssist(e, proto.AssistTaskControl{ID: clinicCareScript.ID}, clinicCareScript.Title)
	if run == nil {
		// One attempt per return trip, as at the nurse's counter.
		r.clinicVisited = true
		w.recordAIProfile(e.aiActor, "脚本未完成", clinicCareScript.Title+" · "+result.Detail)
		w.saveAIActor(e)
		return false
	}
	e.aiActor.goal = "回医院治疗"
	return true
}

// stepResidentCare is the care branch of stepResidentSharedAssist, on the
// resident's own step. It drives the executor at the resident's pace. A care
// script that waits for a decision, or has run for careMaxRun, is ended and
// its outcome handed back to the planner. It reports whether the step was
// used by the care script.
func (w *World) stepResidentCare(e *entity, run *residentSharedAssist) bool {
	r := e.aiActor.resident
	task, used := run.task, false
	clinic := w.activeHeroBagClinic(e, run)
	if e.assistTask != task && (task.state == "running" || task.state == "paused") {
		// The entity lost the task without it ending (a restart or a
		// respawn that kept the hold). The visit never happened: let the
		// planner start it again rather than count the trip as visited.
		w.closeResidentSharedAssist(e.aiActor, run, "")
		return false
	}
	if e.assistTask == task {
		stuck := task.state == "paused" && !task.resume.auto()
		if !stuck && w.now().Sub(task.care.started) < careMaxRun {
			// The resident's paced step drives the shared executor.
			w.advanceAssistTask(e, task)
			// Resident care walks synchronously. Only this run's native
			// clinic entry can advance the unpaid return's marker.
			if clinic != nil && clinic.phase == heroBagClinicApproach && e.assistTask == task &&
				e.floor == fishingClinic && e.moveEpoch == clinic.epoch+1 {
				clinic.phase = heroBagClinicInside
			}
			if e.assistTask == task {
				return true
			}
			used = true // it ended on this step: settle below
		} else {
			if e.fight != nil || task.answering {
				return true
			}
			if !stuck {
				task.reason = assistReasonFailed
				task.detail = "十分钟仍未完成"
			}
			w.finishPlayerAssistTask(e, "stopped", task.detail)
		}
	}
	run.lastResult = task.result()
	w.closeResidentSharedAssist(e.aiActor, run, "")
	result := run.lastResult
	script := careScriptFor(run.care)
	switch run.care {
	case careClinic:
		// As before, one attempt per return trip: the resident then goes
		// home whether or not the fee could be paid.
		r.clinicVisited = true
		if clinic != nil && clinic.phase == heroBagClinicInside && used && result.State == assistTaskCompleted &&
			task.care.treated && !w.residentReturnNeedsClinic(e) {
			clinic.phase = heroBagClinicTreated
		}
	case careCharm:
		if result.State != assistTaskCompleted {
			r.nextCharmCare = w.now().Add(3 * time.Minute)
		}
	case careSupply:
		if result.State == assistTaskCompleted && run.afterSupply != nil {
			run.afterSupply.until = w.now().Add(30 * time.Second)
			r.afterSupply = run.afterSupply
		} else if result.State != assistTaskCompleted {
			r.nextSupplyRetry = w.now().Add(2 * time.Minute)
			if s := task.care.supply; s != nil && s.onFail != nil {
				s.onFail(w, e, result.Detail)
			}
		}
	}
	if result.State != assistTaskCompleted {
		w.recordAIProfile(e.aiActor, "脚本未完成", script.Title+" · "+result.Detail)
	}
	w.saveAIActor(e)
	return used
}

// Check readiness before reserving a trial as well as before starting the run.
func (r *aiResident) canStartSupply(now time.Time) bool {
	return r.sharedAssist == nil && !now.Before(r.nextSupplyRetry)
}

// Only the last failed outdoor approach is cached, never a purchase.
// A position change or an opening at either door invalidates it early.
type residentSupplyGateMiss struct {
	x, y, village int
	blocked       [2]bool
	until         time.Time
}

func (w *World) supplyGateBlockers(e *entity, c *aiResidentCircuit) (blocked [2]bool) {
	for i, door := range c.returnVillage {
		occupied, eligible := w.assistWalkOccupancy(e, door)
		blocked[i] = occupied || !eligible
	}
	return blocked
}

// Check the actual outdoor walk before reserving the executor. A failed
// probe leaves no task or purchase to retry. The next attempt sees any
// change of location or blockage, even at the same quoted shop.
func (w *World) residentSupplyGate(e *entity, lines []supplyLine) (int, bool) {
	c, side := w.supplyCircuit(e)
	for _, line := range lines {
		if line.shop.floor != e.floor && !onCircuit(c, line.shop.floor) {
			return 0, false
		}
	}
	r, now := e.aiActor.resident, w.now()
	if miss := r.supplyGateMiss; miss != nil && now.Before(miss.until) && miss.x == e.x && miss.y == e.y &&
		miss.village == c.villageFloor && miss.blocked == w.supplyGateBlockers(e, c) {
		return 0, false
	}
	for _, entrance := range []int{side, 1 - side} {
		door := c.returnVillage[entrance]
		wp, ok := w.game.WarpAt(e.floor, door.x, door.y)
		if !ok || wp.Free != "" || wp.Period != "" || wp.ToFloor != c.villageFloor || door.exitFloor != c.villageFloor {
			continue
		}
		if door.reached(e.x, e.y) || len(w.aiResidentPath(e, door)) > 0 {
			r.supplyGateMiss = nil
			return entrance, true
		}
	}
	// Match walkAIResidentWithWarp's no-path interval without delaying
	// a different supply task or counting a failed script.
	r.supplyGateMiss = &residentSupplyGateMiss{x: e.x, y: e.y, village: c.villageFloor,
		blocked: w.supplyGateBlockers(e, c), until: now.Add(5 * time.Second)}
	return 0, false
}

// holdResidentSupply runs the shared resupply script (supply_scripts.go) for
// an order the resident's planner decided. onBought follows each purchase
// and onFail a run that did not finish, after the resident's own notes.
func (w *World) holdResidentSupply(e *entity, lines []supplyLine, goal string,
	onBought func(w *World, e *entity, line supplyLine, spent int), onFail func(w *World, e *entity, detail string), source ...*activities.Script) bool {
	r, now := e.aiActor.resident, w.now()
	if len(lines) == 0 || !r.canStartSupply(now) {
		return false
	}
	outside := e.floor == fishingOutskirts && lines[0].shop.floor != e.floor
	var entrance int
	if outside {
		var ok bool
		if entrance, ok = w.residentSupplyGate(e, lines); !ok {
			return false
		}
	}
	if len(lines) == 1 {
		line := &lines[0]
		if q := line.ledgerOrder; q != nil && q.directFlight() {
			if l := r.workLedger; l != nil {
				if b := l.block(q.fact.Work); b != nil && b.checkpoint != nil && b.checkpoint.run == q.run {
					line.paidBagOrder = w.paidBagFlightOrder(e, q.run.script, b.checkpoint, *line)
				}
			}
		} else if line.ledgerOrder == nil && len(source) > 0 && source[0] != nil {
			p := source[0]
			if l := r.workLedger; l != nil {
				if b := l.block("script:" + p.ID); b != nil {
					line.paidBagOrder = w.paidBagFlightOrder(e, p, b.checkpoint, *line)
				}
			}
		}
	}
	var program *activities.Script
	if w.experienceLearningEnabled() && len(lines) == 1 && lines[0].category == supplyItem {
		if len(source) > 0 {
			program = source[0]
		} else {
			program = w.experienceSupplySource(e, lines[0])
		}
	}
	supply := &playerAssistSupply{lines: lines, onFail: onFail,
		onBought: func(w *World, e *entity, line supplyLine, spent int) {
			w.noteFreightPayment(e, line.freightReceipt, spent)
			w.noteResidentSupplyBought(e, line, spent)
			if program != nil {
				w.noteExperiencePurchase(e, program, line, spent)
			}
			if onBought != nil {
				onBought(w, e, line, spent)
			}
		}}
	if program != nil && w.startResidentExperienceSupply(e, program, supply, goal) {
		return true
	}
	r.pendingSupply = supply
	run, result := w.holdResidentAssist(e, proto.AssistTaskControl{ID: villageSupplyScript.ID, ConfirmGold: true,
		GoldLimit: w.residentDiscretionaryGold(e)}, villageSupplyScript.Title)
	r.pendingSupply = nil
	if run == nil {
		r.nextSupplyRetry = now.Add(2 * time.Minute)
		w.recordAIProfile(e.aiActor, "脚本未完成", villageSupplyScript.Title+" · "+result.Detail)
		if onFail != nil {
			onFail(w, e, result.Detail)
		}
		w.saveAIActor(e)
		return false
	}
	if outside {
		run.task.care.side = entrance
	}
	e.aiActor.goal = goal
	return true
}

// noteResidentSupplyBought keeps the resident's history and spacing rules
// for a purchase: the energy medicine waits five minutes; gear ten, unless
// the trip is filling both basic slots.
func (w *World) noteResidentSupplyBought(e *entity, line supplyLine, spent int) {
	r, now := e.aiActor.resident, w.now()
	name := line.good.def.Name
	switch line.category {
	case supplyPetFood:
		w.recordAIProfile(e.aiActor, "养宠", "购买"+name)
	case supplyGear, supplyEnergy, supplyCamp:
		w.recordAIProfile(e.aiActor, "补给", fmt.Sprintf("向%s买%s ×%d，花 %d 石币", line.shop.name, name, line.count, spent))
	}
	switch line.category {
	case supplyEnergy:
		r.nextEnergySupply = now.Add(5 * time.Minute)
	case supplyGear:
		if !residentGearFillsBoth(e, line.good.def) {
			r.nextGearSupply = now.Add(10 * time.Minute)
		}
		w.equipResidentLoot(e)
	}
	w.saveAIActor(e)
}

// startResidentSupplyScript is the resident's own resupply decision: gear
// when it is missing a basic piece before an expedition or an upgrade would
// fix a failed training build, and energy medicine below half energy with a
// recovery spirit to use it (residentSupplyAt). The trip itself is the
// shared script.
func (w *World) startResidentSupplyScript(e *entity) bool {
	return w.startResidentSupply(e, false, false)
}

func (w *World) startResidentSupply(e *entity, gearSelected, deferGear bool) bool {
	r, p, now := e.aiActor.resident, e.aiActor, w.now()
	if r.sharedAssist != nil || r.script != nil || r.returning || e.party != nil || e.char.Level < 10 {
		return false
	}
	// At the north exit even an outdoor resident is close enough to
	// shop. Resolve the pending walk before leaving its saved position.
	if e.floor == fishingOutskirts && sotWalkCheckpoint(r.scriptCheckpoint) && w.aiActors.adaptiveTraining && w.residentIslandQuestReady(e) {
		return false
	}
	// A routine equipment trip would leave Marina before the
	// resident can rank its return ticket, departure or prize. Defer
	// only while that leg is actionable. Clinic care runs independently.
	if e.floor == fishingVillage {
		b, next := sotProgress(e)
		if b == 0 && (next == 4 || next == 5) {
			if a, value := w.residentSOT(e); value > 0 && (a.ID == sotPrefix+"C-4" || a.ID == sotCWalkQuest(5)) {
				return false
			}
		}
		if b == 1 && next >= 10 {
			if a, value := w.residentSOT(e); value > 0 && (a.ID == sotMarinaPurchase || a.ID == sotMarinaQuest || a.ID == sotReturnGateQuest || next >= 12) {
				return false
			}
		}
	}
	c := r.circuit
	gearDue, energyDue := !deferGear && !now.Before(r.nextGearSupply), !now.Before(r.nextEnergySupply)
	// Let an accepted Phoenix trip compete before optional shopping eats its fare.
	if gearDue && !gearSelected && w.shinkuBeforeOptionalSpending(e) {
		gearDue = false
	}
	// Keep the selected Phoenix trip's ticket budget out of optional gear.
	if gearDue && !gearSelected && now.Before(r.intent.Until) && w.shinkuDepartureReady(e, residentSelectedBid(r.intent)) {
		gearDue = false
	}
	// Give a ready resident a chance to compare the trip before optional
	// equipment shopping takes it away from the village ticket counter.
	if gearDue && !gearSelected && e.floor == fishingVillage && e.eventDone(4) && !e.eventDone(31) &&
		r.compareBrothersBeforeGear(now) {
		if plan, ok := playerAssistPlan(playerQuestPrefix + "five-brothers"); ok {
			if _, ready := w.residentQuestTravelQuote(e, plan); ready {
				gearDue = false
			}
		}
	}
	if gearDue && w.quarryAtHome(e) {
		if _, leg := w.residentMarefiaLeg(e); leg == mmQuarryTicket {
			gearDue = false
		}
	}
	if e.floor == fishingVillage && (w.savingResidentQuestFare(e) || w.fundedQuestInVillage(e)) {
		gearDue = false
	}
	// Let a prepared resident rank the trip or claim on rejoin before
	// an optional gear purchase. Keep energy care.
	if gearDue && e.floor == fishingVillage && w.rescueNeedsLastSlot(e) {
		gearDue = false
	}
	if gearDue && (w.shinzoDepartureReady(e) || w.shinzoClaimPending(e) && e.pets.freeCount() == 1 && w.shinzoLeg(e) == shinzoGrandma) {
		gearDue = false
	}
	// A free return to the registrar can compete with other goals before
	// optional gear shopping moves the resident away. Keep energy care.
	if gearDue && e.floor == fishingVillage && r.lastScript == abuToMarina {
		if a, v := w.residentSOT(e); v > 0 && a.ID == sotApproachQuest {
			gearDue = false
		}
	}
	// Let a ready pair compete for a departure before an optional
	// gear shop takes the resident off the village map.
	if gearDue && e.floor == c.villageFloor && e.pets != nil && hasMatureMarefia(e) && !w.petCaveRetryHeld(e, "dark-cave-entry") && w.residentBlessingCandidate(e, nil) != nil {
		if trip, ok := w.petCaveTravel(e); ok && trip.Target.Action == "feather" {
			entry, _ := playerAssistPlan(playerQuestPrefix + "dark-cave-entry")
			if _, canBuy := w.residentQuestTravelQuote(e, entry); trip.Blocked == "" || canBuy {
				gearDue = false
			}
		}
	}
	// Do not divert a selected flower transfer to the gear shop between
	// the village entrance and the counter. Energy and clinic care still run.
	if gearDue && e.floor == fishingVillage && residentSelectedBid(r.intent).Quest == flowerDeparture && w.northFlowerReady(e) && w.residentIslandQuestReady(e) && w.shellFlowerEligibility(e) == "" && (w.hasItem(e, 13061) || w.planFlowerDeparture(e).value > 0) {
		gearDue = false
	}
	var categories []supplyCategory
	goal := ""
	switch e.floor {
	case fishingOutskirts:
		goal = w.residentOutskirtsGearTrip(e)
		if goal == "" {
			return false
		}
		categories = []supplyCategory{supplyGear}
		if energyDue {
			categories = append(categories, supplyEnergy)
		}
	case c.villageFloor, c.gearShopFloor, c.clinicFloor:
		if gearDue {
			categories = append(categories, supplyGear)
		}
		if energyDue {
			categories = append(categories, supplyEnergy)
		}
		if e.floor == c.clinicFloor && len(categories) == 2 {
			categories = []supplyCategory{supplyEnergy, supplyGear}
		}
	default:
		return false
	}
	budget := w.residentDiscretionaryGold(e)
	// Resupply runs before the selected skill. Leave its fare intact when
	// a replenished script can start here.
	if script := w.residentGapScript(e); script != nil && now.Before(r.intent.Until) && residentSelectedBid(r.intent).Script == script.ID {
		if start, ok := w.residentScriptStart(e, script); ok && start.reached(e.x, e.y) {
			budget = min(budget, max(0, e.char.Gold-script.Requirements().Gold))
		}
	}
	lines := w.supplyOrder(e, c, categories, budget)
	if len(lines) == 0 {
		return false
	}
	if goal == "" {
		switch {
		case len(lines) > 1:
			goal = "回村补给：装备和气力药"
		case lines[0].category == supplyGear:
			goal = "进店比较武器、防具和精灵"
		default:
			goal = "去医院补气力药"
		}
	}
	if goal == "回村升级装备，再试原练级路线" && p.goal != goal {
		def := lines[0].good.def
		w.recordAIProfile(p, "战力准备", fmt.Sprintf("比较%s · 报价 %d 石币，能补足失败配置，先回店查看", def.Name, lines[0].good.price))
	}
	return w.holdResidentSupply(e, lines, goal, nil, func(w *World, e *entity, _ string) {
		// As before, a trip that could not reach or buy waits two minutes.
		r := e.aiActor.resident
		retry := w.now().Add(2 * time.Minute)
		for _, line := range lines {
			if line.category == supplyGear {
				r.nextGearSupply = retry
			} else {
				r.nextEnergySupply = retry
			}
		}
	})
}

// residentOutskirtsGearTrip is why a resident near the village door should
// turn back for gear, or "": an upgrade in stock would fix the build that
// just failed to train here, or a basic weapon or armour is missing before a
// native expedition.
func (w *World) residentOutskirtsGearTrip(e *entity) string {
	r, now := e.aiActor.resident, w.now()
	c := r.circuit
	if e.char.Level < residentGearPreparationLevel || now.Before(r.nextGearSupply) ||
		r.nativeRouteID != "" || r.trainingRoute != nil || residentHasFreight(e) {
		return ""
	}
	door := c.returnVillage[r.doorOffset]
	if max(abs(e.x-door.x), abs(e.y-door.y)) > supplyApproachRange {
		return ""
	}
	if r.training.noPracticeFloor == e.floor && now.Before(r.training.noPracticeUntil) &&
		max(abs(e.x-r.training.noPracticeAt.x), abs(e.y-r.training.noPracticeAt.y)) < 12 {
		if need := w.residentTrainingSupportNeed(e); need != nil {
			offer := w.residentSupplyAt(e, c.gearShopFloor, false)
			if offer.shop != nil {
				def := offer.good.def
				slot := residentGearSlot(e, def, w.residentItemValue)
				if slot >= 0 && w.residentGearBuildInvestment(e, def, slot, *need) {
					return "回村升级装备，再试原练级路线"
				}
			}
		}
	}
	// The settlement can precede the next ledger observation. Protect
	// the ticket on the field step as well as after the resume is queued.
	if w.savingResidentQuestFare(e) || w.fundedHuntReturn(e) || e.inv[data.SlotArm] != nil && e.inv[data.SlotBody] != nil {
		return ""
	}
	if _, ready := w.residentNativeTrainingDestination(e); !ready {
		return ""
	}
	if offer := w.residentSupplyAt(e, c.gearShopFloor, false); offer.shop != nil && fillsResidentBasicGear(e, offer.good.def) {
		return "远行前回村补齐武器或护甲"
	}
	return ""
}

// Protect the selected quest's budget on both sides of the gate.
// Clinic care and gear needed after a failed fight still take priority.
func (w *World) savingResidentQuestFare(e *entity) bool {
	return w.residentFareBlock(e) != nil
}

func (w *World) residentFareBlock(e *entity) *residentWorkBlock {
	r, now := e.aiActor.resident, w.now()
	g := r.earnGoal
	if g == nil || !now.Before(g.Until) || e.char.Gold >= g.Target || r.circuit == nil || r.circuit.villageFloor != fishingVillage ||
		w.residentLedgerMode() != residentLedgerOn || r.workLedger == nil || r.workLedger.fromPreviousLife(e) {
		return nil
	}
	for i := range r.workLedger.Blocked {
		b := &r.workLedger.Blocked[i]
		if b.Reason == residentBlockGold && b.earnQuest != "" && b.NeedGold == g.Target && b.earnStartUntil.Equal(g.Until) && g.For == residentLedgerQuestTitle(b.earnQuest) {
			program := w.aiActors.activityScripts[b.earnQuest]
			if program != nil && program.ID == b.Bid.Script && program == w.aiActors.scripts[b.Bid.Script] {
				return b
			}
			return nil
		}
	}
	return nil
}

func (w *World) fundedQuestInVillage(e *entity) bool {
	l := e.aiActor.resident.workLedger
	return e.floor == fishingVillage && l != nil && l.Resume != nil && l.Resume.fundedActivity() && w.residentLedgerMode() == residentLedgerOn && !l.fromPreviousLife(e) && !w.staleFundedActivity(l.Resume, w.now())
}

func (w *World) fundedHuntReturn(e *entity) bool {
	r := e.aiActor.resident
	g, l, now := r.gateFare, r.workLedger, w.now()
	if e.floor != fishingOutskirts || g == nil || e.char.Gold < g.Target || !now.Before(r.gateForageUntil) || !now.Before(g.Until) || w.residentLedgerMode() != residentLedgerOn || l == nil || l.fromPreviousLife(e) {
		return false
	}
	if res := l.Resume; res != nil {
		return res.modelHunt == g && res.fundedActivity() && !w.staleFundedActivity(res, now)
	}
	for i := range l.Blocked {
		if b := &l.Blocked[i]; b.modelFare == g && b.modelFunded && b.earnStartUntil.Equal(g.Until) {
			return true
		}
	}
	return false
}

// Match chooseResidentIntent's two deadlines. An expired goal still has
// its old name until the next decision replaces it.
func (r *aiResident) compareBrothersBeforeGear(now time.Time) bool {
	if now.Before(r.nextPetQuest) {
		return false
	}
	if now.Before(r.intent.Until) {
		return residentSelectedBid(r.intent).Quest == "five-brothers"
	}
	return !now.Before(r.nextIntent)
}

// Give the existing ticket plan one normal scoring opportunity before
// an optional errand can spend its fare or occupy its storage space.
func (w *World) shinkuBeforeOptionalSpending(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if e.floor != fishingVillage || !e.eventNow(40) || now.Before(r.intent.Until) || now.Before(r.nextIntent) {
		return false
	}
	b := residentBid{Goal: "quest", Quest: "shinku-cave"}
	_, storage := w.shinkuStock(e)
	return !w.residentWorkBlocked(e, b) && (storage || w.shinkuDepartureReady(e, b) || w.shinkuSaleWindow(e, b) > 0)
}
