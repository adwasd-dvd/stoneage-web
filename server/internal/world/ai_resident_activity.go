package world

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const adultRiteHall = 10204
const adultRiteBagSlots = 15
const heroIslandRescuePlan = "hero-island-rescue"
const heroFireStonePlan = "hero-fire-stone"
const heroFourStonesPlan = "hero-four-stones"

const foobaPlan = "fooba-antidote"

const foobaFatherPlan = "fooba-father"

var residentFoobaFatherScript = activities.Script{
	ID: "native-fooba-father", Title: "逃走的呼拔拔 · 送药给小孩的父亲", Category: "任务",
	Purpose: "在乌鲁力药剂师家交一份麻痹解药，换阿萨Lv3鸣子。想留药请勿启动。",
	Code:    [][]string{{"activity", foobaFatherPlan}},
}

var residentFoobaScript = activities.Script{
	ID: "native-fooba-antidote", Title: "多多村 · 逃走的呼拔拔", Category: "任务",
	Purpose: "从加加村备两张乌鲁力羽毛，或从乌鲁力、多多备一张。从零开始留十一格，已有竖琴或骨头可少留。携竖琴收骨，药剂师会收走全部同种骨头，给一份麻痹解药。",
	Code:    [][]string{{"activity", foobaPlan}},
}

const marjuPlan = "marju-mail"

var residentMarjuScript = activities.Script{
	ID: "native-marju-mail", Title: "霍特尔村 · 水田家送信", Category: "任务",
	Purpose: "50 级起单人从霍特尔村找马祖接信。备萨村、霍特尔村羽毛各一张，穿过三层迷宫找卡伊特拿切绳石，再回村领取随机武器。",
	Code:    [][]string{{"activity", marjuPlan}},
}

func deliveryPlan(id string) bool {
	return id == shellFlowerPlan || id == yamPlan || id == marjuPlan || id == foobaPlan || id == foobaFatherPlan || id == marlonFlightID
}

const yamPlan = "yam-axe"

// Keep hand-ins between goals even before a reconnected resident scores
// the next task. The bracelet, flute and random rewards are not hand-ins.
func mailHandIn(id int) bool {
	switch id {
	case 2415: // Yayoi and Himiko
		return true
	case 2424, 2425, 2426: // Goaya flower and both letters
		return true
	case 2486, 2487, 2488: // Chikaka flower, mother's hair ornament and reply
		return true
	}
	return false
}

func deliveryQuestItem(id int) bool {
	return mailHandIn(id) || id == 2446 || id == 2447 || id == 2449 || id == 2416 || id == 2423 || id == 2687 || id == 2697
}

var residentYamScript = activities.Script{
	ID: "native-yam-axe", Title: "卡坦村 · 亚姆亚姆的斧头", Category: "任务",
	Purpose: "从卡坦村出发，备好霍特尔村和卡坦村羽毛各一张。送斧给马提，带回感谢信换改良斧头。",
	Code:    [][]string{{"activity", yamPlan}},
}

const mousePlan = "jiajia-mouse"

func mouseQuestItem(id int) bool { return id == 1696 || id == 1750 || id == 1697 || id == 1698 }

var residentMouseScript = activities.Script{
	ID: "native-jiajia-mouse", Title: "加加村 · 偷吃粮食的老鼠", Category: "任务",
	Purpose: "建议50级，带不可思议的贝壳找帕尔多，取鼠牙，到村长家打鼠骨，交付后领取随机手环。",
	Code:    [][]string{{"activity", mousePlan}},
}

var residentHekiseiScript = activities.Script{
	ID: "native-hekisei-cave", Title: "碧青洞窟", Category: "任务",
	Purpose: "取群青的水、打深蓝色石头，经贤者合成水晶并领取水的戒指",
	Code:    [][]string{{"activity", "hekisei-cave"}},
}

var residentForestryPermitScript = activities.Script{
	ID: "native-forestry-permit", Title: "采伐许可证", Category: "任务",
	Purpose: "给樵夫巴尔取来石斧，用他的介绍信找赛尚领取采伐许可证",
	Code:    [][]string{{"activity", "forestry-permit"}},
}

var residentHeroWaterStoneScript = activities.Script{
	ID: "native-hero-water-stone", Title: "涛之圣石", Category: "任务",
	Purpose: "替米兰达训练指定的迪欧，办理采伐许可证，完成原生交付",
	Code:    [][]string{{"activity", "hero-water-stone"}},
}

var residentHeroWindStoneScript = activities.Script{
	ID: "native-hero-wind-stone", Title: "岚之圣石与加美训练", Category: "任务",
	Purpose: "领取加美、分段练到 33 级，按需拼接仙人钓竿微脚本并交付原生圣石任务",
	Code:    [][]string{{"activity", "hero-wind-stone"}},
}

var residentHeroFireStoneScript = activities.Script{
	ID: "native-hero-fire-stone", Title: "炎之圣石", Category: "任务",
	Purpose: "向泰坦队员换钥匙，搭原生航线到考古家处换炎之圣石",
	Code:    [][]string{{"activity", heroFireStonePlan}},
}

var residentHeroFourStonesScript = activities.Script{
	ID: "native-hero-four-stones", Title: "四圣石交付", Category: "任务",
	Purpose: "将四圣石交给海底宫殿的萨姆吉尔，按原生规则领取金格萨贝鲁",
	Code:    [][]string{{"activity", heroFourStonesPlan}},
}

var residentHeroShellScript = activities.Script{
	ID: "native-hero-shell", Title: "不可思议的贝壳", Category: "任务",
	Purpose: "根据角色已登记的原生记录点完成贝壳与花的交换委托",
	Code:    [][]string{{"activity", "hero-shell"}},
}

var residentHeroIslandRescueScript = activities.Script{
	ID: "native-hero-island-rescue", Title: "英雄岛前传 · 寻找失踪的孙女", Category: "任务",
	Purpose: "走波拉山原生路线，击败龙王守卫并交付委托",
	Code:    [][]string{{"activity", heroIslandRescuePlan}},
}

var residentHeroIslandEntryScript = activities.Script{
	ID: "native-hero-island-entry", Title: "英雄岛入岛", Category: "任务",
	Purpose: "携带不可思议的贝壳，按原生条件从萨村免费进入英雄岛",
	Code:    [][]string{{"activity", "hero-island-entry"}},
}

var residentDarkCaveEntryScript = activities.Script{
	ID: "native-dark-cave-entry", Title: "漆黑洞窟入洞", Category: "任务",
	Purpose: "从吉鲁岛西侧通过漆黑洞窟的两道原生守卫",
	Code:    [][]string{{"activity", "dark-cave-entry"}},
}

var residentDarkCaveMazeScript = activities.Script{
	ID: "native-dark-cave-maze", Title: "漆黑洞窟迷宫", Category: "任务",
	Purpose: "沿原生传送点穿越漆黑洞窟迷宫，挑战漆黑的守护兽",
	Code:    [][]string{{"activity", "dark-cave-maze"}},
}

var residentDarkCaveUpperScript = activities.Script{
	ID: "native-dark-cave-upper", Title: "漆黑洞窟深处", Category: "任务",
	Purpose: "从漆黑守护兽之后继续前进，挑战帖拉所伊朵",
	Code:    [][]string{{"activity", "dark-cave-upper"}},
}

var residentHeroKameiPoleScript = activities.Script{
	ID: "native-hero-kamei-pole", Title: "制作仙人钓竿", Category: "任务",
	Purpose: "白天向渔村钓竿专家交付曼模竿和超级姆依",
	Code:    [][]string{{"activity", "hero-kamei-pole"}},
}

func (w *World) reserveAdultRiteBag(e *entity) bool {
	if e.aiActor == nil || e.aiActor.resident == nil || e.char.Level < 30 || e.eventDone(4) ||
		w.exBagEntries(e, 2417) >= adultRiteBagSlots || w.freeBagSlots(e) > adultRiteBagSlots {
		return false
	}
	run := e.aiActor.resident.script
	program := w.aiActors.activityScripts["adult-rite"]
	return e.floor == adultRiteHall || run != nil && program != nil && run.entryID == program.ID
}

var residentActivities = func() []activities.Plan {
	plans, err := activities.Plans()
	if err != nil {
		panic(err)
	}
	var fire, rescue, salt, kuga, wind, princess *activities.Plan
	for i := range plans {
		switch plans[i].ID {
		case heroWindStonePlan:
			wind = &plans[i]
		case princessTraining:
			princess = &plans[i]
		case saltPlan:
			salt = &plans[i]
		case kugaPlan:
			kuga = &plans[i]
		case heroFireStonePlan:
			fire = &plans[i]
		case heroIslandRescuePlan:
			rescue = &plans[i]
		}
	}
	// Share only the verified walk from the earth city to Eden.
	if salt != nil && kuga != nil {
		for _, stage := range salt.Stage {
			if stage.Phase != "submit" {
				continue
			}
			for _, r := range stage.Travel {
				switch r.Floor {
				case 7112, 7100, 708, 701, 60004, 60003, 700:
					kuga.Travel = append(kuga.Travel, r)
				}
			}
		}
	}
	if fire != nil && rescue != nil {
		fire.Travel = append(fire.Travel, rescue.Travel...)
	}
	// The same Abu and undersea entrances are used to train Kamei.
	if wind != nil && princess != nil {
		for _, r := range wind.Travel {
			if r.Action == "walk" && (r.Floor == 100 && (r.To == 10001 || r.To == 31401) || r.Floor == 10001 && r.To == 100 || r.Floor == 31401 && r.To == 100) {
				princess.Travel = append(princess.Travel, r)
			}
		}
	}
	return append(plans, kugaVisitPlan)
}()

func residentCanRunActivityWithParty(e *entity, id string) bool {
	return e.party == nil ||
		id == heroIslandRescuePlan && (e.floor == 5510 || e.floor == 5511) && residentOwnTeam(e)
}

func (w *World) startResidentActivityScript(e *entity, program *activities.Script, id string) bool {
	return w.tryResidentActivityScript(e, program, id, true)
}

// A paid preparation belongs to the quest that requested it. Offer that
// quest one fresh readiness check, never a second shopping trip.
type residentActivityReturn struct {
	villageShop    int                 // last shop of a local order, never a flight or checkpoint
	freightReceipt *residentWorkResume // observation only
	freightResume  *residentWorkResume
	origin         int
	fare           *residentScriptRemedy // outbound quote, cleared before flight
	entity         *entity
	program        *activities.Script
	id             string
	until          time.Time
}

// Only a plain purchase from a village script gets a direct handoff.
// Interrupted steps and funded jobs keep their own ledger authorization.
func (w *World) bookVillageScriptReturn(e *entity, p *activities.Script, remedies []residentScriptRemedy) {
	r := e.aiActor.resident
	run := r.sharedAssist
	if run == nil || run.care != careSupply || run.afterSupply != nil || r.circuit == nil || len(remedies) == 0 {
		return
	}
	// Visiting Qika residents buy at the departure counter itself.
	if e.floor != r.circuit.villageFloor && !(p.ID == airlineFishPrepared && e.floor == 3400 && len(remedies) == 1 && remedies[0].npc != nil && remedies[0].npc.floor == e.floor) {
		return
	}
	for _, line := range remedies {
		if line.kind != remedyBuy || line.npc == nil {
			return
		}
	}
	supply := run.task.care.supply
	if supply == nil || len(supply.lines) != len(remedies) || supply.lines[0].freightResume != nil || supply.lines[0].freightReceipt != nil {
		return
	}
	run.afterSupply = &residentActivityReturn{entity: e, program: p, origin: e.floor, villageShop: remedies[len(remedies)-1].npc.floor}
}

