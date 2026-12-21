package world

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

type residentDungeonRoute struct {
	name         string
	floor, level int
	approach     []aiWaypoint
	samugir      []aiWaypoint
	hunt, exit   aiWaypoint
}

var residentDungeons = [...]residentDungeonRoute{
	{name: "柯奥山小洞窟", floor: 11001, level: 12,
		approach: []aiWaypoint{{x: 157, y: 631, radius: 4}, {x: 211, y: 632, radius: 5}, {x: 269, y: 631, radius: 5}, {x: 328, y: 633, exitFloor: 11001}},
		hunt:     aiWaypoint{x: 20, y: 38, radius: 3}, exit: aiWaypoint{x: 0, y: 43, exitFloor: fishingOutskirts}},
	{name: "阿布洞窟", floor: 10001, level: 21,
		approach: []aiWaypoint{{x: 156, y: 628, radius: 3}, {x: 188, y: 596, radius: 4}, {x: 220, y: 564, radius: 4},
			{x: 252, y: 532, radius: 4}, {x: 265, y: 492, radius: 2}, {x: 233, y: 478, radius: 2},
			{x: 201, y: 446, radius: 2}, {x: 169, y: 415, radius: 2}, {x: 174, y: 383, radius: 2}, {x: 191, y: 365, exitFloor: 10001}},
		samugir: []aiWaypoint{{x: 599, y: 461}, {x: 565, y: 427}, {x: 531, y: 393}, {x: 497, y: 364},
			{x: 463, y: 398}, {x: 429, y: 430}, {x: 395, y: 461}, {x: 361, y: 439}, {x: 327, y: 428},
			{x: 293, y: 431}, {x: 259, y: 455}, {x: 225, y: 448}, {x: 191, y: 428}, {x: 176, y: 403},
			{x: 188, y: 369}, {x: 191, y: 365, exitFloor: 10001}},
		hunt: aiWaypoint{x: 34, y: 17, radius: 3}, exit: aiWaypoint{x: 40, y: 3, exitFloor: fishingOutskirts}},
	{name: "奇努伊的海底通路（海主人）", floor: 31401, level: 36,
		approach: []aiWaypoint{{x: 148, y: 656}, {x: 182, y: 629}, {x: 216, y: 628}, {x: 250, y: 597},
			{x: 284, y: 563}, {x: 318, y: 530}, {x: 352, y: 497}, {x: 386, y: 470}, {x: 394, y: 436},
			{x: 404, y: 402}, {x: 426, y: 368}, {x: 435, y: 334}, {x: 469, y: 300}, {x: 498, y: 300},
			{x: 532, y: 332}, {x: 566, y: 319}, {x: 600, y: 287}, {x: 634, y: 267}, {x: 666, y: 235, exitFloor: 31401}},
		samugir: []aiWaypoint{{x: 613, y: 458}, {x: 583, y: 424}, {x: 552, y: 390}, {x: 524, y: 356},
			{x: 496, y: 322}, {x: 476, y: 290}, {x: 510, y: 311}, {x: 544, y: 340}, {x: 578, y: 309},
			{x: 612, y: 276}, {x: 646, y: 255}, {x: 666, y: 235, exitFloor: 31401}},
		hunt: aiWaypoint{x: 48, y: 31, radius: 2}, exit: aiWaypoint{x: 12, y: 2, exitFloor: fishingOutskirts}},
}

func (route *residentDungeonRoute) waypoints(circuit *aiResidentCircuit) []aiWaypoint {
	if circuit.villageFloor == samugirCircuit.villageFloor {
		return route.samugir
	}
	return route.approach
}

var residentAbuStairs = [...]struct {
	down aiWaypoint
	up   aiWaypoint
}{
	{aiWaypoint{x: 25, y: 42, exitFloor: 10002}, aiWaypoint{x: 40, y: 3, exitFloor: fishingOutskirts}},
	{aiWaypoint{x: 8, y: 18, exitFloor: 10003}, aiWaypoint{x: 16, y: 41, exitFloor: 10001}},
	{aiWaypoint{x: 36, y: 3, exitFloor: 10004}, aiWaypoint{x: 26, y: 25, exitFloor: 10002}},
	{aiWaypoint{x: 24, y: 33, exitFloor: 10005}, aiWaypoint{x: 26, y: 25, exitFloor: 10003}},
	{aiWaypoint{x: 19, y: 26, exitFloor: 10006}, aiWaypoint{x: 47, y: 23, exitFloor: 10004}},
	{aiWaypoint{}, aiWaypoint{x: 17, y: 3, exitFloor: 10005}},
}

var residentAbuSixthHunt = aiWaypoint{x: 25, y: 50}

// Join the usual Abu trail by retracing the road out of Koao.
var residentAbuFromKoao = slices.Concat([]aiWaypoint{
	{x: 464, y: 628, radius: 2}, {x: 434, y: 605, radius: 2}, {x: 402, y: 590, radius: 2},
	{x: 370, y: 566, radius: 2}, {x: 338, y: 534, radius: 2}, {x: 306, y: 503, radius: 2},
	{x: 274, y: 510, radius: 2},
}, residentDungeons[1].approach[4:])

var residentGoldCave = residentDungeonRoute{
	name: "金暴洞", floor: 60054,
	hunt: aiWaypoint{x: 56, y: 49, radius: 2},
	exit: aiWaypoint{x: 42, y: 48, exitFloor: 60056},
}

// Kutai's late-game hunting floors are reached through the shared fishing
// village transporter. Retreat one native stair at a time before leaving.
var residentKutaiTrainingDungeons = [...]residentDungeonRoute{
	{name: "库塔伊洞窟一楼雷龙区", floor: 60049, level: 120,
		hunt: aiWaypoint{x: 35, y: 36, radius: 2}, exit: aiWaypoint{x: 62, y: 8, exitFloor: 708}},
	{name: "库塔伊洞窟二楼雷龙区", floor: 60050, level: 126,
		hunt: aiWaypoint{x: 35, y: 36, radius: 2}, exit: aiWaypoint{x: 9, y: 25, exitFloor: 60049}},
	{name: "库塔伊洞窟三楼雷龙区", floor: 60051, level: 131,
		hunt: aiWaypoint{x: 35, y: 36, radius: 2}, exit: aiWaypoint{x: 49, y: 68, exitFloor: 60050}},
}

func residentDungeonAt(floor int) *residentDungeonRoute {
	if floor == residentGoldCave.floor {
		return &residentGoldCave
	}
	for i := range residentKutaiTrainingDungeons {
		if residentKutaiTrainingDungeons[i].floor == floor {
			return &residentKutaiTrainingDungeons[i]
		}
	}
	if floor >= 10001 && floor < 10001+len(residentAbuStairs) {
		return &residentDungeons[1]
	}
	for i := range residentDungeons {
		if residentDungeons[i].floor == floor {
			return &residentDungeons[i]
		}
	}
	return nil
}

func (w *World) travelAIResident(e *entity) bool {
	return w.travelResidentWithPractice(e, residentAbuPractice{})
}

