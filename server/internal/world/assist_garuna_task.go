package world

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	garunaBon        = playerQuestPrefix + "garuna-bon"
	garunaParu       = playerQuestPrefix + "garuna-paru"
	garunaFeather    = 13065
	garunaOrePrice   = 3000
	garunaShellPrice = 1200
)

type garunaStage int

const (
	oreStart garunaStage = iota + 1
	oreMeet
	oreTake
	oreSend
	oreReply
	oreShell
	oreBuy
	oreCombine
)

type oreTrip struct {
	fromKui bool
	stage   garunaStage
	npc     int // giiru/event/garunaev number
	event   int
	request bool
	cost    int
	budget  int
}

func garunaTask(id string) bool { return id == garunaBon || id == garunaParu }

func garunaReserved(e *entity, it *Item) bool {
	switch it.ID {
	case 2499, 2500, 2501, 2502:
		return true
	case 2503, 2504:
		return e.assistTask != nil && e.assistTask.ore != nil || !hasGarunaProduct(e) && (e.eventNow(23) || e.eventNow(24) || e.eventNow(25) || e.eventNow(26) || e.eventDone(23) || e.eventDone(24) || e.eventDone(25) || e.eventDone(26))
	case 2506:
		return it.QuestReward
	}
	return false
}

func hasGarunaProduct(e *entity) bool {
	for _, it := range e.inv {
		if it != nil && it.ID == 2506 {
			return true
		}
	}
	return false
}

var oreNPCs = [...]struct {
	floor, x, y int
	digest      string
}{
	8: {31002, 45, 21, "94e924001de352272eedd0ff7bc63b76006b560e825252820280b8b0e191412c"}, // 矿石贩卖者
	4: {31003, 13, 5, "3f22b0dda05ee87a637f330abd7391e3d07ad3fea246bb180c55bcb4acd93dda"},  // 族长邦恩达鲁
	5: {31003, 16, 8, "39e4bfa38bef654b2af74284a0817e1344963660a56bbcf118c27a1b79cba6ce"},  // 附近的左恩巴
	7: {31102, 45, 42, "5312e2778dd5151916b2ecff55d4c9e7bddc8bfc147b181350e563d860675b27"}, // 矿石贩卖者
	2: {31103, 16, 8, "d595c5e19b04a1a259a6294e8e19c97308939f6b6ce11f8f4b4700ae328e5bf7"},  // 附近的雪鲁
	1: {31103, 18, 10, "e6b077542341dac4af8a79437700b8b619661910eb8d4dfd288036819ebf7e86"}, // 族长帕鲁
	3: {31205, 12, 11, "55c947b1db154b24131449f6561eb3ec05dbbbeb55d1378709a353a99d2aced6"}, // 美鲁
	6: {31205, 12, 12, "a3dc4eaac3fac9fdd23e5e8fb11eaf3b73a29bcbd2ca02b7011aa11dc69d13bd"}, // 加洛
}

func (w *World) oreNPC(i int) *entity {
	s := oreNPCs[i]
	arg := fmt.Sprintf("file:giiru/event/garunaev%d", i)
	var found *entity
	for _, n := range w.floors[s.floor] {
		if n.npc == nil || n.hidden() || n.x != s.x || n.y != s.y || !slices.Contains(n.npc.Args, arg) {
			continue
		}
		if found != nil || n.npc.Function != "ExChangeMan" || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != s.digest {
			return nil
		}
		found = n
	}
	return found
}

func (w *World) garunaFlightSlot(e *entity) (int, string) {
	return w.singleQuestFlightSlot(e, garunaFeather, 5000, "0 5000 45 53", "福尔德", "，或自行前往福村")
}
func oreArea(f int) bool {
	return f == 30600 || f == 5000 || f == 300 || f >= 31001 && f <= 31003 || f >= 31101 && f <= 31103 || f >= 31201 && f <= 31205
}