func (w *World) resumeSuppliedActivity(e *entity) {
	r := e.aiActor.resident
	next := r.afterSupply
	r.afterSupply = nil
	if next == nil || next.entity != e || !w.now().Before(next.until) || r.script != nil || r.returning || e.busy() || e.assistTask != nil || r.sharedAssist != nil {
		return
	}
	if w.aiActors.activeScriptTrials >= 6 || w.fixedResidentReadyForRebirth(e) && !residentRebirthCavePlan(next.id) {
		return
	}
	bid := residentBid{Goal: "quest", Quest: next.id}
	if next.id == "" {
		bid = residentBid{Goal: "script", Script: next.program.ID}
		// The outbound feather itself frees one slot. The trip planner
		// still requires room for the entire order before authorizing flight.
		free := 2
		if next.fare != nil {
			free = 1
		}
		if w.aiActors.scripts[bid.Script] != next.program || !w.residentScriptReadyWithSpace(e, next.program, free) {
			return
		}
	}
	if w.residentWorkBlocked(e, bid) {
		return
	}
	if next.fare != nil {
		w.flyForSuppliedTrip(e, next)
		return
	}
	if next.id != "" {
		if res := next.freightResume; res != nil && (!w.validSupplyResume(e, res) || res.Bid.Quest != next.id || w.aiActors.scripts[res.Bid.Script] != next.program) {
			return
		}
		if res := next.freightReceipt; res != nil && res.freightPaid && res.Bid.Quest == next.id && res.Bid.Script == next.program.ID {
			previous := r.dispatchReceipt
			r.dispatchReceipt = res
			defer func() { r.dispatchReceipt = previous }()
		}
		w.tryResidentActivityScript(e, next.program, next.id, false)
		return
	}
	// Use the normal executor selection and entrance walk, but never place
	// a new order for a different shortage under the previous authorization.
	if w.residentItemContinuation(e, next.program) != nil {
		return
	}
	if e.floor != next.origin {
		c := r.circuit
		if e.floor != c.villageFloor && (next.origin != c.villageFloor || next.villageShop != e.floor) {
			return
		}
		door, why := supplyLeg(e, c, r.doorOffset, next.origin)
		if c.homeFloor == next.origin {
			door = c.returnHome[r.doorOffset]
			why = ""
		}
		if why != "" || door.exitFloor != next.origin {
			return
		}
		warp, ok := w.game.WarpAt(e.floor, door.x, door.y)
		if !ok || warp.Free != "" || warp.ToFloor != next.origin {
			return
		}
		w.walkAIResident(e, door)
		r.afterSupply = next
		return
	}
	if missing, blocked := w.residentScriptPreparation(e, next.program); blocked != nil || len(missing) != 0 {
		return
	}
	start, ok := w.residentScriptStart(e, next.program)
	if !ok {
		return
	}
	if !start.reached(e.x, e.y) {
		w.walkAIResident(e, start)
		r.afterSupply = next
		return
	}
	bid.freightProof = next.freightReceipt
	w.runResidentScoredAction(e, bid)
}

// A stale fallback can arrive during supply or before the interpreter
// validates a saved activity. Reserve both the scripted and direct paths.
func (r *aiResident) deferActivityDispatch(id string) bool {
	switch id {
	case "adult-rite":
		return r.returning || r.scriptCheckpoint.riteWalk()
	case "genou-cave", "hekisei-cave", heroIslandRescuePlan:
		cp := r.scriptCheckpoint
		return r.returning || cp != nil && cp.Resident != nil && cp.Resident.ActivityID == id
	}
	return false
}

// A pre-fix activity can have exhausted its retries while polling the
// stone encounter. Recover only the same native step after its cooldown,
// with no new shopping, flight, or direct fallback outside the interpreter.
func (w *World) recoverResidentStoneHunt(e *entity) bool {
	const id = "hekisei-cave"
	r := e.aiActor.resident
	p := w.aiActors.activityScripts[id]
	if p != &residentHekiseiScript || w.aiActors.scripts[p.ID] != p || r.script != nil || r.scriptCheckpoint != nil ||
		e.aiActor.owner != nil || e.busy() || e.window != nil || e.assistTask != nil || r.sharedAssist != nil ||
		!e.eventNow(46) || e.eventDone(46) || !w.hasItem(e, 2768) || w.hasItem(e, 2767) || w.hasItem(e, 2769) || residentHasFreight(e) {
		return false
	}
	last := r.scriptExperience[p.ID]
	if last.FailLine != p.ID+":1|"+residentBranchLoop || last.FailStreak < 1 || last.Deaths > 0 ||
		!w.now().Before(last.Until.Add(residentScriptFailMemory)) || !w.residentScriptReadyWithSpace(e, p, 1) ||
		w.residentWorkResumePending(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id}) ||
		w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) {
		return false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + id)
	if !ok {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Blocked != "" || step.Target.Action != "encounter" || step.Target.At != (activities.Point{e.x, e.y}) ||
		!w.activityEncounterEnabled(e, step.Target) {
		return false
	}
	return w.tryResidentActivityScript(e, p, id, false)
}

func (w *World) tryResidentActivityScript(e *entity, program *activities.Script, id string, prepare bool) bool {
	// Check ownership before planning supplies or committing a paid trip.
	// An earlier market bid may have started the return on this same turn.
	r := e.aiActor.resident
	if r.script != nil || r.deferActivityDispatch(id) || id == heroBagReturnQuest && r.unpaidHeroBagReturn() != nil {
		return false
	}
	if !residentCanRunActivityWithParty(e, id) || w.residentActivityCoolingAfterDeath(e, program) {
		return false
	}
	for _, plan := range residentActivities {
		if plan.ID != id || w.nativeActivityComplete(e, plan) {
			continue
		}
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Blocked != "" || w.now().Before(e.aiActor.resident.nextPetQuest) {
			return false
		}
		// Check the whole way to the quest's next action before starting
		// (#660): prepare a gap the shared planner can fill, and leave the
		// quest to the decision layer when nothing fills it.
		if remedies, blocked := w.residentActivityStartCheck(e, plan, step); blocked != nil {
			w.commitResidentGoldGap(e, plan.Title, blocked)
			w.noteResidentScriptSkip(e, program, blocked)
			return false
		} else if len(remedies) > 0 {
			if !prepare {
				return false
			}
			previous := r.sharedAssist
			if remedies[0].kind == remedyTrip {
				return w.startQuestTrip(e, program, id, remedies[0])
			}
			started := w.prepareResidentScriptRemedies(e, program, remedies)
			if run := r.sharedAssist; started && run != nil && run != previous && run.care == careSupply && remedies[0].kind == remedyBuy {
				run.afterSupply = &residentActivityReturn{entity: e, program: program, id: id,
					freightResume: run.task.care.supply.lines[0].freightResume, freightReceipt: run.task.care.supply.lines[0].freightReceipt}
			}
			return started
		}
		r.afterSupply = nil
		r.activityFloor = 0
		r.activityDetour = residentActivityDetour{}
		var pair *petBlessing
		if residentRebirthCavePlan(id) && hasMatureMarefia(e) {
			pair = w.residentBlessingCandidate(e, nil)
			if pair == nil {
				return false
			}
		}
		w.startResidentScript(e, program)
		// Keep the veteran selected between practice areas. Adaptive selection
		// must not adopt the recruit as the new default mid-route.
		if id == princessTraining {
			r.script.battleChosen = true
		}
		if pair != nil {
			r.script.bindCavePets(pair)
		}
		r.script.escapeEncounters = true
		minutes := plan.RunMinutes
		if pair != nil && id == "dark-cave-entry" && (e.floor != 300 || !w.canReachPetCaveEntrance(e)) {
			// The local gate budget excludes the crossing to western Giiru.
			minutes += residentDarkApproachMinutes
		}
		if minutes <= 0 {
			minutes = min(20, max(5, plan.Reward.Minutes+5))
		}
		r.script.expires = w.now().Add(time.Duration(minutes) * time.Minute)
		w.stepResidentScript(e)
		return true
	}
	return false
}

// residentActivityRouteGap reports a ready native quest whose route ahead
// has a gap nothing fills (#660): it is neither started nor walked.
func (w *World) residentActivityRouteGap(e *entity, id string) bool {
	purpose, blocked := w.residentActivityRouteBlock(e, id)
	w.commitResidentGoldGap(e, purpose, blocked)
	return blocked != nil
}

// Read-only counterpart for matching a wish to an existing native bid.
func (w *World) residentActivityRouteBlock(e *entity, id string) (string, *scriptShortfall) {
	for _, plan := range residentActivities {
		if plan.ID != id {
			continue
		}
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Blocked != "" {
			break
		}
		_, blocked := w.residentActivityStartCheck(e, plan, step)
		return plan.Title, blocked
	}
	return "", nil
}

func (w *World) resolveResidentActivityDeadline(e *entity, run *residentScriptRun) bool {
	if run.activityID == "" {
		return false
	}
	for _, plan := range residentActivities {
		if plan.ID != run.activityID {
			continue
		}
		step, ok := w.residentActivityStep(e, plan)
		done := w.nativeActivityComplete(e, plan)
		// At normal cadence the maze alone takes nearly all 45 minutes.
		// Allow one more leg budget only after measurable forward progress.
		if run.cavePets != nil && !run.activityGrace && ok && step.Blocked == "" && !done &&
			e.floor > run.entryFloor && (plan.ID == "dark-cave-maze" && e.floor >= 32006 || plan.ID == "dark-cave-upper" && e.floor >= 32016) {
			run.activityGrace = true
			run.expires = w.now().Add(time.Duration(plan.RunMinutes) * time.Minute)
			w.recordAIProfile(e.aiActor, "脚本续跑", plan.Title+" · 已通过前半程，继续转宠行程")
			return true
		}
		freshStage := e.char.NowEvents != run.entryActive || e.char.EndEvents != run.entryEvents
		if !run.activityGrace && ok && step.Blocked == "" && step.Target.Floor == e.floor &&
			(done || step.Target.Action == "exchange" && (step.Phase == "submit" || step.Phase == "collect" && freshStage)) {
			distance := max(abs(e.x-step.Target.At[0]), abs(e.y-step.Target.At[1]))
			minutes := min(8, 2+(distance+29)/30)
			run.activityGrace = true
			run.expires = w.now().Add(time.Duration(minutes) * time.Minute)
			w.recordAIProfile(e.aiActor, "脚本续跑", fmt.Sprintf("%s · 可就地继续%s，续跑 %d 分钟", plan.Title, step.Task, minutes))
			return true
		}
		if done {
			w.finishResidentScript(e, "原生任务已完成", true)
			return true
		}
		break
	}
	return false
}

func (w *World) leaveResidentAdultRite(e *entity) bool {
	for _, plan := range residentActivities {
		if plan.ID == "adult-rite" {
			for _, exit := range plan.Exit {
				if exit.Floor == e.floor && exit.Action == "walk" {
					goal := aiWaypoint{x: exit.At[0], y: exit.At[1], exitFloor: exit.To}
					return w.walkPublicResidentExit(e, goal, "成人礼 · 离开任务地点")
				}
			}
			return false
		}
	}
	return false
}

