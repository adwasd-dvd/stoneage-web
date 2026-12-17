package world

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const goayaMailID = playerQuestPrefix + "goaya-mail"

type mailPhase int

const (
	mailStart mailPhase = iota + 1
	mailFlower
	mailDeliver
	mailReply
	mailReturn
)

// Reviewed event07n.create and event07_1..3. Delivery and reply are separate conversations.
type mailStop struct {
	floor, x, y  int
	file, digest string
}

var mailMerchant = mailStop{4000, 71, 97, "jaruga/event/event06_2", "74fef3b9d3e155296c86803c1794c0d4bb91001abd9b058823a4603d19c34ce3"}

var mailStops = [...]mailStop{
	{20401, 14, 10, "jaruga/event/event07_1", "737985d9a2c443dd19e570f440597201d7786774549b347c8ba2486c4c5f947b"},
	{20404, 44, 13, "jaruga/event/event07_3", "18dfa61766544a70998bbe897a3eee1fc55362235b58b93274a3786d56d6cae9"},
	{20406, 36, 34, "jaruga/event/event07_2", "8f69ed76f6b2fdb6486225d24608f3898a64630280bd2cb0b7627b7af530f6d0"},
}

func (w *World) mailNPC(i int) *entity {
	return w.mailContact(mailStops[i])
}

func (w *World) mailContact(s mailStop) *entity {
	var found *entity
	for _, n := range w.floors[s.floor] {
		if n.npc == nil || n.hidden() || n.x != s.x || n.y != s.y || !slices.Contains(n.npc.Args, "file:"+s.file) {
			continue
		}
		if found != nil || n.npc.Function != "ExChangeMan" || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != s.digest {
			return nil
		}
		found = n
	}
	return found
}

// Each pair is the two ends of one bidirectional staircase, starting on 1F.
var mailStairs = [...][2][2]int{
	{{42, 10}, {42, 10}}, {{12, 7}, {14, 5}}, {{46, 31}, {6, 35}}, {{20, 7}, {12, 29}}, {{38, 9}, {23, 34}},
}

func (w *World) mailReady() bool {
	for i := range mailStops {
		if w.mailNPC(i) == nil {
			return false
		}
	}
	for i, pair := range mailStairs {
		for j, at := range pair {
			wp := w.game.Warps[20401+i+j][at]
			if wp.ToFloor != 20402+i-j || [2]int{wp.ToX, wp.ToY} != pair[1-j] || wp.Free != "" || wp.Period != "" {
				return false
			}
		}
	}
	return true
}

// Reuse the approach only. The pet quest's level, pet slot and hand-in
// are not prerequisites for delivering mail.
func (w *World) mailApproach(e *entity) (activities.Route, bool) {
	plan, ok := playerAssistPlan("quest:goaya")
	if !ok || len(plan.Stage) == 0 || plan.Stage[0].Phase != "accept" {
		return activities.Route{}, false
	}
	routes := plan.Stage[0].Travel
	// Only the pet quest can fly from the herb recipient's house.
	if len(routes) > 0 && routes[0].Floor == 3110 && routes[0].To == 4000 && routes[0].Action == "feather" {
		routes = routes[1:]
	}
	if len(routes) != 2 || routes[0].Floor != 4000 || routes[0].To != 200 || routes[1].Floor != 200 || routes[1].To != 20401 {
		return activities.Route{}, false
	}
	var current activities.Route
	for _, r := range routes {
		wp, ok := w.game.WarpAt(r.Floor, r.At[0], r.At[1])
		if !ok || wp.ToFloor != r.To || wp.Free != "" || wp.Period != "" || r.Action != "walk" {
			return activities.Route{}, false
		}
		if r.Floor == e.floor {
			current = r
		}
	}
	return current, current.Floor != 0 && current.AllowsStart(activities.Point{e.x, e.y})
}

func (w *World) mailPickup(e *entity) int {
	if e.floor != 4000 || w.hasItem(e, 2414) || e.eventNow(6) == e.eventDone(6) {
		return 0
	}
	if e.eventNow(6) {
		return 2
	}
	return 1
}

