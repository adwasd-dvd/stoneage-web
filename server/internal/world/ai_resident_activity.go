package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const adultRiteHall = 10204
const adultRiteBagSlots = 15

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
	return plans
}()

func (w *World) startResidentActivityScript(e *entity, program *activities.Script, id string) bool {
	if w.residentActivityCoolingAfterDeath(e, program) {
		return false
	}
	for _, plan := range residentActivities {
		if plan.ID != id || e.eventDone(plan.Event) {
			continue
		}
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Blocked != "" || w.now().Before(e.aiActor.resident.nextPetQuest) {
			return false
		}
		r := e.aiActor.resident
		r.activityFloor = 0
		r.activityDetour = residentActivityDetour{}
		w.startResidentScript(e, program)
		r.script.escapeEncounters = plan.EscapeWild
		minutes := plan.RunMinutes
		if minutes <= 0 {
			minutes = min(20, max(5, plan.Reward.Minutes+5))
		}
		r.script.expires = w.now().Add(time.Duration(minutes) * time.Minute)
		w.stepResidentScript(e)
		return true
	}
	return false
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
		done := e.eventDone(plan.Event)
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

func (w *World) pursueResidentActivity(e *entity, id string) bool {
	r := e.aiActor.resident
	if r.returning || e.busy() || e.party != nil || w.now().Before(r.nextPetQuest) {
		return false
	}
	for _, p := range residentActivities {
		if id != "" && p.ID != id {
			continue
		}
		if w.residentActivityCoolingAfterDeath(e, w.aiActors.activityScripts[p.ID]) {
			continue
		}
		step, ok := w.residentActivityStep(e, p)
		if (!ok || step.Blocked != "") && w.stepResidentQuestTravel(e, p) {
			return true
		}
		if !ok {
			continue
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

func (w *World) residentActivityCoolingAfterDeath(e *entity, program *activities.Script) bool {
	if program == nil {
		return false
	}
	outcome := e.aiActor.resident.scriptExperience[program.ID]
	return outcome.Deaths > 0 && w.now().Before(outcome.Until)
}

func (w *World) residentActivityStep(e *entity, plan activities.Plan) (activities.Step, bool) {
	state := activities.State{
		Floor: e.floor, Level: e.char.Level, At: activities.Point{e.x, e.y},
		FreeBag: w.freeBagSlots(e), FreePets: e.pets.freeCount(), Items: w.exBagEntries(e, plan.Item),
		Started: e.eventNow(plan.Event), Complete: e.eventDone(plan.Event),
		EventActive: e.eventNow, EventFinished: e.eventDone,
		HasItem: func(item int) bool { return w.exBagEntries(e, item) > 0 },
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
		HasFeather: func(floor int) bool {
			_, item := w.residentScriptNamedItem(e, fmt.Sprintf("feather:%d", floor))
			return item != nil && !residentHasFreight(e)
		},
	}
	if len(w.aiActors.scriptTravel[e.floor]) != 0 {
		state.Approach = func(target int, routes []activities.Route) (activities.Route, bool) {
			return w.residentScriptApproach(e, target, routes)
		}
	}
	step, ok := plan.Next(state)
	if ok && step.Blocked == "" && plan.ID == "five-brothers" && (e.floor == 300 || e.floor == 5000) {
		// Apply the same preparation check when the resident is already on
		// Giiru and can start on foot, before it invests in the dungeon route.
		step.Blocked = w.residentQuestTrialBlock(e, plan)
	}
	if ok && step.Blocked == "" && step.Target.Floor == e.floor && step.Target.ApproachGuard != "" &&
		(len(step.Target.Checkpoints) == 0 || max(abs(e.x-step.Target.At[0]), abs(e.y-step.Target.At[1])) <= 24) {
		if npc := w.residentActivityNPC(step.Target); npc != nil {
			goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
			if !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) == 0 {
				if guard, found := w.residentReachableActivityGuard(e, step.Target.ApproachGuard); found {
					step.Task = "击败通往" + npc.name + "的守关怪"
					step.Target = guard
				} else if exit, found := w.residentActivityLocalExit(e, plan.Travel); found {
					step.Task = "循原路退出，前往" + npc.name + "所在洞区"
					step.Target = exit
				}
			}
		}
	}
	return step, ok
}

func (w *World) residentActivityLocalExit(e *entity, routes []activities.Route) (activities.Route, bool) {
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

func (w *World) residentReachableActivityGuard(e *entity, file string) (activities.Route, bool) {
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
		if item.ID == 1572 && item.count() == 1 {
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
			if !w.residentWalkable(e, x, y) {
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

func (w *World) executeResidentActivity(e *entity, plan activities.Plan, step activities.Step) bool {
	r := e.aiActor.resident
	route := step.Target
	x, y := route.At[0], route.At[1]
	label := step.Plan + " · " + step.Task
	e.aiActor.goal = label
	if route.Action == "record" {
		if !w.residentQuestRecordInVillage(e) || !w.returnHome(e) {
			w.residentActivityBlocked(e, step, "无法返回驻地记录点")
			return false
		}
		r.clinicVisited = false
		w.recordResidentTravel(e, "按原生规则返回记录点，继续"+plan.Title)
		return true
	}
	if route.Action == "feather" {
		name := fmt.Sprintf("feather:%d", route.To)
		_, item := w.residentScriptNamedItem(e, name)
		if item == nil || residentHasFreight(e) || !w.residentScriptUseItem(e, []string{name}) || e.floor != route.To {
			w.residentActivityBlocked(e, step, "无法使用原生羽毛到达下一站")
			return false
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
		if !ok || warp.ToFloor != route.To || warp.Free != "" {
			w.residentActivityBlocked(e, step, "原生入口不存在、落点改变或需要另行确认")
			return false
		}
		goal := w.residentActivityWaypoint(e, step)
		w.walkAIResident(e, goal)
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
						w.walkAIResident(e, fresh)
						return true
					}
				}
			}
			if goal.exitFloor != 0 && w.tryResidentAlternateEntrance(e, step) {
				e.aiActor.nextStep = e.aiActor.pacedStep
				return true
			}
			w.residentActivityBlocked(e, step, fmt.Sprintf("原生寻路无法走到路标 (%d,%d)", goal.x, goal.y))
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
	if !goal.reached(e.x, e.y) {
		if len(route.Checkpoints) > 0 {
			waypoint := w.residentActivityWaypoint(e, step)
			if waypoint.exitFloor == 0 && (waypoint.x != route.At[0] || waypoint.y != route.At[1]) {
				goal = waypoint
			}
		}
		w.walkAIResident(e, goal)
		if w.now().Before(e.aiActor.nextStep) && !e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
			w.residentActivityBlocked(e, step, "原生寻路无法走到 NPC 身边")
			return false
		}
		return true
	}
	var helpers []*entity
	if route.Action == "battle" {
		maxHP, _ := w.maxHPMP(e)
		if e.char.HP >= 0 && e.char.HP*5 < maxHP*3 {
			r.returning, r.clinicVisited = true, false
			w.recordAIProfile(e.aiActor, "补给", "守关战前耐久不足，先撤回治疗")
			return true
		}
		if w.prepareResidentGuardPets(e) {
			return true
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
	defer func() {
		e.residentNPC = nil
		e.window = nil
	}()
	e.window = nil
	floor, x, y := e.floor, e.x, e.y
	if route.Action == "gate" && route.Keyword != "" {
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
	if e.fight != nil && route.Action == "battle" && route.To > 0 && r.script != nil {
		r.script.expectedBattleArrival = route.To
	}
	next, ok := w.residentActivityStep(e, plan)
	if result.refused != "" || (e.fight == nil && e.floor == floor && e.x == x && e.y == y && ok && next.Task == step.Task) {
		w.residentActivityBlocked(e, step, result.describe("NPC 对话结束，任务仍在同一步"))
	}
	return true
}

func (w *World) residentActivityNPC(route activities.Route) *entity {
	for _, n := range w.floors[route.Floor] {
		if n.npc == nil || n.hidden() {
			continue
		}
		if route.Action == "battle" {
			if n.npc.Function == "NPCEnemy" && slices.Contains(n.npc.Args, "file:"+route.NPC) &&
				(route.At == (activities.Point{}) || abs(n.x-route.At[0]) <= 1 && abs(n.y-route.At[1]) <= 1) {
				return n
			}
			continue
		}
		if !route.Mobile && (n.x != route.At[0] || n.y != route.At[1]) {
			continue
		}
		switch route.Action {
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

func activityReply(step activities.Step, event int, win *npcWindow) int {
	route := step.Target
	switch {
	case route.Action == "battle" && win.seq == seqNpcEnemyStart:
		return win.buttons & BtnYes
	case route.Action == "gate" && win.seq == seqWarpMan && win.cost == -1:
		return win.buttons & BtnYes
	case route.Action == "exchange":
		switch win.seq {
		case seqExReqMain, seqExAccMain:
			if (step.DialogueEvent != 0 && win.questEvent != step.DialogueEvent) ||
				(step.DialogueEvent == 0 && step.Phase != "" && win.questEvent != event) ||
				(step.Phase == "accept" && win.seq != seqExReqMain) ||
				((step.Phase == "collect" || step.Phase == "submit") && win.seq != seqExAccMain) {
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
	exit := aiWaypoint{x: route.At[0], y: route.At[1], exitFloor: route.To}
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
	if r.activityFloor != e.floor || r.activityTask != step.Task || r.activityRouteAt != route.At {
		r.activityFloor, r.activityTask, r.activityRouteAt = e.floor, step.Task, route.At
		r.activityWaypoint = nearestResidentWaypoint(points, e.x, e.y)
	}
	if at := r.activityWaypoint; at < len(points)-1 && points[at].reached(e.x, e.y) {
		r.activityWaypoint++
	}
	return points[r.activityWaypoint]
}
