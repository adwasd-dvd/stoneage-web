package world

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"sa/server/internal/proto"
)

func (w *World) assistFloorName(floor int) string {
	if f := w.game.Floors[floor]; f != nil && f.Name != "" {
		return f.Name
	}
	return fmt.Sprintf("地图 %d", floor)
}

func learnedJourneyKey(line int) string {
	return fmt.Sprintf("assist-learned-journeys:v1:%d", line)
}

// LoadAssistJourneys restores the public catalogue before the world starts.
func (w *World) LoadAssistJourneys(line int) {
	w.learnedJourneys = w.readAssistRouteBook(learnedJourneyKey(line), "journey-")
	for id, route := range w.learnedJourneys {
		if route.Practice != nil {
			if route.Activity != nil || route.Guard || route.MobileContact != nil || len(route.Workflow) != 0 || len(route.Approach) != 0 || len(route.OtherApproaches) != 0 ||
				route.Observations <= 0 || route.Source != route.Practice.source() ||
				!w.validLearnedPracticeTrace(*route.Practice, route.Trace) || id != route.stableID() {
				delete(w.learnedJourneys, id)
			}
			continue
		}
		if len(route.Workflow) != 0 {
			if route.Activity != nil || route.Guard || route.MobileContact != nil || len(route.Trace) != 0 || !w.validLearnedWorkflow(route.Workflow) || id != route.stableID() ||
				route.Observations <= 0 || route.Source != workflowSource(route.Workflow) {
				delete(w.learnedJourneys, id)
				continue
			}
			w.restoreWorkflowApproaches(&route)
			w.learnedJourneys[id] = route
			continue
		}
		action := route.Activity
		if route.Source == jiajiaCavernApproachSource && !validJiajiaCavernApproach(route.Trace) {
			delete(w.learnedJourneys, id)
			continue
		}
		if len(route.Approach) != 0 || len(route.OtherApproaches) != 0 || (route.Guard || route.MobileContact != nil) && action == nil || !w.validAssistJourney(route.Trace) || id != route.stableID() ||
			action != nil && (route.Source != learnedActionSource(*action, route.Guard) || route.Observations <= 0 ||
				!w.validLearnedAssistActivity(route.Trace, *action, route.Guard, route.MobileContact)) {
			delete(w.learnedJourneys, id)
		}
	}
}

func assistJourneyID(trace []assistRouteMove) string {
	key := sha256.Sum256([]byte(fmt.Sprintf("%v:%v", trace[0].From, trace[len(trace)-1].To)))
	return fmt.Sprintf("journey-%x", key[:8])
}

func (route learnedAssistRoute) stableID() string {
	if route.Source == jiajiaCavernApproachSource {
		key := sha256.Sum256([]byte(route.Source))
		return fmt.Sprintf("journey-%x", key[:8])
	}
	if route.Practice != nil {
		key := sha256.Sum256([]byte(fmt.Sprintf("practice:%v:%v", route.Trace[0].From, *route.Practice)))
		return fmt.Sprintf("journey-%x", key[:8])
	}
	if len(route.Workflow) != 0 {
		actions := make([]learnedAssistActivity, 0, len(route.Workflow))
		var guards, gates []string
		for i, leg := range route.Workflow {
			actions = append(actions, leg.Action)
			if leg.GuardArrival != nil {
				guards = append(guards, fmt.Sprintf("%d:%v", i, *leg.GuardArrival))
			}
			if leg.GateArrival != nil {
				gates = append(gates, fmt.Sprintf("%d:%v", i, *leg.GateArrival))
			}
		}
		identity := fmt.Sprintf("workflow:%v:%v", route.Workflow[0].start(), actions)
		if len(guards) > 0 {
			identity += fmt.Sprintf(":guards:%v", guards)
		}
		if len(gates) > 0 {
			identity += fmt.Sprintf(":gates:%v", gates)
		}
		key := sha256.Sum256([]byte(identity))
		return fmt.Sprintf("journey-%x", key[:8])
	}
	if route.Activity == nil {
		return assistJourneyID(route.Trace)
	}
	start := route.Trace[0].From
	if route.Guard {
		key := sha256.Sum256([]byte(fmt.Sprintf("guard:%v:%v", start, *route.Activity)))
		return fmt.Sprintf("journey-%x", key[:8])
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("%v:%v", start, *route.Activity)))
	return fmt.Sprintf("journey-%x", key[:8])
}