// Keep a verified practice offer through route selection even when the
// resident resumed a capture after login without a current pet bid.
func (w *World) travelResidentWithPractice(e *entity, practice residentAbuPractice) bool {
	r := e.aiActor.resident
	if r.supportGate != nil {
		return w.stepResidentSupportGate(e)
	}
	if e.floor != fishingOutskirts || !r.returning {
		r.fishingRetreatWaypoints = nil
	}
	if e.busy() || (e.party != nil && !residentOwnTeam(e)) || w.game.Battle == nil {
		return false
	}
	if r.returning && w.discardResidentYearBeastRecallItems(e) {
		return true
	}
	if w.stepResidentJiajiaCrystalRetreat(e) {
		return true
	}
	_, originalTeam := residentSupportTrainingMembers(e)
	followTeamRoute := originalTeam && r.supportRoute != ""
	dungeon := residentDungeonAt(e.floor)
	abu := &residentDungeons[1]
	recruiting := practice.floor == 0 && (r.intent.Goal == "pet" || r.trainingRoute == abu || dungeon == abu) && w.residentCanRecruitBackup(e)
	// Arrival does not make a risky site safe. A previous fight may have
	// cost the resident its main pet, or a teammate may have left.
	if !r.returning && e.floor == 31401 && !w.prepareResidentSeaTeam(e) {
		w.pauseResidentTraining(e)
		r.training.assigned = false
		r.nativeRouteID, r.trainingRoute = "", nil
		r.returning = true
		e.aiActor.goal = "海洞战力不足，撤回补给"
		w.recordAIProfile(e.aiActor, "补给", e.aiActor.goal+"，下次按血量和可用战宠选择练级点")
	}
	if r.returning {
		r.nativeRouteID, r.nativeRouteStep, r.trainingRoute = "", 0, nil
		continuingPublicApproach := e.floor == 200 && r.assistTravel.source == namidaReturnAssistSource ||
			e.floor == 300 && r.assistTravel.source == dannaApproachAssistSource
		if !continuingPublicApproach {
			r.assistTravel = residentAssistTravel{}
		}
		r.fordeShortcutLoadout = nil
		if w.residentPrioritizesFordeClinic(e) && w.stepResidentSeaQuestClinic(e) {
			return true
		}
		if e.floor != fishingOutskirts && dungeon == nil {
			c := r.circuit
			if e.floor != c.villageFloor && e.floor != c.homeFloor && e.floor != c.clinicFloor &&
				!residentShopInterior(e) && e.bus == nil {
				checkedReturn := !w.now().Before(r.nextTravel)
				if checkedReturn {
					r.nextTravel = w.now().Add(30 * time.Second)
					beforeFloor, beforeX, beforeY := e.floor, e.x, e.y
					w.resetResidentAtRecordPoint(e, "离开陌生地图，按原生规则回记录点补给")
					if e.floor != beforeFloor || e.x != beforeX || e.y != beforeY {
						return true
					}
					if w.returnResidentWithQuestFeather(e) {
						return true
					}
				}
				if w.walkResidentDreamRetreat(e) || w.startResidentFreightWalkHome(e) || w.walkResidentKoaoRetreat(e) {
					return true
				}
				if w.stepResidentSeaQuestClinic(e) || w.stepResidentDannaSupplySale(e) || w.walkResidentFiveBrothersRetreat(e) {
					return true
				}
				if w.stepResidentCrystalClinic(e) {
					return true
				}
				if w.stepResidentTearSeaRetreat(e) {
					return true
				}
				if w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.Type == data.ItemWares || d.DropAtLogout }) {
					w.noteResidentStall(e, "原生返回受物品限制，未找到步行出口",
						residentStallAttempt{Direction: "返回记录点", Result: "检查到原生规则禁止携带这些任务物品或货物返回"},
						residentStallAttempt{Direction: "沿已核实的原生道路撤离", Result: "检查了当地货运、柯奥、五兄弟和泪之海出口，没有可用的下一段"},
						residentStallAttempt{Direction: "到达那出售补给物资", Result: "当前地图、货品或现金条件不满足这条退路"})
					if checkedReturn && w.aiActors.adaptiveTraining {
						r.stall.exhausted = true
					}
					e.aiActor.goal = "随身物品限制回记录点，等待安全撤离"
					e.aiActor.nextStep = r.nextTravel
					return true
				}
			}
			return false
		}
		w.pauseResidentTraining(e)
		if dungeon != nil && r.defeats >= 2 {
			r.retryTrainingRoute = w.now().Add(12 * time.Minute)
		}
		if !w.now().Before(r.nextTravel) {
			r.nextTravel = w.now().Add(30 * time.Second)
			home := w.elderPos(e)
			door := r.circuit.returnVillage[r.doorOffset]
			far := dungeon != nil || max(abs(e.x-door.x), abs(e.y-door.y)) >= 18
			f := w.game.Floors[home.Floor]
			if far && (home.Floor == r.circuit.homeFloor || home.Floor == r.circuit.villageFloor) &&
				f != nil && f.In(home.X, home.Y) && w.returnHome(e) {
				w.recordResidentTravel(e, "用返回记录点回村补给")
				return true
			}
			if far && w.useResidentFeather(e, nil) {
				return true
			}
		}
		if dungeon != nil {
			exit := dungeon.exit
			if dungeon.floor == 10001 {
				exit = residentAbuStairs[e.floor-10001].up
			}
			w.walkAIResident(e, exit)
			return true
		}
		if w.walkResidentFishingRetreat(e) {
			return true
		}
		return false
	}
	if w.residentFiveBrothersRetreat(e) {
		var exit aiWaypoint
		switch e.floor {
		case 5005:
			exit = aiWaypoint{x: 10, y: 15, exitFloor: 5000}
		case 5000:
			exit = aiWaypoint{x: 57, y: 23, exitFloor: 300}
		case dannaClinicFloor:
			if w.walkResidentDannaClinicExit(e) {
				return true
			}
		case dannaVillageFloor:
			if w.walkResidentDannaDeparture(e, "离开达那补给点，再选下一步") {
				return true
			}
		}
		if exit.exitFloor != 0 && w.walkFiveBrothersExit(e, exit) {
			return true
		}
	}
	if practice.floor == 0 && (r.intent.Goal == "pet" || r.abuPracticeTarget > 0) {
		practice = w.residentAbuPetPractice(e)
		if (practice.nextRoute != nil || practice.recovery) && r.abuPracticeTarget == 0 {
			w.commitResidentAbuPractice(e, practice)
		}
	}
	if e.floor == fishingVillage && r.circuit.villageFloor == fishingVillage && r.resupplied && r.intent.Goal == "train" &&
		r.nativeRouteID == "" && r.script == nil && practice.target == 0 && !recruiting && !followTeamRoute &&
		!w.now().Before(r.nextTravel) && !w.now().Before(r.retryTrainingRoute) && w.takeResidentNativeTrainingTransport(e) {
		return true
	}
	if !recruiting && practice.target == 0 && w.takeResidentFordeFeather(e) {
		return true
	}
	if e.floor == fishingOutskirts && w.residentNeedsCheapRecovery(e) {
		// Leave dangerous routes until the resident can afford to recover.
		hunt := r.circuit.training[r.doorOffset]
		if r.circuit.villageFloor == fishingVillage {
			hunt = fishingCircuit.training[r.doorOffset]
		}
		if max(abs(e.x-hunt.x), abs(e.y-hunt.y)) > 24 {
			r.returning = true
			return false
		}
		return w.grindAIResident(e, hunt)
	}
	if e.floor == fishingOutskirts && e.char.Trans == 0 && e.char.Level <= 20 && r.trainingRoute == nil {
		hunt := r.circuit.training[r.doorOffset]
		if max(abs(e.x-hunt.x), abs(e.y-hunt.y)) <= 85 {
			// Keep winning near the home village. If our current band has
			// dried up, prefer another reachable band on this map first.
			if w.trainResidentNearby(e) {
				return true
			}
			if anchor, ok := w.residentNearbyTrainingAnchor(e); ok {
				r.training.replacementFloor, r.training.replacement = e.floor, anchor
				return w.grindAIResident(e, anchor)
			}
		}
	}
	var giiru residentTrainingDestination
	toGiiru := false
	var teamRouteChecks []residentStallAttempt
	if !recruiting && practice.target == 0 {
		if followTeamRoute {
			giiru, toGiiru = w.inspectResidentNativeTraining(e, &teamRouteChecks)
		} else {
			giiru, toGiiru = w.residentNativeTrainingDestination(e)
		}
	}
	if recruiting && e.floor == 10006 {
		w.pauseResidentTraining(e)
		r.nativeRouteID, r.nativeRouteStep = "", 0
		e.aiActor.goal = "捕捉可用战宠"
		anchor := aiWaypoint{x: 25, y: 50}
		if !w.walkResidentEncounterArea(e, anchor, 78) {
			w.walkAIResident(e, anchor)
		}
		return true
	}
	if toGiiru && w.travelResidentNativeRoute(e, giiru) {
		w.noteResidentBBSRouteChoice(e, giiru)
		return true
	}
	if !toGiiru {
		if followTeamRoute && e.floor != r.circuit.villageFloor && e.floor != r.circuit.homeFloor {
			reason := "已约好的路线条件发生变化，先回补给点重新评估"
			if len(teamRouteChecks) > 0 {
				reason = teamRouteChecks[0].Result
				if reason == residentTrainingDangerReason && w.recoverResidentTrainingTeam(e) {
					return true
				}
			}
			return w.failResidentNativeRoute(e, "结伴练级", reason)
		}
		r.nativeRouteID, r.nativeRouteStep = "", 0
		r.fordeShortcutLoadout = nil
		if w.stepResidentChinuiTrainingTransfer(e) {
			return true
		}
	}
	if dungeon != nil {
		r.trainingRoute = nil
		if dungeon == abu {
			return w.stepResidentAbuTraining(e, practice, recruiting)
		}
		return w.grindAIResident(e, dungeon.hunt)
	}
	if (r.circuit.villageFloor != fishingVillage && r.circuit.villageFloor != samugirCircuit.villageFloor) ||
		w.Rules.EncounterRate <= 0 {
		return false
	}
	if w.now().Before(r.retryTrainingRoute) {
		return e.floor == fishingOutskirts && (w.trainResidentNearby(e) || w.seekResidentTraining(e))
	}
	if r.training.replacementFloor == e.floor && !toGiiru && practice.floor == 0 {
		return w.grindAIResident(e, r.training.replacement)
	}
	if r.training.assigned && r.training.floor == e.floor && !toGiiru && practice.floor == 0 && w.trainingCampaignAtStop(e) {
		return w.grindAIResident(e, r.training.anchor)
	}
	route := w.residentWalkingTrainingRoute(e, toGiiru, recruiting)
	if practice.floor != 0 {
		route = abu
	}
	if route == nil {
		return e.floor == fishingOutskirts && (w.trainResidentNearby(e) || w.seekResidentTraining(e))
	}
	if e.floor == fishingVillage && r.resupplied && !w.now().Before(r.nextTravel) && !toGiiru && !followTeamRoute &&
		!recruiting && practice.target == 0 && r.script == nil && w.takeResidentTrainingTransport(e, route) {
		return true
	}
	if e.floor == r.circuit.villageFloor && r.resupplied && !followTeamRoute && !w.now().Before(r.nextTravel) && w.useResidentFeather(e, route) {
		return true
	}
	if e.floor != fishingOutskirts {
		if route == abu && (recruiting || practice.floor != 0) && len(abu.waypoints(r.circuit)) > 0 {
			var exit aiWaypoint
			switch e.floor {
			case r.circuit.homeFloor:
				exit = r.circuit.leaveHome[r.doorOffset]
			case r.circuit.villageFloor:
				exit = r.circuit.leaveVillage[r.doorOffset]
			}
			if exit.exitFloor != 0 {
				r.training.gateLayover = false
				e.aiActor.goal = "前往阿布洞窟补练战宠"
				if recruiting {
					e.aiActor.goal = "前往阿布洞窟寻找战宠"
				}
				w.walkAIResident(e, exit)
				return true
			}
		}
		return false
	}
	if route.floor == 31401 && !w.prepareResidentSeaTeam(e) {
		return false
	}
	if toGiiru && route.floor == 31401 && r.nativeRouteID == "" {
		w.startResidentNativeRoute(e, giiru.script, -1)
	}
	waypoints := route.waypoints(r.circuit)
	if r.trainingRoute == route {
		oldPath := r.trainingWaypoints
		if r.trainingRouteStep >= len(oldPath) ||
			max(abs(e.x-oldPath[r.trainingRouteStep].x), abs(e.y-oldPath[r.trainingRouteStep].y)) > 90 {
			r.trainingRoute = nil
		} else {
			waypoints = oldPath
		}
	}
	if r.trainingRoute != route {
		// A resident may have used a feather or escorted someone to the
		// other side of the map. Start from the local approach when near it.
		if route.floor == 31401 && len(route.samugir) > 0 {
			start := route.samugir[0]
			if max(abs(e.x-start.x), abs(e.y-start.y)) <= 60 {
				waypoints = route.samugir
			}
		}
		if route == abu {
			// The village training trail ends next to the Samugir approach,
			// beyond path search range of the fishing village approach.
			if practice.floor == abu.floor && w.katanTrainee(e, e.pets.Battle) && max(abs(e.x-residentPetTrailAnchor.x), abs(e.y-residentPetTrailAnchor.y)) <= 12 {
				waypoints = route.samugir
			}
			nearest := waypoints[nearestResidentWaypoint(waypoints, e.x, e.y)]
			fromKoao := residentAbuFromKoao[nearestResidentWaypoint(residentAbuFromKoao, e.x, e.y)]
			if d := max(abs(e.x-fromKoao.x), abs(e.y-fromKoao.y)); d <= 55 &&
				d < max(abs(e.x-nearest.x), abs(e.y-nearest.y)) &&
				(fromKoao.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, fromKoao, 80)) != 0) {
				waypoints = residentAbuFromKoao
			}
		}
		r.trainingRoute, r.trainingRouteStep = route, nearestResidentWaypoint(waypoints, e.x, e.y)
		r.assistTravel = residentAssistTravel{}
		r.trainingWaypoints = waypoints
		name := route.name
		if toGiiru {
			name = giiru.name
		}
		w.recordAIProfile(e.aiActor, "赶路", "出发去"+name)
		w.saveAIActor(e)
	}
	goal := waypoints[r.trainingRouteStep]
	if goal.exitFloor == 0 && goal.reached(e.x, e.y) {
		r.trainingRouteStep++
		goal = waypoints[r.trainingRouteStep]
	}
	if (r.destination != goal || len(r.path) == 0) && !goal.reached(e.x, e.y) {
		path := w.aiResidentPath(e, goal)
		if len(path) == 0 {
			if route.floor == 31401 && w.tryResidentSeaBridge(e) {
				return true
			}
			// A resident rejoining mid-route may be on the opposite bank
			// from the nearest waypoint. Look farther along the sea route
			// without taking any unstated warp.
			recoveryDistance := 85
			if route.floor == 31401 {
				recoveryDistance = 125
			}
			for j := r.trainingRouteStep + 1; j < min(len(waypoints), r.trainingRouteStep+4); j++ {
				candidate := waypoints[j]
				if max(abs(e.x-candidate.x), abs(e.y-candidate.y)) > recoveryDistance-10 {
					continue
				}
				if candidatePath := w.searchAIResidentPath(e, e.x, e.y, candidate, recoveryDistance); len(candidatePath) != 0 {
					r.trainingRouteStep, goal, path = j, candidate, candidatePath
					break
				}
			}
			if len(path) == 0 {
				r.trainingRoute, r.path = nil, nil
				r.assistTravel = residentAssistTravel{}
				r.retryTrainingRoute = w.now().Add(8 * time.Minute)
				w.recordAIProfile(e.aiActor, "路线恢复", fmt.Sprintf("从地图 %d (%d,%d) 通往%s的 (%d,%d) 不通，先找附近可练级的地方",
					e.floor, e.x, e.y, route.name, goal.x, goal.y))
				if w.trainResidentNearby(e) {
					w.saveAIActor(e)
					return true
				}
				beforeX, beforeY := e.x, e.y
				w.resetResidentAtRecordPoint(e, "附近没有可练级的落脚点，按原生规则回记录点")
				return e.floor != fishingOutskirts || e.x != beforeX || e.y != beforeY
			}
		}
		r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
	}
	w.pauseResidentTraining(e)
	r.training.assigned = false
	e.aiActor.goal = "explore"
	source := fmt.Sprintf("training-dungeon-%d", route.floor)
	w.walkResidentAssistTravel(e, goal, source, assistTraceLimit)
	if e.floor == route.floor {
		w.finishResidentAssistTravel(e, source)
		w.recordResidentTravel(e, "走原生入口进入"+route.name+"练级")
	}
	return true
}