// A full bag can trigger a market return before the interpreter gets a
// turn. Give the live mining step one local packing attempt first. An
// unfillable shortage still takes the normal return path.
func (w *World) prepareMiningBeforeUnload(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	run := r.script
	if run == nil || run.activityID != heroWaterStonePlan || !now.Before(run.expires) ||
		run.deaths > 0 || e.party != nil || e.aiActor.owner != nil || e.busy() ||
		e.assistTask != nil || run.help != nil || !w.aiActors.adaptiveTraining {
		return false
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
	if !ok {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || !miningBagShortage(step) {
		return false
	}
	if !now.Before(r.nextActivityReview) {
		w.residentActivityBlocked(e, step, step.Blocked)
		return true
	}
	return now.Before(r.nextPetQuest) || w.packMiningSupplies(e, step.BagNeed)
}

func (w *World) pursueResidentActivity(e *entity, id string) bool {
	r := e.aiActor.resident
	if r.returning || e.busy() {
		return false
	}
	if w.now().Before(r.nextPetQuest) {
		return id == "genou-cave" && w.waitForFundedGenou(e)
	}
	for _, p := range residentActivities {
		// A full script roster cannot fall back to a walk without a pair.
		if residentRebirthCavePlan(p.ID) && r.script == nil && hasMatureMarefia(e) {
			// A scored missing-feather trip can shop, but may not fly
			// until the interpreter has taken ownership of the pair.
			if id == "dark-cave-entry" && p.ID == id && w.aiActors.activeScriptTrials < 6 &&
				residentSelectedBid(r.intent).Quest == id && !w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[id]) &&
				w.stepResidentQuestTravel(e, p) {
				return true
			}
			continue
		}
		if id == "" && p.ID == "dream-light" {
			continue
		}
		// The direct walk (including the level-60 shortcut) cannot run
		// ahead of the interpreter's checkpoint validation.
		if r.script == nil && r.deferActivityDispatch(p.ID) {
			continue
		}
		if id != "" && p.ID != id || w.deferRiteForKatan(e, p.ID) || !residentCanRunActivityWithParty(e, p.ID) {
			continue
		}
		if w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[p.ID]) {
			continue
		}
		if p.ID == "shinku-cave" && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) &&
			e.eventNow(40) && !w.hasItem(e, 2706) && w.freeBagSlots(e) < 3 {
			slot := w.residentSpareRiteSupply(e)
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				item := e.inv[i]
				if item != nil && !item.QuestReward && !item.Merged && item.ID >= 1235 && item.ID <= 1238 && item.count() == 1 {
					slot = i
					break
				}
			}
			if slot >= 0 {
				if _, _, ok := w.dropTile(e, false, "item", "gold"); ok {
					w.dropItem(e, slot)
				}
			}
		}
		step, ok := w.residentActivityStep(e, p)
		if ok && miningBagShortage(step) {
			// Report the first obstruction through the normal scheduler. On
			// retry, pack locally even if no planner was available. Re-read
			// the native step next tick before travelling or spending.
			if w.now().Before(r.nextActivityReview) && w.packMiningSupplies(e, step.BagNeed) {
				if r.script != nil {
					r.script.stagnant = 0
				}
				return true
			}
			w.residentActivityBlocked(e, step, step.Blocked)
			return true
		}
		if ok && step.BagNeed > 0 && step.Blocked != "" && w.freeBagSlots(e) < step.BagNeed &&
			w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && e.char.Trans == 0 && e.char.Level == MaxLevel && e.eventDone(4) && e.party == nil && !residentHasFreight(e) && e.eventNow(p.Event) &&
			(p.ID == "genou-cave" || p.ID == "hekisei-cave" || p.ID == "ruri-cave" || p.ID == "shinku-cave") {
			if slot := w.residentSpareRiteSupply(e); slot >= 0 {
				if _, _, possible := w.dropTile(e, false, "item", "gold"); possible {
					before := e.inv[slot].count()
					w.dropItem(e, slot)
					if e.inv[slot] == nil || e.inv[slot].count() < before {
						return true
					}
				}
			}
		}
		if ok && p.ID == "hero-island-entry" && (e.floor == fishingVillage || e.floor == fishingOutskirts) &&
			step.Target.Action == "walk" && step.Blocked != "" {
			// Readiness can recover. Keep the current task without consuming
			// an entry-block attempt or offering a paid fallback.
			if run := r.script; run != nil && run.activityID == p.ID {
				run.stagnant = 0
				e.aiActor.goal = step.Plan + " · " + step.Blocked
				return true
			}
			continue
		}
		prepareAzureDeparture := p.ID == "hekisei-cave" && !e.eventNow(p.Event) && e.floor == fishingVillage && step.Target.Action == "feather"
		before := r.earnGoal
		if (!ok || step.Blocked != "" || prepareAzureDeparture) && w.stepResidentQuestTravel(e, p) {
			return true
		}
		if !ok {
			continue
		}
		// A selected entry that just started saving is making progress.
		// Keep the usual departure pause without opening a stuck-step review.
		if p.ID == "hero-island-entry" && r.script == nil && r.intent.heroStorage == nil && step.Lack != nil && step.Lack.Name == "feather:1000" &&
			r.earnGoal != nil && r.earnGoal != before && r.earnGoal.For == p.Title && w.now().Before(r.intent.Until) {
			if bid := residentSelectedBid(r.intent); bid.Goal == "quest" && bid.Quest == p.ID && bid.Script == residentHeroIslandEntryScript.ID {
				r.nextPetQuest = w.now().Add(time.Minute)
				e.aiActor.goal = p.Title + " · 羽毛与路费不足"
				return true
			}
		}
		if step.Blocked != "" && p.ID == "adult-rite" && e.floor == adultRiteHall {
			return w.makeAdultRiteBagSpace(e, step)
		}
		if step.Blocked != "" {
			w.residentActivityBlocked(e, step, step.Blocked)
			return true
		}
		if w.executeResidentActivity(e, p, step) {
			return true
		}
	}
	return false
}

const genouDeathHoldKey = "quest:genou-cave:retry"

func (w *World) residentActivityCoolingAfterDeath(e *entity, program *activities.Script) bool {
	if program == nil {
		return false
	}
	if len(program.Code) == 1 && scriptArg(program.Code[0], 0) == "activity" && scriptArg(program.Code[0], 1) == "genou-cave" &&
		w.now().Before(e.aiActor.resident.nativeRouteFees[genouDeathHoldKey]) {
		return true
	}
	outcome := e.aiActor.resident.scriptExperience[program.ID]
	return outcome.Deaths > 0 && w.now().Before(outcome.Until)
}

const petCaveHoldPrefix = "quest:pet-rebirth:retry:"

// A pet trip uses three script IDs but pays before the first step.
// Don't fund a new departure while a later required leg is on death hold.
func (w *World) petCaveRetryHeld(e *entity, id string) bool {
	if !residentRebirthCavePlan(id) || !isResident(e) || e.aiActor.resident.script != nil || e.pets == nil || !hasMatureMarefia(e) {
		return false
	}
	held := func(leg string, program *activities.Script) bool {
		return w.now().Before(e.aiActor.resident.nativeRouteFees[petCaveHoldPrefix+leg]) || w.residentActivityCoolingAfterDeath(e, program)
	}
	return id == "dark-cave-entry" && held("dark-cave-entry", &residentDarkCaveEntryScript) ||
		id != "dark-cave-upper" && held("dark-cave-maze", &residentDarkCaveMazeScript) ||
		held("dark-cave-upper", &residentDarkCaveUpperScript)
}

func (w *World) residentActivityStep(e *entity, plan activities.Plan) (activities.Step, bool) {
	// Also gate ranked scripts before they claim the resident. Once running,
	// a script owns its steps and the resident is no longer a free trainee.
	if w.deferRiteForKatan(e, plan.ID) || w.petCaveRetryHeld(e, plan.ID) {
		return activities.Step{}, false
	}
	step, ok := w.nativeActivityStep(e, plan)
	if plan.ID == "hero-island-entry" && e.aiActor != nil && e.aiActor.resident != nil {
		if walk, ready := w.residentHeroEntryWalk(e, plan, step, false); ready {
			return walk, true
		}
	}
	if ok && step.Blocked == "" && residentRebirthCavePlan(plan.ID) {
		var run *residentScriptRun
		if isResident(e) {
			run = e.aiActor.resident.script
		}
		if run != nil && run.cavePets != nil {
			if live := w.residentBlessingCandidate(e, run); live == nil || *live != *run.cavePets {
				step.Blocked = "转宠条件或同行宠物已变化，请重新核对"
			}
			return step, true
		}
		if run == nil && e.pets != nil && hasMatureMarefia(e) && w.residentBlessingCandidate(e, nil) != nil {
			return step, true
		}
		step.Blocked = w.characterRebirthQualification(e)
		if step.Blocked == "" && plan.ID == "dark-cave-entry" && e.char.Level < residentRebirthTarget(e) {
			step.Blocked = "尚未达到居民计划转生的等级"
		}
	}
	if e.aiActor != nil && e.aiActor.resident != nil &&
		ok && step.Blocked == "" && plan.ID == "five-brothers" && (e.floor == 300 || e.floor == 5000 || e.floor == dannaVillageFloor || e.floor == 5106 || e.floor == 31610) {
		// Compare the resident's readiness before it spends time on the dungeon approach.
		step.Blocked = w.residentQuestTrialBlock(e, plan)
	}
	return w.protectPlayerQuestFeather(e, step), ok
}

func (w *World) nativeActivityComplete(e *entity, plan activities.Plan) bool {
	if plan.ID == kugaVisitID {
		if e.eventDone(105) {
			return true
		}
		if isResident(e) {
			if run := e.aiActor.resident.script; run != nil && run.activityID == kugaVisitID {
				for _, id := range []int{99, 100, 101, 102, 104} {
					if e.eventDone(id) && !hasFlag(run.entryEvents, id) || e.eventNow(id) && !hasFlag(run.entryActive, id) {
						return true
					}
				}
			}
		}
		return false
	}
	if plan.ID == princessTraining {
		_, pet := activityPracticePet(e, 1893)
		return e.eventDone(116) || (e.eventDone(124) && e.eventNow(116) && pet != nil && pet.TempNo == 946 &&
			pet.PrincessRecipient != 0 && pet.PrincessRecipient == e.char.ID && pet.Level >= 50)
	}
	if plan.ID == krakenPlan && e.eventNow(89) {
		return true
	}
	if plan.ID == kugaPlan && e.eventNow(99) {
		return true
	}
	if plan.CompletionFloor > 0 {
		return e.floor == plan.CompletionFloor
	}
	if plan.CompletionItem > 0 {
		return w.hasItem(e, plan.CompletionItem) || plan.ID == heroFireStonePlan && e.eventDone(plan.Event)
	}
	return e.eventDone(plan.Event)
}

func (w *World) nativeActivityStep(e *entity, plan activities.Plan) (activities.Step, bool) {
	if plan.ID == heroIslandRescuePlan && isResident(e) && (e.floor == samugirCircuit.homeFloor || e.floor == samugirCircuit.villageFloor) {
		if step, ok := w.samugirRescueApproach(e, plan); ok {
			return step, true
		}
	}
	if plan.ID == kugaVisitID {
		return w.kugaVisitStep(e)
	}
	step, ok := w.nativeActivityStepWithSubplan(e, plan, true)
	if !ok && plan.ID == "dark-cave-entry" {
		return w.petCaveTravel(e)
	}
	return step, ok
}