func (w *World) validAssistJourney(trace []assistRouteMove) bool {
	return w.validAssistTrace(trace, 4, assistTraceLimit)
}

func (w *World) validAssistTrace(trace []assistRouteMove, minimum, maximum int) bool {
	if len(trace) < minimum || len(trace) > maximum {
		return false
	}
	prev := trace[0].From
	seen := map[assistRoutePoint]bool{prev: true}
	for _, move := range trace {
		if _, valid := w.assistMoveDirection(move); !valid || move.From != prev || seen[move.To] {
			return false
		}
		seen[move.To] = true
		prev = move.To
	}
	return true
}

// The catalogue uses whole, continuous runs. Its saved trace is independent of
// the resident fragment cache, whose entries may be replaced or evicted.
func (w *World) publishAssistJourney(e *entity, source string, trace []assistRouteMove) bool {
	return w.publishAssistJourneyWithAction(e, source, trace, nil, false, nil)
}

func (w *World) publishAssistJourneyWithAction(e *entity, source string, trace []assistRouteMove, action *learnedAssistActivity,
	guard bool, observedNPC *assistRoutePoint) bool {
	if !w.validAssistJourney(trace) || action != nil && !w.validLearnedAssistActivity(trace, *action, guard, observedNPC) {
		return false
	}
	start, end := trace[0].From, trace[len(trace)-1].To
	title := fmt.Sprintf("%s (%d,%d) → %s (%d,%d)", w.assistFloorName(start.Floor), start.X, start.Y,
		w.assistFloorName(end.Floor), end.X, end.Y)
	if action != nil {
		title = action.Task + fmt.Sprintf(" · (%d,%d) 出发", start.X, start.Y)
	}
	w.storeAssistJourney(e, learnedAssistRoute{Source: source, Title: title, Trace: slices.Clone(trace), Activity: action, Guard: guard,
		MobileContact: observedNPC})
	return true
}

func (route learnedAssistRoute) retentionPriority() int {
	switch {
	case len(route.Workflow) != 0:
		return 2
	case route.Activity != nil || route.Practice != nil || route.Source == jiajiaCavernApproachSource:
		return 1
	default:
		return 0
	}
}

func (w *World) storeAssistJourney(e *entity, candidate learnedAssistRoute) {
	id := candidate.stableID()
	if w.learnedJourneys == nil {
		w.learnedJourneys = make(map[string]learnedAssistRoute)
	}
	route, existing := w.learnedJourneys[id]
	if !existing && len(w.learnedJourneys) >= learnedAssistRouteLimit {
		// Routine walks are observed much more often than native quest
		// completions. Keep the rare workflows available for replay.
		var evict learnedAssistRoute
		evictPriority := candidate.retentionPriority()
		for _, saved := range w.learnedJourneys {
			priority := saved.retentionPriority()
			if priority > evictPriority {
				continue
			}
			if evict.ID == "" || priority < evictPriority || saved.LastObserved < evict.LastObserved ||
				saved.LastObserved == evict.LastObserved && saved.ID < evict.ID {
				evict, evictPriority = saved, priority
			}
		}
		if evict.ID == "" {
			return
		}
		delete(w.learnedJourneys, evict.ID)
	}
	if existing && len(route.Workflow) != 0 {
		hadApproach := len(route.Approach) != 0
		added := route.keepWorkflowApproach(candidate.Approach)
		if !hadApproach && added {
			route.Title = candidate.Title
		}
		if added {
			w.recordAIProfile(e.aiActor, "共用路线", "新增可重放的任务入口 · "+candidate.Title)
		}
		if candidate.workflowSteps() < route.workflowSteps() {
			w.recordAIProfile(e.aiActor, "共用路线", fmt.Sprintf("任务步骤从 %d 步缩短到 %d 步 · %s", route.workflowSteps(), candidate.workflowSteps(), route.Title))
			route.Workflow = candidate.Workflow
		}
	} else if !existing || candidate.walkSteps() < route.walkSteps() {
		switch {
		case existing:
			w.recordAIProfile(e.aiActor, "共用路线", fmt.Sprintf("路线从 %d 步缩短到 %d 步 · %s", route.walkSteps(), candidate.walkSteps(), candidate.Title))
		case candidate.Practice != nil:
			w.recordAIProfile(e.aiActor, "共用路线", "原生练宠达标后记录路线 · "+candidate.Title)
		default:
			w.recordAIProfile(e.aiActor, "共用路线", "发布已走通的路线 · "+candidate.Title)
		}
		candidate.ID, candidate.Observations = id, route.Observations
		route = candidate
	}
	route.Observations++
	route.LastObserved = w.now().Unix()
	w.learnedJourneys[id] = route
	w.saveAssistRouteBook(learnedJourneyKey(w.aiActors.line), w.learnedJourneys)
}

