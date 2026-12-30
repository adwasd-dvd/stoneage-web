package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const assistTrainingWins = 10

type playerAssistTraining struct {
	trainingCycle
	pairDown       bool
	pairPractice   bool
	pair           trainingPair
	strictOrder    bool
	village        trioVillageRun
	guardAttempted bool
	hub            *assistHubQuote
	chain          []assistPlannedSegment
	destination    residentTrainingDestination
	step, budget   int
	wins           int
	area           int
	next           time.Time
	confirmTicket  bool
	boughtFeather  bool

	earlyFieldRecovery bool // only for the current explicit human start
	dailySTWEligible   bool // only set by an accepted resident-selected local goal
	dailySTWUsed       bool // do not re-arm on the same task, even after interruption
	dailySTW           *stwTrial
	// goal is set when the route ends in a goal segment.
	goal *assistGoalRun
	// What an imported program started with, to measure its contract.
	entryAt    time.Time
	entryGold  int
	entryItems map[int]int
}

func playerTrainingID(d residentTrainingDestination) string {
	if d.campaign {
		return d.campaignFact().ID
	}
	if d.script != nil {
		return d.script.ID
	}
	return fmt.Sprintf("practice-%d-%d-%d", d.floor, d.anchor.x, d.anchor.y)
}

func (w *World) playerTrainingDestination(id string) (residentTrainingDestination, bool) {
	if strings.HasPrefix(id, "fishing-training-") && w.fishingTrainingTransport() != nil {
		for _, d := range trainingDestinations() {
			r := d.campaignFact()
			if id == r.ID {
				return d, true
			}
		}
	}
	if route, ok := w.importedAssistRoutes[id]; ok {
		return route, true
	}
	for _, d := range residentTrainingDestinations {
		if playerTrainingID(d) == id {
			return d, true
		}
	}
	return residentTrainingDestination{}, false
}

func (w *World) playerTrainingEntry(e *entity, d residentTrainingDestination) proto.AssistScript {
	if d.campaign {
		r := d.campaignFact()
		folder := "按等级和地点"
		if d.stage == 0 {
			folder = "全自动"
			if !d.petPair && !isResident(e) {
				reason := ""
				if e.party != nil {
					reason = "请先离队"
				} else if !w.trainingBase(e) && !w.trainingCampaignAtStop(e) {
					reason = "请从渔村、村长家或练级点开始"
				}
				return proto.AssistScript{ID: r.ID, Title: r.Title, Category: "练级", Folder: folder, Native: true,
					GoldBudget: trainingClinicLimit, Purpose: r.Text, Reason: reason,
					Steps: []string{"选择人物和宠物目标", "按未达标对象当前等级选区", "回诊续练，全部达标后停止"}}
			}
		}
		if d.petPair {
			if d.trio {
				folder = "人宠同练 / " + folder
			} else {
				folder = "双宠练级 / " + folder
			}
		}
		return proto.AssistScript{ID: r.ID, Title: r.Title, Category: "练级", Folder: folder, Native: true, GoldBudget: trainingClinicLimit,
			Purpose: r.Text, Steps: []string{"检查单人状态、记录点和出战宠物", "由练级传送员送往可用练级点", "战后检查人物、战宠和骑宠，按授权回诊后续练"}, Reason: w.playerTrainingBlock(e, d)}
	}
	entry := proto.AssistScript{ID: playerTrainingID(d), Title: d.name, Category: "练级", Native: true,
		Purpose: "前往练级点，完成 10 场野怪胜利后停止"}
	if route := d.script; route != nil {
		entry.Purpose, entry.GoldBudget = route.Purpose, route.TravelBudget
		entry.Steps = make([]string, 0, len(route.Steps)+1)
		skipUntil := 0
		for index, step := range route.Steps {
			if index < skipUntil {
				continue
			}
			if step.ToothGuard {
				skipUntil = index + 4
				step.Note = toothPrompt
			}
			entry.Steps = append(entry.Steps, nativeRouteStepLabel(assistWalkTarget(step), index))
		}
	}
	if startsFordeSouthTraining(e, d) {
		entry.Purpose = "从福尔德村的原生南门步行到南岸，练 40–42 级怪。"
		entry.GoldBudget = 0
		entry.Steps = []string{"从当前村庄步行通过福尔德南门"}
	} else if w.playerTrainingApproach(e, d).Floor != 0 {
		entry.Steps = append([]string{"从当前村庄或野外走到原生入口"}, entry.Steps...)
	}
	if d.craft != nil {
		entry.Category = "合成"
		entry.Craft = w.playerCraftDescription(d.craft)
		entry.Steps = append(entry.Steps, "在原生柜台购买缺少的材料", "由符合配方条件的宠物加工一次")
	} else if playerAssistTransport(d) {
		entry.Category = "交通"
		entry.Steps = append(entry.Steps, "到站后停止")
	} else {
		entry.Steps = append(entry.Steps, "抵达指定遇敌区，完成 10 场野怪胜利")
	}
	if ticket := playerTrainingTicket(e, d); ticket > 0 {
		entry.Ticket = w.game.Items[ticket].Name
	}
	entry.Reason = w.playerTrainingBlock(e, d)
	if destination := playerTrainingFeather(e, d); destination > 0 {
		entry.Ticket = "精灵的羽毛"
		if _, item := w.playerHeldFeather(e, destination); item == nil {
			offer := w.playerFeatherOffer(e, destination)
			if offer.shop != nil {
				entry.GoldBudget = offer.good.price
			}
		}
	}
	if d.program != nil && !isSeaPass(d.program.ID) {
		w.describeScript2Entry(e, d, &entry)
	}
	if d.craft != nil {
		entry.GoldBudget, _ = w.playerCraftQuote(e, d)
		if w.craftNeedsExcursion(e, d) {
			entry.Ticket = "精灵的羽毛"
			if remote := d.craft.remote; remote.feather == 0 && !remote.includes(e.floor) {
				entry.Ticket = "金飞航空机票、精灵的羽毛"
			}
			material := w.game.Items[d.craft.remote.material]
			entry.Steps = append([]string{"跨村采购「" + material.Name + "」，再回萨姆吉尔工坊"}, entry.Steps...)
		}
	}
	if d.program != nil && d.program.ID == sotApproach {
		entry.Purpose = sotApproachHint
		if reason := w.sotApproachBlock(e, false); reason != "" {
			entry.Reason = reason
			entry.StartAnyway = false
			return entry
		}
	}
	if reason := w.abuDepartureReason(e, d.program); reason != "" {
		entry.Reason = reason
		entry.StartAnyway = false
		return entry
	}
	if w.playerRouteLevelAdvice(e, d) {
		entry.StartAnyway = true
		entry.Gaps = []proto.AssistGap{{Kind: string(shortfallLevelLow), Name: entry.Reason, Have: e.char.Level, Need: d.level, Remedy: "可确认后尝试，遇敌和关卡仍按原规则处理"}}
	}
	return entry
}