func (w *World) walkResidentKoaoRetreat(e *entity) bool {
	r := e.aiActor.resident
	hp, _ := w.maxHPMP(e)
	hurt := e.char.HP >= 0 && e.char.HP*5 < hp*4
	var exit aiWaypoint
	switch e.floor {
	case adultRiteHall:
		exit = aiWaypoint{x: 0, y: 6, exitFloor: 10202}
	case 10202:
		exit = aiWaypoint{x: 9, y: 7, exitFloor: 10201}
	case 10201:
		exit = aiWaypoint{x: 6, y: 4, exitFloor: 1100}
	case 1100:
		exit = aiWaypoint{x: 65, y: 34, exitFloor: fishingOutskirts}
		if !r.clinicVisited && (hurt || w.petsHurt(e)) {
			exit = aiWaypoint{x: 88, y: 80, exitFloor: 1105}
		}
		if r.clinicVisited && !hurt {
			r.returning, r.clinicVisited, r.resupplied = false, false, false
			r.defeats, r.criticalSince = 0, time.Time{}
			e.aiActor.goal = "在柯奥村补给后重新选择行动"
			w.saveAIActor(e)
			return true
		}
	case 1105:
		exit = aiWaypoint{x: 10, y: 16, exitFloor: 1100}
		if !r.clinicVisited {
			for _, nurse := range w.floors[e.floor] {
				if nurse.npc == nil || nurse.npc.Function != "WindowHealer" || nurse.hidden() {
					continue
				}
				goal := residentCounter(nurse)
				e.aiActor.goal = "去柯奥医院补给"
				if goal.reached(e.x, e.y) {
					w.residentClinic(e)
					r.clinicVisited = true
				} else {
					w.walkAIResident(e, goal)
				}
				return true
			}
		}
	default:
		return false
	}
	warp, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
	if !ok || warp.ToFloor != exit.exitFloor || warp.Free != "" {
		return false
	}
	if !exit.reached(e.x, e.y) && (r.destination != exit || len(r.path) == 0) && len(w.aiResidentPath(e, exit)) == 0 {
		return false
	}
	e.aiActor.goal = "沿柯奥村原生出口撤离"
	floor := e.floor
	w.walkAIResident(e, exit)
	if e.floor != floor {
		w.recordAIProfile(e.aiActor, "路线恢复", e.aiActor.goal)
		w.saveAIActor(e)
	}
	return true
}

// residentRouteBagRejection is a route turned down for bag space alone.
const residentRouteBagRejection = "达不到路线要求的背包空位"

func (w *World) residentNativeTrainingDestination(e *entity) (residentTrainingDestination, bool) {
	return w.inspectResidentNativeTraining(e, nil)
}

func (w *World) inspectResidentNativeTraining(e *entity, checks *[]residentStallAttempt) (residentTrainingDestination, bool) {
	r := e.aiActor.resident
	reject := func(route, result string, detail ...string) {
		if checks != nil {
			*checks = append(*checks, residentStallAttempt{Direction: route, Result: result, Detail: strings.Join(detail, "；")})
		}
	}
	switch {
	case w.now().Before(r.retryTrainingRoute):
		reject("评估原生跨图路线", "原生路线的失败冷却尚未结束")
		return residentTrainingDestination{}, false
	case residentHasFreight(e):
		reject("评估原生跨图路线", "携带未交付的货物，暂不开始跨图练级")
		return residentTrainingDestination{}, false
	}
	planned := ""
	if _, ok := residentSupportTrainingMembers(e); ok {
		planned = r.supportRoute
	}
	var best residentTrainingDestination
	bestUtility := -100.0
	for _, d := range residentTrainingDestinations {
		script := d.script
		if script == nil || planned != "" && script.ID != planned || !script.IncludesFloor(e.floor) && !(e.floor == fishingOutskirts && script.Approach == "giiru-sea") {
			continue
		}
		switch {
		case e.char.Level < d.level:
			reject(script.Title, "人物等级低于路线门槛")
			continue
		case r.nativeRouteID != "" && r.nativeRouteID != script.ID:
			reject(script.Title, "正在执行另一条原生路线")
			continue
		case script.RequiredEvent != 0 && !e.eventDone(script.RequiredEvent):
			reject(script.Title, "尚未完成原生前置任务")
			continue

		// The outdoor training detour traverses the same seven cave
		// floors even when the resident takes the paid sea passage.
		case w.fordeWestBlocked(e, script):
			reject(script.Title, mmDoorAdvice)
			continue
		case script.ID == "giiru-forde-training" && r.nativeRouteID == "" && w.quarryTrainingUnsafe(e):
			reject(script.Title, quarrySafetyAdvice)
			continue
		case w.residentDownBlocked(e, script.Destination.Encounter):
			reject(script.Title, residentDownBlockReason)
			continue
		case w.residentWaterRouteWait(e, script.Destination.Floor):
			w.bumpSpotDiag("water_hold:route")
			reject(script.Title, "刚因缺氧扣血离开水下，稍后再来")
			continue
		}
		if d.floor == 10006 && residentDungeonAt(e.floor) == &residentDungeons[1] {
			// Inside Abu the normal training policy evaluates every floor and
			// can stop at a suitable encounter before the scripted sixth floor.
			reject(script.Title, "已在阿布洞内，由楼层练级策略检查上下楼")
			continue
		}
		if script.ID == "jaruga-namida-shallows-training" && r.nativeRouteID == "" &&
			e.floor == fishingOutskirts && w.residentDungeonTrainingFits(e, &residentDungeons[1]) {
			// Do not buy a new passage when the nearer free route is still productive.
			reject(script.Title, "附近免费练级路线仍可用，先保留通行费")
			continue
		}
		seaApproach := script.Approach == "giiru-sea" && (e.floor == fishingOutskirts || e.floor == 31401)
		switch {
		case seaApproach && !w.residentReadyForSea(e):
			reject(script.Title, "当前人物或出战宠未通过海路安全检查", w.residentSeaGateShortfall(e))
			continue
		case seaApproach && w.residentDiscretionaryGold(e) < script.TravelBudget:
			reject(script.Title, "扣除补给和待还欠款后，石币不足以支付海路费用")
			continue
		case seaApproach && !w.residentSeaReturnReady(e):
			reject(script.Title, "携带限制安全返程的任务物品或货物，暂不开始海路")
			continue
		case r.nativeRouteID == "" && w.freeBagSlots(e) < w.residentTrainingDepartureSlots(e, d):
			reject(script.Title, residentRouteBagRejection)
			continue
		}
		if !seaApproach && e.floor == fishingOutskirts {
			hp, _ := w.maxHPMP(e)
			if e.char.HP >= 0 && e.char.HP*5 < hp*4 {
				reject(script.Title, "人物耐久不足，远行前先补给")
				continue
			}
			if w.residentDiscretionaryGold(e) < script.TravelBudget && slices.ContainsFunc(script.Steps, func(step activities.NativeRouteStep) bool {
				return step.Action == activities.RouteBuy && !w.hasItem(e, step.Item)
			}) {
				reject(script.Title, "需要购买通行物品，扣除备用金后石币不足")
				continue
			}
		}
		if residentRouteNeedsPet(script) && r.nativeRouteID == "" && e.floor != d.floor {
			sample := r.training.known[script.Destination.Encounter]
			hp, _ := w.maxHPMP(e)
			switch {
			case e.char.HP >= 0 && e.char.HP*5 < hp*4:
				reject(script.Title, "人物耐久不足，先补给再出发")
				continue
			case w.residentRoutePetSlot(e, script) < 0:
				reject(script.Title, "没有满足这条原生路线条件的战宠", w.residentPetGateShortfall(e, 0,
					script.MinPetLevelPercent, max(residentSafeBattleLoyalty, script.MinPetLoyalty)))
				continue
			case sample.UnsafeLoadout == nil && !sample.UnsafeUntil.IsZero() && e.char.Level < sample.UnsafeLevel+3 &&
				w.now().Before(sample.UnsafeUntil.Add(65*time.Minute)):
				reject(script.Title, "近期失败后，人物等级变化还不足以重试")
				continue
			}
		}
		if w.residentDiscretionaryGold(e) < script.TravelBudget {
			if _, _, needsSupply := w.residentNativeSupplyStep(e, script.Steps); needsSupply {
				reject(script.Title, "可支配石币不足以在路上补买必需物品")
				continue
			}
		}
		anchor, blocked := w.inspectResidentTrainingAnchor(e, d)
		if blocked != "" {
			reject(script.Title, blocked)
			continue
		}
		utility, ok := w.residentNativeRouteUtility(e, d)
		if !ok {
			reject(script.Title, "实测收益或当前费用冷却不支持这段路")
			continue
		}
		if r.abuPracticeTarget == 0 && r.abuPracticeRoute == script.ID && w.now().Before(r.abuPracticeRouteUntil) {
			utility += 1
		}
		if utility <= bestUtility {
			continue
		}
		d.anchor = anchor
		if (e.floor == 200 || e.floor == 300 || e.floor == tearSeaFloor) && r.nativeRouteID == "" {
			// Sharing a floor does not establish a usable connection to a route.
			area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
			if area == nil || area.Index != script.Destination.Encounter {
				if _, _, reachable := w.residentNativeRouteStep(e, d); !reachable {
					reject(script.Title, "当前地图区域接不上这条路线的下一段原生入口")
					continue
				}
			}
		}
		best, bestUtility = d, utility
	}
	if best.script == nil && checks != nil && len(*checks) == 0 {
		reject("评估原生跨图路线", "没有从当前地图起步的已知路线")
	}
	return best, best.script != nil
}

