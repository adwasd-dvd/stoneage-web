package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
)

func residentScriptIsTransport(p *activities.Script) bool {
	if isSeaPass(p.ID) {
		return true
	}
	if p.Category == "练级" || p.Category == "抓宠" {
		return false
	}
	// A walking handoff is not a quest reward. Imported routes can put
	// the handoff notice after the coordinates, regardless of folder.
	if p.Category == "任务" && strings.Contains(p.Purpose, "仅带路，") {
		// MM scenery routes have a resident arrival action (drop, talk,
		// recover the pet). Only the player handoff is walk-only.
		if sceneryLevel(p.ID) != 0 {
			return false
		}
		return true
	}
	return p.Category == "交通" || p.StartFeather > 0 || strings.HasPrefix(p.Purpose, "沿旧脚本路线前往") ||
		strings.HasPrefix(p.Purpose, "从") && strings.Contains(p.Purpose, "前往")
}

// Price the trip together with a task the resident can actually continue
// after arrival. The projected position is only used to read the next step.
func (w *World) residentTransportOpportunity(e *entity, p *activities.Script, state residentDecisionState) (float64, string, string) {
	after := *e
	price := 0
	if p.StartFeather == 0 {
		if isSeaPass(p.ID) {
			if !w.residentScriptTripReady(e, p) {
				return 0, "", ""
			}
			price = seaPassFare
			after.char.Gold -= price
		} else if !w.canStartVillageWalk(e, p) {
			return 0, "", ""
		}
		d := w.importedAssistRoutes[p.ID]
		after.floor, after.x, after.y = d.floor, d.anchor.x, d.anchor.y
	} else {
		if p.StartFeather < 0 || p.StartFeather == e.floor || p.ID == jiajiaMountFlight && w.automaticWarpBlocked(e) {
			return 0, "", ""
		}
		feather, quote := w.residentScriptFeatherQuote(e, p.StartFeather)
		if feather == nil {
			return 0, "", ""
		}
		price = quote
		args := strings.Fields(feather.Argument)
		after.floor, after.x, after.y = p.StartFeather, scriptNumber(args[2]), scriptNumber(args[3])
	}
	if w.game.Floors[after.floor] == nil {
		return 0, "", ""
	}
	best, reason, objective := 0.0, "", ""
	if p.ID == katanSamugirWalk && after.floor == 1000 {
		if m, ticket := w.katanPracticeReturn(e); m != nil && ticket < 0 && w.sotBridgeCanPass(e) && w.residentSeaPetRouteReady(e, e.pets.Battle) {
			best, reason, objective = 6-.45-float64(len(p.Code))/500, "步行过愿藏桥回萨村，"+marefiaPracticeGoal(m), katanPracticeTrip
		}
	}
	for _, plan := range residentActivities {
		if (p.ID == officeWalkID && plan.ID != "lumberjack-office") ||
			(isDreamGuide(p.ID) && !strings.HasPrefix(plan.ID, "dream-deliver-")) {
			continue
		}
		if nearby, ok := w.residentActivityStep(e, plan); ok && nearby.Blocked == "" && !w.residentQuestFinished(e, plan) {
			continue
		}
		step, ok := w.residentActivityStep(&after, plan)
		if !ok || step.Blocked != "" || w.residentQuestFinished(e, plan) {
			continue
		}
		// The projected arrival still carries the ticket consumed en route.
		if plan.ID == foobaPlan && step.Phase == "accept" && p.StartFeather == 3300 && w.residentQuestFeatherCount(e, "feather:3300") < 2 {
			continue
		}
		// The flight and its destination have different ledger keys. A
		// reachable landing must not bypass a hold on the actual quest.
		// Use the real resident for the holds, not the projected position.
		if p.StartFeather > 0 && (w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[plan.ID]) ||
			w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: plan.ID})) {
			continue
		}
		if p.StartFeather == 0 && !w.walkQuestReady(&after, plan, step) {
			continue
		}
		bid := w.residentQuestOpportunity(&after, plan, step, state)
		cost := .45 + float64(price)/float64(max(300, state.Spendable/4))
		if p.StartFeather == 0 {
			cost += float64(len(p.Code)) / 500
		}
		if rate := bid.value - cost; rate > best {
			best, reason, objective = rate, fmt.Sprintf("到达后可推进%s，羽毛实时报价 %d 石币", plan.Title, price), plan.ID
			if p.StartFeather == 0 {
				reason = "步行到达后可推进" + plan.Title
				if isSeaPass(p.ID) {
					reason = fmt.Sprintf("付 %d 石币过关后可推进%s", price, plan.Title)
				}
			}
		}
	}
	if p.ID == jiajiaMountFlight && e.floor == fishingVillage && p.StartFeather == 3000 && price <= w.residentDiscretionaryGold(e) {
		after.char.Gold -= price
		if hunt := w.jiajiaMountReady(&after); hunt != nil {
			cost := price
			if e.pets.free() < 0 {
				cost += petPoolCost(e)
			}
			// This is a one-time investment. Price it against spendable
			// cash like a pet deposit, not the recurring travel allowance.
			if rate := residentFirstMountValue - .45 - float64(cost)/float64(max(1, state.Spendable)); rate > best {
				return rate, fmt.Sprintf("去加加村捕捉首只骑宠贝鲁卡，交通和寄存预计 %d 石币", cost), jiajiaMountHunt
			}
		}
	}
	return best, reason, objective
}