// A player can accept a route recommendation only when it is the sole
// obstacle. Recheck at start, since the catalog can be stale.
func (w *World) playerRouteLevelAdvice(e *entity, d residentTrainingDestination) bool {
	if e.aiActor != nil || e.char.Level >= d.level || d.campaign || d.craft != nil {
		return false
	}
	d.level = 0
	if w.playerTrainingBlock(e, d) != "" {
		return false
	}
	if d.program != nil {
		if d.program.Goal != nil || d.program.Composite() {
			return false
		}
		// Requirements folds AutoMinLevel into the explicit contract level.
		// Clear only the recommendation on a private copy.
		p := *d.program
		p.AutoMinLevel = 0
		return len(w.contractShortfalls(e, playerScriptRequirements(e, &p))) == 0
	}
	return true
}

func playerAssistTransport(d residentTrainingDestination) bool {
	return d.script != nil && d.script.Destination.Encounter == 0
}

func playerTrainingTicket(e *entity, d residentTrainingDestination) int {
	if d.script != nil && d.script.Steps[0].Action == activities.RouteUseTicket && d.script.Steps[0].Floor == e.floor {
		return d.script.Steps[0].Item
	}
	return 0
}

func (w *World) playerTrainingBlock(e *entity, d residentTrainingDestination) string {
	_, detail := w.playerTrainingObstruction(e, d)
	return detail
}

func (w *World) playerTrainingObstruction(e *entity, d residentTrainingDestination) (assistTaskReason, string) {
	if d.campaign {
		if _, detail := w.trainingCampaignPlan(e, d); detail != "" {
			return assistReasonUnavailable, detail
		}
		return "", ""
	}
	if !playerAssistTransport(d) && (w.game.Battle == nil || w.Rules.EncounterRate <= 0) {
		return assistReasonUnavailable, "此线路未开启野怪遇敌"
	}
	if w.fordeWestBlocked(e, d.script) {
		return assistReasonUnavailable, mmDoorAdvice
	}
	if e.char.Level < d.level {
		// Requirements also folds in a suggested level. Only describe the
		// explicit material gate as mandatory, never the merged suggestion.
		if p := d.program; p != nil && p.Category == "素材" && p.Contract != nil {
			req := p.Contract.Requires
			if len(req.Gates) > 0 {
				missingRite := slices.Contains(req.Events, 4) && !e.eventDone(4)
				if e.char.Level < req.CharLevel {
					detail := fmt.Sprintf("此路线要求人物达到 %d 级，当前 %d 级", req.CharLevel, e.char.Level)
					if missingRite {
						detail += "，还需完成成人礼"
					}
					return assistReasonUnavailable, detail
				}
				if missingRite {
					return assistReasonUnavailable, "此路线要求先完成成人礼"
				}
			}
		}
		return assistReasonUnavailable, fmt.Sprintf("建议 %d 级后使用", d.level)
	}
	if route := d.script; route != nil {
		if startsFordeSouthTraining(e, d) && w.playerFordeSouthApproach(e, route).Floor == 0 {
			return assistReasonPath, "找不到可步行到达并通往南岸练级区的福尔德村门"
		}
		if !route.IncludesFloor(e.floor) && w.playerTrainingApproach(e, d).Floor == 0 &&
			(d.craft == nil || d.craft.remote == nil || !d.craft.remote.includes(e.floor)) {
			return assistReasonPath, fmt.Sprintf("请先到路线入口（地图 %d）", route.Steps[0].Floor)
		}
		if route.RequiredEvent > 0 && !e.eventDone(route.RequiredEvent) {
			return assistReasonUnavailable, "请先完成这条路线要求的原生任务"
		}
		if e.floor != d.floor && w.freeBagSlots(e) < route.MinFreeBag {
			return assistReasonBagFull, fmt.Sprintf("出发前需要留 %d 格背包空位", route.MinFreeBag)
		}
	} else if e.floor != d.floor && w.playerTrainingApproach(e, d).Floor == 0 {
		return assistReasonPath, fmt.Sprintf("请先到练级地图 %d", d.floor)
	}
	if playerTrainingTicket(e, d) > 0 && w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.Type == data.ItemWares }) {
		return assistReasonUnavailable, "携带货物时不能使用机票，请先处理货物"
	}
	if (playerTrainingTicket(e, d) > 0 || playerTrainingFeather(e, d) > 0) && w.automaticWarpBlocked(e) {
		return assistReasonUnavailable, automaticWarpAdvice
	}
	if ticket := playerTrainingTicket(e, d); ticket > 0 && !w.hasItem(e, ticket) {
		return assistReasonMissingItem, "缺少「" + w.game.Items[ticket].Name + "」"
	}
	if destination := playerTrainingFeather(e, d); destination > 0 {
		if _, item := w.playerHeldFeather(e, destination); item == nil {
			offer := w.playerFeatherOffer(e, destination)
			switch {
			case offer.shop == nil:
				return assistReasonMissingItem, "请准备通往目的村庄的羽毛"
			case w.freeBagSlots(e) == 0:
				return assistReasonBagFull, "请留一格背包空位购买羽毛"
			case e.char.Gold < offer.good.price:
				return assistReasonBudget, fmt.Sprintf("购买羽毛需要 %d 石币", offer.good.price)
			}
		}
	}
	if d.craft != nil {
		_, reason := w.playerCraftQuote(e, d)
		if reason != "" {
			return assistReasonAction, reason
		}
	}
	return "", ""
}

func startsFordeSouthTraining(e *entity, d residentTrainingDestination) bool {
	return e.floor == 5000 && d.script != nil && d.script.ID == fordeSouthTrainingRoute
}