// Treat a trip as an investment in a training session. An untried place
// can be explored, but a paid trip should improve on a known local option.
func (w *World) residentNativeRouteUtility(e *entity, d residentTrainingDestination) (float64, bool) {
	r := e.aiActor.resident
	script, now := d.script, w.now()
	pace := w.residentIdleSpeed(now)
	utility := 1 + float64(d.level)/60
	if script.ID == "jaruga-namida-shallows-training" {
		// The entry shallows are a fallback with weaker encounters and a
		// longer paid approach than the other beginner expedition.
		utility -= .45
	}
	sample := r.training.known[script.Destination.Encounter]
	if w.residentOwnRouteSample(e, sample, now) {
		utility = min(6, max(-5, sample.locationScore(pace)))
	} else if forum, _, ok := w.residentBBSEstimate(e, script.Destination.Floor, script.Destination.Encounter); ok {
		// Another resident's measured post is a candidate input, weighed
		// against the untried prior; the gates above already passed.
		utility = (utility + forum) / 2
	}
	if r.nativeRouteID == script.ID || e.floor == d.floor {
		return utility + .3, true
	}
	if script.TravelBudget == 0 {
		return utility, true
	}
	if now.Before(r.nativeRouteFees[residentRouteFeeKey(script)]) {
		return 0, false
	}
	if sample.usableRouteScore(pace) && sample.Minutes >= 2 && now.Sub(sample.MeasuredAt) < 45*time.Minute &&
		abs(sample.Level-e.char.Level) < 3 && sample.Team == (e.party != nil) && sample.locationScore(pace) <= 0 {
		return 0, false
	}
	if local := w.game.Battle.AreaAt(e.floor, e.x, e.y); local != nil && w.residentTrainingSpotAllowed(e, local) {
		known := r.training.known[local.Index]
		if known.Minutes >= 2 && now.Before(known.Until) && known.Team == (e.party != nil) &&
			abs(known.Level-e.char.Level) < 3 && known.Spot != nil && known.locationScore(pace) > 0 {
			// Fees and travel only need to be repaid when the alternative
			// is already yielding some measured progress here.
			feeCost := min(1, float64(script.TravelBudget)/float64(max(1, w.residentCashReserve(e))))
			if utility <= known.locationScore(pace)+.3+feeCost {
				return 0, false
			}
		}
	}
	return utility, true
}

// Approach to the first scripted floor uses the existing sea route, including
// the native bridge encounter. The remaining stops come from the guide.
func (w *World) travelResidentNativeRoute(e *entity, d residentTrainingDestination) bool {
	if e.floor == fishingOutskirts && d.script.Approach == "giiru-sea" {
		return false
	}
	r := e.aiActor.resident
	script := d.script
	// Keep the paid reservation through the sea passage and Forde.
	// Only the village exit reaches the destination floor where a handback
	// can continue without waiting out the approach fee cooldown.
	i := r.nativeRouteStep
	landed := r.nativeRouteID == script.ID && script.Approach == "giiru-sea" &&
		e.floor == 300 && e.floor == d.floor && i > 0 && i < len(script.Steps) &&
		script.Steps[i-1].Action == activities.RouteWarp && script.Steps[i-1].Floor == 5000 &&
		script.Steps[i-1].To == e.floor && script.Steps[i].Floor == e.floor
	if (r.nativeRouteID != script.ID || landed) && w.startResidentGoalTraining(e, d) {
		if landed {
			r.sharedAssist.trainingApproach = i
			r.sharedAssist.fordeLoadout, r.fordeShortcutLoadout = r.fordeShortcutLoadout, nil
			r.nativeRouteID, r.nativeRouteStep = "", 0
			r.trainingRoute = nil
		}
		return true
	}
	if e.floor == d.floor {
		if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.Index == script.Destination.Encounter {
			if r.nativeRouteID == script.ID {
				w.finishResidentAssistTravel(e, script.ID)
				w.recordAIProfile(e.aiActor, "路线完成", script.Title+" · 已到达原生遇敌区")
				if _, ok := residentSupportTrainingMembers(e); ok && r.supportRoute == script.ID {
					r.supportPracticeArea = area
					r.residentTeamUntil = w.now().Add(5 * time.Minute)
				}
				r.nativeRouteID, r.nativeRouteStep = "", 0
				r.supportRoute = ""
				r.fordeShortcutLoadout = nil
				w.pauseResidentTraining(e)
				r.training.assigned, r.training.replacementFloor = false, 0
			}
			return w.grindAIResident(e, d.anchor)
		}
	}
	step, index, ok := w.residentNativeRouteStep(e, d)
	if !ok {
		return w.failResidentNativeRoute(e, script.Title, "当前地图接不上已核实的练级路线")
	}
	if residentRouteNeedsPet(script) {
		w.equipResidentRoutePet(e, script)
	}
	if r.nativeRouteID != script.ID {
		w.startResidentNativeRoute(e, script, index)
	} else if r.nativeRouteStep != index {
		r.nativeRouteStep = index
		r.nativeRouteFailures, r.nativeRouteRetry = 0, time.Time{}
	}
	e.aiActor.goal = script.Title + " · " + nativeRouteStepLabel(step, index)
	if w.now().Before(r.nativeRouteRetry) {
		e.aiActor.nextStep = r.nativeRouteRetry
		return true
	}
	if step.Action == activities.RouteBuy {
		return w.buyResidentNativeRouteItem(e, script.Title, step)
	}
	if step.Action == activities.RouteCollect {
		return w.collectResidentRouteHerb(e, script.Title, step)
	}
	var gate *entity
	if step.Action == activities.RouteGate {
		gate = w.residentActivityNPC(activities.Route{Floor: step.Floor, At: step.At, To: step.To, Action: "gate"})
		if gate == nil {
			return w.retryResidentNativeRoute(e, script.Title, "当前地图找不到路线指定的通关员")
		}
		if chebyshev(e, gate) <= 1 {
			return w.useResidentNativeRouteGate(e, gate, step.To, script.Title)
		}
	}
	goal := nativeRouteWaypoint(step)
	if fordeWestEntrance(script, step) && !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) == 0 {
		if w.fordeWestBlocked(e, script) {
			return w.failResidentNativeRoute(e, script.Title, mmDoorAdvice)
		}
		goal = fordeWestApproach
		if goal.reached(e.x, e.y) {
			if !w.passMMDoor(e) {
				return w.failResidentNativeRoute(e, script.Title, mmDoorAdvice)
			}
			r.path = nil
			return true
		}
	}
	// The Namida approach spans the guarded bridge in one walk. Visit the
	// north bank without advancing the route. Only normal movement after
	// the guard clears can reach the original south-bank checkpoint.
	bridge := kinzoBattle
	if namidaBridgeWalk(e, script, step) {
		if guard := bridge.guard(w, e, bridge.point); guard != nil {
			goal = aiWaypoint{x: bridge.approach[0], y: bridge.approach[1]}
			if goal.reached(e.x, e.y) {
				if w.treatNamidaBridgePet(e, guard) {
					r.nativeKinzoPetTreated = true
					w.recordAIProfile(e.aiActor, "补给", "在桥北给战宠用药，下一步复查战备")
					return true
				}
				if w.challengeNamidaBridge(e, guard) {
					w.recordAIProfile(e.aiActor, "赶路", "在桥北挑战"+guard.name)
					return true
				}
				return w.retryResidentNativeRoute(e, script.Title, bridge.wait)
			}
		}
	}
	if r.destination != goal || len(r.path) == 0 || r.pathFloor != e.floor || r.pathX != e.x || r.pathY != e.y {
		path := w.aiResidentPath(e, goal)
		if len(path) == 0 {
			return w.retryResidentNativeRoute(e, script.Title, fmt.Sprintf("找不到通往 (%d,%d) 的原生道路", goal.x, goal.y))
		}
		r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
	}
	w.pauseResidentTraining(e)
	r.training.assigned = false
	floor, x, y := e.floor, e.x, e.y
	w.walkResidentAssistTravel(e, goal, script.ID, assistTraceLimit)
	if e.floor != floor || e.x != x || e.y != y {
		r.nativeRouteFailures, r.nativeRouteRetry = 0, time.Time{}
	}
	switch step.Action {
	case activities.RouteWarp:
		if warp, ok := w.game.WarpAt(floor, goal.x, goal.y); ok && e.floor == step.To &&
			e.x == warp.ToX && e.y == warp.ToY && (e.floor != floor || e.x != x || e.y != y) {
			r.nativeRouteStep++
		}
	case activities.RouteWalk:
		if e.floor == floor && nativeRouteWaypoint(step).reached(e.x, e.y) {
			r.nativeRouteStep++
		}
	}
	return true
}