// The introduction and the letter use independent event pairs. The two
// defaults follow opposite chiefs; an existing introduction never needs replay.
func (w *World) oreProgress(e *entity, id string) (oreTrip, string) {
	var r oreTrip
	if !garunaTask(id) || !oreArea(e.floor) {
		return r, "请先到福村或加鲁娜矿区"
	}
	if e.party != nil {
		return r, "请单人进行矿石任务"
	}
	if w.hasItem(e, 2506) {
		return r, "已持有卡鲁娜矿石"
	}
	if e.char.Level < 31 {
		return r, "请达到 31 级"
	}
	intro, mail := 23, 26
	giver, partner, chief, other, seller := 2, 3, 4, 1, 7
	letter, reply, earned, missing := 2500, 2501, 2503, 2504
	if id == garunaParu {
		intro, mail = 24, 25
		giver, partner, chief, other, seller = 5, 6, 1, 4, 8
		letter, reply, earned, missing = 2499, 2502, 2504, 2503
	}
	shell := w.hasItem(e, 2414)
	met := e.eventDone(23) || e.eventDone(24)
	bad := "两条委托的信件、矿石或任务进度不一致，请核对"
	otherIntro, otherMail := 24, 25
	if id == garunaParu {
		otherIntro, otherMail = 23, 26
	}
	if e.eventNow(otherIntro) || e.eventNow(otherMail) || e.eventDone(otherMail) {
		return r, "请按在办委托或原送信方向接续"
	}
	if e.eventDone(23) && e.eventDone(24) || e.eventNow(intro) && met || e.eventNow(mail) && e.eventDone(mail) || !met && (e.eventDone(mail) || e.eventNow(mail)) {
		return r, bad
	}
	for i := 2499; i <= 2504; i++ {
		if w.countItem(e, i) > 1 || i <= 2502 && w.hasItem(e, i) && (!e.eventNow(mail) || i != letter && i != reply) {
			return r, bad
		}
	}
	hasEarned, hasOther := w.hasItem(e, earned), w.hasItem(e, missing)
	// The original collection flies back from Kui only after returning the mirror.
	if e.floor == 30600 {
		if !e.eventDone(54) || met || e.eventNow(intro) || hasEarned && hasOther {
			return r, "请先还镜领宠，已有矿区进度请从福村继续"
		}
		if _, why := w.garunaFlightSlot(e); why != "" {
			return r, why
		}
		r.fromKui = true
	}
	// Both partners also accept a direct hand-in without either clan event.
	if hasEarned && hasOther && shell && !e.eventNow(intro) && !e.eventNow(mail) {
		if w.freeBagSlots(e) < 1 {
			return r, "请为成品留一格背包"
		}
		return oreTrip{stage: oreCombine, npc: partner, event: -1}, ""
	}
	if hasEarned && !e.eventDone(mail) {
		return r, "请选能补齐另一种矿石的族长路线"
	}
	if e.eventDone(mail) && !hasEarned {
		return r, "已领过矿石，请先找回该矿石"
	}
	if !hasOther {
		r.budget = garunaOrePrice
	}
	// A lost shell can only be bought back after returning the reply.
	if met && !shell {
		r.budget += garunaShellPrice
	}
	slots := 1 // room for the product before ExChangeMan removes ingredients
	if met && !shell {
		slots++
	}
	if !hasOther {
		slots++
	}
	if !hasEarned && !w.hasItem(e, letter) && !w.hasItem(e, reply) {
		slots++
	}
	switch {
	case !met && !e.eventNow(intro):
		r.stage, r.npc, r.event, r.request = oreStart, giver, intro, true
		slots++ // new shell, even if carrying a shell from another quest
	case !met:
		if !shell {
			return r, "请找原委托人补回贝壳"
		}
		r.stage, r.npc, r.event = oreMeet, partner, intro
	case !e.eventDone(mail) && !e.eventNow(mail):
		r.stage, r.npc, r.event, r.request = oreTake, chief, mail, true
	case !e.eventDone(mail):
		if w.hasItem(e, letter) == w.hasItem(e, reply) {
			return r, bad
		}
		if w.hasItem(e, letter) {
			r.stage, r.npc, r.event, r.request = oreSend, other, -1, true
		} else {
			r.stage, r.npc, r.event = oreReply, chief, mail
		}
	case !shell:
		r.stage, r.npc, r.event, r.request, r.cost = oreShell, giver, -1, true, garunaShellPrice
	case !hasOther:
		r.stage, r.npc, r.event, r.request, r.cost = oreBuy, seller, -1, true, garunaOrePrice
	default:
		r.stage, r.npc, r.event = oreCombine, partner, -1
	}
	if w.freeBagSlots(e) < slots {
		return r, fmt.Sprintf("请预留 %d 格背包", slots)
	}
	if e.char.Gold < r.budget {
		return r, fmt.Sprintf("本次需备足 %d 石币", r.budget)
	}
	return r, ""
}