func (w *World) playerTrainingApproach(e *entity, d residentTrainingDestination) activities.Route {
	if startsFordeSouthTraining(e, d) {
		return w.playerFordeSouthApproach(e, d.script)
	}
	if d.campaign {
		switch e.floor {
		case fishingClinic:
			return activities.Route{Floor: e.floor, At: activities.Point{w.fishingResidentCircuit().leaveClinic[0].x, w.fishingResidentCircuit().leaveClinic[0].y}, To: fishingVillage, Action: "walk"}
		case fishingElderHouse:
			return activities.Route{Floor: e.floor, At: activities.Point{20, 21}, To: fishingVillage, Action: "walk"}
		}
	}
	entry := d.floor
	if d.script != nil {
		if d.script.IncludesFloor(e.floor) {
			return activities.Route{}
		}
		entry = d.script.Steps[0].Floor
	}
	for _, dungeon := range residentDungeons {
		if dungeon.floor != entry {
			continue
		}
		switch e.floor {
		case fishingClinic:
			return activities.Route{Floor: e.floor, At: activities.Point{w.fishingResidentCircuit().leaveClinic[0].x, w.fishingResidentCircuit().leaveClinic[0].y}, To: fishingVillage, Action: "walk"}
		case fishingElderHouse:
			return activities.Route{Floor: e.floor, At: activities.Point{20, 21}, To: fishingVillage, Action: "walk"}
		case fishingVillage:
			return activities.Route{Floor: e.floor, At: activities.Point{108, 81}, To: fishingOutskirts, Action: "walk"}
		case samugirCircuit.homeFloor:
			return activities.Route{Floor: e.floor, At: activities.Point{10, 20}, To: samugirCircuit.villageFloor, Action: "walk"}
		case samugirCircuit.villageFloor:
			return activities.Route{Floor: e.floor, At: activities.Point{49, 117}, To: fishingOutskirts, Action: "walk"}
		case fishingOutskirts:
			circuit := &fishingCircuit
			if len(dungeon.samugir) > 0 {
				west, east := dungeon.approach[0], dungeon.samugir[0]
				if max(abs(e.x-east.x), abs(e.y-east.y)) < max(abs(e.x-west.x), abs(e.y-west.y)) {
					circuit = &samugirCircuit
				}
			}
			points := dungeon.waypoints(circuit)
			end := points[len(points)-1]
			route := activities.Route{Floor: e.floor, To: end.exitFloor, At: activities.Point{end.x, end.y}, Action: "walk"}
			for _, point := range points[:len(points)-1] {
				route.Checkpoints = append(route.Checkpoints, activities.Point{point.x, point.y})
			}
			return route
		}
		break
	}
	return activities.Route{}
}

func (w *World) playerFordeSouthApproach(e *entity, route *activities.NativeRoute) activities.Route {
	var best activities.Route
	distance := residentTrainingGateReturnSteps + 1
	for point, warp := range w.game.Warps[e.floor] {
		if !fordeSouthTrainingLanding(warp, route) {
			continue
		}
		goal := aiWaypoint{x: point[0], y: point[1], exitFloor: warp.ToFloor}
		steps := len(w.searchAIResidentPath(e, e.x, e.y, goal, residentTrainingGateReturnSteps))
		if steps == 0 && !goal.reached(e.x, e.y) || steps > distance ||
			steps == distance && (point[0] > best.At[0] || point[0] == best.At[0] && point[1] >= best.At[1]) {
			continue
		}
		best = activities.Route{Floor: e.floor, To: warp.ToFloor, At: activities.Point(point), Action: "walk"}
		distance = steps
	}
	return best
}