func (w *World) mailStage(e *entity) (mailPhase, string) {
	switch {
	case e.eventDone(8):
		return 0, "回信已经交付"
	case e.party != nil:
		return 0, "请单人进行哥亚山送信"
	case w.mailPickup(e) > 0:
		if w.mailContact(mailMerchant) == nil {
			return 0, "卡鲁它那商人的贝壳对话已变化"
		}
	case !w.hasItem(e, 2414):
		if e.eventDone(6) {
			return 0, "缺不可思议的贝壳。留一格背包，到卡鲁它那村（71,97）找玛丽娜丝的商人免费补领，再到哥亚山一至六层"
		}
		return 0, "缺不可思议的贝壳。可查看哥亚山领宠，接取后到卡鲁它那村（71,97）找玛丽娜丝的商人领取。送信只需随身带一枚，无需先领宠"
	}
	if e.floor == 4000 || e.floor == 200 {
		if _, ok := w.mailApproach(e); !ok {
			return 0, "请回卡鲁它那村或哥亚山入口附近，核对上山路线"
		}
	} else if e.floor < 20401 || e.floor > 20406 {
		return 0, "请先到卡鲁它那村或哥亚山一至六层"
	}
	if e.char.Level < 1 {
		return 0, "请核对人物等级"
	}
	letter, flower, reply := w.countItem(e, 2425), w.countItem(e, 2424), w.countItem(e, 2426)
	var phase mailPhase
	switch {
	case !e.eventDone(7) && !e.eventNow(8) && reply == 0:
		switch {
		case !e.eventNow(7) && letter == 0 && flower == 0:
			phase = mailStart
		case e.eventNow(7) && letter == 1 && flower == 0:
			phase = mailFlower
		case e.eventNow(7) && letter == 1 && flower == 1:
			phase = mailDeliver
		}
	case e.eventDone(7) && !e.eventNow(7) && letter == 0 && flower == 0:
		if !e.eventNow(8) && reply == 0 {
			phase = mailReply
		}
		if e.eventNow(8) && reply == 1 {
			phase = mailReturn
		}
	}
	if phase == 0 {
		return 0, "请核对两封信、月光花和任务进度"
	}
	return phase, ""
}

// Both the runner and the guide use the same event and item checks, even
// when the next exchange is blocked by the number of free slots.
var mailStages = [...]struct {
	phase, next string
	free        int
}{
	mailStart:   {"accept", "一层向乌力斯凯领信", 2},
	mailFlower:  {"flower", "四层取月光花", 1},
	mailDeliver: {"deliver", "六层向乌力美交花和信", 0},
	mailReply:   {"reply", "再次与乌力美交谈取回信", 1},
	mailReturn:  {"return", "回一层交回信领取红玉的手环", 1},
}

func (w *World) mailProgress(e *entity) (mailPhase, string) {
	phase, reason := w.mailStage(e)
	if reason != "" {
		return 0, reason
	}
	need := mailStages[phase].free
	if n := w.mailPickup(e); n > 0 && w.freeBagSlots(e) < need+n {
		return 0, fmt.Sprintf("请留 %d 格背包（含商人免费发放的 %d 枚贝壳）", need+n, n)
	}
	if w.freeBagSlots(e) < need {
		return 0, "请为信、月光花或手环预留背包空间"
	}
	return phase, ""
}

func (w *World) goayaMailEntry(e *entity) (proto.AssistScript, mailPhase) {
	phase, reason := w.mailProgress(e)
	if reason == "" && !w.mailReady() {
		reason = "哥亚山楼梯或送信对话已变化"
	}
	a := proto.AssistScript{ID: goayaMailID, Title: "哥亚山送信", Category: "任务", Folder: "版本任务 › 1.82", Native: true, Reason: reason,
		Purpose: "单人带不可思议的贝壳上山送信，贝壳保留，出发前留两格背包。", Steps: []string{"一层向乌力斯凯领信", "四层取月光花", "六层向乌力美交花和信，再交谈取回信", "回一层交回信领取红玉的手环"},
		MaterialIDs: []int{2426}, Materials: []string{"交出乌力美的信 1 封"}}
	if n := w.mailPickup(e); n > 0 && phase != 0 {
		a.Purpose = fmt.Sprintf("先到卡鲁它那村（71,97）找玛丽娜丝的商人免费领取 %d 枚贝壳，再上山送信。贝壳保留，不领宠。", n)
	} else if phase != 0 && (e.floor == 4000 || e.floor == 200) {
		a.Purpose = "从卡鲁它那前往哥亚山送信，使用随身贝壳，不消耗、不领宠。"
	}
	if phase < mailReply {
		a.MaterialIDs = []int{2425, 2424, 2426}
		a.Materials = []string{"交出乌力斯凯的信和月光花各 1 件", a.Materials[0]}
	}
	return a, phase
}

const mailStartValue = 4.5

// Quote the inventory after the flight and pet trade without touching
// the traveller. With one shell, the pet plan skips the merchant and
// spends the only shell. Starting empty earns two and spends one.
func (w *World) canPlanGoayaMail(e *entity) bool {
	if !e.eventDone(1) || !w.hasItem(e, 2427) || e.eventDone(6) || e.eventNow(6) || !w.residentIslandQuestReady(e) || w.automaticWarpBlocked(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: goayaMailID}) {
		return false
	}
	slot, ticket := w.playerHeldFeather(e, 4000)
	shells := w.countItem(e, 2414)
	if (e.floor != 4000 && ticket == nil) || shells == 1 {
		return false
	}
	probe, bag := *e, *e.inv
	probe.inv = &bag
	spend := func(i int) {
		it := *bag[i]
		it.Pile = it.count() - 1
		if it.Pile == 0 {
			bag[i] = nil
		} else {
			bag[i] = &it
		}
	}
	if e.floor != 4000 {
		spend(slot)
	}
	if shells == 0 {
		if w.hasItem(e, 2414) || w.mailContact(mailMerchant) == nil || w.freeBagSlots(&probe) < 2 {
			return false
		}
		w.addItem(&bag, &Item{ID: 2414, Pile: 1})
	} else {
		for i := data.EquipSlots; i < len(bag); i++ {
			if bag[i] != nil && bag[i].ID == 2414 {
				spend(i)
				break
			}
		}
	}
	probe.floor = 20401
	phase, why := w.mailProgress(&probe)
	return phase == mailStart && why == "" && w.mailReady()
}

