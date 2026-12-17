package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	dreamTripID    = playerQuestPrefix + "dream-trip"
	dreamTitle     = "梦幻洞窟"
	dreamElderWalk = "s2-a92af8604141-walk874"
	dreamNightWalk = "s2-a92af8604141-night874"
	dreamNightMaze = "s2-a92af8604141-maze874"
	dreamDayMaze   = "s2-dde9cbd97260-day874"
)

type dreamTrip struct {
	retreat          aiWaypoint
	event, index     int
	hasLight, passed bool
	road             string
	guard            *entity
}

func (w *World) dreamCheckpoint(e *entity, event int) string {
	return fmt.Sprintf("dream:%d/%t/%d", event, e.eventNow(event), w.countItem(e, 2603))
}
func (w *World) dreamCatalog(e *entity) proto.AssistScript {
	a, event := w.dreamTripEntry(e)
	if event >= 32 && event <= 34 {
		w.addAssistProduct(&a, 2638-event)
	}
	return a
}
func (w *World) dreamTripEntry(e *entity) (proto.AssistScript, int) {
	a := proto.AssistScript{ID: dreamTripID, Title: dreamTitle, Native: true, Folder: "版本任务 › 1.82", Category: "任务", Purpose: "成人单人从福村步行，自动向老人领光、按时段进洞、挑战卡卡金宝、交付一件先见之光。本次只送一趟，不买羽毛。先见之光登出后消失，放弃重接可能扣 1 点魅力。", Steps: []string{"向村中的老人领光", "昼夜迷宫", "挑战守卫并交光"}}
	fail := func(reason string) (proto.AssistScript, int) { a.Reason = reason; return a, 0 }
	if e.party != nil || !e.eventDone(4) {
		return fail("请先完成成人礼并单人出发")
	}
	ev := 32
	for ev <= 34 && e.eventDone(ev) {
		ev++
	}
	if ev > 34 {
		return fail("前三次已完成，后续委托请自行与老人对话")
	}
	for i := 32; i <= 34; i++ {
		if i > ev && e.eventDone(i) || i != ev && e.eventNow(i) {
			return fail("请核对前三次送信顺序")
		}
	}
	count := w.countItem(e, 2603)
	if count > 1 || count == 1 && !e.eventNow(ev) {
		return fail("请核对委托和先见之光，只能交一件")
	}
	// exItemRoom accounts for handing over the light before adding a gift.
	if count == 0 && w.freeBagSlots(e) == 0 {
		return fail("请留一个背包空位领取先见之光")
	}
	switch e.floor {
	case 5000, 31301, 40, 6000:
	case 400, 41, 42:
		if count != 1 && !e.eventNow(ev) {
			return fail("请先回村中的老人处领取先见之光")
		}
	default:
		return fail("请从福村或老人处出发")
	}
	for _, key := range []string{dreamElderWalk, dreamNightWalk, dreamNightMaze, dreamDayMaze} {
		if d := w.importedAssistRoutes[key]; d.script == nil || len(d.script.Steps) == 0 {
			return fail("请核对梦幻洞窟昼夜路线")
		}
	}
	a.MaterialIDs = []int{2603}
	a.Materials = []string{fmt.Sprintf("第%d次送信的先见之光", ev-31)}
	return a, ev
}
func (w *World) residentDreamTrip(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	if !w.residentIslandQuestAvailable(e) {
		return none, 0
	}
	r := e.aiActor.resident
	active := w.carryingDreamLight(e) || e.aiActor.goal == "辅助 · "+dreamTitle
	if !active && e.floor != 5000 && e.floor != 6000 || r.lastScript == dreamTripID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: dreamTripID}) {
		return none, 0
	}
	if !w.hasItem(e, 2603) && (e.eventNow(32) || e.eventNow(33) || e.eventNow(34)) {
		return none, 0
	}
	a, _ := w.dreamTripEntry(e)
	if a.Reason != "" {
		return none, 0
	}
	if !w.dreamPastGuard(e) {
		if w.belowEncounterHP(e, 65) || !w.residentHuntReady(e, 1) {
			return none, 0
		}
		f := 41
		if e.floor == 42 || e.floor != 41 && w.dreamGateOpen(dreamNightMaze) {
			f = 42
		}
		n := w.mineNPC(&entity{floor: f}, 33, 41, dreamGuardDigest)
		if !dreamGuard(n) || w.dreamGuardRisk(e, n) != "" {
			return none, 0
		}
	}
	if active {
		return a, 6
	}
	return a, 4.25
}

const dreamGuardDigest = "d6afa57cc3595068e03a551a830b713e99ca3b902c2ff94a513f2ec0da54e29a"