func (w *World) stepPlayerAssistTraining(e *entity, task *playerAssistTask) {
	t := task.training
	// A recovery hold can end and recur between two resident decisions.
	if task.recoveryHold != "" && task.help.countedWait {
		defer func() {
			if task.recoveryHold == "" {
				task.help.countedWait = false
			}
		}()
	}
	task.recoveryHold = ""
	d := t.destination
	if task.sotWellJourney && !sotCHolds(e, 11) {
		w.finishPlayerAssistTask(e, "stopped", "请重新核对萨岛 C 线第十一站检查石和单人状态")
		return
	}
	if d.program != nil && !w.sotDWalkAllowed(e, d.program.ID) {
		w.finishPlayerAssistTask(e, "stopped", sotDStoneHint)
		return
	}
	if d.program != nil && d.program.ID == sotDMine && (e.party != nil || e.bus != nil || e.floor == 100 && e.x == 411 && e.y == 339 && !w.sotMineReady(e)) {
		w.finishPlayerAssistTask(e, "stopped", "请单人核对矿工免费入口")
		return
	}
	if t.hub != nil && w.checkAssistHub(e, t) {
		return
	}
	transport := playerAssistTransport(d)
	routeDone := !t.strictOrder || t.step >= len(d.script.Steps)
	if routeDone && transport && d.craft == nil && e.floor == d.floor && d.anchor.reached(e.x, e.y) {
		detail := "已到站"
		if hint := w.sceneryInstruction(e, d); hint != "" {
			detail += "。" + hint
		}
		w.finishPlayerAssistTask(e, "done", detail)
		return
	}
	if d.goals != nil && w.stepTrainingGoals(e, d.goals) {
		return
	}
	if d.petPair && w.recoverTrainingPair(e, task) {
		return
	}
	if d.petPair && t.pair != w.selectedTrainingPair(e) {
		w.pausePlayerAssistTask(e, "双宠阵容已变动，请恢复原骑宠和战宠再继续")
		return
	}
	if d.campaign && w.trainingLevel(e, d) >= d.campaignFact().Until {
		detail := fmt.Sprintf("已达到 %d 级", d.campaignFact().Until)
		if d.trio {
			detail = fmt.Sprintf("人物 %d 级、骑宠 %d 级、战宠 %d 级，三者均已达标", e.char.Level, t.pair.ride.Level, t.pair.battle.Level)
		} else if d.petPair {
			detail = fmt.Sprintf("骑宠 %d 级、战宠 %d 级，双宠均已达标", t.pair.ride.Level, t.pair.battle.Level)
		}
		w.finishPlayerAssistTask(e, "done", detail)
		return
	}
	if t.pairPractice && t.wins >= assistTrainingWins {
		w.finishPlayerAssistTask(e, "done", "宠物已练十胜，重新评估培养计划")
		return
	}
	if routeDone && t.goal != nil && w.stepAssistGoal(e, task) {
		return
	}
	if routeDone && t.goal == nil && !d.campaign && t.wins >= assistTrainingWins {
		w.finishPlayerAssistTask(e, "done", "练级完成 · 10 场野怪胜利")
		return
	}
	if d.campaign && isResident(e) && e.party == nil && d.stage == 0 && !t.checkAgain.IsZero() && w.now().Before(t.checkAgain) {
		return
	}
	if d.trioVillageTrip() && e.party == nil && w.stepTrioVillage(e, task) {
		return
	}
	// Heal before choosing a fallback. Even the lowest zone may be
	// unavailable, and the resident safety check needs the healed party.
	if d.campaign && t.retreats > 0 && t.clinic && e.party == nil && w.stepTrainingClinic(e, task) {
		return
	}
	var stop trainingTransportStop
	var code assistTaskReason
	var detail string
	if d.campaign {
		stop, detail = w.trainingCampaignPlan(e, d)
		if detail != "" {
			code = assistReasonUnavailable
		}
	} else {
		code, detail = w.playerTrainingObstruction(e, d)
	}
	if code == assistReasonBagFull {
		need := 1 // a feather purchase
		if d.script != nil && e.floor != d.floor {
			need = max(need, d.script.MinFreeBag)
		}
		w.pausePlayerAssistUntil(e, code, detail, assistResumeCondition{bag: need})
		return
	}
	if code != "" {
		if d.campaign && detail == noTrainingSpot && isResident(e) && d.stage == 0 && t.wins > 0 && w.restTraining(e, task) {
			return
		}
		if d.campaign && detail == noTrainingSpot && t.retreats > 0 && w.now().Before(t.avoidUntil) {
			minutes := (t.avoidUntil.Sub(w.now()) + time.Minute - 1) / time.Minute
			detail = fmt.Sprintf("战败后没有可用的低等级练级点，请整备后约 %d 分钟再点继续", minutes)
		}
		w.pausePlayerAssistTaskFor(e, code, detail)
		return
	}
	t.restingSince = time.Time{}
	if w.stepPlayerWaterBreath(e, task) {
		return
	}
	if d.craft != nil {
		if quote, _ := w.playerCraftQuote(e, d); quote > t.budget {
			w.pausePlayerAssistTaskFor(e, assistReasonBudget, fmt.Sprintf("剩余采购需要 %d 石币，超出已确认的金额", quote))
			return
		}
		if w.craftNeedsExcursion(e, d) {
			w.stepPlayerCraftExcursion(e, task, d)
			return
		}
		if e.floor == d.floor {
			w.stepPlayerAssistCraft(e, task)
			return
		}
	}
	if d.campaign && w.stepTrainingCycle(e, task) {
		return
	}
	// An explicit encounter pause/resume pair replaces campaign defaults.
	// Recovery thresholds still control treatment, not when to stop moving.
	if policy, state := e.fieldRecoveryPolicy(); policy.pauseBelow > 0 {
		if w.recoverBeforeWildEncounter(e) {
			if state.paused {
				reason := state.pauseTrigger
				// Shared resident training exposes a pause when recovery is
				// unavailable. Capture the active policy's resume threshold
				// so the reported condition holds even if the script ends.
				// A partial heal must stay inside the campaign until the resume
				// threshold is met. A generic pause would release the resident
				// to the planner before the trip to the nurse.
				if d.campaign && (isResident(e) || t.budget > 0) {
					if state.reason == "no_recovery" {
						t.clinic = true
					}
					return
				}
				if task.residentFieldRecovery.pauseBelow > 0 && state.reason == "no_recovery" {
					if reason == assistReasonPlayerHP && w.rechargeSceneryEscort(e, task, policy) {
						return
					}
					w.pausePlayerAssistUntil(e, reason, fmt.Sprintf("当前没有可用的野外回复手段，请补充回复药或治疗，继续所需耐久为%d%%", policy.resumeAt),
						assistResumeCondition{encounterHP: policy.resumeAt})
				} else {
					task.recoveryHold = reason
				}
			}
			return
		}
	} else if w.checkPlayerTrainingVitals(e, d.campaign) {
		return
	}
	if d.campaign {
		d.floor, d.anchor = stop.floor, aiWaypoint{x: stop.x, y: stop.y}
		t.destination = d
		if w.game.Battle.AreaAt(e.floor, e.x, e.y) != w.trainingTransportArea(stop) {
			switch {
			case e.floor == fishingVillage:
				npc := w.fishingTrainingTransport()
				if !trainingTransportNearby(e, npc) {
					goal := aiWaypoint{x: npc.x, y: npc.y, radius: 2}
					task.sendStatus(e, "running", "前往练级传送员", false)
					w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{npc.x, npc.y}, Action: "walk"}, goal)
					return
				}
				if !w.takeTrainingTransport(e, npc, stop) {
					w.pausePlayerAssistTask(e, "传送条件发生变化，请处理后继续")
				}
				return
			case w.trainingCampaignAtStop(e):
				w.returnFromTraining(e)
				return
			}
		}
	}
	if routeDone && e.floor == d.floor && !transport {
		target := w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y)
		if target == nil || target.ProbMax <= 0 || d.script != nil && target.Index != d.script.Destination.Encounter {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "原生遇敌点已变更，请换一条练级路线")
			return
		}
		if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.Index == target.Index {
			t.area = target.Index
			w.armAssistGoal(e, t.goal)
			if d.campaign {
				if w.encounterBlocked(e) {
					t.next = time.Time{}
					task.sendStatus(e, "running", "驱魔状态阻止遇敌，解除后自动继续", false)
					return
				}
				if isResident(e) && w.useResidentExperienceItem(e) {
					return
				}
				task.sendStatus(e, "running", w.trainingStatus(e, t, stop), false)
			} else if t.goal != nil {
				task.sendStatus(e, "running", w.assistGoalProgress(e, t.goal), false)
			} else {
				task.sendStatus(e, "running", fmt.Sprintf("已到达练级点 · 胜利 %d/%d", t.wins, assistTrainingWins), false)
			}
			if w.stepDailySTW(e, task, target) {
				return
			}
			w.assistStationary(e, &t.next)
			return
		}
	}
	if route := d.script; residentRouteNeedsPet(route) && !w.residentRoutePetReady(e, route, e.pets.Battle) {
		code := assistReasonPetRequired
		if pet := w.petAt(e, e.pets.Battle); pet != nil && !pet.Away && pet.CommissionID == 0 {
			switch {
			case pet.HP*4 < w.petMaxHP(pet)*3:
				code = assistReasonPetHP
			case w.petLoyalty(e, pet) < max(residentSafeBattleLoyalty, route.MinPetLoyalty):
				code = assistReasonPetLoyalty
			}
		}
		w.pauseForRoutePet(e, route, code)
		return
	}
	t.area, t.next = 0, time.Time{}
	// A return to a bind point must not rewind a spent crossing. Limit
	// re-anchoring to the walk after the gate, preserving absolute cursors.
	offset := 0
	if _, crossing := villageCrossings[task.start.ID]; crossing && t.budget == 0 && e.aiActor == nil && !t.strictOrder {
		suffix := *d.script
		for i, s := range suffix.Steps {
			if s.Action == activities.RouteGate {
				offset = i + 1
				break
			}
		}
		suffix.Steps = suffix.Steps[offset:]
		if offset == 0 || !suffix.IncludesFloor(e.floor) {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "已付过路费，请回到关卡后的路线再继续，或放弃本次路线")
			return
		}
		d.script = &suffix
	}
	if approach := w.playerTrainingApproach(e, d); offset == 0 && !t.strictOrder && approach.Floor != 0 {
		if warp, ok := w.game.WarpAt(approach.Floor, approach.At[0], approach.At[1]); !ok || warp.Free != "" || warp.ToFloor != approach.To {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "通往练级点的原生入口已变更")
			return
		}
		task.sendStatus(e, "running", "前往练级路线的原生入口", false)
		w.walkPlayerAssistRoute(e, task, approach, aiWaypoint{x: approach.At[0], y: approach.At[1], exitFloor: approach.To})
		return
	}
	step, index := activities.NativeRouteStep{Floor: d.floor, At: activities.Point{d.anchor.x, d.anchor.y}, Action: activities.RouteWalk}, -1
	if t.strictOrder {
		if routeDone {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "连做路线已走完，请返回终点后继续")
			return
		}
		index, step = t.step, d.script.Steps[t.step]
		// An accepted manual challenge can leave a saved chain at the old
		// guard step. Skip only that tile, preserving all later plan actions.
		if e.floor == 200 && e.y > 507 && step.Floor == 200 && step.Action == activities.RouteWalk && step.At == kinzoBattle.point && t.sceneryBattle() == kinzoBattle {
			t.step++
			return
		}

		if step.Action == activities.RoutePause && step.To > 0 {
			if e.floor == step.To && e.x == step.At[0] && e.y == step.At[1] {
				t.step++
				// Advance past the manual gate before offering a one-time stop.
				if step.Floor == 60040 && step.To == 60041 && e.aiActor == nil && !w.hasItem(e, sigFlag) {
					w.pausePlayerAssistTaskFor(e, sigWaiting, sigHuntHint)
				}
			} else if step.Floor == 60040 && step.To == 60041 && e.floor == 60041 {
				w.pausePlayerAssistTaskFor(e, assistReasonUser, "已过少年关卡，请回到地下通道入口（3,29）后点「继续」，重新检查黑色的旗。")
			} else {
				w.pausePlayerAssistTaskFor(e, assistReasonUser, step.Note)
			}
			return
		}
		if step.ToothGuard && step.Floor == e.floor {
			w.pausePlayerAssistTaskFor(e, assistReasonUser, toothPrompt)
			return
		}
		if step.Floor != e.floor {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "当前地图与连做步骤不符，请回到该步骤的地图")
			return
		}
	} else if d.script != nil && !(e.floor == d.floor && t.step < 0 &&
		len(w.searchAIResidentPath(e, e.x, e.y, nativeRouteWaypoint(step), 60)) > 0) {
		var ok bool
		step, index, ok = w.nativeTrainingRouteStep(e, d, t.step-offset)
		index += offset
		if !ok {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "当前坐标接不上原生路线，请靠近路线入口后继续")
			return
		}
	}
	t.step = index
	// Route selection can jump to a nearer step. Only the executor advancing
	// the exact blocked cursor is evidence of progress.
	if q := task.help.progress; q != nil && q.plan.Checkpoint.Step >= 0 {
		if index < 0 || q.plan.Checkpoint != w.assistHelpCheckpoint(e, task) {
			task.help.progress = nil
		} else {
			defer func() {
				if t.step == index+1 {
					task.help.trainingAdvanced(q, step.Action)
				}
			}()
		}
	}
	// The original daytime script targets the morning door. At noon and
	// dusk use the adjacent door only if it still lands on the same tile.
	if d.program != nil && step.Action == activities.RouteWarp && step.Floor == 400 && step.At == (activities.Point{97, 120}) && step.To == 41 {
		switch lsSection(w.saHour()) {
		case 0:
			w.pauseAssistForWarpTime(e, "日间洞口已关闭，天亮后可继续，或改走夜间路线")
			return
		case 2, 3:
			alternate, ok := w.game.WarpAt(400, 97, 119)
			if !ok || alternate.Free != "" || alternate.ToFloor != 41 || alternate.ToX != 11 || alternate.ToY != 8 {
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "日间洞口已变更")
				return
			}
			step.At = activities.Point{97, 119}
		}
	}
	step = assistWalkTarget(step)
	label := nativeRouteStepLabel(step, index)
	if label == "" {
		label = "前往练级点"
	}
	task.sendStatus(e, "running", label, false)
	before := assistRoutePoint{e.floor, e.x, e.y}
	goal := nativeRouteWaypoint(step)
	route := activities.Route{Floor: step.Floor, At: step.At, To: step.To, Action: step.Action}
	switch step.Action {
	case activities.RoutePause:
		if w.pauseAtScriptBridge(e, task, index) {
			return
		}
		// The next explicit resume (including at login) acknowledges this step.
		t.step++
		if w.assistPauseSatisfied(e, step.SkipPauseIfEquipped) {
			return
		}
		w.pausePlayerAssistTaskFor(e, assistReasonUser, step.Note)
	case activities.RouteBuy:
		// A resident may already have the pass from an interrupted attempt.
		// Match the departure check even when arriving from the previous map.
		if e.aiActor != nil && e.aiActor.resident != nil && t.goal != nil &&
			d.script != nil && d.script.Approach == "namida-entry" && w.hasItem(e, step.Item) {
			t.step++
			return
		}
		w.buyPlayerTrainingPass(e, task, route, step.Item)
	case activities.RouteCollect:
		if !w.needsRouteHerb(e, step) {
			t.step++
			return
		}
		npc := w.routeHerbFisher(step)
		switch {
		case npc == nil || w.freeBagSlots(e) == 0:
			w.pausePlayerAssistTask(e, "找不到老渔民或背包已满，请准备鱼鳃草后继续")
		case chebyshev(e, npc) > 1:
			goal.radius = 1
			w.walkPlayerAssistRoute(e, task, route, goal)
		default:
			task.answering = true
			collected := w.collectRouteHerb(e, npc)
			task.answering = false
			if !collected {
				w.pausePlayerAssistTask(e, "无法领取鱼鳃草，请完成老渔民对话后继续")
				return
			}
			t.step++
		}
	case activities.RouteUseTicket:
		w.usePlayerTrainingTicket(e, task, step)
	case activities.RouteUseFeather:
		w.usePlayerTrainingFeather(e, task, step)
	case activities.RouteGate:
		var npc *entity
		if d.program != nil && mmFlightFloor(d.program.ID) != 0 {
			// The generic gate lookup reads only the first WARP (5578).
			npc = w.mmFlightGate()
		} else {
			npc = w.residentActivityNPC(route)
		}
		if npc == nil {
			w.pausePlayerAssistTaskFor(e, assistReasonNPC, "找不到路线指定的原生通关员")
		} else if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, task, route, goal)
		} else {
			if isSeaPass(d.script.ID) {
				if t.budget < seaPassFare || !w.canPaySeaPass(e, d.script.ID) {
					w.pausePlayerAssistTaskFor(e, assistReasonBudget, "南岛通行费为 300 石币，请核对余额和近期付款记录")
					return
				}
				if !w.seaPassGate(e, npc, d.script.ID) {
					w.pausePlayerAssistTaskFor(e, assistReasonNPC, "请核对南岛关卡、单人状态及 300 石币通行费，已暂停付款")
					return
				}
			} else if d.program != nil && d.program.ID == sotEleventhWalk && w.sotWellGate(e) != npc {
				w.finishPlayerAssistTask(e, "stopped", "请核对水井免费入口和落点")
				return
			} else if d.program != nil && d.program.ID == sotDMine && w.sotMiner(e) != npc {
				w.finishPlayerAssistTask(e, "stopped", "矿工免费入口已变化")
				return
			} else if d.program != nil && mmFlightFloor(d.program.ID) != 0 {
				if chebyshev(e, npc) != 1 || e.floor != 5540 || step.To != mmFlightFloor(d.program.ID) || w.mmFlightBlock(e, d.program.ID) != "" || e.window != nil {
					w.pausePlayerAssistTaskFor(e, assistReasonNPC, "飞龙场入口或通行条件已变化")
					return
				}
			} else if d.program != nil && !w.script2GateReady(e, npc, step, d.program.Requirements().Gates) {
				w.pausePlayerAssistTaskFor(e, assistReasonNPC, "免费通关条件或入口已变化，请核对后再继续")
				return
			}
			w.usePlayerTrainingGate(e, task, npc, step.To)
			if isSeaPass(d.script.ID) && e.floor == step.To && d.anchor.reached(e.x, e.y) {
				w.finishPlayerAssistTask(e, "done", "已到站")
			}
		}
	case activities.RouteWarp:
		if fordeWestEntrance(d.script, step) && !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) == 0 {
			if w.fordeWestBlocked(e, d.script) {
				w.pausePlayerAssistTaskFor(e, assistReasonNPC, mmDoorAdvice)
				return
			}
			if !fordeWestApproach.reached(e.x, e.y) {
				route.At = activities.Point{117, 171}
				route.Action, route.To = activities.RouteWalk, 0
				w.walkPlayerAssistRoute(e, task, route, fordeWestApproach)
				return
			}
			task.answering = true
			passed := w.passMMDoor(e)
			task.answering = false
			if !passed {
				w.pausePlayerAssistTaskFor(e, assistReasonNPC, mmDoorAdvice)
			}
			return
		}
		warp, ok := w.game.WarpAt(step.Floor, goal.x, goal.y)
		if ok && warp.Free != "" && d.program != nil {
			goal.office = true
			warp, ok = w.scriptExit(e, warp, step.To)
			if !ok {
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "请单人前往林务局，核对等级 90、前序任务和命令书")
				return
			}
		}
		if !ok || warp.ToFloor != step.To || warp.Free != "" && !goal.office {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "本服的原生入口已变更")
			return
		}
		w.walkPlayerAssistRouteStep(e, task, route, goal, func() {
			if after := (assistRoutePoint{e.floor, e.x, e.y}); after != before && after == (assistRoutePoint{step.To, warp.ToX, warp.ToY}) {
				t.step++
			}
		})
	case activities.RouteWalk:
		if step.Floor == 300 && step.At == (activities.Point{119, 171}) && mmDoorWalk(d, index-offset) {
			task.answering = true
			passed := w.passMMDoor(e)
			task.answering = false
			if passed {
				t.step++
			} else {
				w.pausePlayerAssistTaskFor(e, assistReasonNPC, mmDoorAdvice)
			}
			return
		}
		// A manual equipment pause advances the cursor before the player
		// resumes. The bridge guard may have respawned in the meantime.
		if w.pauseAtScriptBridge(e, task, index-1) || w.stepDragonCaveStairs(e, task, step) {
			return
		}
		b, point := t.sceneryBattle(), step.At
		// Keep the south-bank cursor until the native guard has cleared.
		if namidaBridgeWalk(e, d.script, step) {
			b, point = kinzoBattle, kinzoBattle.point
			if b.guard(w, e, point) != nil && (activities.Point{e.x, e.y}) != b.approach {
				route.At = b.approach
				w.walkPlayerAssistRoute(e, task, route, aiWaypoint{x: b.approach[0], y: b.approach[1]})
				return
			}
		}
		if b != nil {
			if guard := b.guard(w, e, point); guard != nil {
				if e.aiActor == nil {
					w.offerBridge(e, task, b, nil)
					w.pausePlayerAssistTaskFor(e, assistReasonUser, b.prompt)
				} else if !t.guardAttempted && t.destination.program != nil && e.x == b.approach[0] && e.y == b.approach[1] &&
					((t.destination.program.ID == mmKatanFromCamp && w.recoverKatanTeam(e, nil)) ||
						((b == kinzoBattle || b == mineBattle) && w.recoverAtSceneryGuard(e, guard, t.destination.program, b))) {
					// Ordinary encounters on the way can leave the team below the danger threshold.
					return
				} else if !b.challenge(w, e, guard, &t.guardAttempted) {
					w.pausePlayerAssistTaskFor(e, assistReasonUser, b.wait)
				}
				return
			}
		}
		if !goal.reached(e.x, e.y) && !w.walkPlayerAssistRoute(e, task, route, goal) {
			return
		}
		// The synthetic final walk after reconnect is already at the end
		// cursor. It must still be resumable until arrival commits.
		if goal.reached(e.x, e.y) && (offset == 0 || t.step < len(t.destination.script.Steps)) {
			t.step++
		}
	}
}