func (w *World) checkResidentCaveDeparture(e *entity, plan activities.Plan, step activities.Step) activities.Step {
	// After acceptance, the Phoenix flight can look ready even though
	// the hand-in flight is still missing. Check while still at the vendor,
	// both during planning and immediately before consuming the first ticket.
	if plan.ID == "shinku-cave" && isResident(e) && e.floor == fishingVillage && e.eventNow(plan.Event) && step.Phase == "collect" &&
		step.Blocked == "" && step.Target.Action == "feather" && step.Target.To == 3300 &&
		!w.automaticWarpBlocked(e) && !residentHasFreight(e) && w.residentQuestFeatherCount(e, "feather:30502") == 0 {
		step.Lack = &activities.ContractItem{Name: "feather:30502"}
		step.Blocked = "前往乌鲁力村前，先备好交付不死鸟羽毛所需的地图 30502 羽毛"
		return step
	}
	if plan.ID != "hekisei-cave" || step.Phase != "accept" || step.Target.Action != "feather" || step.Target.To != plan.StartFeather {
		return step
	}
	for _, floor := range plan.EntryFeathers {
		want := caveEntryFeather(plan, step, floor)
		if w.residentQuestFeatherCount(e, want.Name) < want.Need() {
			step.Lack = &want
			step.Blocked = fmt.Sprintf("前往%s的羽毛需备%d张，出发后仍要留一张", w.assistFloorName(floor), want.Need())
			return step
		}
	}
	if w.freeBagSlots(e) < 1 || w.hekiseiStackShortfall(e, plan, step) {
		step.BagNeed = 2
		step.Blocked = "碧青接任务需要两格空位，叠放的羽毛使用后仍占一格"
	}
	return step
}

func (w *World) foobaSpace(e *entity) int {
	need := 10 - w.countItem(e, 2446)
	if !w.hasItem(e, 2447) {
		need++
	}
	return max(0, need)
}

func (w *World) foobaProgress(e *entity) string {
	bones := w.countItem(e, 2446)
	if bones >= 10 {
		return fmt.Sprintf("已有 %d 根，药剂师会收走全部同种骨头，想留的请先寄存", bones)
	}
	return fmt.Sprintf("已有 %d 根，还需 %d 根，竖琴和剩余骨头需留 %d 格", bones, 10-bones, w.foobaSpace(e))
}

func (w *World) nativeActivityStepWithSubplan(e *entity, plan activities.Plan, allowSubplan bool) (activities.Step, bool) {
	state := activities.State{
		TimeSection: lsSection(w.saHour()),
		Floor:       e.floor, Level: e.char.Level, Hometown: e.char.Hometown, SavePoints: e.char.SavePoints, InParty: e.party != nil,
		At:      activities.Point{e.x, e.y},
		FreeBag: w.freeBagSlots(e), FreePets: e.pets.freeCount(), Items: w.exBagEntries(e, plan.Item),
		Started: e.eventNow(plan.Event), Complete: w.nativeActivityComplete(e, plan),
		EventActive: e.eventNow, EventFinished: e.eventDone,
		HasItem: func(item int) bool {
			// GROUP_APPEARBYITEMID checks equipped items as well as bag items.
			if plan.ID == foobaPlan && item == 2447 {
				return w.hasItem(e, item)
			}
			return w.exBagEntries(e, item) > 0
		},
		CountItem: func(item int) int { return w.countItem(e, item) },
		LevelOfPet: func(enemy int) int {
			return activityPracticePetLevel(e, enemy)
		},
		NeedsPetClinic: func(enemy int) bool {
			return w.needsActivityPetClinic(e, enemy)
		},
		NeedsPetCharm: func(enemy int) bool {
			return w.needsActivityPetCharm(e, enemy)
		},
		HasPet: func(template, level int) bool {
			condition := exPetCond{temp: template, level: level, flg: exEq}
			return slices.ContainsFunc(e.pets.Pets[:], func(pet *Pet) bool {
				return condition.match(pet, "", false)
			})
		},
		NPCAt: func(floor int, at activities.Point, file string) bool {
			return w.residentActivityNPC(activities.Route{Floor: floor, At: at, Action: "exchange", NPC: file}) != nil
		},
		Reaches: func(at activities.Point) bool {
			goal := aiWaypoint{x: at[0], y: at[1]}
			return goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 130)) != 0
		},
		ReachesExit: func(route activities.Route) bool {
			goal := aiWaypoint{x: route.At[0], y: route.At[1], exitFloor: route.To}
			return goal.reached(e.x, e.y) || len(w.aiResidentPath(e, goal)) != 0
		},
		HasFeather: func(floor int) bool {
			_, item := w.residentScriptNamedItem(e, fmt.Sprintf("feather:%d", floor))
			return item != nil && !residentHasFreight(e)
		},
	}
	if allowSubplan {
		state.RunSubplan = func(id string) (activities.Step, bool) {
			if child, ok := playerAssistPlan(playerQuestPrefix + id); ok {
				if plan.ID == heroWindStonePlan {
					child.Travel = slices.Concat(child.Travel, plan.Travel)
				}
				return w.nativeActivityStepWithSubplan(e, child, false)
			}
			return activities.Step{}, false
		}
	}
	if w.aiActors != nil && len(w.aiActors.scriptTravel[e.floor]) != 0 {
		state.Approach = func(target int, routes []activities.Route) (activities.Route, bool) {
			return w.residentScriptApproach(e, target, routes)
		}
	}
	// Only the two reviewed walks. Do not start a separate journey to reach the mine.
	if plan.ID == saltPlan || plan.ID == kugaPlan || lovePlan(plan.ID) || princessScript(plan.ID) != nil {
		state.Approach = nil
	}
	if plan.ID == foobaPlan && !w.hasItem(e, 2447) && w.countItem(e, 2446) < 10 {
		// Only the reviewed approach to Dodo, never another village's travel graph.
		state.Approach = nil
	}
	if plan.ID == shellFlowerPlan && e.floor == 1300 && e.eventDone(38) && !e.eventNow(2) && !state.Complete && !w.hasItem(e, 2414) {
		if !w.hasItem(e, 13062) || !w.hasItem(e, 13061) {
			return activities.Step{}, false
		}
		plan.Travel = append(slices.Clip(plan.Travel), activities.Route{Floor: 1300, To: 2000, Action: "feather"})
		state.Approach = nil
	}
	if plan.ID == marlonFlightID {
		state.Approach = nil
	}
	if plan.ID == heroWaterStonePlan && e.eventNow(64) && e.eventNow(55) && !w.hasItem(e, 2474) {
		switch e.floor {
		case fishingVillage, fishingElderHouse, fishingClinic, 2009:
			state.Approach = func(target int, _ []activities.Route) (activities.Route, bool) {
				return w.heroMineDeparture(e, target)
			}
		}
	}
	step, ok := plan.Next(state)
	if ok && plan.ID == heroWaterStonePlan && step.Target.Floor == fishingOutskirts &&
		(step.Target.Action == "buy" && step.Target.Item == 2477 || step.Target.Action == "gate" && step.Target.To == 10601) {
		if !w.heroMineRoad(e, plan, &step.Target) {
			return activities.Step{}, false
		}
	}
	if ok && princessScript(plan.ID) != nil && step.Blocked == "" {
		step.Blocked = w.princessGap(e, step)
	}
	if ok && lovePlan(plan.ID) && step.Blocked == "" {
		step.Blocked = w.loveGap(e, plan)
	}
	if ok && plan.ID == krakenPlan && step.Blocked == "" {
		if !krakenEligible(e) || w.residentActivityNPC(step.Target) == nil {
			step.Blocked = "请核对副园长巴克和小水怪任务进度"
		}
	}
	if ok && plan.ID == kugaPlan && step.Blocked == "" {
		step.Blocked = w.kugaGap(e, plan)
	}
	if ok && plan.ID == marlonFlightID && step.Blocked == "" {
		step.Blocked = w.marlonFlightGap(e)
	}
	if plan.ID == "hero-shell" && !state.Complete && e.eventDone(2) {
		if reason := w.heroShellRecoveryBlock(e); reason != "" {
			if isResident(e) {
				return activities.Step{}, false
			}
			return activities.Step{Plan: plan.Title, PlanID: plan.ID, Blocked: reason}, true
		}
	}
	if plan.ID == shellFlowerPlan && !state.Complete {
		if reason := w.shellFlowerBlock(e); reason != "" {
			if isResident(e) {
				return activities.Step{}, false
			}
			return activities.Step{Plan: plan.Title, PlanID: plan.ID, Blocked: reason}, true
		}
	}
	if ok && deliveryPlan(plan.ID) && step.Blocked == "" {
		if step.Target.NPC != "" && w.residentActivityNPC(step.Target) == nil {
			step.Blocked = plan.Title + "任务对话不匹配，请核对后继续"
		}
		if plan.ID == foobaPlan {
			if e.floor == 3000 && step.Phase == "accept" && w.residentQuestFeatherCount(e, "feather:3300") < 2 {
				step.Blocked = "从加加出发须备两张乌鲁力羽毛，去程和交骨各用一张"
			}
			// The pharmacist accepts ten or more and takes all copies.
			if step.Blocked == "" && step.Phase != "submit" {
				need := w.foobaSpace(e)
				if free := w.freeBagSlots(e); free < need {
					step.Blocked = fmt.Sprintf("%s，背包还差 %d 格", w.foobaProgress(e), need-free)
					step.BagNeed = need
				}
			}
		} else if plan.ID != foobaFatherPlan {
			// The father's reviewed DelItem:2449*1 takes just one dose.
			// Native DelItem takes every copy, including equipped axes.
			for _, id := range plan.Reward.SpendItems {
				count := 0
				for _, it := range e.inv {
					if it != nil && it.ID == id {
						count += it.count()
					}
				}
				if count > 1 {
					step.Blocked = "交付会收走同类道具，请只携带一份要交付的物品"
				}
			}
		}
	}
	if ok && plan.ID == mousePlan && step.Blocked == "" {
		if step.Target.NPC != "" && w.residentActivityNPC(step.Target) == nil {
			step.Blocked = "未找到匹配的加加村任务对话，请核对 NPC 后继续"
		} else if e.aiActor != nil && e.char.Level < 50 && !w.hasItem(e, 1698) {
			step.Blocked = "居民请到50级再挑战吉比"
		} else if !w.hasItem(e, 1697) && !w.hasItem(e, 2414) {
			step.Blocked = "找老鼠前请准备不可思议的贝壳，任务不会消耗贝壳"
			step.Lack = &activities.ContractItem{ID: 2414, Count: 1}
		}
		if w.countItem(e, 1696) > 1 || w.countItem(e, 1750) > 1 || (w.hasItem(e, 1696) && w.hasItem(e, 1750)) {
			step.Blocked = "请先整理重复的大福，只带一份再继续"
			step.Lack = nil
		}
	}
	if ok && e.aiActor != nil && step.Blocked == "" {
		step = w.checkResidentCaveDeparture(e, plan, step)
	}
	if ok && plan.ID == "compass-guardians" && step.Blocked == "" && step.Target.Action == "gate" {
		// The native password gate removes all copies of each required gem.
		for _, item := range plan.Reward.SpendItems {
			if !w.singleCompassGem(e, item) {
				step.Blocked = "石像会收走全部同类勾玉，请每种只携带一枚再继续"
				break
			}
		}
	}
	if ok && plan.ID == "lumberjack-office" && step.Blocked == "" {
		// Both DelItem operations remove every copy, including equipped items.
		item := 20214
		if e.floor == fishingVillage || step.Target.Action == "feather" {
			item = 20198
		}
		count := 0
		for _, it := range e.inv {
			if it != nil && it.ID == item {
				count += it.count()
			}
		}
		if count != 1 {
			step.Blocked = "林务局交付会收走同类道具，请只携带一份所需材料"
		}
	}
	if ok && step.Blocked == "" && step.Target.Action == fiveBrothersRewardAction && e.aiActor != nil && e.aiActor.resident != nil {
		step = w.residentFiveBrothersReward(e).apply(step)
	}
	if ok && plan.ID == "dark-cave-entry" {
		goal := aiWaypoint{x: step.Target.At[0], y: step.Target.At[1], radius: 1}
		if !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) == 0 {
			return activities.Step{}, false
		}
		for _, event := range transNeedEvents {
			if !e.eventDone(event) {
				step.Blocked = "请先完成四大洞窟"
				break
			}
		}
	}
	if ok && !state.Complete && plan.ID == "genou-cave" && step.Phase == "" {
		// The same physical guards and doorway can be used on both visits.
		step.Phase = "accept"
		if state.Started {
			step.Phase = "collect"
			if state.Items >= plan.Quantity {
				step.Phase = "submit"
			}
		}
	}
	if ok && step.Blocked == "" && plan.ID == heroFourStonesPlan &&
		(w.countItem(e, 18556) > 1 || w.countItem(e, 18557) > 1 || w.countItem(e, 18559) > 1) {
		step.Blocked = "萨姆吉尔会收走全部同类岩、涛、岚之圣石，请各只携带一颗"
	}
	if ok && step.Blocked == "" && slices.Contains(step.RecordFrom, e.floor) && w.canRecallForActivity(e, plan) {
		step.Target = activities.Route{Floor: e.floor, Action: "record"}
		return step, true
	}
	if ok && step.Blocked == "" && step.Target.Floor == e.floor && step.Target.GuardPass != nil {
		pass := *step.Target.GuardPass
		goal := aiWaypoint{x: pass[0], y: pass[1]}
		if max(abs(e.x-goal.x), abs(e.y-goal.y)) <= 32 && !goal.reached(e.x, e.y) &&
			len(w.searchAIResidentPath(e, e.x, e.y, goal, 64)) == 0 {
			if guard, found := w.reachableActivityGuard(e, step.Target.ApproachGuard); found {
				step.Task = "击败愿藏，通过练宠路线的桥"
				step.Target = guard
			}
		}
	}
	if ok && step.Blocked == "" && step.Target.NPC == "poru/team02" && e.eventNow(56) &&
		!hasSingleDioToHandIn(e) {
		step.ProtectedHandIn = true
		step.Blocked = "请只携带一只符合交付条件的 30 级任务迪欧"
	}
	if ok && step.Blocked == "" && plan.ID == heroWaterStonePlan && step.Phase == "submit" && step.Target.NPC == "poru/team02" && !w.singleHeroMaterial(e, 2478) {
		step.ProtectedHandIn = true
		step.Blocked = "米兰达会收走所有同类许可证，请只携带一张采伐许可证" + w.heroMaterialAdvice(e, 2478)
	}
	if ok && miningBagShortage(step) {
		step.Blocked = fmt.Sprintf("%s。%s", step.Blocked, miningSpaceGuide)
	}
	if ok && step.Blocked == "" && plan.ID == heroWaterStonePlan && step.Target.NPC == "poru/team01" &&
		step.DialogueEvent == 55 {
		switch {
		case !hasSingleHeroPetToHandIn(e, "PET=30-720", 1483):
			step.ProtectedHandIn = true
			step.Blocked = "请只携带一只符合交付条件的 30 级任务鲁乌"
		case !w.singleHeroMaterial(e, 2474):
			step.ProtectedHandIn = true
			step.Blocked = "泰坦会收走所有同类鉴定书，请只携带一份采石鉴定书" + w.heroMaterialAdvice(e, 2474)
		}
	}
	if ok && step.Blocked == "" && plan.ID == heroKameiPolePlan &&
		step.Target.NPC == "sainasu/event/nevent01_2" && w.freeBagSlots(e) == 0 &&
		!poleRecipeFreesSlot(e) {
		step.Blocked = "两种钓竿材料均有堆叠，交付不会腾出空格，请先留出一个道具栏空位"
	}

	if ok && step.Blocked == "" && plan.ID == heroFireStonePlan && step.Target.NPC == "poru/mary12" {
		for _, id := range []int{18562, 18561} {
			if w.hasItem(e, id) {
				if !w.singleHeroMaterial(e, id) {
					step.Blocked = "考古家会收走全部同类钥匙，请只携带一把对应钥匙"
				}
				break
			}
		}
	}
	if ok && step.Blocked == "" && plan.ID == heroWindStonePlan {
		switch {
		case step.DialogueEvent == 57 && step.DialogueType == "exchange" && !hasSingleHeroPetToHandIn(e, "PET=33-721", 1482):
			step.Blocked = "请只携带一只符合交付条件的 33 级任务加美"
		case step.DialogueEvent == 57 && step.DialogueType == "exchange" && !w.singleHeroMaterial(e, 2432):
			step.Blocked = "爱丽儿部队队长会收走全部仙人钓竿，请只携带一根"
		case step.PlanID == plan.ID && step.Target.NPC == "sainasu/event/nevent01_2":
			step.Blocked = "请先准备曼模竿和超级姆依，并确认能到达渔村钓竿专家"
		}
	}

	if ok && step.Blocked == "" && step.Target.Floor == e.floor && step.Target.ApproachGuard != "" &&
		(len(step.Target.Checkpoints) == 0 || max(abs(e.x-step.Target.At[0]), abs(e.y-step.Target.At[1])) <= 24) {
		if npc := w.residentActivityNPC(step.Target); npc != nil {
			goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
			if !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) == 0 {
				if guard, found := w.reachableActivityGuard(e, step.Target.ApproachGuard); found {
					step.Task = "击败通往" + npc.name + "的守关怪"
					step.Target = guard
				} else if exit, found := w.nativeActivityLocalExit(e, plan.Travel); found {
					step.Task = "循原路退出，前往" + npc.name + "所在洞区"
					step.Target = exit
				}
			}
		}
	}
	return step, ok
}