// Spend at most one carried ration per trip, and only if healing the
// current pet alone could make the challenge safe. The next route action
// must still pass the normal challenge checks with the actual HP.
func (w *World) treatNamidaBridgePet(e, guard *entity) bool {
	r := e.aiActor.resident
	if r.nativeKinzoAttempted || r.nativeKinzoPetTreated || e.aiActor.owner != nil ||
		e.party != nil || e.busy() || e.window != nil || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return false
	}
	pet := w.petAt(e, e.pets.Battle)
	if pet.HP*10 >= w.petMaxHP(pet)*9 || !slices.Equal(enemyNo(guard.npc.Arg, 64), kinzoBattle.foes) || !kinzoBattle.validVictory(guard) {
		return false
	}
	at := w.healthyKinzoTeam(e)
	at.char.HP = e.char.HP
	return kinzoBattle.ready(w, &at) && w.recoverSceneryTeam(e)
}

func residentRouteNeedsPet(route *activities.NativeRoute) bool {
	return route != nil && (route.MinPetLoyalty > 0 || route.MinPetLevelPercent > 0)
}

func (w *World) residentRoutePetReady(e *entity, route *activities.NativeRoute, slot int) bool {
	if !w.residentBattlePetAvailable(e, slot) {
		return false
	}
	pet := w.petAt(e, slot)
	return pet.HP*4 >= w.petMaxHP(pet)*3 && w.residentRoutePetQualified(e, route, pet)
}

func (w *World) residentRoutePetQualified(e *entity, route *activities.NativeRoute, pet *Pet) bool {
	return pet.CommissionID == 0 && pet.Level*100 >= e.char.Level*route.MinPetLevelPercent &&
		w.petLoyalty(e, pet) >= max(residentSafeBattleLoyalty, route.MinPetLoyalty) &&
		w.residentPetFitsArea(e, pet, w.residentRouteArea(route))
}

// residentRouteArea is the encounter area a native route trains in.
func (w *World) residentRouteArea(route *activities.NativeRoute) *data.EncountArea {
	if route == nil || w.game.Battle == nil {
		return nil
	}
	d := route.Destination
	return w.game.Battle.AreaAt(d.Floor, d.At[0], d.At[1])
}

func (w *World) residentRoutePetSlot(e *entity, route *activities.NativeRoute) int {
	if w.residentRoutePetReady(e, route, e.pets.Battle) {
		return e.pets.Battle
	}
	bestSlot, bestValue := -1, 0
	for slot, pet := range e.pets.Pets {
		if w.residentRoutePetReady(e, route, slot) && w.residentReserveWorthy(e, pet) {
			if value := w.residentBattlePetValue(e, pet); bestSlot < 0 || value > bestValue {
				bestSlot, bestValue = slot, value
			}
		}
	}
	return bestSlot
}

// residentPetGateShortfall explains why no pet passes a pet gate. It reports
// the candidate that misses the fewest conditions, so the waiting status shows
// whether level, loyalty, health or availability blocks the trip. The gate
// itself stays in residentRoutePetReady and residentSeaPetReady.
func (w *World) residentPetGateShortfall(e *entity, minLevel, minPercent, minLoyalty int) string {
	needLevel := max(minLevel, (e.char.Level*minPercent+99)/100)
	best, bestMisses, bestLevel, total := "", 0, -1, 0
	for slot, pet := range e.pets.Pets {
		if pet == nil {
			continue
		}
		total++
		var misses []string
		switch {
		case pet.CommissionID != 0:
			misses = append(misses, "委托中")
		case slot == e.pets.Ride:
			misses = append(misses, "正作骑宠")
		case pet.Away:
			misses = append(misses, "外出")
		case pet.Guard:
			misses = append(misses, "家族守护兽")
		case e.pets.Standby&(1<<slot) != 0:
			misses = append(misses, "未设为可出战")
		case pet.EventPet && !residentHumanDragon(pet.TempNo), residentKeepsMarefia(pet):
			misses = append(misses, "保留宠")
		}
		if pet.Level < needLevel {
			misses = append(misses, fmt.Sprintf("等级 %d 需≥%d", pet.Level, needLevel))
		}
		if loyalty := w.petLoyalty(e, pet); loyalty < minLoyalty {
			misses = append(misses, fmt.Sprintf("忠诚 %d 需≥%d", loyalty, minLoyalty))
		}
		if maxHP := w.petMaxHP(pet); pet.HP*4 < maxHP*3 {
			misses = append(misses, fmt.Sprintf("HP %d%% 需≥75%%", 100*max(0, pet.HP)/max(1, maxHP)))
		}
		if best == "" || len(misses) < bestMisses || len(misses) == bestMisses && pet.Level > bestLevel {
			best = fmt.Sprintf("%s Lv.%d：%s", pet.displayName(), pet.Level, strings.Join(misses, "，"))
			bestMisses, bestLevel = len(misses), pet.Level
		}
	}
	if total == 0 {
		return "没有宠物"
	}
	return fmt.Sprintf("%d 只宠物均不合格；最接近的是%s", total, best)
}

// residentSeaGateShortfall explains a failed residentReadyForSea check.
func (w *World) residentSeaGateShortfall(e *entity) string {
	describe := func(member *entity) string {
		hp, _ := w.maxHPMP(member)
		if member.char.HP >= 0 && member.char.HP*5 < hp*4 {
			return fmt.Sprintf("人物 HP %d%% 需≥80%%", 100*max(0, member.char.HP)/max(1, hp))
		}
		if w.residentSeaPetSlot(member) < 0 {
			for slot := range member.pets.Pets {
				if w.residentBattlePetAvailable(member, slot) && w.residentSeaPetReady(member, w.petAt(member, slot)) {
					return "合格战宠有近期海路危险战报"
				}
			}
			return w.residentPetGateShortfall(member, 0, 0, residentSeaMinPetLoyalty)
		}
		return ""
	}
	if detail := describe(e); detail != "" {
		return detail
	}
	if residentOwnTeam(e) {
		for _, member := range e.party.slots[1:] {
			if member != nil {
				if detail := describe(member); detail != "" {
					return "队员" + member.char.Name + "：" + detail
				}
			}
		}
	}
	return ""
}

func (w *World) equipResidentRoutePet(e *entity, route *activities.NativeRoute) bool {
	slot := w.residentRoutePetSlot(e, route)
	if slot < 0 {
		return false
	}
	if slot != e.pets.Battle {
		pet := e.pets.Pets[slot]
		if e.pets.Battle >= 0 && w.petAt(e, e.pets.Battle) != nil && !w.residentRoutePetReady(e, route, e.pets.Battle) {
			w.recordAIProfile(e.aiActor, "脱困补救", fmt.Sprintf("换上符合%s条件的宠物：%s（忠诚 %d）",
				route.Title, pet.displayName(), w.petLoyalty(e, pet)))
		}
		e.pets.Battle = slot
		w.petsChanged(e)
		w.recordAIProfile(e.aiActor, "战宠", fmt.Sprintf("为%s换上%s（Lv.%d，忠诚 %d）",
			route.Title, pet.displayName(), pet.Level, w.petLoyalty(e, pet)))
		w.saveAIActor(e)
	}
	return true
}

func (w *World) buyResidentNativeRouteItem(e *entity, title string, step activities.NativeRouteStep) bool {
	r := e.aiActor.resident
	buyer := w.residentNativeSupplyBuyer(e, step.Item)
	if buyer == nil {
		r.nativeRouteStep++
		r.nativeRouteFailures, r.nativeRouteRetry = 0, time.Time{}
		return true
	}
	for _, shop := range w.floors[e.floor] {
		if shop.x != step.At[0] || shop.y != step.At[1] || shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			if good.def.ID != step.Item || good.price > w.residentDiscretionaryGold(buyer) || good.fame > buyer.char.Fame {
				continue
			}
			goal := residentCounter(shop)
			if buyer != e && chebyshev(buyer, shop) > 3 {
				goal.radius = 1 // Pull the party line into the shop's interaction range.
			}
			if !goal.reached(e.x, e.y) {
				if (r.destination != goal || len(r.path) == 0 || r.pathFloor != e.floor || r.pathX != e.x || r.pathY != e.y) &&
					len(w.aiResidentPath(e, goal)) == 0 {
					return w.retryResidentNativeRoute(e, title, "无法到达通行证柜台")
				}
				w.walkAIResident(e, goal)
				return true
			}
			if chebyshev(buyer, shop) > 3 {
				return w.retryResidentNativeRoute(e, title, "等需要通行证的队友走到柜台")
			}
			w.face(buyer, shop)
			if w.shopBuyUnits(buyer, shop, good, 1, good.price, true) {
				if w.residentNativeSupplyBuyer(e, step.Item) == nil {
					r.nativeRouteStep++
				}
				r.nativeRouteFailures, r.nativeRouteRetry = 0, time.Time{}
				w.recordAIProfile(buyer.aiActor, "路线补给", fmt.Sprintf("向%s买%s，实付 %d 石币", shop.name, good.def.Name, good.price))
				w.itemsChanged(buyer)
				return true
			}
		}
	}
	return w.retryResidentNativeRoute(e, title, "商店无法购买通行证或需要留出补给金")
}

func nativeRouteWaypoint(step activities.NativeRouteStep) aiWaypoint {
	goal := aiWaypoint{x: step.At[0], y: step.At[1], radius: step.Radius}
	switch step.Action {
	case activities.RouteGate:
		goal.radius = 1
	case activities.RouteWarp:
		goal.exitFloor = step.To
	}
	return goal
}

func nativeRouteStepLabel(step activities.NativeRouteStep, index int) string {
	if index < 0 {
		return step.Note
	}
	if step.Note != "" {
		return fmt.Sprintf("第 %d 步 · %s", index+1, step.Note)
	}
	switch step.Action {
	case activities.RouteWarp:
		return fmt.Sprintf("第 %d 步 · 走到 (%d,%d) 进入地图 %d", index+1, step.At[0], step.At[1], step.To)
	default:
		return fmt.Sprintf("第 %d 步 · 走到 (%d,%d)", index+1, step.At[0], step.At[1])
	}
}