func (w *World) oreEntry(e *entity, id string) (proto.AssistScript, oreTrip) {
	r, why := w.oreProgress(e, id)
	title := "加鲁娜矿石 · 邦恩达鲁发信"
	letter, reply := 2500, 2501
	if id == garunaParu {
		title = "加鲁娜矿石 · 帕鲁发信"
		letter, reply = 2499, 2502
	}
	a := proto.AssistScript{ID: id, Title: title, Folder: "版本任务 › 1.82", Category: "任务", Native: true, Reason: why, GoldBudget: r.budget,
		Purpose: "31 级起单人从福村出发，送信并带回回信。合成卡鲁娜矿石，保留贝壳。", Steps: []string{"领取贝壳，去矿坑五层见面", "向所选族长接信，送给另一位族长并带回回信", "缺另一块矿石时购买，返回矿坑合成"}}
	if why != "" {
		return a, r
	}
	if r.fromKui {
		a.MaterialIDs = []int{garunaFeather}
		a.Materials = []string{"福尔德村单人羽毛 1 张"}
		a.Steps = append([]string{"从库伊家飞回福尔德村"}, a.Steps...)
	}
	for _, item := range []int{letter, reply, 2503, 2504} {
		if item == letter && r.stage > oreSend || item == reply && r.stage > oreReply {
			continue
		}
		if d := w.game.Items[item]; d != nil {
			a.MaterialIDs = append(a.MaterialIDs, item)
			a.Materials = append(a.Materials, d.Name+" 1 件")
		} else {
			a.Reason = "请核对信件和矿石数据"
			return a, r
		}
	}
	return a, r
}

func (w *World) residentOre(e *entity) (proto.AssistScript, float64) {
	if !oreArea(e.floor) || !w.residentIslandQuestReady(e) || w.hasItem(e, 2506) {
		return proto.AssistScript{}, 0
	}
	if e.floor == 300 && !e.eventNow(23) && !e.eventNow(24) && !e.eventDone(23) && !e.eventDone(24) {
		return proto.AssistScript{}, 0
	}
	choices := [2]string{garunaBon, garunaParu}
	if e.eventDone(24) || e.floor >= 31001 && e.floor <= 31003 && !e.eventDone(23) {
		choices[0], choices[1] = choices[1], choices[0]
	}
	for _, id := range choices {
		a, r := w.oreEntry(e, id)
		state := e.aiActor.resident
		if a.Reason != "" || w.residentDiscretionaryGold(e) < r.budget || state.lastScript == id && w.now().Before(state.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id}) {
			continue
		}
		if r.stage == oreCombine && !e.eventDone(25) && !e.eventDone(26) {
			continue
		}
		if r.stage == oreStart {
			return a, 4.3
		}
		return a, 5.5
	}
	return proto.AssistScript{}, 0
}

type oreExit struct{ x, y, to int }

var oreUp = map[int]oreExit{
	31001: {7, 4, 31002}, 31002: {26, 3, 31003}, 31101: {5, 3, 31102}, 31102: {33, 25, 31103},
	31201: {45, 17, 31202}, 31202: {35, 43, 31203}, 31203: {23, 3, 31204}, 31204: {55, 29, 31205},
}
var oreDown = map[int]oreExit{
	31003: {14, 24, 31002}, 31002: {8, 5, 31001}, 31001: {25, 49, 300},
	31103: {0, 13, 31102}, 31102: {8, 4, 31101}, 31101: {0, 28, 300}, 31205: {20, 11, 300},
}