func (route learnedAssistRoute) playerPosition(e *entity) int {
	return assistTracePosition(e, route.Trace)
}

func assistTracePosition(e *entity, trace []assistRouteMove) int {
	at := assistRoutePoint{e.floor, e.x, e.y}
	if at == trace[len(trace)-1].To {
		return len(trace)
	}
	return slices.IndexFunc(trace, func(move assistRouteMove) bool { return move.From == at })
}

// Rejoin the witnessed start on foot, without taking any map entrance.
func (w *World) learnedJoinDirection(e *entity, start assistRoutePoint) int {
	const maxSteps = 8
	if e.floor != start.Floor || max(abs(e.x-start.X), abs(e.y-start.Y)) > maxSteps {
		return -1
	}
	if path := w.findAIResidentPath(e, e.x, e.y, aiWaypoint{x: start.X, y: start.Y}, maxSteps, true); len(path) != 0 {
		return path[0]
	}
	return -1
}

func (w *World) canJoinLearnedJourney(e *entity, route learnedAssistRoute) bool {
	return route.playerPosition(e) >= 0 || w.learnedJoinDirection(e, route.Trace[0].From) >= 0
}

func (w *World) stepPlayerLearnedJoin(e *entity, task *playerAssistTask, start assistRoutePoint) {
	dir := w.learnedJoinDirection(e, start)
	if dir < 0 {
		w.pausePlayerAssistTask(e, "暂时走不到居民路线起点，可手动到达后继续")
		return
	}
	from := assistRoutePoint{e.floor, e.x, e.y}
	next := assistRoutePoint{e.floor, e.x + MOVE[dir][0], e.y + MOVE[dir][1]}
	w.stepPlayerLearnedMove(e, task, assistRouteMove{From: from, Through: next, To: next}, "步行接入居民路线", next != start, false)
}