const residentPaidRouteRetryDelay = 12 * time.Minute

func residentRouteFeeKey(route *activities.NativeRoute) string {
	if route.Approach != "" {
		return route.Approach
	}
	return route.ID
}

func residentTrainingTollKey(n *entity) string {
	// Share the paid gate across plain NPC visits, scripts and training.
	for _, spec := range seaPasses {
		if spec.matchesGate(n) {
			return spec.tollKey()
		}
	}
	for _, destination := range residentTrainingDestinations {
		if route := destination.script; route != nil && route.TravelBudget > 0 {
			for _, step := range route.Steps {
				if step.Action == activities.RouteGate && step.Floor == n.floor && step.At == (activities.Point{n.x, n.y}) {
					return fmt.Sprintf("gate:%d:%d:%d", n.floor, n.x, n.y)
				}
			}
		}
	}
	return ""
}

func (w *World) rememberResidentRouteFee(e *entity, key string) {
	r, now := e.aiActor.resident, w.now()
	if r.nativeRouteFees == nil {
		r.nativeRouteFees = make(map[string]time.Time)
	}
	maps.DeleteFunc(r.nativeRouteFees, func(_ string, until time.Time) bool {
		return !now.Before(until)
	})
	r.nativeRouteFees[key] = now.Add(residentPaidRouteRetryDelay)
	if key == seaPasses[seaPassID].tollKey() {
		// A rollback must still recognize the fare without a data migration.
		r.nativeRouteFees[seaPassID] = r.nativeRouteFees[key]
	}
}

func (w *World) useResidentNativeRouteGate(e, gate *entity, destination int, title string) bool {
	if members, ok := residentSupportTrainingMembers(e); ok {
		return w.startResidentSupportGate(e, gate, members, destination, title)
	}
	if e.party != nil {
		w.leaveParty(e, false) // travelAIResident only accepts the resident's own team.
	}
	reply := e.captureResidentNPC()
	e.window = nil
	floor, x, y, gold := e.floor, e.x, e.y, e.char.Gold
	r := e.aiActor.resident
	route := residentNativeRouteByID(r.nativeRouteID)
	w.talkNPC(e, gate)
	win := e.window
	if win != nil && win.cost > 0 && route != nil && w.now().Before(r.nativeRouteFees[residentRouteFeeKey(route)]) {
		e.residentNPC, e.window = nil, nil
		return w.failResidentNativeRoute(e, title, "近期已付过这段通行费，先在附近练级或补给")
	}
	if win != nil && win.npc == gate.id && win.seq == seqWarpMan && win.buttons&BtnYes != 0 &&
		win.cost <= w.residentDiscretionaryGold(e) {
		w.npcWindowReply(e.id, gate.id, win.seq, BtnYes, "")
	}
	e.residentNPC, e.window = nil, nil
	if route != nil && e.char.Gold < gold {
		w.rememberResidentRouteFee(e, residentRouteFeeKey(route))
		w.saveAIActor(e)
	}
	if e.floor != destination || (e.floor == floor && e.x == x && e.y == y) {
		return w.failResidentNativeRoute(e, title, reply.describe("通关未完成或需要保留补给金"))
	}
	r.nativeRouteStep++
	r.nativeRouteFailures, r.nativeRouteRetry = 0, time.Time{}
	w.recordResidentTravel(e, "通过"+gate.name+"的原生通关对话")
	return true
}

const samugirNamidaApproachIndex = -100

var samugirNamidaApproach = [...]aiWaypoint{
	{x: 615, y: 515}, {x: 597, y: 537}, {x: 575, y: 559}, {x: 553, y: 581},
	{x: 533, y: 603}, {x: 524, y: 610}, {x: 502, y: 602}, {x: 480, y: 619},
	{x: 470, y: 631, exitFloor: 1100},
}

// Join the Koao approach from the Samugir side of Sainas. Each waypoint
// stays within the live pathfinder's search budget.
func (w *World) residentSamugirNamidaStep(e *entity, script *activities.NativeRoute) (activities.NativeRouteStep, int, bool) {
	r := e.aiActor.resident
	index := -1
	if previous := r.nativeRouteStep - samugirNamidaApproachIndex; r.nativeRouteID == script.ID &&
		previous >= 0 && previous < len(samugirNamidaApproach) {
		index = previous
	} else {
		distance := 60
		for i, point := range samugirNamidaApproach {
			d := max(abs(e.x-point.x), abs(e.y-point.y))
			if d < distance && (point.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, point, 70)) != 0) {
				index, distance = i, d
			}
		}
	}
	if index < 0 {
		return activities.NativeRouteStep{}, 0, false
	}
	point := samugirNamidaApproach[index]
	if point.exitFloor == 0 && point.reached(e.x, e.y) {
		index++
		point = samugirNamidaApproach[index]
	}
	action := activities.RouteWalk
	if point.exitFloor != 0 {
		action = activities.RouteWarp
	}
	return activities.NativeRouteStep{
		Floor: e.floor, At: activities.Point{point.x, point.y}, To: point.exitFloor,
		Action: action, Note: fmt.Sprintf("从萨村方向走萨伊那斯原生道路前往柯奥村 (%d,%d)", point.x, point.y),
	}, samugirNamidaApproachIndex + index, true
}

func (w *World) residentNativeRouteStep(e *entity, d residentTrainingDestination) (activities.NativeRouteStep, int, bool) {
	r, script := e.aiActor.resident, d.script
	if script.Approach == "namida-entry" && e.floor == fishingOutskirts && r.circuit.villageFloor == samugirCircuit.villageFloor {
		if step, index, ok := w.residentSamugirNamidaStep(e, script); ok {
			return step, index, true
		}
	}
	index := -1
	if r.nativeRouteID == script.ID {
		index = r.nativeRouteStep
	}
	return w.nativeTrainingRouteStep(e, d, index)
}

func (w *World) nativeTrainingRouteStep(e *entity, d residentTrainingDestination, index int) (activities.NativeRouteStep, int, bool) {
	script := d.script
	steps := script.Steps
	if supply, index, ok := w.residentNativeSupplyStep(e, steps); ok {
		return supply, index, true
	}
	final := activities.NativeRouteStep{Floor: d.floor, At: activities.Point{d.anchor.x, d.anchor.y}, Action: activities.RouteWalk}
	if e.floor == tearSeaFloor && d.floor == e.floor &&
		(index == len(steps) ||
			max(abs(e.x-d.anchor.x), abs(e.y-d.anchor.y)) <= 48 &&
				(final.At == (activities.Point{e.x, e.y}) || len(w.searchAIResidentPath(e, e.x, e.y, nativeRouteWaypoint(final), 60)) > 0)) {
		// The incoming same-floor gate may already be behind this character.
		// An ordinary path to the destination proves that no gate is needed.
		return final, len(steps), true
	}
	// A restart on the southern stretch must not send the party back to the bridge.
	kinzo := e.floor == 200 && (kinzoLevel(script.ID) != 0 || kinzoCrossing(script.ID) != 0)
	if kinzo && index >= 0 && index < len(steps) && steps[index].Floor == 200 && e.y != 507 && (e.y > 507) != (steps[index].At[1] > 507) {
		index = -1
	}
	if index >= 0 {
		for index < len(steps) && steps[index].Floor == e.floor {
			step := steps[index]
			if step.Action != activities.RouteWalk || !nativeRouteWaypoint(step).reached(e.x, e.y) {
				return step, index, true
			}
			index++
		}
		if index == len(steps) && e.floor == d.floor {
			return final, index, true
		}
	}
	// On the far side of the first seal portal the entrance is on the
	// same floor, but unreachable. Re-anchor on a reachable step below.
	// MM cave walks can resume well past the first checkpoint on their starting map.
	caveWalk := script.ID == mmQuarry || script.ID == mmDoor || script.ID == mmQuarryFull || script.ID == mmDoorFull || script.ID == mmGateRoad
	if !kinzo && !caveWalk && steps[0].Floor == e.floor && e.floor != fishingOutskirts && e.floor != d.floor && script.ID != sealEntrance && script.ID != sealReturn && script.ID != sealDescent && !slices.Contains(sealClimbs[:], script.ID) {
		return steps[0], 0, true
	}
	best, distance := -1, 110
	for i, step := range steps {
		if step.Floor != e.floor {
			continue
		}
		if kinzo && (e.y <= 507) != (step.At[1] <= 507) {
			continue
		}
		goal := nativeRouteWaypoint(step)
		diff := max(abs(e.x-goal.x), abs(e.y-goal.y))
		if diff < distance && (goal.reached(e.x, e.y) || len(w.aiResidentPath(e, goal)) > 0) {
			best, distance = i, diff
		}
	}
	if best < 0 {
		return activities.NativeRouteStep{}, 0, false
	}
	if steps[best].Action == activities.RouteWalk && nativeRouteWaypoint(steps[best]).reached(e.x, e.y) {
		best++
	}
	if best == len(steps) {
		return final, best, true
	}
	// A route joined at the shore still visits the fisher before the entrance.
	if best > 0 && steps[best].Action == activities.RouteWarp && steps[best-1].Action == activities.RouteCollect {
		best--
	}
	return steps[best], best, true
}

func (w *World) residentNativeSupplyStep(e *entity, steps []activities.NativeRouteStep) (activities.NativeRouteStep, int, bool) {
	for index, buy := range steps {
		if buy.Action != activities.RouteBuy || w.residentNativeSupplyBuyer(e, buy.Item) == nil {
			continue
		}
		if e.floor == buy.Floor {
			return buy, index, true
		}
		// A resident who comes from a quest can enter the approach after the
		// shop. Backtrack only along verified, reversible public entrances.
		for offset, step := range steps[index+1:] {
			if step.Action == activities.RouteGate {
				break
			}
			if step.Action != activities.RouteWarp || step.To != e.floor || step.Floor == e.floor {
				continue
			}
			entry, ok := w.game.WarpAt(step.Floor, step.At[0], step.At[1])
			if !ok || entry.ToFloor != e.floor || entry.Free != "" {
				continue
			}
			back, ok := w.game.WarpAt(e.floor, entry.ToX, entry.ToY)
			if ok && back.Free == "" && back.ToFloor == step.Floor && back.ToX == step.At[0] && back.ToY == step.At[1] {
				return activities.NativeRouteStep{
					Floor: e.floor, To: back.ToFloor, At: activities.Point{entry.ToX, entry.ToY},
					Action: activities.RouteWarp, Note: "沿原生入口返回商店补买通行证",
				}, -2 - index - offset, true
			}
		}
	}
	return activities.NativeRouteStep{}, 0, false
}

