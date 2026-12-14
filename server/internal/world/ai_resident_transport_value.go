package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
)

func residentScriptIsTransport(p *activities.Script) bool {
	if p.ID == seaPassID {
		return true
	}
	if p.Category == "练级" || p.Category == "抓宠" {
		return false
	}
	// Version folders describe the player's quest. A walking handoff by
	// itself has no quest reward and needs a separate reason to travel.
	if p.Category == "任务" && strings.HasPrefix(p.Folder, "版本任务 › ") && strings.HasPrefix(p.Purpose, "仅带路，") {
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
		if p.ID == seaPassID {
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
		if p.StartFeather < 0 || p.StartFeather == e.floor {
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
	for _, plan := range residentActivities {
		if p.ID == officeWalkID && plan.ID != "lumberjack-office" {
			continue
		}
		if nearby, ok := w.residentActivityStep(e, plan); ok && nearby.Blocked == "" && !e.eventDone(plan.Event) {
			continue
		}
		step, ok := w.residentActivityStep(&after, plan)
		if !ok || step.Blocked != "" || e.eventDone(plan.Event) {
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
				if p.ID == seaPassID {
					reason = fmt.Sprintf("付 %d 石币过关后可推进%s", price, plan.Title)
				}
			}
		}
	}
	return best, reason, objective
}

const officeWalkID = "s2-8a38ecfe2916-walk874"

func verifiedVillageWalk(p *activities.Script, route *activities.NativeRoute) bool {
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
	return d.program == p && d.verifiedWalk && e.floor == d.floor && e.x == d.anchor.x && e.y == d.anchor.y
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