func (w *World) playerJourneyEntry(e *entity, route learnedAssistRoute) proto.AssistScript {
	if len(route.Workflow) != 0 {
		return w.playerLearnedWorkflowEntry(e, route)
	}
	trace := route.Trace
	first, last := trace[0].From, trace[len(trace)-1].To
	entry := proto.AssistScript{
		ID: route.ID, Title: route.Title, Category: "居民路线", Native: true,
		Purpose: "沿居民已走通的路线前往终点，可从沿途原坐标继续",
		Steps:   []string{fmt.Sprintf("从 %s (%d,%d) 出发", w.assistFloorName(first.Floor), first.X, first.Y)},
	}
	if e.party != nil {
		entry.Reason = "请单独行动"
	} else if route.MobileContact != nil && e.floor != route.MobileContact.Floor {
		entry.Reason = "请先到任务 NPC 所在地图"
	} else if at := route.playerPosition(e); at < 0 && route.MobileContact == nil && w.learnedJoinDirection(e, first) < 0 {
		entry.Reason = "请先走到路线附近的可达位置"
	} else if at == len(trace) && route.Activity == nil {
		entry.Reason = "角色已到达终点"
	}
	for _, move := range trace {
		if _, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); portal {
			entry.Steps = append(entry.Steps, fmt.Sprintf("经过 (%d,%d) 的入口抵达 %s (%d,%d)",
				move.Through.X, move.Through.Y, w.assistFloorName(move.To.Floor), move.To.X, move.To.Y))
		}
	}
	if route.Source == dannaApproachAssistSource {
		entry.Purpose = "沿已验证的公共村门步行到达那村"
		if entry.Reason == "" {
			door := trace[len(trace)-1].Through
			warp, ok := w.game.WarpAt(door.Floor, door.X, door.Y)
			if !ok || warp.Free != "" || last.Floor != dannaVillageFloor ||
				warp.ToFloor != last.Floor || warp.ToX != last.X || warp.ToY != last.Y {
				entry.Reason = "暂时无法通过达那村门"
			}
		}
	}
	if route.Source == namidaReturnAssistSource || route.Source == jiajiaCavernApproachSource {
		if route.Source == jiajiaCavernApproachSource {
			entry.Purpose = "从加加村沿原生村门接上海底洞窟返程线，到公共道路汇合点后停止"
		} else {
			entry.Purpose = "沿已走通的公共道路进入海底洞窟，后续关卡仍需原生通行证"
		}
		if entry.Reason == "" && w.residentNamidaReturnGate(e) == nil {
			entry.Reason = "请先准备海底洞窟返程通行证"
		}
	}
	if action := route.Activity; action != nil {
		entry.Category = "居民任务路线"
		entry.Purpose = "沿居民走过的路线，完成这个原生任务步骤后停止"
		if route.MobileContact != nil {
			entry.Purpose = "按原生任务进度寻找 NPC 当前所在位置，完成此步骤后停止"
		}
		if isFiveBrothersRewardLeg(*action) {
			entry.Steps = append(entry.Steps, "选择五兄弟任务奖励")
		} else {
			entry.Steps = append(entry.Steps, action.Task)
		}
		if entry.Reason == "" {
			_, _, entry.Reason = w.playerLearnedActivityStep(e, *action, route.Guard)
		}
	} else {
		entry.Steps = append(entry.Steps, fmt.Sprintf("到达 %s (%d,%d) 后停止", w.assistFloorName(last.Floor), last.X, last.Y))
	}
	return entry
}

func (w *World) stepPlayerJourney(e *entity, task *playerAssistTask) {
	route := task.journey
	if len(route.Workflow) != 0 {
		w.stepPlayerLearnedWorkflow(e, task)
		return
	}
	at := route.playerPosition(e)
	if e.party != nil {
		w.pausePlayerAssistTask(e, "请单独行动后继续")
		return
	}
	if action := route.Activity; action != nil {
		if isFiveBrothersRewardLeg(*action) && e.eventDone(31) {
			w.finishPlayerAssistTask(e, "done", "原生任务步骤已完成")
			return
		}
		plan, step, reason := w.playerLearnedActivityStep(e, *action, route.Guard)
		if reason != "" {
			w.pausePlayerAssistTask(e, reason)
			return
		}
		if step.Target.Action == fiveBrothersRewardAction {
			task.plan = plan
			w.stepPlayerNativeActivity(e, task, step)
			return
		}
		if route.MobileContact != nil && w.stepPlayerLearnedMobile(e, task, plan, step, *route.MobileContact, at >= 0, false) {
			return
		}
		if at == len(route.Trace) {
			if route.Guard {
				w.startPlayerLearnedGuard(e, task, plan, step, nil)
			} else if w.answerPlayerLearnedActivity(e, task, plan, step) {
				w.finishPlayerAssistTask(e, "done", "原生任务步骤已完成")
			}
			return
		}
	}
	if at == len(route.Trace) {
		w.finishPlayerAssistTask(e, "done", "已到达居民路线终点")
		return
	}
	if at < 0 {
		w.stepPlayerLearnedJoin(e, task, route.Trace[0].From)
		return
	}
	w.stepPlayerLearnedTrace(e, task, route.Trace[at:], fmt.Sprintf("前往终点 · %d / %d 步", at, len(route.Trace)))
}