func (w *World) checkPlayerTrainingVitals(e *entity, campaign bool) bool {
	maxHP, _ := w.maxHPMP(e)
	charBelow, petBelow := max(35, e.assist.healHP), max(25, e.assist.petHP)
	rideBelow := max(25, e.assist.mountThreshold())
	// When both checks would pause the same pet, bind the pause to the
	// stricter role. Removing the mount then rechecks the battle role.
	preferRide := campaign && e.pets.Battle == e.pets.Ride && e.assist.mountThreshold() > e.assist.petHP
	pause := assistPause{}
	if e.char.HP >= 0 && e.char.HP*100 < maxHP*charBelow {
		target := e.assistResumePercent(charBelow)
		pause = assistPause{kind: assistReasonPlayerHP, reason: fmt.Sprintf("人物体力不足，使用回复药或治疗精灵恢复到%d%%后继续", target),
			resume: assistResumeCondition{charHP: target}}
	} else if p := w.petAt(e, e.pets.Battle); !preferRide && p != nil && p.HP*100 < w.petMaxHP(p)*petBelow {
		pause = assistPause{kind: assistReasonPetHP, reason: "战宠体力不足，回复或更换战宠后继续",
			resume: assistResumeCondition{petHP: e.assistResumePercent(petBelow)}}
	} else if p := w.petAt(e, e.pets.Ride); campaign && p != nil && p.HP*100 < w.petMaxHP(p)*rideBelow {
		pause = assistPause{kind: assistReasonPetHP, reason: "乘骑宠物体力不足，回复或解除乘骑后继续",
			resume: assistResumeCondition{rideHP: e.assistResumePercent(rideBelow)}}
	}
	if pause.kind == "" {
		return false
	}
	splitPetHold := campaign && e.assist.separateRideHP && (pause.resume.rideHP > 0 || pause.resume.petHP > 0)
	if splitPetHold {
		slot := e.pets.Battle
		if pause.resume.rideHP > 0 {
			slot = e.pets.Ride
		}
		pause.resume.heldPet = w.petAt(e, slot)
	}
	if !w.tickAssistRecovery(e) || (splitPetHold && !w.assistResumeMet(e, pause.resume)) {
		w.pausePlayerAssist(e, pause)
	}
	return true
}