func (w *World) canRecallForActivity(e *entity, plan activities.Plan) bool {
	record := w.elderPos(e).Floor
	if e.party != nil || !slices.Contains(plan.RecordFloors, record) {
		return false
	}
	if e.aiActor != nil && e.aiActor.resident != nil && !w.residentQuestRecordInVillage(e) {
		return false
	}
	return !w.hasItemWhere(e, func(d *data.ItemDef) bool {
		return d.Type == data.ItemWares || d.DropAtLogout
	})
}

func (w *World) nativeActivityLocalExit(e *entity, routes []activities.Route) (activities.Route, bool) {
	for _, route := range routes {
		if route.Floor != e.floor || route.To == 0 || route.To == e.floor || route.Action != "walk" {
			continue
		}
		goal := aiWaypoint{x: route.At[0], y: route.At[1], exitFloor: route.To}
		if goal.reached(e.x, e.y) || len(w.aiResidentPath(e, goal)) != 0 {
			return route, true
		}
	}
	return activities.Route{}, false
}

func (w *World) reachableActivityGuard(e *entity, file string) (activities.Route, bool) {
	var guard *entity
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.hidden() || n.npc.Function != "NPCEnemy" || !slices.Contains(n.npc.Args, "file:"+file) {
			continue
		}
		goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
		if (guard == nil || chebyshev(e, n) < chebyshev(e, guard) || chebyshev(e, n) == chebyshev(e, guard) && n.id < guard.id) &&
			(goal.reached(e.x, e.y) || len(w.aiResidentPath(e, goal)) != 0) {
			guard = n
		}
	}
	if guard == nil {
		return activities.Route{}, false
	}
	return activities.Route{Floor: e.floor, At: activities.Point{guard.x, guard.y}, Action: "battle", NPC: file}, true
}

func (w *World) residentSpareRiteSupply(e *entity) int {
	slot := -1
	seen := make(map[int]bool)
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		item := e.inv[i]
		if item == nil || item.QuestReward || item.Merged || w.riteMaterialReserved(e, i) {
			continue
		}
		// A full pile is still eligible for one native drop at a time.
		// Apply the usual spare-material check to unmodified stacks.
		if item.count() > 1 {
			if w.aiActors == nil || !w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) || e.char.Trans != 0 || e.char.Level != MaxLevel || *item != (Item{ID: item.ID, Pile: item.Pile}) || !w.hasSpareMaterial(e, i) {
				continue
			}
		}
		switch item.ID {
		case 1568, 1573, 1575, 1579, 1585, 2006, 2007, 2010, 2011, 2012, 21670, 21702, 21729, 21738: // Ordinary materials from hunting or pet eggs.
			slot = i
		case 1246, 1247, 1248, 1249: // Keep one of each treatment.
			if seen[item.ID] && item.count() == 1 {
				slot = i
			}
			seen[item.ID] = true
		}
		if slot >= 0 {
			break
		}
	}
	return slot
}

func (w *World) makeAdultRiteBagSpace(e *entity, step activities.Step) bool {
	free := w.freeBagSlots(e)
	e.aiActor.goal = fmt.Sprintf("成人礼 · 整理背包（空 %d / 需 %d 格）", free, adultRiteBagSlots)
	if w.sellResidentMeat(e) {
		return true
	}
	herb, meat, food := -1, -1, 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		item := e.inv[i]
		if item == nil || item.QuestReward {
			continue
		}
		if item.ID == 1572 && item.count() == 1 && !w.riteMaterialReserved(e, i) {
			herb = i
		}
		if residentMeat(w.itemDef(item)) {
			food += item.count()
			if item.count() == 1 {
				meat = i
			}
		}
	}
	slot := herb
	if slot < 0 {
		slot = w.residentOverflowSlot(e, false)
	}
	if slot < 0 && food > residentMeatReserve {
		slot = meat
	}
	if slot < 0 && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) {
		slot = w.residentSpareRiteSupply(e)
	}
	if slot >= 0 {
		if _, _, ok := w.dropTile(e, false, "item", "gold"); ok {
			w.dropItem(e, slot)
			if w.freeBagSlots(e) >= adultRiteBagSlots {
				w.recordAIProfile(e.aiActor, "成人礼准备", "整理多余材料和补给，已留出 15 格领取仪玉")
				w.saveAIActor(e)
			}
			return true
		}
		// Move to a clear adjacent patch instead of repeatedly trying the same crowded tiles.
		for _, delta := range MOVE {
			x, y := e.x+delta[0], e.y+delta[1]
			next := *e
			next.x, next.y = x, y
			if !w.residentCanStep(e, x, y) {
				continue
			}
			if _, _, ok := w.dropTile(&next, false, "item", "gold"); ok {
				w.walkAIResident(e, aiWaypoint{x: x, y: y})
				return true
			}
		}
	}
	w.residentActivityBlocked(e, step, fmt.Sprintf("仪玉需要 15 个空格，目前有 %d 格", free))
	e.aiActor.nextStep = w.now().Add(time.Minute)
	return true
}