// Replay an already validated trace segment, then let the actor tick
// arbitrate the next segment or interaction.
func (w *World) stepPlayerLearnedTrace(e *entity, task *playerAssistTask, trace []assistRouteMove, detail string) {
	move := trace[0]
	if move.From != (assistRoutePoint{e.floor, e.x, e.y}) {
		return
	}
	if humanAssistWalk(e, task) {
		if at := e.lastStep.Add(w.assistWalkGap()); w.now().Before(at) {
			w.queueAssistWalk(e, task, at, func() { w.stepPlayerLearnedTrace(e, task, trace, detail) })
			return
		}
	}
	w.stepPlayerLearnedMove(e, task, move, detail, len(trace) > 1, !w.assistTimedExitAhead(trace))
	_, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y)
	if len(trace) > 1 && !portal && e.fight == nil && move.To == (assistRoutePoint{e.floor, e.x, e.y}) {
		w.queueAssistWalk(e, task, e.lastStep.Add(w.assistWalkGap()), func() {
			next := trace[1].Through
			_, portal := w.game.WarpAt(next.Floor, next.X, next.Y)
			if portal || w.aiWalkTile(next.Floor, next.X, next.Y, len(trace) > 2, false) {
				w.stepPlayerLearnedTrace(e, task, trace[1:], detail)
			}
		})
	}
}

// assistTimedExitAhead looks no further than the first warp of the trace.
// What lies behind it is checked again after the map change.
func (w *World) assistTimedExitAhead(trace []assistRouteMove) bool {
	for _, move := range trace {
		if _, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y); portal {
			return w.assistTimedExit(move.Through.Floor, move.Through.X, move.Through.Y)
		}
	}
	return false
}

// wait allows a short pause for a player on the next tile. It stays a path
// problem, so script help is offered during the wait and after it times out.
func (w *World) stepPlayerLearnedMove(e *entity, task *playerAssistTask, move assistRouteMove, detail string, transit, wait bool) {
	dir, valid := w.assistMoveDirection(move)
	if !valid {
		w.pausePlayerAssistTask(e, "原生地图或入口已变更，请等待路线重新验证")
		return
	}
	warp, portal := w.game.WarpAt(move.Through.Floor, move.Through.X, move.Through.Y)
	if reason := w.warpClosedReason(warp); portal && reason != "" {
		w.pausePlayerAssistTaskFor(e, assistReasonUser, reason+"，开放后可继续")
		return
	}
	if !portal && !w.aiWalkTile(e.floor, move.Through.X, move.Through.Y, transit, false) {
		goal := aiWaypoint{x: move.Through.X, y: move.Through.Y}
		if occupied, eligible := w.assistWalkOccupancy(e, goal); wait && humanAssistWalk(e, task) && occupied && eligible {
			w.pauseForAssistTile(e, task, assistReasonPath, fmt.Sprintf("目标格 (%d,%d) 有人", goal.x, goal.y), goal, false)
			return
		}
		w.pausePlayerAssist(e, assistPause{kind: assistReasonPath, reason: "前方暂时走不过去，障碍移开后可继续"})
		return
	}
	task.sendStatus(e, "running", detail, false)
	w.movePlayer(e, e.x, e.y, dir)
	landed := assistRoutePoint{e.floor, e.x, e.y}
	if !portal && landed == move.To {
		e.client.Send(&proto.ObjMove{ID: e.id, X: e.x, Y: e.y, Dir: e.dir})
	}
	if landed != move.From && landed != move.To {
		w.pausePlayerAssistTask(e, "实际落点与居民路线不一致，已暂停")
	}
}