// Several maze rooms also have y <= 39. Require a walkable path on
// the sage's side without using any portal, even after a reconnect.
func (w *World) dreamPastGuard(e *entity) bool {
	if e.floor != 41 || e.y > 39 {
		return false
	}
	goal := aiWaypoint{x: 34, y: 25, radius: 1}
	return goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 45)) > 0
}
func (w *World) stepDreamTrip(e *entity, t *playerAssistTask) {
	m := t.dream
	stop := func(s string) { w.finishPlayerAssistTask(e, "stopped", s) }
	a, event := w.dreamTripEntry(e)
	if event != m.event || a.Reason != "" || m.hasLight != w.hasItem(e, 2603) {
		stop("请重新核对梦幻洞窟委托和先见之光")
		return
	}
	if w.tickGuardRecovery(e, t) {
		return
	}
	if p, s := e.fieldRecoveryPolicy(); s.paused {
		w.pausePlayerAssistUntil(e, s.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: p.resumeAt})
		return
	}
	if !m.hasLight && (e.floor == 41 || e.floor == 42 || e.floor == 400) {
		w.dreamRetreat(e, t)
		return
	}
	switch e.floor {
	case 5000, 31301, 40:
		w.dreamWalk(e, t, dreamElderWalk)
		return
	case 6000:
		if !m.hasLight {
			w.dreamTalk(e, t, "dream-light", "fe821f71c21a6f90bfddcea8eda290222cb7b80a0a9e7c614c6b53b85596102f")
			return
		}
		fallthrough
	case 400:
		switch {
		case w.dreamGateOpen(dreamNightMaze):
			if e.floor == 6000 {
				w.dreamWalk(e, t, dreamNightWalk)
			} else {
				w.dreamWalk(e, t, dreamNightMaze)
			}
		case w.dreamGateOpen(dreamDayMaze):
			w.dreamWalk(e, t, dreamDayMaze)
		default:
			w.pauseAssistForWarpTime(e, "梦幻洞口未开放")
		}
		return
	}
	if m.passed || w.dreamPastGuard(e) {
		if e.floor != 41 || e.y > 39 {
			stop("请确认已到达仙人一侧")
			return
		}
		m.passed = true
		w.dreamTalk(e, t, fmt.Sprintf("dream-deliver-%d", event-31), "913fa84c1654417392d69b0d986a5e609abd9e27492c7120919817063e3e9c51")
		return
	}
	if e.x == 33 && e.y == 42 {
		w.dreamTalk(e, t, fmt.Sprintf("dream-deliver-%d", event-31), dreamGuardDigest)
		return
	}
	if e.floor == 42 {
		w.dreamWalk(e, t, dreamNightMaze)
	} else {
		w.dreamWalk(e, t, dreamDayMaze)
	}
}

func (w *World) dreamWalk(e *entity, t *playerAssistTask, id string) {
	d := w.importedAssistRoutes[id]
	m := t.dream
	if m.road != id {
		m.road = id
		m.index = -1
	}
	s, i, ok := w.nativeTrainingRouteStep(e, d, m.index)
	if !ok || s.Floor != e.floor || s.Action != activities.RouteWalk && s.Action != activities.RouteWarp {
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "请回到梦幻洞窟路线")
		return
	}
	m.index = i
	if s.Floor == 400 && s.At == (activities.Point{97, 120}) && s.To == 41 {
		if part := lsSection(w.saHour()); part == 2 || part == 3 {
			s.At[1] = 119
		}
	}
	goal := nativeRouteWaypoint(s)
	r := activities.Route{Floor: s.Floor, Action: "walk", At: s.At, To: s.To}
	t.sendStatus(e, "running", d.name, false)
	if s.Action == activities.RouteWalk {
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, t, r, goal)
		}
		if goal.reached(e.x, e.y) && i < len(d.script.Steps) {
			m.index++
		}
		return
	}
	g, ok := w.game.WarpAt(e.floor, goal.x, goal.y)
	if !ok || g.ToFloor != s.To || g.Free != "" || s.Floor == 400 && (g.ToX != 11 || g.ToY != 8) {
		w.finishPlayerAssistTask(e, "stopped", "入口已变更，请核对路线")
		return
	}
	w.walkPlayerAssistRouteStep(e, t, r, goal, func() {
		if e.floor == s.To && e.x == g.ToX && e.y == g.ToY {
			m.index = i + 1
		}
	})
}