const officeWalkID = "s2-8a38ecfe2916-walk874"

func verifiedVillageWalk(p *activities.Script, route *activities.NativeRoute) bool {
	if isDreamGuide(p.ID) {
		floor, digest := 42, "9d2c239c93f0bc7ec069b00a3085a097ea2db817ecb408241e7f7c6d5471c4c0"
		if p.ID == "s2-dde9cbd97260-day874" {
			floor, digest = 41, "5627c99b012e6a7b7b16d2f4926fdfd7c879b4cbeeab2b6198393d4e14984963"
		}
		return route.Destination.Floor == floor && route.Destination.At == (activities.Point{33, 42}) && fmt.Sprintf("%x", experienceSourceVersion(p)) == digest
	}
	if p.ID == officeWalkID {
		return route.Destination.Floor == 7024 && route.Destination.At == (activities.Point{16, 4}) &&
			fmt.Sprintf("%x", experienceSourceVersion(p)) == "717de9b0f146e4fab5e1501ead22432a1101a2e8e19ba07136d9a028f8e48652"
	}
	digest, ok := replayedVillageWalks[p.ID]
	return ok && p.Category == "交通" && p.StartFeather == 0 && p.Floor > 0 && route.Destination.Floor != p.Floor && !p.Composite() && residentTrialInstructions(p, true) && fmt.Sprintf("%x", experienceSourceVersion(p)) == digest
}

// Only the autonomous office objective promises a return. A player can
// still ask for the outbound walk alone and decide how to get back.
func (w *World) officeReturnGap(e *entity) string {
	if w.questFeatherWouldDiscardItems(e) {
		return "羽毛飞行会清除任务麦克风，请先处理麦克风或自行返村。"
	}
	if residentHasFreight(e) {
		return freightFeatherAdvice
	}
	if _, it := w.playerHeldFeather(e, fishingVillage); it == nil {
		return "返程建议带 1 张渔村羽毛（单人或全体均可），可在渔村或其他三大村提前购买。"
	}
	return ""
}

func (w *World) canStartVillageWalk(e *entity, p *activities.Script) bool {
	if isDreamGuide(p.ID) {
		d := w.importedAssistRoutes[p.ID]
		if d.program != p || !d.verifiedWalk || e.floor != p.Floor || e.party != nil ||
			!w.carryingDreamLight(e) || !w.dreamGateOpen(p.ID) || w.residentWaitingForGate(e, p.ID) ||
			w.residentTripCommitment(e) != "" || !w.residentUsesSharedExecutor(e, p) {
			return false
		}
		return w.dreamWalkReady(e, d, "")
	}
	if p.ID == officeWalkID {
		d := w.importedAssistRoutes[p.ID]
		return d.program == p && d.verifiedWalk && e.floor == p.Floor && e.party == nil && !e.eventDone(115) && !w.hasItem(e, 20198) && w.officeReturnGap(e) == "" && len(w.scriptShortfalls(e, p)) == 0
	}
	if p.Category != "交通" || p.Floor != e.floor {
		return false
	}
	_, ok := w.villageWalkGear(e, p)
	return ok
}