func (w *World) activityEncounterEnabled(e *entity, route activities.Route) bool {
	if w.game.Battle == nil || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
		return false
	}
	area := w.game.Battle.AreaAt(route.Floor, route.At[0], route.At[1])
	return area != nil && area.Index == route.Encounter && area.ProbMax > 0
}

func (w *World) executeResidentActivity(e *entity, plan activities.Plan, step activities.Step) bool {
	if step.PlanID != "" && step.PlanID != plan.ID {
		if subplan, found := playerAssistPlan(playerQuestPrefix + step.PlanID); found {
			plan = subplan
		}
	}
	r := e.aiActor.resident
	if finish := w.watchResidentQuestHelp(e, plan, step); finish != nil {
		defer finish()
	}
	if finish := w.watchActivityReview(e, plan, step); finish != nil {
		defer finish()
	}
	route := step.Target
	x, y := route.At[0], route.At[1]
	label := step.Plan + " · " + step.Task
	e.aiActor.goal = label
	if r.script != nil && route.PracticePet == 0 && r.script.practice.restore(w, e) {
		r.script.battleChosen = plan.ID == princessTraining
	}
	if route.Action == "encounter" {
		if !w.activityEncounterEnabled(e, route) {
			w.residentActivityBlocked(e, step, "此处无法进行任务遇敌，请核对线路和驱魔状态")
			return false
		}
		next := &e.assist.nextEncounter
		var practice *activityPracticeSelection
		if r.script != nil {
			next = &r.script.assistNext
			practice = &r.script.practice
		}
		if route.PracticePet > 0 && !w.atActivityPractice(e, route.Encounter) {
			if practice != nil && practice.restore(w, e) {
				r.script.battleChosen = plan.ID == princessTraining
			}
		} else if route.PracticePet > 0 {
			if ready, reason := w.prepareActivityPracticePet(e, route.PracticePet, practice); !ready {
				if reason != "" {
					w.residentActivityBlocked(e, step, reason)
				}
				return true
			}
			if r.script != nil {
				r.script.battleChosen = true
			}
		}
		goal := aiWaypoint{x: x, y: y}
		entrance := workflowEntrance(route)
		practiceRoute, tracksPractice := w.reviewedLearnedPractice(plan, step)
		tracksPractice = tracksPractice && e.party == nil
		if !goal.reached(e.x, e.y) {
			*next = time.Time{}
			if len(route.Checkpoints) > 0 {
				goal = w.residentActivityWaypoint(e, step)
			}
			if tracksPractice {
				w.walkResidentAssistTravel(e, goal, practiceRoute.source(), learnedWorkflowTravelLimit)
				w.observeResidentLearnedPractice(e, practiceRoute)
			} else if residentCanLearnWorkflowTravel(e, plan, step, entrance) {
				w.walkResidentAssistTravel(e, goal, entrance.source(plan), learnedWorkflowTravelLimit)
				if e.floor == route.Floor && e.x == x && e.y == y {
					w.observeResidentWorkflowEncounter(e, plan, step, entrance)
				}
			} else {
				w.walkAIResident(e, goal)
			}
			return true
		}
		w.assistStationary(e, next)
		// Accelerated slots can poll the same real-time encounter deadline
		// hundreds of times. Only a pending native wait breaks the loop count.
		if r.script != nil && (w.now().Before(*next) || w.battleScreenOpen(e)) {
			r.script.stagnant = 0
		}
		if tracksPractice {
			w.observeResidentLearnedPractice(e, practiceRoute)
		} else {
			w.observeResidentWorkflowEncounter(e, plan, step, entrance)
		}
		return true
	}
	if route.Action == "record" {
		entrance := workflowEntrance(route)
		contact := assistRoutePoint{e.floor, e.x, e.y}
		observe := residentCanLearnWorkflowTravel(e, plan, step, entrance)
		if !w.residentQuestRecordInVillage(e) || !w.returnHome(e) {
			w.residentActivityBlocked(e, step, "无法返回驻地记录点")
			return false
		}
		if observe {
			w.recordResidentWorkflowTravel(e, plan, step, learnedWorkflowTravel{Entrance: entrance,
				Contact: contact, Landing: assistRoutePoint{e.floor, e.x, e.y}})
		}
		r.clinicVisited = false
		w.recordResidentTravel(e, "按原生规则返回记录点，继续"+plan.Title)
		return true
	}
	if route.Action == "feather" {
		// Recheck the inventory in case a quest item arrived after planning.
		if safe := w.protectPlayerQuestFeather(e, w.checkResidentCaveDeparture(e, plan, step)); safe.Blocked != "" {
			w.residentActivityBlocked(e, step, safe.Blocked)
			return false
		}
		name := w.activityFeatherName(e, plan.ID, route.To)
		slot, item := w.residentScriptNamedItem(e, name)
		if item == nil || residentHasFreight(e) {
			w.residentActivityBlocked(e, step, "无法使用原生羽毛到达下一站")
			return false
		}
		entrance := workflowEntrance(route)
		contact := assistRoutePoint{e.floor, e.x, e.y}
		observe := residentCanLearnWorkflowTravel(e, plan, step, entrance)
		before := item.count()
		if !w.residentScriptUseItem(e, []string{name}) || e.floor != route.To {
			w.residentActivityBlocked(e, step, "无法使用原生羽毛到达下一站")
			return false
		}
		consumed := e.inv[slot] != item || item.count() < before
		if plan.ID == "shinku-cave" && route.To == 3300 && consumed {
			if r.shinkuTicket == item && contact.Floor == fishingVillage && step.Phase == "collect" &&
				r.script != nil && r.script.activityID == plan.ID && e.aiActor.owner == nil {
				build := w.residentTrainingLoadout(e)
				r.script.shinkuFlight = &build
			}
			r.shinkuTicket = nil
		}
		if plan.ID == "hero-island-entry" && route.To == 1000 && consumed {
			w.equipHeroEscort(e)
		}
		if plan.ID == "hero-island-entry" && r.intent.heroFeather == item {
			r.intent.heroFeather = nil
			r.intent.heroGate = r.script == nil && consumed
			if consumed && route.To == 1000 {
				r.intent.heroRescue = &residentHeroRescue{fare: r.nativeRouteFees[heroEntryFareKey]}
			}
		}
		if plan.ID == marjuPlan && contact.Floor == 1300 && route.To == 1000 && w.buyMarjuShellFare(e) {
			w.recordResidentTravel(e, "在萨村花 2000 石币备好贝壳换花的单人羽毛")
		}
		if observe && (e.inv[slot] != item || item.count() < before) {
			w.recordResidentWorkflowTravel(e, plan, step, learnedWorkflowTravel{Entrance: entrance,
				Contact: contact, Landing: assistRoutePoint{e.floor, e.x, e.y}, Feather: item.ID})
		}
		w.recordResidentTravel(e, fmt.Sprintf("使用%s前往%s", w.itemName(item), w.game.Floors[route.To].Name))
		return true
	}
	if route.Action == "walk" {
		if r.activityDetour.matches(route) {
			w.walkAIResident(e, r.activityDetour.goal)
			if !w.now().Before(e.aiActor.nextStep) || e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
				return true
			}
			r.activityDetour = residentActivityDetour{}
			e.aiActor.nextStep = e.aiActor.pacedStep
		}
		warp, ok := w.game.WarpAt(route.Floor, x, y)
		if !ok || !w.waypointExit(e, warp, activityWalkGoal(plan.ID, route)) {
			w.residentActivityBlocked(e, step, "原生入口不存在、落点改变或需要另行确认")
			return false
		}
		// Match the paid route's escort choice, but only after crossing
		// the village exit. Looking up a walk must not change the lineup.
		if plan.ID == "hero-island-entry" && route.Floor == fishingVillage && route.To == fishingOutskirts {
			defer func() {
				if e.floor == fishingOutskirts {
					w.equipHeroEscort(e)
				}
			}()
		}
		goal := w.residentActivityWaypoint(e, step)
		if goal.kuga || goal.love || goal.princess {
			// Never teach a conditional portal as a reusable fixed shortcut.
			w.walkAIResident(e, goal)
		} else {
			w.walkResidentWorkflowEntrance(e, plan, step, goal)
		}
		if w.now().Before(e.aiActor.nextStep) && !e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
			if len(route.Checkpoints) > 0 {
				// A retreat can bring the resident back to the same map with
				// the same task but on the other side of the old checkpoint.
				r.activityFloor = 0
				fresh := w.residentActivityWaypoint(e, step)
				if fresh != goal {
					if path := w.aiResidentPath(e, fresh); len(path) != 0 {
						r.destination, r.path, r.pathFloor, r.pathX, r.pathY = fresh, path, e.floor, e.x, e.y
						e.aiActor.nextStep = e.aiActor.pacedStep
						w.walkResidentWorkflowEntrance(e, plan, step, fresh)
						return true
					}
				}
			}
			if goal.exitFloor != 0 && w.tryResidentAlternateEntrance(e, step, nil) {
				e.aiActor.nextStep = e.aiActor.pacedStep
				return true
			}
			w.residentActivityBlocked(e, step, fmt.Sprintf("原生寻路无法走到路标 (%d,%d)", goal.x, goal.y))
			return false
		}
		return true
	}
	if route.Action == "vehicle" {
		vehicle, ready := w.activityVehicle(route)
		if vehicle == nil {
			w.residentActivityBlocked(e, step, "找不到配置中的原生航线")
			return false
		}
		goal := aiWaypoint{x: x, y: y, radius: 1}
		if !goal.reached(e.x, e.y) {
			waypoint := w.residentActivityWaypoint(e, step)
			if waypoint.x != x || waypoint.y != y {
				goal = waypoint
			}
			w.walkAIResident(e, goal)
			return true
		}
		if !ready {
			r.nextPetQuest = w.now().Add(2 * time.Second)
			return true
		}
		if _, reason := w.boardActivityVehicle(e, vehicle, w.residentDiscretionaryGold(e)); reason != "" {
			w.residentActivityBlocked(e, step, reason)
			return false
		}
		if r.script != nil {
			r.script.expectedActivityArrival = route.To
			r.script.stagnant = 0
		}
		return true
	}
	if route.Action == "buy" {
		offer := w.activityShopOffer(route)
		if offer.shop == nil || offer.good.price > w.residentDiscretionaryGold(e) {
			w.residentActivityBlocked(e, step, "找不到权利书柜台或可支配石币不足")
			return false
		}
		goal := residentCounter(offer.shop)
		if !goal.reached(e.x, e.y) {
			waypoint := w.residentActivityWaypoint(e, step)
			if waypoint.x != route.At[0] || waypoint.y != route.At[1] {
				goal = waypoint
			}
			w.walkAIResident(e, goal)
			return true
		}
		if !w.buyActivityShopItem(e, offer) {
			w.residentActivityBlocked(e, step, "柜台无法出售任务物品")
			return false
		}
		return true
	}
	n := w.residentActivityNPC(route)
	if n == nil {
		w.residentActivityBlocked(e, step, "当前地图未找到配置中的 NPC")
		return false
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if route.Counter {
		goal = residentCounter(n)
	}
	learnedStep, canLearnStep := learnedActivityForStep(plan, step)
	canLearnStep = canLearnStep && e.party == nil && w.learnableActivityNPC(plan, n)
	var observedNPC *assistRoutePoint
	if canLearnStep && route.Mobile {
		canLearnStep = w.learnedExchangeNPC(route) == n
		if canLearnStep {
			observedNPC = &assistRoutePoint{n.floor, n.x, n.y}
		}
	}
	guardStep, canLearnGuard := learnedGuardForStep(plan, step)
	canLearnGuard = canLearnGuard && e.party == nil && learnableGuardNPC(n)
	if canLearnGuard {
		w.retainResidentApproachToGuard(e, plan, guardStep)
	}
	gateStep, sameFloorGate := learnedGateForStep(plan, step)
	gateEntrance := workflowEntrance(route)
	var sameFloorLanding assistRoutePoint
	var mayWalkThroughGateArea bool
	if sameFloorGate {
		gateNPC, landing := w.workflowGate(gateEntrance)
		stage, reviewed := gateStep.reviewedGateStage(plan)
		sameFloorGate = reviewed && e.party == nil && gateNPC == n
		mayWalkThroughGateArea = stage.Require.NotReachable != nil
		sameFloorLanding = landing
	}
	if route.Action == "heal-pets" {
		goal.radius, goal.counter = healerRange(n), true
	} else if route.Action == "charm-pet" {
		goal = charmNPCGoal(n)
	}
	if !goal.reached(e.x, e.y) {
		if len(route.Checkpoints) > 0 {
			// A mobile contact can change while we walk. Key the route
			// cursor by the live contact, without changing the quest.
			if route.Mobile {
				step.Target.At = activities.Point{goal.x, goal.y}
			}
			waypoint := w.residentActivityWaypoint(e, step)
			if waypoint.exitFloor == 0 && (waypoint.x != step.Target.At[0] || waypoint.y != step.Target.At[1]) {
				goal = waypoint
			}
		}
		if canLearnStep {
			w.walkResidentAssistTravel(e, goal, learnedStep.source(), assistTraceLimit)
		} else if canLearnGuard {
			w.walkResidentAssistTravel(e, goal, learnedActionSource(guardStep, true), assistTraceLimit)
		} else if sameFloorGate {
			w.walkResidentAssistTravel(e, goal, gateEntrance.source(plan), assistTraceLimit)
			// Some corridors can be reached on foot. Keep the observed path if
			// the native planner switched tasks before the resident used the gate.
			if mayWalkThroughGateArea && residentCanLearnWorkflowApproach(e, plan, step) {
				next, ok := w.residentActivityStep(e, plan)
				if ok && next.Blocked == "" && next.Phase == step.Phase && !samePlayerAssistRoute(next.Target, route) {
					travel := r.assistTravel
					w.recordResidentWorkflowTravel(e, plan, step, learnedWorkflowTravel{Entrance: gateEntrance,
						Trace: optimizeAssistTrace(travel.trace), GateApproach: true, Landing: assistRoutePoint{e.floor, e.x, e.y}})
					r.assistTravel = residentAssistTravel{}
				}
			}
		} else if route.Action == "gate" {
			w.walkResidentWorkflowEntrance(e, plan, step, goal)
		} else {
			w.walkAIResident(e, goal)
		}
		if w.now().Before(e.aiActor.nextStep) && !e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
			w.residentActivityBlocked(e, step, "原生寻路无法走到 NPC 身边")
			return false
		}
		return true
	}
	var helpers []*entity
	if route.Action == "heal-pets" {
		w.healActivityPets(e, n)
		return true
	}
	if route.Action == "charm-pet" {
		budget := w.residentDiscretionaryGold(e)
		if w.heroPracticeCharmQuote(e) > budget {
			w.residentActivityBlocked(e, step, "剩余石币不足以支付训练迪欧的美容费用")
			return false
		}
		spent, reason := w.buyActivityPracticeCharm(e, n, budget)
		if reason != "" {
			w.residentActivityBlocked(e, step, reason)
			return false
		}
		w.recordAIProfile(e.aiActor, "练宠准备", fmt.Sprintf("为训练迪欧美容，实付 %d 石币，魅力升到 %d", spent, e.char.Charm))
		w.saveAIActor(e)
		return true
	}
	if route.Action == "battle" {
		maxHP, _ := w.maxHPMP(e)
		if e.char.HP >= 0 && e.char.HP*5 < maxHP*3 {
			r.returning, r.clinicVisited = true, false
			w.recordAIProfile(e.aiActor, "补给", "守关战前耐久不足，先撤回治疗")
			return true
		}
		if w.prepareResidentGuardPets(e) || r.script != nil && r.script.cavePets != nil && !r.script.cavePets.stillTravelling(e) {
			return true
		}
		if w.mmGuardRation(e) {
			return true
		}
		if dreamGuard(n) {
			if reason := w.dreamGuardRisk(e, n); reason != "" {
				if w.equipResidentLoot(e) {
					return true
				}
				w.residentActivityBlocked(e, step, reason)
				r.returning, r.clinicVisited = true, false
				if r.script != nil {
					w.finishResidentScript(e, reason, false)
				}
				return true
			}
		}
		if reason := w.residentQuestTrialBlock(e, plan); reason != "" {
			helpers = w.residentBrudeHelpers(e, n, 1)
			if len(helpers) == 0 {
				if w.waitForResidentBrudeHelp(e, n) {
					return true
				}
				r.brudeWaitUntil = time.Time{}
				w.residentActivityBlocked(e, step, reason)
				r.nextPetQuest = w.now().Add(3 * time.Minute)
				if r.script != nil {
					w.finishResidentScript(e, reason, false)
				}
				return true
			}
		}
	}
	r.brudeWaitUntil = time.Time{}
	r.nextPetQuest = w.now().Add(2 * time.Second)
	result := e.captureResidentNPC()
	result.handIn = residentActivityHandIn(e, plan, step)
	if plan.ID == princessKidd {
		result.handIn = princessCandidate(e)
	}
	if plan.ID == kugaVisitID {
		visit, ok := w.kugaVisitAt(e)
		if !ok || w.residentActivityNPC(visit.route()) != n {
			e.residentNPC = nil
			return false
		}
		result.kuga = &visit
		if visit.event == 99 || visit.event == 102 {
			result.handIn = residentKugaPet(e, visit.event == 102)
		}
	}
	defer func() {
		e.residentNPC = nil
		e.window = nil
	}()
	e.window = nil
	floor, x, y := e.floor, e.x, e.y
	var trace []assistRouteMove
	var stationary *assistRoutePoint
	var before assistExchangeState
	pets, gold := e.pets.Pets, e.char.Gold
	var gate *entity
	var gateLanding assistRoutePoint
	if route.Action == "gate" && residentCanLearnWorkflowTravel(e, plan, step, gateEntrance) {
		gate, gateLanding = w.workflowGate(gateEntrance)
	}
	if canLearnStep || canLearnGuard || sameFloorGate {
		travel := r.assistTravel
		r.assistTravel = residentAssistTravel{}
		source := learnedStep.source()
		if canLearnGuard {
			source = learnedActionSource(guardStep, true)
		} else if sameFloorGate {
			source = gateEntrance.source(plan)
		}
		if travel.source == source && len(travel.trace) > 0 &&
			travel.trace[len(travel.trace)-1].To == (assistRoutePoint{floor, x, y}) {
			trace = optimizeAssistTrace(travel.trace)
		}
		if canLearnStep {
			contact := assistRoutePoint{floor, x, y}
			if len(trace) == 0 && (len(r.assistWorkflow.legs) > 0 || learnedStep.Phase == "accept") &&
				w.validStationaryLearnedExchange(learnedStep, contact) {
				stationary = &contact
			}
			if len(trace) > 0 || stationary != nil {
				before = observeAssistExchange(e)
			}
		}
	}
	if (plan.ID == foobaPlan || lovePlan(plan.ID)) && route.Action == "exchange" && route.Keyword != "" {
		w.face(e, n)
		w.exchangeTalk(e, n, route.Keyword)
	} else if route.Action == "gate" && route.Keyword != "" {
		w.face(e, n)
		w.warpmanTalk(e, n, route.Keyword)
	} else {
		w.talkNPC(e, n)
	}
	for range 12 {
		win := e.window
		if result.refused != "" || win == nil || win.npc != n.id {
			break
		}
		button := activityReply(step, plan.Event, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if e.fight != nil && e.fight.room.help {
		for _, helper := range helpers {
			w.joinResidentRescue(helper, e)
			helper.aiActor.resident.brudeHelpTarget = 0
			helper.aiActor.resident.brudeHelpUntil = time.Time{}
		}
	}
	if plan.ID == "five-brothers" && step.DialogueEvent == 31 && e.floor == 31706 && e.eventDone(31) {
		// The old decision predates the reward. Let the next ranking include it.
		r.intent.Until, r.nextIntent = w.now(), w.now()
	}
	if plan.ID == "hero-island-entry" && route.Action == "gate" && floor == samugirCircuit.villageFloor &&
		e.floor == plan.CompletionFloor && result.refused == "" && gold == e.char.Gold {
		w.noteSamugirArrival(e)
		if receipt := r.intent.heroRescue; receipt != nil && receipt.fare.Equal(r.nativeRouteFees[heroEntryFareKey]) {
			receipt.landed = true
		}
	}
	w.continueHeroRuuTrainingAfterRecruitment(e, plan, step)
	if e.fight != nil && route.Action == "battle" && route.To > 0 && r.script != nil {
		r.script.expectedActivityArrival = route.To
	}
	if result.refused == "" && e.fight != nil && r.activityReview != nil {
		w.watchReviewedGuard(e, n, plan, step, assistRoutePoint{floor, x, y})
	}
	if canLearnGuard && result.refused == "" {
		w.observeResidentGuardWin(e, n, plan, step, guardStep, trace)
	}
	next, ok := w.residentActivityStep(e, plan)
	if sameFloorGate && len(trace) > 0 && e.fight == nil && result.refused == "" && gold == e.char.Gold && ok &&
		sameFloorLanding == (assistRoutePoint{e.floor, e.x, e.y}) &&
		(next.Task != step.Task || !samePlayerAssistRoute(next.Target, step.Target)) {
		leg := learnedActivityLeg{Action: gateStep, Trace: trace, GateArrival: &sameFloorLanding}
		if w.validLearnedGateLeg(plan, leg) {
			w.observeResidentLearnedWorkflow(e, plan, leg, next)
		}
	}
	if gate != nil && result.refused == "" && gold == e.char.Gold && gateLanding == (assistRoutePoint{e.floor, e.x, e.y}) {
		contact := assistRoutePoint{floor, x, y}
		travel := r.assistTravel
		r.assistTravel = residentAssistTravel{}
		var walked []assistRouteMove
		if travel.source == gateEntrance.source(plan) && len(travel.trace) > 0 && travel.trace[len(travel.trace)-1].To == contact {
			walked = optimizeAssistTrace(travel.trace)
		}
		w.recordResidentWorkflowTravel(e, plan, step, learnedWorkflowTravel{Entrance: gateEntrance, Trace: walked,
			Contact: contact, Landing: gateLanding})
	}
	if canLearnStep && (len(trace) > 0 || stationary != nil) && result.refused == "" && e.fight == nil && e.floor == floor && e.x == x && e.y == y &&
		learnedActivityPetsMatch(plan, learnedStep, pets, e.pets.Pets) && e.char.Gold == gold && before.progressed(e) &&
		(w.nativeActivityComplete(e, plan) || !ok || next.Task != step.Task || !samePlayerAssistRoute(next.Target, step.Target)) {
		if stationary != nil || w.validAssistTrace(trace, 1, assistTraceLimit) && w.validLearnedAssistActivity(trace, learnedStep, false, observedNPC) {
			if stationary == nil && w.publishAssistJourneyWithAction(e, learnedStep.source(), trace, &learnedStep, false, observedNPC) {
				w.publishResidentAssistFragments(e, learnedStep.source(), trace)
			}
			w.observeResidentLearnedWorkflow(e, plan, learnedActivityLeg{Action: learnedStep, Trace: trace, MobileContact: observedNPC, Contact: stationary}, next)
		}
	}
	if result.refused != "" || (e.fight == nil && e.floor == floor && e.x == x && e.y == y && ok && next.Task == step.Task) {
		w.residentActivityBlocked(e, step, result.describe("NPC 对话结束，任务仍在同一步"))
	}
	return true
}

func (w *World) residentActivityNPC(route activities.Route) *entity {
	if route.Action == "battle" {
		return w.residentActivityGuard(route, false)
	}
	for _, n := range w.floors[route.Floor] {
		if n.npc == nil || n.hidden() {
			continue
		}
		if !route.Mobile && (n.x != route.At[0] || n.y != route.At[1]) {
			continue
		}
		// Only confirm reviewed exchanges, including the no-event cake replacement.
		switch route.NPC {
		case "sainasu/event/event02_1":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "72eeb4fb37c67d25ef0e92c9d2b1252f0ef31c1eea1f7d37c8cb9257a33e9b8d" {
				continue
			}
		case "sainasu/event/event02_2":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "91b9f17158c9c1f615d37c86dcd63c653d7de0c24ca50fdf8753110d19ad94a9" {
				continue
			}
		case "sainasu/event/nevent02_4":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "3c815d781e58ae177f05f858354dbd3c47af1a5455397479a7b37f43e9bcb4ef" {
				continue
			}
		case "sainasu/event/nevent02_3":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "be0d4a904e09e4ed4d23abb22b074a9b95b77f46c3a088f77967d432c6270f07" {
				continue
			}
		case "sainasu/event/nevent02_2":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "54391aaff40edeefe320f73278dc34710cdcc54fe0ca63df63409b5fca57c744" {
				continue
			}
		case "extra/event/marju":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "413c8688be12bb4eb1a0506e27ed4e87216e2f7f279b73bad4f7eb579753cc7a" {
				continue
			}
		case "extra/event/marju01":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "836f059554a75db9721e92b5486857735a31bee4a8571ba23bea234c4c884016" {
				continue
			}
		case "genout/wpm_120_19_15":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "dc3a9247bb00024db9eaf1eafc3d4524377870cb38e36cc28133ee5b549685e8" {
				continue
			}
		case "sainasu/event/event03_1":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "5dc966612e8b8062dd031be1d6dec05658247c40aca9c9063c0f64631b0e2fc7" {
				continue
			}
		case "sainasu/event/event03_2":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "cd4d23dfb1dd9305a8e12eea529e24445c2d55f899a331f4ece10b30cb73fafe" {
				continue
			}
		case "sa60/mouse/mouse1.arg":
			if n.npc.Function == "WarpMan" && slices.Contains(n.npc.Args, "file:"+route.NPC) && fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) == "d043a9644a8aca5f97bed63ba5c177a1e3ae05ca4c951ae465794926cd828cfd" && route.Action == "gate" {
				return n
			}
			continue
		case "sa60/mouse/mouse2.arg":
			if fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "2eac094271e0c512830bd74b43c514a33fd61b7d06fe9acb873fdcd92c055093" {
				continue
			}
		}
		switch route.Action {
		case "donation-trainer":
			if n.npc.Function == "NPC_FreePetSkill" && slices.Contains(n.npc.Args, "file:freeshop/freeshop05.arg") {
				return n
			}
		case "heal-pets":
			if n.npc.Function == "WindowHealer" {
				return n
			}
		case "charm-pet":
			if n.npc.Function == "Charm" {
				return n
			}
		case "gate":
			warp, _ := data.ArgField(n.npc.Arg, "WARP")
			if n.npc.Function == "WarpMan" && data.Atoi(strings.Split(warp, ",")[0]) == route.To {
				return n
			}
		case "exchange":
			if n.npc.Function != "ExChangeMan" {
				continue
			}
			if strings.HasPrefix(route.NPC, "EventNo:") {
				for _, segment := range strings.Split(n.npc.Arg, "EventEnd") {
					if event, _ := data.ArgField(segment, "EventNo"); "EventNo:"+event == route.NPC {
						return n
					}
				}
			} else if slices.Contains(n.npc.Args, "file:"+route.NPC) {
				return n
			}
		}
	}
	return nil
}