func (w *World) dreamTalk(e *entity, t *playerAssistTask, id, digest string) {
	m := t.dream
	stop := func(s string) { w.finishPlayerAssistTask(e, "stopped", s) }
	plan, found := playerAssistPlan(playerQuestPrefix + id)
	step, ok := w.nativeActivityStep(e, plan)
	r := step.Target
	if !found || !ok || r.Floor != e.floor {
		stop("请核对送信进度")
		return
	}
	n := w.mineNPC(e, r.At[0], r.At[1], digest)
	if n == nil || n.hidden() {
		stop("梦幻洞窟任务人物暂不可用")
		return
	}
	t.sendStatus(e, "running", plan.Title, false)
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	if id == "dream-light" && e.eventNow(m.event) {
		w.pausePlayerAssistTaskFor(e, assistReasonUser, "先见之光已消失。放弃旧委托可能扣 1 点魅力，请自行和老人决定。若已放弃，点继续重新领取。")
		return
	}
	if r.Action == "battle" {
		if !dreamGuard(n) {
			stop("守卫配置不符，请核对后重试")
			return
		}
		if w.npcEnemyBusy(n) {
			w.waitForAssistGuard(e, n)
			return
		}
		if isResident(e) {
			if why := w.dreamGuardRisk(e, n); why != "" {
				stop(why)
				return
			}
		}
		if w.belowEncounterHP(e, 65) {
			w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 65), "请先恢复体力", assistResumeCondition{encounterHP: 65})
			return
		}
		m.guard = n
	} else {
		_, _, event, _, selected := w.exSelect(e, n, 0)
		if r.Action != "exchange" || !selected || event != m.event || step.DialogueEvent != event {
			stop("当前对话不属于本次送信")
			return
		}
	}
	reward := 2638 - m.event
	before := w.countItem(e, reward)
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	switch {
	case r.Action == "battle":
		if e.fight == nil || e.fight.room.npc != n {
			m.guard = nil
			stop("未能挑战卡卡金宝")
		}
	case id == "dream-light":
		if !e.eventNow(m.event) || w.countItem(e, 2603) != 1 {
			stop("未领到先见之光")
			return
		}
		m.hasLight = true
		m.passed = false
	case e.eventDone(m.event) && !w.hasItem(e, 2603) && w.countItem(e, reward) == before+1:
		w.finishPlayerAssistTask(e, "done", "已向仙人交付先见之光并领取谢礼")
	default:
		stop("请核对仙人的谢礼")
	}
}

// The light disappears on logout. Follow public, untimed portals to
// the elder. Searching the destination of a door never moves the actor.
func (w *World) dreamReturnDoor(e *entity) aiWaypoint {
	if e.floor == 400 {
		for _, p := range []activities.Point{{33, 98}, {34, 98}, {79, 79}, {79, 78}, {79, 80}} {
			goal := aiWaypoint{x: p[0], y: p[1], exitFloor: 6000}
			g, ok := w.game.WarpAt(400, goal.x, goal.y)
			if ok && g.ToFloor == 6000 && g.Free == "" && g.Period == "" && (goal.reached(e.x, e.y) || len(w.findAIResidentPath(e, e.x, e.y, goal, 150, false)) > 0) {
				return goal
			}
		}
		return aiWaypoint{}
	}
	type node struct {
		x, y  int
		first aiWaypoint
	}
	queue := []node{{x: e.x, y: e.y}}
	seen := map[[2]int]bool{{e.x, e.y}: true}
	var exits [][2]int
	for xy, g := range w.game.Warps[e.floor] {
		if g.Free == "" && g.Period == "" && (g.ToFloor == e.floor || g.ToFloor == 400) {
			exits = append(exits, xy)
		}
	}
	slices.SortFunc(exits, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return a[1] - b[1]
	})
	for len(queue) > 0 {
		here := queue[0]
		queue = queue[1:]
		for _, xy := range exits {
			g := w.game.Warps[e.floor][xy]
			if max(abs(here.x-xy[0]), abs(here.y-xy[1])) > 24 {
				continue
			}
			dst := [2]int{g.ToX, g.ToY}
			if g.ToFloor == e.floor && seen[dst] {
				continue
			}
			door := aiWaypoint{x: xy[0], y: xy[1], exitFloor: g.ToFloor}
			if !door.reached(here.x, here.y) && len(w.findAIResidentPath(e, here.x, here.y, door, 30, false)) == 0 {
				continue
			}
			first := here.first
			if first.exitFloor == 0 {
				first = door
			}
			if g.ToFloor == 400 {
				return first
			}
			seen[dst] = true
			queue = append(queue, node{g.ToX, g.ToY, first})
		}
	}
	return aiWaypoint{}
}
func (w *World) dreamRetreat(e *entity, t *playerAssistTask) {
	m := t.dream
	if m.retreat.exitFloor == 0 {
		m.retreat = w.dreamReturnDoor(e)
	}
	goal := m.retreat
	if goal.exitFloor == 0 {
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "先见之光已消失，请回到老人处")
		return
	}
	t.sendStatus(e, "running", "先见之光已消失，步行回村找老人", false)
	r := activities.Route{Floor: e.floor, Action: "walk", At: activities.Point{goal.x, goal.y}, To: goal.exitFloor}
	w.walkPlayerAssistRouteStep(e, t, r, goal, func() { m.retreat = aiWaypoint{} })
}