func (w *World) usePlayerTrainingTicket(e *entity, task *playerAssistTask, step activities.NativeRouteStep) {
	if w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.Type == data.ItemWares }) {
		w.pausePlayerAssistTask(e, "携带货物时不能使用机票，请先处理货物")
		return
	}
	if w.automaticWarpBlocked(e) {
		w.pausePlayerAssistTask(e, automaticWarpAdvice)
		return
	}
	def := w.game.Items[step.Item]
	if def == nil || !validAssistTicket(def, step.To) || e.party != nil {
		w.pausePlayerAssistTask(e, "请单独行动并检查原生机票是否仍然有效")
		return
	}
	slot := slices.IndexFunc(e.inv[:], func(item *Item) bool { return item != nil && item.ID == def.ID })
	if slot < 0 {
		w.pausePlayerAssistTaskFor(e, assistReasonMissingItem, "背包中的机票已变更")
		return
	}
	if !task.training.confirmTicket {
		name := def.Name
		if step.Item == 20593 {
			name += "（团体票）"
		}
		w.pausePlayerAssistForTicket(e, name+"（消耗 1 张）", "请确认使用原生机票，或自行前往机场后继续")
		return
	}
	// A second attempt needs an explicit confirmation after an unexpected result.
	task.training.confirmTicket = false
	w.useWarp(e, slot, def)
	if e.floor != step.To {
		w.pausePlayerAssistTask(e, "机票未将角色送到预定机场")
		return
	}
	task.training.step++
}