func (w *World) residentGoayaMail(e *entity) (proto.AssistScript, float64) {
	// The pet script can finish just outside the first floor. mailProgress
	// also validates the entrance radius, shell and current walking route.
	atExit := e.floor == 200 && e.eventDone(6) && max(abs(e.x-98), abs(e.y-425)) <= 32
	// Do not displace an available ranch job when coming through the village.
	atVillage := e.floor == 4000 && e.eventDone(6) && !e.eventDone(8) && !w.residentRanchReady(e)
	if !atVillage && !atExit && (e.floor < 20401 || e.floor > 20406) || !w.residentIslandQuestReady(e) {
		return proto.AssistScript{}, 0
	}
	a, p := w.goayaMailEntry(e)
	r := e.aiActor.resident
	if a.Reason != "" || r.lastScript == a.ID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: a.ID}) {
		return a, 0
	}
	if p == mailStart {
		if !e.eventDone(6) {
			return a, 0
		}
		return a, mailStartValue
	}
	return a, 5.5
}

func (w *World) stepGoayaMail(e *entity, t *playerAssistTask) {
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	p, reason := w.mailProgress(e)
	if reason != "" {
		stop(reason)
		return
	}
	if p != t.mail {
		stop("送信进度已变化，请重新确认")
		return
	}
	if e.floor == 4000 || e.floor == 200 {
		r, ok := w.mailApproach(e)
		if !ok {
			stop("上山路线已变化")
			return
		}
		if n := w.mailPickup(e); n > 0 {
			t.sendStatus(e, "running", "向玛丽娜丝的商人免费领取贝壳", false)
			s := mailMerchant
			goal := aiWaypoint{x: s.x, y: s.y, radius: 1}
			target := activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: s.file}
			if !goal.reached(e.x, e.y) {
				w.walkPlayerAssistRoute(e, t, target, goal)
				return
			}
			event := -1
			if n == 2 {
				event = 6
			}
			result := w.mailDialogue(e, t, activities.Step{Target: target, DialogueType: "exchange", DialogueEvent: event}, w.mailContact(s))
			if result.refused != "" || w.countItem(e, 2414) != n {
				stop(result.describe("未按预期领到贝壳，请核对任务进度"))
			}
			return
		}
		t.sendStatus(e, "running", "从卡鲁它那前往哥亚山", false)
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To})
		return
	}
	t.sendStatus(e, "running", mailStages[p].next, false)
	i := [...]int{0, 0, 1, 2, 2, 0}[p]
	s := mailStops[i]
	if e.floor != s.floor {
		j := 0
		if e.floor > s.floor {
			j = 1
		}
		at := mailStairs[e.floor-20401-j][j]
		to := e.floor + 1 - 2*j
		if !w.mailReady() {
			stop("送信路线已变化")
			return
		}
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: at, To: to}, aiWaypoint{x: at[0], y: at[1], exitFloor: to})
		return
	}
	n := w.mailNPC(i)
	if n == nil {
		stop("送信对话已变化")
		return
	}
	r := activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: s.file}
	goal := aiWaypoint{x: s.x, y: s.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	step := activities.Step{Target: r, DialogueType: "exchange", DialogueEvent: 7}
	if p == mailStart || p == mailReply {
		step.DialogueType = "request"
	}
	if p >= mailReply {
		step.DialogueEvent = 8
	}
	before, shell := w.countItem(e, 1206), w.countItem(e, 2414)
	result := w.mailDialogue(e, t, step, n)
	if result.refused != "" || w.countItem(e, 2414) != shell {
		stop(result.describe("送信未受理"))
		return
	}
	if p == mailReturn && e.eventDone(8) && !e.eventNow(8) && !w.hasItem(e, 2426) && w.countItem(e, 1206) == before+1 {
		w.finishPlayerAssistTask(e, "done", "已交回信，获得红玉的手环")
		return
	}
	next, _ := w.mailProgress(e)
	if next != p+1 {
		stop("送信未按预期推进，请检查任务和背包")
		return
	}
	t.mail = next
}

func (w *World) mailDialogue(e *entity, t *playerAssistTask, step activities.Step, n *entity) *residentNPCResult {
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	return result
}