func (w *World) residentActivityGuard(route activities.Route, includeHidden bool) *entity {
	return w.residentActivityGuardAtContact(route, includeHidden, nil)
}

func (w *World) residentActivityGuardAtContact(route activities.Route, includeHidden bool, contact *assistRoutePoint) *entity {
	var selected *entity
	distance := 0
	for _, n := range w.floors[route.Floor] {
		if n.npc == nil || !includeHidden && n.hidden() || n.npc.Function != "NPCEnemy" ||
			!slices.Contains(n.npc.Args, "file:"+route.NPC) {
			continue
		}
		d := 0
		if route.At != (activities.Point{}) {
			d = max(abs(n.x-route.At[0]), abs(n.y-route.At[1]))
			if d > 1 {
				continue
			}
		}
		if contact != nil && (contact.Floor != n.floor || max(abs(contact.X-n.x), abs(contact.Y-n.y)) != 1) {
			continue
		}
		if selected == nil || d < distance || d == distance && (n.x < selected.x ||
			n.x == selected.x && (n.y < selected.y || n.y == selected.y && n.id < selected.id)) {
			selected, distance = n, d
		}
	}
	return selected
}

func activityReply(step activities.Step, event int, win *npcWindow) int {
	route := step.Target
	switch {
	case route.Action == "battle" && win.seq == seqNpcEnemyStart:
		return win.buttons & BtnYes
	case step.PlanID == mousePlan && event == 140 && route.Action == "gate" && route.NPC == "sa60/mouse/mouse1.arg" && win.seq == seqNewWarpMan && win.cost == -1 && (win.event == 1 || win.event == 2):
		return win.buttons & BtnYes
	case route.Action == "gate" && win.seq == seqWarpMan && win.cost == -1:
		return win.buttons & BtnYes
	case route.Action == "exchange":
		switch win.seq {
		case seqExClean:
			if step.CleanEvent {
				return win.buttons & BtnYes
			}
		case seqExReqMain, seqExAccMain:
			dialogue := step.DialogueType
			if dialogue == "" {
				switch step.Phase {
				case "accept", "trial":
					dialogue = "request"
				case "collect", "submit":
					dialogue = "exchange"
				}
			}
			if (step.DialogueEvent != 0 && win.questEvent != step.DialogueEvent) ||
				(step.DialogueEvent == 0 && step.Phase != "" && win.questEvent != event) ||
				(dialogue == "request" && win.seq != seqExReqMain) ||
				(dialogue == "exchange" && win.seq != seqExAccMain) {
				return 0
			}
			if win.buttons&BtnYes != 0 {
				return BtnYes
			}
			return win.buttons & BtnNext
		case seqExReqThank, seqExAccThankNew:
			if win.buttons&BtnNext != 0 {
				return BtnNext
			}
			return win.buttons & BtnOK
		}
	}
	return 0
}