func (w *World) transportArrived(e *entity, p *activities.Script) bool {
	if p.StartFeather > 0 {
		return e.floor == p.StartFeather
	}
	d := w.importedAssistRoutes[p.ID]
	_, crossing := villageCrossings[p.ID]
	return d.program == p && (d.verifiedWalk || crossing) && e.floor == d.floor && e.x == d.anchor.x && e.y == d.anchor.y
}

func (w *World) walkQuestReady(e *entity, plan activities.Plan, step activities.Step) bool {
	if w.now().Before(e.aiActor.resident.nextPetQuest) || w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[plan.ID]) || !residentCanRunActivityWithParty(e, plan.ID) {
		return false
	}
	if w.fixedResidentReadyForRebirth(e) && !residentRebirthCavePlan(plan.ID) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: plan.ID}) {
		return false
	}
	_, blocked := w.residentActivityStartCheck(e, plan, step)
	return blocked == nil
}

// The resident may have changed pets, spent supplies or completed a
// delivery while the gate was closed. Recheck the projected guard step
// without requiring the resident to walk back to the original start.
func (w *World) dreamWalkReady(e *entity, d residentTrainingDestination, objective string) bool {
	hp, mp := w.maxHPMP(e)
	if !w.carryingDreamLight(e) || (e.char.HP >= 0 && e.char.HP*4 < hp*3) || e.char.MP*2 < mp || w.freeBagSlots(e) < 2 {
		return false
	}
	if objective != "" {
		after := *e
		after.floor, after.x, after.y = d.floor, d.anchor.x, d.anchor.y
		ready := false
		for _, plan := range residentActivities {
			if plan.ID != objective {
				continue
			}
			step, ok := w.residentActivityStep(&after, plan)
			ready = ok && step.Blocked == "" && !w.residentQuestFinished(e, plan) && w.walkQuestReady(&after, plan, step)
			break
		}
		if !ready {
			return false
		}
	}
	for _, guard := range w.floors[d.floor] {
		if guard.x == 33 && guard.y == 41 && dreamGuard(guard) {
			return w.dreamGuardRisk(e, guard) == ""
		}
	}
	return false
}

const (
	// Price the first mount like an MM hunt, below a ready rebirth.
	residentFirstMountValue = 4.0
	jiajiaMountFlight       = "assa-9202d16d1228"
	jiajiaMountHunt         = "s2-62552fec1720"
)

// Probe the landing twice, before buying the feather and after consuming
// it. Only the booked continuation may follow a just-finished flight.
func (w *World) jiajiaMountReady(e *entity) *activities.Script {
	p := w.aiActors.scripts[jiajiaMountHunt]
	if e.floor != 3000 || p == nil || w.Rules.EncounterRate <= 0 || !w.aiActors.adaptiveTraining || e.aiActor.owner != nil || e.bus != nil || residentHasFreight(e) || w.fixedResidentReadyForRebirth(e) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
		return nil
	}
	target, ok := arrivalFor(p)
	if !ok || !w.residentFirstMountRoute(e, target) {
		return nil
	}
	if _, ok := w.residentScriptStart(e, p); !ok {
		return nil
	}
	probe, bag := *e, *e.pets
	probe.pets = &bag
	if bag.free() < 0 {
		slot := w.captureStorageSlot(e, p)
		if slot < 0 {
			return nil
		}
		bag.Pets[slot] = nil
		probe.char.Gold -= petPoolCost(e)
	}
	if len(w.scriptShortfalls(&probe, p)) != 0 || w.arrivalDeparture(&probe, p) != "" {
		return nil
	}
	return p
}