func (w *World) buyPlayerTrainingPass(e *entity, task *playerAssistTask, route activities.Route, item int) {
	for _, shop := range w.floors[e.floor] {
		if shop.x != route.At[0] || shop.y != route.At[1] || shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			if good.def.ID != item {
				continue
			}
			if good.price > task.training.budget || good.fame > 0 {
				w.pausePlayerAssistTaskFor(e, assistReasonBudget, "购买通行道具超出已确认的范围，请手动购买后继续")
				return
			}
			if goal := residentCounter(shop); !goal.reached(e.x, e.y) {
				w.walkPlayerAssistRoute(e, task, route, goal)
				return
			}
			w.face(e, shop)
			if w.shopBuyUnits(e, shop, good, 1, good.price, true) {
				task.training.budget -= good.price
				task.training.step++
				w.itemsChanged(e)
				return
			}
		}
	}
	w.pausePlayerAssistTask(e, "无法购买指定通行道具，请检查商人、石币和背包后继续")
}

func (w *World) usePlayerTrainingGate(e *entity, task *playerAssistTask, npc *entity, destination int) {
	program := task.training.destination.program
	if program != nil {
		if s, ok := mmHunts[program.ID]; ok && (s.Floor != destination || s.keeper(w) != npc || !s.ready(w, e) || w.freeBagSlots(e) < 2 || e.window != nil) {
			w.pausePlayerAssistTaskFor(e, assistReasonNPC, "请核对灵石猎场守人、单人通行条件、任务项链和两个空位")
			return
		}
	}
	task.answering = true
	result := e.captureResidentNPC()
	defer func() { task.answering, e.residentNPC = false, nil }()
	before := assistRoutePoint{e.floor, e.x, e.y}
	gold := e.char.Gold
	w.face(e, npc)
	w.talkNPC(e, npc)
	flight := program != nil && mmFlightFloor(program.ID) == destination && w.mmFlightConfirm(e, npc, destination)
	if win := e.window; win != nil && win.npc == npc.id && (win.seq == seqWarpMan || flight) && win.buttons&BtnYes != 0 &&
		win.cost <= task.training.budget && win.cost <= e.char.Gold && w.assistGoalAllows(e, win.cost) {
		w.npcWindowReply(e.id, npc.id, win.seq, BtnYes, "")
	}
	task.training.budget -= max(0, gold-e.char.Gold)
	w.chargeAssistGoal(e, max(0, gold-e.char.Gold))
	if e.floor == destination && before != (assistRoutePoint{e.floor, e.x, e.y}) {
		task.training.step++
		return
	}
	if win := e.window; win != nil {
		e.client.Send(&proto.NpcWindow{ID: win.npc, Seq: win.clientSeq(), Kind: win.kind, Text: win.text, Buttons: win.buttons})
	}
	w.pausePlayerAssistTaskFor(e, assistReasonNPC, result.describe("请手动处理通行窗口，再继续脚本"))
	// If the player handles a door themselves, reconnect from the actual position.
	task.training.step = -1
}