func (w *World) failResidentNativeRoute(e *entity, title, reason string) bool {
	r := e.aiActor.resident
	label := fmt.Sprintf("%s [%s] · 第 %d 步 · 地图 %d (%d,%d) · %s",
		title, r.nativeRouteID, r.nativeRouteStep+1, e.floor, e.x, e.y, reason)
	r.retryTrainingRoute = w.now().Add(8 * time.Minute)
	r.returning = true
	r.assistTravel = residentAssistTravel{}
	r.nativeRouteID, r.nativeRouteStep = "", 0
	e.aiActor.goal = title + " · " + reason
	w.recordAIProfile(e.aiActor, "路线卡关", label)
	w.saveAIActor(e)
	return true
}

func (w *World) startResidentNativeRoute(e *entity, script *activities.NativeRoute, index int) {
	w.noteLedgerTrainingRoute(e, script.ID)
	r := e.aiActor.resident
	r.fordeShortcutLoadout = nil
	r.nativeRouteCaptureStop = false
	r.nativeKinzoAttempted = false
	r.nativeKinzoPetTreated = false
	r.nativeRouteID, r.nativeRouteStep = script.ID, index
	r.assistTravel = residentAssistTravel{}
	r.nativeRouteFailures, r.nativeRouteRetry = 0, time.Time{}
	if r.abuPracticeRoute == script.ID {
		r.abuPracticeRoute, r.abuPracticeRouteUntil = "", time.Time{}
		r.abuPracticeTarget, r.abuPracticePet = 0, nil
	}
	w.recordAIProfile(e.aiActor, "原生路线", fmt.Sprintf("开始%s · %s", script.Title, script.ID))
}

func (w *World) retryResidentNativeRoute(e *entity, title, reason string) bool {
	r := e.aiActor.resident
	r.nativeRouteFailures++
	if r.nativeRouteFailures >= residentScriptRetries {
		return w.failResidentNativeRoute(e, title, "重试 5 次仍未推进 · "+reason)
	}
	r.path = nil
	r.nativeRouteRetry = w.now().Add(time.Duration(3*r.nativeRouteFailures) * time.Second)
	e.aiActor.nextStep = r.nativeRouteRetry
	e.aiActor.goal = title + " · 等待重新寻路"
	return true
}

func residentNativeRouteByID(id string) *activities.NativeRoute {
	if id == "" {
		return nil
	}
	for _, d := range residentTrainingDestinations {
		if d.script != nil && d.script.ID == id {
			return d.script
		}
	}
	return nil
}

func residentNativeRouteStatus(r *aiResident) *residentScriptBrief {
	script := residentNativeRouteByID(r.nativeRouteID)
	if script == nil {
		return nil
	}
	brief := &residentScriptBrief{Title: script.Title, Purpose: script.Purpose, Step: "走原生海洞入口"}
	if r.nativeRouteStep >= samugirNamidaApproachIndex &&
		r.nativeRouteStep < samugirNamidaApproachIndex+len(samugirNamidaApproach) {
		point := samugirNamidaApproach[r.nativeRouteStep-samugirNamidaApproachIndex]
		brief.Step = fmt.Sprintf("从萨村方向前往柯奥村 (%d,%d)", point.x, point.y)
	} else if r.nativeRouteStep < -1 {
		brief.Step = "沿原生入口返回商店补买通行证"
	}
	if r.nativeRouteStep >= 0 {
		brief.Step = "进入练级区"
		if r.nativeRouteStep < len(script.Steps) {
			brief.Step = nativeRouteStepLabel(script.Steps[r.nativeRouteStep], r.nativeRouteStep)
		}
	}
	if r.nativeRouteFailures > 0 {
		brief.RetryCount = r.nativeRouteFailures
		brief.Step += " · 等待重试"
	}
	return brief
}

func (w *World) trainResidentNearby(e *entity) bool {
	if w.Rules.EncounterRate <= 0 || e.isFollower() || w.game.Battle == nil {
		return false
	}
	if t := &e.aiActor.resident.training; t.replacementFloor == e.floor {
		return w.grindAIResident(e, t.replacement)
	}
	if w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(e.floor, e.x, e.y)) {
		return w.grindAIResident(e, aiWaypoint{x: e.x, y: e.y})
	}
	return false
}

func (w *World) residentWalkingTrainingRoute(e *entity, toGiiru, recruiting bool) *residentDungeonRoute {
	abu := &residentDungeons[1]
	var route *residentDungeonRoute
	for i := range residentDungeons {
		candidate := &residentDungeons[i]
		if e.char.Level >= candidate.level && len(candidate.waypoints(e.aiActor.resident.circuit)) > 0 &&
			(candidate.floor != 31401 || w.residentReadyForSea(e)) &&
			(w.residentDungeonTrainingFits(e, candidate) || toGiiru && candidate.floor == 31401 || recruiting && candidate == abu) {
			route = candidate
		}
	}
	if recruiting {
		route = abu
	}
	return route
}

func (w *World) residentDungeonTrainingFits(e *entity, route *residentDungeonRoute) bool {
	if route.floor == 31401 {
		slot := w.residentSeaPetSlot(e)
		if slot < 0 {
			return false
		}
		e = residentWithBattlePet(e, slot)
	} else if w.residentDungeonDanger(e, route) {
		return false
	}
	if route == &residentDungeons[1] {
		for i := range residentAbuStairs {
			if w.residentAbuFloorFits(e, route.floor+i) {
				return true
			}
		}
		return false
	}
	return w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(route.floor, route.hunt.x, route.hunt.y))
}

// residentDungeonDanger is the danger report a dungeon route keeps under its
// entrance key (-floor), judged like an area report at the route's hunting
// area: an old report at a spot whose monsters are not above the character
// stops closing the route after residentDangerReportLifetime (#633). The sea
// passage report used to close the Giiru routes for good.
func (w *World) residentDungeonDanger(e *entity, route *residentDungeonRoute) bool {
	sample := e.aiActor.resident.training.known[-route.floor]
	var area *data.EncountArea
	if w.game.Battle != nil {
		area = w.game.Battle.AreaAt(route.floor, route.hunt.x, route.hunt.y)
	}
	if area == nil {
		return w.residentRecentTrainingDanger(e, sample)
	}
	return w.residentRecentTrainingDanger(e, sample) && !w.residentStaleDangerReport(e, area, sample)
}

func (w *World) residentAbuFloorFits(e *entity, floor int) bool {
	return slices.ContainsFunc(w.aiActors.training[floor], func(area data.EncountArea) bool {
		return w.residentTrainingSpotAllowed(e, &area)
	})
}

func (w *World) stepResidentAbuTraining(e *entity, practice residentAbuPractice, recruiting bool) bool {
	if w.Rules.EncounterRate <= 0 || e.isFollower() {
		return false
	}
	t := &e.aiActor.resident.training
	const firstFloor = 10001
	lastFloor := firstFloor + len(residentAbuStairs) - 1
	target := practice.floor
	if recruiting {
		target = lastFloor
	}
	if target == 0 {
		bd := w.game.Battle
		if t.replacementFloor == e.floor && w.residentTrainingSpotAllowed(e, bd.AreaAt(e.floor, t.replacement.x, t.replacement.y)) {
			return w.grindAIResident(e, t.replacement)
		}
		if w.residentTrainingSpotAllowed(e, bd.AreaAt(e.floor, e.x, e.y)) {
			return w.grindAIResident(e, aiWaypoint{x: e.x, y: e.y})
		}
		if anchor, ok := w.residentNearbyTrainingAnchor(e); ok {
			t.replacement, t.replacementFloor = anchor, e.floor
			return w.grindAIResident(e, anchor)
		}
		for distance := 1; distance < len(residentAbuStairs); distance++ {
			up, down := e.floor-distance, e.floor+distance
			if down <= lastFloor && w.residentAbuFloorFits(e, down) {
				target = down
				break
			}
			if up >= firstFloor && w.residentAbuFloorFits(e, up) {
				target = up
				break
			}
		}
	}
	if target == 0 && e.floor == lastFloor && w.residentCashShortfall(e) < residentCashMaterialShortfall {
		if plan := w.residentAbuPetPracticePlan(e, true); plan.recovery {
			w.commitResidentAbuPractice(e, plan)
			practice, target = plan, plan.floor
		}
	}
	if e.floor == practice.floor {
		w.pauseResidentTraining(e)
		t.assigned = false
		e.aiActor.goal = residentAbuPetPracticeGoal
		w.walkResidentPracticeArea(e, practice.anchor, practice.area)
		return true
	}
	if target == 0 || target == e.floor {
		return w.seekResidentTraining(e)
	}
	stairs := residentAbuStairs[e.floor-firstFloor]
	exit := stairs.down
	if target < e.floor {
		exit = stairs.up
	}
	w.pauseResidentTraining(e)
	t.assigned, t.replacementFloor = false, 0
	e.aiActor.goal = fmt.Sprintf("前往阿布洞窟地下 %d 楼", target-firstFloor+1)
	w.walkAIResident(e, exit)
	return true
}

func (w *World) tryResidentSeaBridge(e *entity) bool {
	for _, guard := range w.floors[e.floor] {
		if guard.npc == nil || guard.npc.Function != "NPCEnemy" || guard.name != "坏心眼的愿藏" ||
			guard.hidden() || chebyshev(e, guard) > 40 {
			continue
		}
		if chebyshev(e, guard) > 1 {
			goal := aiWaypoint{x: guard.x, y: guard.y, radius: 1}
			if (e.aiActor.resident.destination != goal || len(e.aiActor.resident.path) == 0) &&
				len(w.searchAIResidentPath(e, e.x, e.y, goal, 64)) == 0 {
				return false
			}
			w.walkAIResident(e, goal)
			return true
		}
		w.face(e, guard)
		w.npcEnemyTalk(e, guard)
		if win := e.window; win != nil && win.npc == guard.id && win.seq == seqNpcEnemyStart {
			e.window = nil
			w.npcEnemyReply(e, guard, win, BtnYes, "")
		}
		return e.fight != nil
	}
	return false
}