// Exit 444,494 has three definitions. Like the MM mine walk, use the
// loaded destination. Never synthesize a warp to the scripted floor.
func (w *World) oreWalk(e *entity, t *playerAssistTask, target int) {
	f := e.floor
	var x oreExit
	var via []activities.Point
	switch {
	case f == 5000:
		x = oreExit{57, 23, 300}
	case f == 300:
		switch target / 100 {
		case 310:
			x = oreExit{383, 432, 31001}
			via = []activities.Point{{299, 395}, {338, 377}, {366, 378}, {381, 375}, {402, 373}, {426, 382}, {447, 405}, {465, 413}, {452, 438}, {436, 474}, {416, 474}, {391, 447}}
		case 311:
			x = oreExit{448, 405, 31101}
			via = []activities.Point{{299, 395}, {338, 377}, {366, 378}, {381, 375}, {402, 373}, {426, 382}, {440, 398}}
		case 312:
			x = oreExit{444, 494, 31205}
			if w.game.Warps[300][[2]int{444, 494}].ToFloor == 31201 {
				x.to = 31201
			}
			via = []activities.Point{{299, 395}, {338, 377}, {366, 378}, {381, 375}, {402, 373}, {426, 382}, {447, 405}, {465, 413}, {452, 438}, {441, 468}, {430, 489}}
		}
	case f/100 == target/100 && f < target || f/100 == 312 && f != 31205:
		x = oreUp[f]
	default:
		x = oreDown[f]
	}
	wp := w.game.Warps[f][[2]int{x.x, x.y}]
	if x.to == 0 || wp.ToFloor != x.to || wp.Free != "" || wp.Period != "" {
		w.finishPlayerAssistTask(e, "stopped", "矿区出口已变化")
		return
	}
	r := activities.Route{Floor: f, At: activities.Point{x.x, x.y}, To: x.to, Checkpoints: via, FallbackCheckpoints: true}
	w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: x.x, y: x.y, exitFloor: x.to})
}

func (w *World) stepOre(e *entity, t *playerAssistTask) {
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	r, why := w.oreProgress(e, t.start.ID)
	if why != "" {
		stop(why)
		return
	}
	if r != *t.ore || r.budget != t.goldRemaining {
		stop("委托或费用发生变化，请重新确认")
		return
	}
	if r.fromKui {
		slot, why := w.garunaFlightSlot(e)
		if why != "" {
			stop(why)
			return
		}
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != 5000 {
			stop("未到达福尔德村，请核对飞行条件")
			return
		}
		t.ore.fromKui = false
		t.start.ConfirmItems = slices.DeleteFunc(slices.Clone(t.start.ConfirmItems), func(id int) bool { return id == garunaFeather })
		return
	}
	s := oreNPCs[r.npc]
	t.sendStatus(e, "running", [...]string{"", "向委托人领贝壳", "去矿坑五层见面", "向族长领信", "给另一位族长送信", "带回回信领取矿石", "补领贝壳", "购买缺少的矿石", "合成卡鲁娜矿石"}[r.stage], false)
	if e.floor != s.floor {
		w.oreWalk(e, t, s.floor)
		return
	}
	n := w.oreNPC(r.npc)
	if n == nil {
		stop("矿区对话已变化")
		return
	}
	route := activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: fmt.Sprintf("giiru/event/garunaev%d", r.npc)}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	// The mineral sellers stand behind counters. Match the two-tile ExChangeMan facing check.
	if r.stage == oreBuy {
		goal.radius, goal.counter = 2, true
	}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, route, goal)
		return
	}
	if r.cost > 0 && isResident(e) && w.residentDiscretionaryGold(e) < r.cost {
		stop("需保留居民生活费")
		return
	}
	step := activities.Step{Target: route, DialogueType: "exchange", DialogueEvent: r.event}
	if r.request {
		step.DialogueType = "request"
	}
	gold, shell := e.char.Gold, w.countItem(e, 2414)
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	if r.stage == oreStart || r.stage == oreShell {
		shell++
	}
	if result.refused != "" || gold-e.char.Gold != r.cost || w.countItem(e, 2414) != shell {
		stop(result.describe("矿区对话未完成"))
		return
	}
	t.goldRemaining -= r.cost
	if r.stage == oreCombine {
		if w.countItem(e, 2506) == 1 && !w.hasItem(e, 2503) && !w.hasItem(e, 2504) {
			w.finishPlayerAssistTask(e, "done", "已合成卡鲁娜矿石，贝壳保留")
		} else {
			stop("请检查合成结果")
		}
		return
	}
	next, why := w.oreProgress(e, t.start.ID)
	if why != "" || next.stage <= r.stage || next.budget != t.goldRemaining {
		stop("矿区委托未按预期推进，请检查信件和矿石")
		return
	}
	t.ore = &next
}