func (w *World) recordPlayerAssistTrainingBattle(e *entity, ft *fight, result string) {
	if task := e.assistTask; task != nil && task.training != nil && !task.training.destination.campaign && !ft.room.pvp && ft.room.npc == nil &&
		ft.room.practiceArea != nil && task.training.area != 0 && ft.room.practiceArea.Index == task.training.area && result == "win" {
		task.training.wins++
	}
}

func nativeRouteAvoidsWild(route *activities.NativeRoute, floor int, area *data.EncountArea) bool {
	return route != nil && route.WildBattles == activities.RouteEscapeWild &&
		(floor != route.Destination.Floor || area == nil || area.Index != route.Destination.Encounter)
}

func (w *World) playerAssistWildPolicy(e *entity, area *data.EncountArea) (flee, training bool) {
	task := e.assistTask
	if area == nil || task == nil || task.state != "running" {
		return false, false
	}
	if q := task.mm; q != nil {
		// Only the explicitly selected training or hunting point authorizes
		// ordinary auto-combat. A walking or dialogue goal has no such right.
		return false, q.encounter != nil && q.encounter == area && q.matches(e)
	}
	if f := task.fishPractice; f != nil {
		return false, area.Floor == 10001 && area.Index == 72 && w.petAt(e, e.pets.Battle) == f.pet && f.pet.Level < 25
	}
	if task.capture != nil {
		return e.party == nil && (area.Floor != task.capture.spot.floor || area.Index != task.capture.spot.area), false
	}
	if task.journey != nil {
		if step, ok := w.playerActivityStep(e, task.plan); ok && step.Blocked == "" && step.Target.Action == "encounter" &&
			step.Target.Floor == area.Floor && step.Target.Encounter == area.Index &&
			(activities.Point{e.x, e.y}) == step.Target.At {
			return false, true
		}
		return e.party == nil && !slices.Contains(w.Rules.NoEscapeFloors, e.floor), false
	}
	if task.training != nil {
		d := task.training.destination
		if d.campaign {
			atStop := area.Floor == d.floor && task.training.area != 0 && area.Index == task.training.area
			return !atStop, atStop
		}
		return e.party == nil && nativeRouteAvoidsWild(d.script, e.floor, area), !playerAssistTransport(d)
	}
	if task.meng != nil || task.start.ID == marjuApproachID {
		return true, false
	}
	if task.mine != nil {
		if e.floor == 10603 && e.x == 33 && e.y == 10 && area.Index == 239 && e.fight != nil && w.countItem(e, 2471) > 0 && w.countItem(e, 2471) < 5 {
			for _, f := range e.fight.b.F {
				if f != nil && f.Enemy() && f.Seed != nil && (f.Seed.EnemyID == 583 || f.Seed.EnemyID == 584) {
					return false, true
				}
			}
		}
		return true, false
	}
	if task.start.ID == cedarID {
		if e.floor == 200 && area.Index == 88 && e.fight != nil && w.countItem(e, 2468) < 14 {
			for _, f := range e.fight.b.F {
				if f != nil && f.Enemy() && f.Seed != nil && f.Seed.EnemyID == 563 {
					return false, true
				}
			}
		}
		return true, false
	}
	if task.gems != nil {
		hunt := task.gems.hunt(e, area)
		return !hunt, hunt
	}
	if task.rex != 0 {
		mine := task.rex == rexMining && area.Floor == 31803 && area.Index == 358 && !w.hasItem(e, 2534)
		return !mine, mine
	}
	if w.nativeActivityNeedsEncounter(e, task.plan, area) {
		return false, true
	}
	return e.party == nil && task.plan.EscapeWild, false
}

func (w *World) nativeActivityNeedsEncounter(e *entity, plan activities.Plan, area *data.EncountArea) bool {
	return area != nil && plan.NeedsEncounter(e.floor, area.Index,
		func(item int) bool { return w.hasItem(e, item) },
		func(item int) int { return w.countItem(e, item) },
		func(enemy int) int { return activeActivityPracticePetLevel(e, enemy) })
}

// AssistTraining also enables automatic fighting on the way when the
// player leaves auto-flee off. Only the armed destination is required.
func (task *playerAssistTask) travelEncounter(area *data.EncountArea, training bool) bool {
	if task == nil || task.state != "running" || area == nil {
		return false
	}
	if c := task.capture; c != nil {
		return area.Floor != c.spot.floor || area.Index != c.spot.area
	}
	if t := task.training; t != nil {
		return t.area == 0 || t.area != area.Index || t.destination.floor != area.Floor
	}
	return !training
}

// Leave the original route intact for checkpoint hashes and subsequent runs.
func assistWalkTarget(step activities.NativeRouteStep) activities.NativeRouteStep {
	if step.Action == activities.RouteWalk && step.Floor == 5106 && step.WalkOverride != (activities.Point{}) {
		step.At = step.WalkOverride
	}
	return step
}

// On a resident scenery walk, use an available MP-only supply before
// handing a paid trip back to the planner. The native recovery tick still
// has to cast and reach the configured threshold before the next step.
func (w *World) rechargeSceneryEscort(e *entity, task *playerAssistTask, policy fieldRecovery) bool {
	if !isResident(e) || e.aiActor.owner != nil || e.aiActor.entity != e || !w.aiActors.adaptiveTraining || e.busy() || e.window != nil || e.party != nil || e.char.HP <= 0 || e.inv == nil {
		return false
	}
	run := e.aiActor.resident.sharedAssist
	if run == nil || run.closed || run.entity != e || task == nil || run.task != task || e.assistTask != task || !fordScenery(run.id) || !policy.spirits || !policy.medicine || policy.spiritKey != "" || policy.mpKey != "" {
		return false
	}
	hp, mp := w.maxHPMP(e)
	if e.char.HP*100 >= hp*policy.resumeAt {
		return false
	}
	reserve := policy.mp * mp / 100
	spell, cost, _ := w.residentHealingSpirit(e, hp-e.char.HP, mp-reserve, false, false)
	if spell < 0 || cost+reserve <= e.char.MP {
		return false
	}
	slot := w.recoverySlotForChoice(e, false, false, mp-e.char.MP, "", true)
	if slot < 0 || residentReservesQuestItem(e, e.inv[slot].ID) {
		return false
	}
	before := e.char.MP
	w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
	return e.char.MP > before
}