func (w *World) residentReadyForSea(e *entity) bool {
	if w.residentSeaPetSlot(e) < 0 {
		return false
	}
	if residentOwnTeam(e) {
		for _, member := range e.party.slots[1:] {
			if member != nil && w.residentSeaPetSlot(member) < 0 {
				return false
			}
		}
	}
	return true
}

func (w *World) residentSeaPetSlot(e *entity) int {
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*5 < hp*4 {
		return -1
	}
	if w.residentSeaPetRouteReady(e, e.pets.Battle) {
		return e.pets.Battle
	}
	bestSlot, best := -1, 0
	for slot, pet := range e.pets.Pets {
		if w.residentSeaPetRouteReady(e, slot) && w.residentReserveWorthy(e, pet) {
			if value := w.residentBattlePetValue(e, pet); bestSlot < 0 || value > best {
				bestSlot, best = slot, value
			}
		}
	}
	return bestSlot
}

// residentReserveWorthy keeps a reserve swapped in for a route or the sea a
// real fighter, not just a loyal pet: the battle pet picker would swap a far
// weaker one straight back, and it would be a liability on the trip (#523
// replays 3 and 4). A lower-level reserve must be worth at least half of the
// current battle pet; otherwise practice or another route remedies the gap.
func (w *World) residentReserveWorthy(e *entity, pet *Pet) bool {
	if !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return true
	}
	current := w.petAt(e, e.pets.Battle)
	return pet == current || pet.Level >= current.Level ||
		w.residentBattlePetValue(e, pet)*2 >= w.residentBattlePetValue(e, current)
}

func residentWithBattlePet(e *entity, slot int) *entity {
	if slot == e.pets.Battle {
		return e
	}
	probe, bag := *e, *e.pets
	bag.Battle, probe.pets = slot, &bag
	return &probe
}

func (w *World) residentSeaPetRouteReady(e *entity, slot int) bool {
	if !w.residentBattlePetAvailable(e, slot) || !w.residentSeaPetReady(e, w.petAt(e, slot)) {
		return false
	}
	sample := e.aiActor.resident.training.known[-31401]
	if sample.UnsafeUntil.IsZero() && sample.UnsafeLoadout == nil {
		return true
	}
	return !w.residentDungeonDanger(residentWithBattlePet(e, slot), &residentDungeons[2])
}

// residentSeaPetReady is a healthy, obedient battle pet for the sea passage.
// Its level is not checked against the sea cave (#633); a route that trains
// at the far end judges the pet against its own destination area.
func (w *World) residentSeaPetReady(e *entity, pet *Pet) bool {
	return pet != nil && !pet.Away && pet.HP*4 >= w.petMaxHP(pet)*3 && w.petLoyalty(e, pet) >= residentSeaMinPetLoyalty
}

// Pet level is not a sea gate (#530, #633: the owner removed the sea-route
// pet level check). Loyalty only needs the safe battle line: from 20 up a pet
// at worst picks a random target or acts randomly (BATTLE_PetLoyalCheck in
// GMSV); below it the pet attacks its owner or runs. The original sea passage
// asks nothing of the pet, so the former line of 50 was a resident-only rule
// that kept most of the fishing village waiting (#633).
const residentSeaMinPetLoyalty = residentSafeBattleLoyalty

func (w *World) prepareResidentSeaTeam(e *entity) bool {
	if !w.residentReadyForSea(e) {
		return false
	}
	w.equipResidentSeaPet(e)
	if residentOwnTeam(e) {
		for _, member := range e.party.slots[1:] {
			if member != nil {
				w.equipResidentSeaPet(member)
			}
		}
	}
	return true
}

func (w *World) equipResidentSeaPet(e *entity) {
	slot := w.residentSeaPetSlot(e)
	if slot >= 0 && e.aiActor != nil && e.aiActor.resident != nil {
		e.aiActor.resident.seaPetPrepUntil = w.now().Add(10 * time.Minute)
	}
	if slot >= 0 && slot != e.pets.Battle {
		e.pets.Battle = slot
		w.petsChanged(e)
		w.recordAIProfile(e.aiActor, "战宠", "换上"+e.pets.Pets[slot].displayName()+"，准备海洞练级")
		w.saveAIActor(e)
	}
}

func (w *World) residentNeedsCheapRecovery(e *entity) bool {
	hp, _ := w.maxHPMP(e)
	if e.char.HP < 0 || e.char.HP*3 >= hp || w.residentRecoverySlot(e, true, false) >= 0 {
		return false
	}
	for _, nurse := range w.floors[e.aiActor.resident.circuit.clinicFloor] {
		if nurse.npc != nil && nurse.npc.Function == "WindowHealer" && e.char.Gold >= healerCost(e, nurse, true, false) {
			return false
		}
	}
	return true
}

func nearestResidentWaypoint(waypoints []aiWaypoint, x, y int) int {
	best, distance := 0, -1
	for i, p := range waypoints {
		if d := max(abs(p.x-x), abs(p.y-y)); distance < 0 || d < distance {
			best, distance = i, d
		}
	}
	return best
}

func (w *World) useResidentFeather(e *entity, route *residentDungeonRoute) bool {
	if route == nil && w.returnResidentWithQuestFeather(e) {
		return true
	}
	r := e.aiActor.resident
	if noWarpFloors[e.floor] ||
		w.hasItemWhere(e, func(d *data.ItemDef) bool {
			return d.DropAtLogout || d.Type == data.ItemWares || d.ID == 2609 || d.ID == 2704
		}) {
		return false
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		item := e.inv[slot]
		def := w.itemDef(item)
		if !residentTravelFeather(def) {
			continue
		}
		arg, uses := def.Argument, def.Uses
		if def.UseFunc == "ITEM_useWarpForNum" && item.Arg != "" {
			arg, uses = item.Arg, item.Uses
		}
		if def.UseFunc == "ITEM_useWarpForNum" && uses > 1 && warpRecordFloors[e.floor] == "" {
			continue
		}
		p := strings.Fields(arg)
		if len(p) < 4 {
			continue
		}
		floor, x, y := data.Atoi(p[1]), data.Atoi(p[2]), data.Atoi(p[3])
		if !w.aiWalkable(floor, x, y) {
			continue
		}
		if route == nil {
			if floor != r.circuit.villageFloor {
				continue
			}
		} else {
			if floor != fishingOutskirts {
				continue
			}
			waypoints := route.waypoints(r.circuit)
			index := nearestResidentWaypoint(waypoints, x, y)
			near := waypoints[index]
			if index < 2 || max(abs(near.x-x), abs(near.y-y)) > 80 {
				continue
			}
			landing := *e
			landing.floor = floor
			if !near.reached(x, y) && len(w.searchAIResidentPath(&landing, x, y, near, 95)) == 0 {
				continue
			}
		}
		if def.UseFunc == "ITEM_useWarpForNum" {
			w.useWarpForNum(e, slot, def)
		} else {
			w.useWarp(e, slot, def)
		}
		if e.floor == floor && e.x == x && e.y == y {
			r.nextTravel = w.now().Add(30 * time.Second)
			purpose := "回村补给"
			if route != nil {
				purpose = "赶往" + route.name
			}
			w.recordResidentTravel(e, fmt.Sprintf("使用%s%s (%d,%d)", def.Name, purpose, x, y))
			return true
		}
	}
	return false
}

func residentTravelFeather(def *data.ItemDef) bool {
	return def != nil && (def.UseFunc == "ITEM_useWarp" || def.UseFunc == "ITEM_useWarpForNum") && strings.Contains(def.Name, "羽毛")
}

func (w *World) recordResidentTravel(e *entity, text string) {
	r := e.aiActor.resident
	r.path, r.trainingRoute = nil, nil
	w.recordAIProfile(e.aiActor, "赶路", text)
	w.saveAIActor(e)
}

// A recoverable pause inside the caves must not turn a paid trip into a
// new purchase. Never carry the reservation back to a pre-toll floor.
func (w *World) sharedApproachHandback(e *entity, run *residentSharedAssist, reason assistTaskReason) int {
	r := e.aiActor.resident
	if run != currentSharedApproach(e) || r.returning || e.party != nil || r.script != nil {
		return 0
	}
	switch reason {
	case assistReasonPetHP:
		r.returning, r.clinicVisited = true, false
		if run.fordeLoadout != nil {
			w.rememberFordeLoadout(e, run.fordeLoadout)
			run.fordeLoadout = nil
		}
		return 0
	case assistReasonPath, assistReasonBusy, assistReasonOccupied, assistReasonBagFull, assistReasonMissingItem:
	default:
		return 0
	}
	t := run.task.training
	step, index, ok := w.nativeTrainingRouteStep(e, t.destination, t.step)
	if !ok || index < run.trainingApproach || step.Floor != e.floor {
		return 0
	}
	return index
}

func namidaBridgeWalk(e *entity, script *activities.NativeRoute, step activities.NativeRouteStep) bool {
	b := kinzoBattle
	return script != nil && script.Approach == "namida-entry" && step.Action == activities.RouteWalk &&
		e.floor == b.floor && step.Floor == b.floor && e.y < b.point[1] && step.At[1] > b.point[1]
}

// NPC_NPCEnemy_Encount permits the party leader to accept on the
// party's behalf. A support trip may only commit its own resident team.
func (w *World) challengeNamidaBridge(e, guard *entity) bool {
	r := e.aiActor.resident
	if e.party == nil {
		return kinzoBattle.challenge(w, e, guard, &r.nativeKinzoAttempted)
	}
	if r.supportRoute == "" || r.supportRoute != r.nativeRouteID {
		return false
	}
	members, team := residentSupportTrainingMembers(e)
	helpers := members[1:]
	if !team {
		peer := residentSupportTrainingPeer(e)
		if peer == nil {
			return false
		}
		helpers = []*entity{peer}
	}
	for _, member := range helpers {
		if !isResident(member) || member.party != e.party || member.busy() || member.window != nil ||
			member.hasAngelEncounterProtection() || !kinzoBattle.ready(w, member) {
			return false
		}
	}
	// As for the leader, joinEncounter must use the evaluated lineup.
	for _, member := range helpers {
		member.aiActor.inSceneryBattle = true
		defer func() { member.aiActor.inSceneryBattle = false }()
	}
	return kinzoBattle.beginChallenge(w, e, guard, &r.nativeKinzoAttempted, kinzoBattle.approach)
}