func (w *World) residentActivityWaypoint(e *entity, step activities.Step) aiWaypoint {
	r, route := e.aiActor.resident, step.Target
	exit := activityWalkGoal(step.PlanID, route)
	if len(route.Checkpoints) == 0 {
		return exit
	}
	points := make([]aiWaypoint, 0, len(route.Checkpoints)+1)
	radius := 2
	if route.ExactCheckpoints {
		radius = 0
	}
	for _, p := range route.Checkpoints {
		points = append(points, aiWaypoint{x: p[0], y: p[1], radius: radius})
	}
	points = append(points, exit)
	// Two approaches to the same exit can overlap. A waypoint index
	// belongs to its checkpoint list, even when the destination is unchanged.
	if r.activityFloor != e.floor || r.activityTask != step.Task || r.activityRouteAt != route.At ||
		!slices.Equal(r.activityCheckpoints, route.Checkpoints) || r.activityWaypoint < 0 || r.activityWaypoint >= len(points) {
		r.activityCheckpoints = slices.Clone(route.Checkpoints)
		r.activityFloor, r.activityTask, r.activityRouteAt = e.floor, step.Task, route.At
		if route.Mobile {
			exit.radius = 1
		}
		r.activityWaypoint = w.questStartWaypoint(e, route, points, exit)
	}
	if at := r.activityWaypoint; at < len(points)-1 && points[at].reached(e.x, e.y) {
		r.activityWaypoint++
	}
	return points[r.activityWaypoint]
}

// Guidance only. Storage fees and consent remain with the normal shop.
func (w *World) heroMaterialAdvice(e *entity, id int) string {
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && it.ID == id {
			return "。装备栏也会被收走，先卸下再清点，不要丢弃"
		}
	}
	if w.countItem(e, id) == 0 {
		return "。背包缺少材料，先核对寄存或补齐再继续"
	}
	if !poolable(w.game.Items[id]) {
		return "。该材料无法寄放，暂停交付并保留多余材料，不要丢弃"
	}
	if len(parsePool(e.char.Pool)) >= itemPoolLimit(e) {
		return "。寄放店已满，先暂停交付，保留多余材料，不要丢弃"
	}
	return "。请先到道具寄放店核对费用，寄存多余材料，背包只留一份再交。不能寄存就暂停，不要丢弃"
}

// The two native pet exchanges use bare DelItem, including equipment slots.
func (w *World) singleHeroMaterial(e *entity, id int) bool {
	for _, item := range e.inv[:data.EquipSlots] {
		if item != nil && item.ID == id {
			return false
		}
	}
	return w.countItem(e, id) == 1
}

// A solo trip should use its personal ticket even when a group ticket
// occupies an earlier slot. Keep the native fallback for other routes.
func (w *World) activityFeatherName(e *entity, plan string, to int) string {
	if e.party == nil {
		fare := 0
		switch {
		case isResident(e) && plan == "forestry-permit" && to == 3000:
			fare = 13063
		case plan == shellFlowerPlan && to == 2000:
			fare = 13062
		case (plan == marjuPlan || plan == shellFlowerPlan) && to == 1000:
			fare = 13061
		case plan == yamPlan && to == 1400:
			fare = 13070
		case (plan == marjuPlan || plan == yamPlan) && to == 1300:
			fare = 13072
		}
		if fare != 0 {
			if i := residentFreightFeatherItemSlot(e, fare); i >= 0 && playerFeatherFits(e, w.itemDef(e.inv[i]), to) {
				return fmt.Sprint(i - data.EquipSlots + 1)
			}
		}
	}
	return fmt.Sprintf("feather:%d", to)
}
