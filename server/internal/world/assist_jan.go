package world

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const janID = playerQuestPrefix + "jan-family"
const janFare = 2000

type janPhase int

const (
	janFlower janPhase = iota + 1
	janAccept
	janOrnament
	janClimb
	janDaughter
	janReward
	janLetter
	janHome
	janFinish
)

type janRun struct {
	departureFloor int
	phase          janPhase
	challenged     bool
	wifeSpoken     bool
	friendSpoken   bool
}

const (
	janFriend = iota
	janFather
	janSon
	janChief
	janWife
	janSarah
	janRedGate
	janBlueGate
	janWhiteGate
	janLeader
	janShop
)

// event20.create, three password warps and the central sb_jan NPC.
// Only these exact dialogues may be answered on the player's behalf.
var janNPCs = [...]struct {
	floor, x, y      int
	fn, file, digest string
}{
	janFriend:    {3400, 59, 66, "ExChangeMan", "jaruga/event/event20_1", "65ce3457eef913054befb38e19376da9ef5f0d8e491f5ddbe667b9afb343198e"},
	janFather:    {3406, 27, 14, "ExChangeMan", "jaruga/event/event20_2", "b5219d9201406619f10dbe25bd70949e5221d6e31a5decd1c1819684814637d5"},
	janSon:       {3406, 28, 17, "ExChangeMan", "jaruga/event/event20_3", "32932df155897e4ad8b1a8d3b1f2a9fa2199f6e0f0c464a0e80ced9957c74ea3"},
	janChief:     {20607, 68, 5, "ExChangeMan", "jaruga/event/event20_4", "a0300eca39732560e42a2ef99d210e602e6ee09f6f0c0a4646f87348ab021365"},
	janWife:      {20607, 71, 7, "ExChangeMan", "jaruga/event/event20_5", "a1c4274d13b041fe0792d3bb17231d2c6e33e998e559e1c2635ae3a2dec0bb29"},
	janSarah:     {20608, 9, 3, "ExChangeMan", "jaruga/event/event20_6", "eec23e9089004cd3656e7b743d5956ccb9bb8d3708485326c4fcc0ca282e9f41"},
	janRedGate:   {20604, 11, 53, "WarpMan", "genout/wpm_20604_11_53", "caa0cccbeaa915ced8d4412fc71fa1f4fd0aa3ed66cc316708d053213c4b52b6"},
	janBlueGate:  {20605, 51, 4, "WarpMan", "genout/wpm_20605_51_4", "27584197dccfbde707e508ae4c92645857992f2bac3c2f00f6b3867dbce41d01"},
	janWhiteGate: {20606, 9, 23, "WarpMan", "genout/wpm_20606_9_23", "2ff4810644d59bedefa9ddb3864906416354d274159f6be39156fd1e9dc3e64d"},
	janLeader:    {20607, 29, 31, "NPCEnemy", "200/sb_jan1.arg", "6fa9ee2b3d79bdf6608d5b94a646215f63497cf34124bf5473ff320fe6c292e3"},
	janShop:      {3400, 63, 46, "ItemShop", "genout/ss_3400_63_46", "d90191ab21c5cb35d3dfdd30260536b212aeb3e1cdeee4556f1dcb5e921c764d"},
}

func (w *World) janNPC(i int) *entity {
	s := janNPCs[i]
	var found *entity
	for _, n := range w.floors[s.floor] {
		if n.npc == nil || n.hidden() || n.x != s.x || n.y != s.y || !slices.Contains(n.npc.Args, "file:"+s.file) {
			continue
		}
		if found != nil || n.npc.Function != s.fn || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != s.digest {
			return nil
		}
		found = n
	}
	return found
}

func janFeather(e *entity) int {
	return preferredQuestFeather(e, 13066, 13046)
}

func janTicket(e *entity) int {
	if slot := janFeather(e); slot >= 0 {
		return e.inv[slot].ID
	}
	return 13066
}

func (w *World) janProgress(e *entity) (janPhase, string) {
	if e.party != nil {
		return 0, "请单人进行强恩一族任务"
	}
	if e.eventDone(21) {
		return 0, "已向吉德交信"
	}
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && it.ID == 2487 {
			return 0, "请先把母亲的发饰放回背包"
		}
	}
	village := e.floor == 3400 || e.floor == 3406
	flower, hair, letter := w.countItem(e, 2486), w.countItem(e, 2487), w.countItem(e, 2488)
	var p janPhase
	switch {
	case !e.eventDone(20) && !e.eventNow(21) && !e.eventDone(22) && letter == 0:
		switch {
		case !e.eventNow(20) && hair == 0 && flower == 0:
			p = janFlower
		case !e.eventNow(20) && hair == 0 && flower == 1:
			p = janAccept
		case e.eventNow(20) && flower == 0 && hair == 0:
			p = janOrnament
		case e.eventNow(20) && flower == 0 && hair == 1:
			p = janClimb
		}
	case e.eventDone(20) && !e.eventNow(20) && flower == 0:
		switch {
		case !e.eventNow(21) && !e.eventDone(22) && letter == 0 && hair == 1:
			p = janDaughter
		case e.eventNow(21) && hair == 0 && letter == 0:
			p = janReward
			if e.eventDone(22) {
				p = janLetter
			}
		case e.eventNow(21) && e.eventDone(22) && hair == 0 && letter == 1:
			p = janHome
			if village {
				p = janFinish
			}
		}
	}
	if p == 0 {
		return 0, "请核对委托、花、背包中的发饰和给双亲的信"
	}
	switch {
	case p < janClimb && !village:
		return 0, "请先到奇喀喀村"
	case p == janClimb && !village && !(e.floor == 200 && e.x >= 100 && e.x <= 320 && e.y >= 890 && e.y <= 1050) && !(e.floor >= 20601 && e.floor <= 20607):
		return 0, "请回到奇喀喀村或阿鲁姆山路线"
	case p >= janDaughter && p <= janHome && e.floor != 20607 && e.floor != 20608:
		return 0, "请回到强恩或沙拉身边"
	}
	need := 1
	if p == janHome {
		need = 0
	}
	if p == janFlower || p == janOrnament || p == janReward {
		need = 2
	}
	if p < janFinish && w.automaticWarpBlocked(e) {
		return 0, automaticWarpAdvice
	}
	if p < janFinish && janFeather(e) < 0 {
		if !village {
			return 0, "请准备奇喀喀村单人或集体羽毛"
		}
		if e.char.Gold < janFare {
			return 0, "请备好购买单人羽毛的 2000 石币"
		}
		need++
	}
	if w.freeBagSlots(e) < need {
		return 0, fmt.Sprintf("请预留 %d 格背包", need)
	}
	return p, ""
}

func (w *World) janDepartureFloor(e *entity) int {
	if !e.eventDone(8) || e.eventNow(20) || e.eventDone(20) || e.eventDone(21) {
		return 0
	}
	switch e.floor {
	case 20401:
		return e.floor
	case 201:
		// The blue bracelet disappears on logout. The introduction survives,
		// but never take a resident away with a certificate still to cash.
		for proof := 2589; proof <= 2592; proof++ {
			if w.hasItem(e, proof) {
				return 0
			}
		}
		if w.countItem(e, 2593) > 0 {
			return e.floor
		}
	}
	return 0
}

func (w *World) janFeatherValid(id int) bool {
	want := "0 3400 63 48"
	if id == 13046 {
		want = "1 3400 63 48"
	}
	d := w.game.Items[id]
	return d != nil && d.UseFunc == "ITEM_useWarp" && strings.Join(strings.Fields(d.Argument), " ") == want
}

// South Island 38 flies after the reply and 35 after ranch work, then buys a return feather.
// Quote the existing village route on the bag as it will be after landing.
func (w *World) janEntry(e *entity) (proto.AssistScript, janPhase) {
	if w.janDepartureFloor(e) == 0 {
		return w.janLocalEntry(e)
	}
	slot := janFeather(e)
	if slot < 0 {
		a, _ := w.janLocalEntry(e)
		a.Reason = "请先备好一张飞往奇喀喀村的羽毛"
		return a, 0
	}
	landed := *e
	landed.floor = 3400
	bag := *e.inv
	it := *bag[slot]
	it.Pile = it.count() - 1
	bag[slot] = &it
	if it.Pile == 0 {
		bag[slot] = nil
	}
	landed.inv = &bag
	a, p := w.janLocalEntry(&landed)
	if a.Reason != "" {
		return a, 0
	}
	if p != janFlower || !w.janFeatherValid(it.ID) || !w.janFeatherValid(janTicket(&landed)) {
		a.Reason = "请核对强恩任务进度和奇喀喀羽毛"
		return a, 0
	}
	source := "哥亚山一层"
	if e.floor == 201 {
		source = "卡鲁它那牧场"
	}
	a.Purpose = "单人从" + source + "飞往奇喀喀村，另需一张返程羽毛。备好战宠挑战山贼三人组。"
	a.MaterialIDs = append([]int{it.ID}, a.MaterialIDs...)
	outbound := "奇喀喀村单人羽毛"
	if it.ID == 13046 {
		outbound = "奇喀喀村集体羽毛"
	}
	a.Materials = append([]string{"去程使用" + outbound + " 1 根"}, a.Materials...)
	return a, p
}

func (w *World) janLocalEntry(e *entity) (proto.AssistScript, janPhase) {
	p, why := w.janProgress(e)
	a := proto.AssistScript{ID: janID, Title: "强恩一族", Folder: "版本任务 › 1.82", Category: "任务", Native: true, Reason: why,
		Purpose: "单人从奇喀喀村出发，三道口令后挑战山贼三人组。备好战宠，预留三格。", Steps: []string{"向吉德的朋友取花，找吉德和儿子", "走过三道口令，挑战山贼三人组", "向强恩夫妻问话，送发饰，转告决定，领取随机奖励", "取信，使用奇喀喀羽毛回村交信，领取卡娜的木笛"}}
	if why != "" {
		return a, p
	}
	add := func(id int, msg string) {
		a.MaterialIDs = append(a.MaterialIDs, id)
		a.Materials = append(a.Materials, msg)
	}
	if p <= janAccept {
		add(2486, "交出开在奇喀喀的花 1 朵")
	}
	if p <= janDaughter {
		add(2487, "将「母亲的发饰」1 件交给沙拉")
	}
	if p < janFinish {
		if janTicket(e) == 13046 {
			add(13046, "返程使用奇喀喀村集体羽毛 1 根")
		} else {
			add(13066, "返程使用奇喀喀村单人羽毛 1 根")
		}
		if janFeather(e) < 0 {
			a.Ticket = "奇喀喀村单人羽毛"
			a.GoldBudget = janFare
		}
	}
	add(2488, "交出给双亲的信 1 封")
	return a, p
}

func (w *World) residentJan(e *entity) (proto.AssistScript, float64) {
	if w.janDepartureFloor(e) == 0 && e.floor != 3400 && e.floor != 3406 && !e.eventNow(20) && !e.eventNow(21) && !e.eventDone(20) || !w.residentIslandQuestReady(e) {
		return proto.AssistScript{}, 0
	}
	a, p := w.janEntry(e)
	r := e.aiActor.resident
	if e.floor == 201 && (r.lastScript != ranchID || !w.now().Before(r.followUpUntil)) {
		return a, 0
	}
	if a.Reason != "" || w.residentDiscretionaryGold(e) < a.GoldBudget || r.lastScript == janID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: janID}) {
		return a, 0
	}
	if p == janFlower {
		return a, 4.4
	}
	return a, 5.5
}

// Walk hints from s2-9b69bcbb7767. Staircases use the loaded map tiles.
var janPath = map[int][]activities.Point{
	200:   {{148, 991}, {168, 982}, {189, 977}, {206, 959}, {229, 954}, {247, 957}, {266, 973}, {285, 964}, {289, 945}, {282, 932}},
	20601: {{6, 44}, {11, 26}, {25, 26}, {39, 32}, {46, 17}},
	20602: {{48, 5}, {32, 11}, {13, 11}, {10, 28}, {15, 39}},
	20603: {{11, 19}, {9, 38}, {23, 43}, {35, 57}, {39, 38}, {43, 24}},
	20604: {{43, 9}, {27, 21}, {24, 36}, {9, 45}},
	20605: {{19, 70}, {38, 73}, {48, 65}, {47, 48}, {45, 30}, {32, 19}, {35, 11}},
	20606: {{57, 17}, {39, 23}, {25, 26}, {19, 18}, {11, 10}},
	20607: {{19, 16}, {21, 29}},
}

func (w *World) janWalk(e *entity, t *playerAssistTask, x, y, to, radius int) {
	r := activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to}
	if t.jan.phase == janClimb && (e.floor != 20607 || x == 28) {
		r.Checkpoints = janPath[e.floor]
		r.FallbackCheckpoints = true
	}
	w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: x, y: y, radius: radius, exitFloor: to})
}

func (w *World) janExit(e *entity, t *playerAssistTask, x, y, to int) {
	wp := w.game.Warps[e.floor][[2]int{x, y}]
	if wp.ToFloor != to || wp.Free != "" || wp.Period != "" {
		w.finishPlayerAssistTask(e, "stopped", "强恩路线出口已改变")
		return
	}
	w.janWalk(e, t, x, y, to, 0)
}

// A resident may equip the reward on its next trip. Preserve the
// bag-only delivery check independently of total ownership.
func (w *World) janPrizes(e *entity) int {
	total := w.janBagPrizes(e)
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && it.ID >= 2490 && it.ID <= 2494 {
			total += it.count()
		}
	}
	return total
}

func (w *World) janBagPrizes(e *entity) int {
	total := 0
	for i := 2490; i <= 2494; i++ {
		total += w.countItem(e, i)
	}
	return total
}

var janSteps = [...]string{"", "向吉德的朋友取花", "交花给吉德", "向儿子取发饰", "上山过三关，挑战山贼后找强恩", "询问妻子，找沙拉送发饰", "向强恩转告决定", "再找妻子、沙拉，领取回信", "使用羽毛回村", "向吉德交信"}

func (w *World) janDepartureMatches(e *entity, t *playerAssistTask, a proto.AssistScript, p janPhase) bool {
	return t.jan.departureFloor != 0 && w.janDepartureFloor(e) == t.jan.departureFloor && p == janFlower && a.Reason == "" && slices.Equal(a.MaterialIDs, t.start.ConfirmItems) && a.GoldBudget == t.goldRemaining && (!isResident(e) || w.residentDiscretionaryGold(e) >= a.GoldBudget)
}

func (w *World) stepJan(e *entity, t *playerAssistTask) {
	stop := func(s string) { w.finishPlayerAssistTask(e, "stopped", s) }
	j := t.jan
	if j.departureFloor != 0 {
		a, p := w.janEntry(e)
		if !w.janDepartureMatches(e, t, a, p) {
			stop("去程羽毛或返程费用已变化，请重新确认")
			return
		}
		w.itemUse(e, janFeather(e), 0)
		if e.floor != 3400 || e.x != 63 || e.y != 48 {
			stop("未能抵达奇喀喀村")
			return
		}
		// Only the remaining materials may be spent or offered on reconnect.
		t.start.ConfirmItems = t.start.ConfirmItems[1:]
		j.departureFloor = 0
		return
	}
	p, why := w.janProgress(e)
	if why != "" {
		stop(why)
		return
	}
	if p != j.phase {
		stop("强恩任务进度已变化，请重新确认")
		return
	}
	if j.challenged {
		if e.floor != 20607 || e.x != 36 || e.y != 31 {
			stop("挑战未通过，请整备后重试")
			return
		}
		j.challenged = false
	}
	t.sendStatus(e, "running", janSteps[p], false)
	if p < janFinish {
		id := janTicket(e)
		if countIntValue(t.start.ConfirmItems, id) != 1 {
			stop("返程羽毛已改变，请重新确认")
			return
		}
		if !w.janFeatherValid(id) {
			stop("返程羽毛已变化")
			return
		}
		if janFeather(e) < 0 {
			if t.goldRemaining < janFare || e.aiActor != nil && w.residentDiscretionaryGold(e) < janFare {
				stop("请重新确认羽毛费用")
				return
			}
			if e.floor == 3406 {
				w.janExit(e, t, 10, 15, 3400)
				return
			}
			n := w.janNPC(janShop)
			if n == nil {
				stop("找不到原羽毛商店")
				return
			}
			if max(abs(e.x-n.x), abs(e.y-n.y)) > 1 {
				w.janWalk(e, t, n.x, n.y, 0, 1)
				return
			}
			goods := w.buyerShopGoods(e, n)
			w.face(e, n)
			if len(goods) == 0 || goods[0].def == nil || goods[0].def.ID != 13066 || goods[0].price != janFare || goods[0].fame > 0 || !w.shopBuy(e, n, "1|1") || janFeather(e) < 0 {
				stop("单人羽毛购买未成功")
				return
			}
			t.goldRemaining = 0
			return
		}
		t.goldRemaining = 0
	}
	if p == janHome {
		w.itemUse(e, janFeather(e), 0)
		if e.floor != 3400 || e.x != 63 || e.y != 48 {
			stop("未能飞回奇喀喀村")
			return
		}
		j.phase = janFinish
		return
	}
	i := -1
	switch p {
	case janFlower:
		i = janFriend
	case janAccept:
		i = janFather
	case janOrnament:
		i = janSon
	case janClimb:
		switch e.floor {
		case 3406:
			w.janExit(e, t, 10, 15, 3400)
			return
		case 3400:
			w.janExit(e, t, 61, 40, 200)
			return
		case 200:
			w.janExit(e, t, 285, 926, 20601)
			return
		case 20601:
			w.janExit(e, t, 49, 4, 20602)
			return
		case 20602:
			w.janExit(e, t, 22, 39, 20603)
			return
		case 20603:
			w.janExit(e, t, 44, 11, 20604)
			return
		case 20604, 20605, 20606:
			i = janRedGate + (e.floor - 20604)
		case 20607:
			i = janChief
			if e.x < 32 {
				i = janLeader
			}
		}
	case janDaughter, janLetter:
		i = janSarah
		if e.floor == 20607 && !j.wifeSpoken {
			i = janWife
		}
	case janReward:
		i = janChief
	case janFinish:
		i = janFather
		if e.floor == 3400 && !j.friendSpoken {
			i = janFriend
		}
	}
	if i < 0 {
		stop("请核对强恩任务地图")
		return
	}
	s := janNPCs[i]
	if e.floor != s.floor {
		switch e.floor {
		case 3400:
			w.janExit(e, t, 54, 62, 3406)
		case 3406:
			w.janExit(e, t, 10, 15, 3400)
		case 20607:
			w.janExit(e, t, 75, 13, 20608)
		case 20608:
			w.janExit(e, t, 0, 7, 20607)
		default:
			stop("请核对强恩任务路线")
		}
		return
	}
	n := w.janNPC(i)
	if n == nil {
		stop("强恩任务对话已变化或暂不可用")
		return
	}
	if i == janLeader {
		if e.x != 28 || e.y != 31 {
			w.janWalk(e, t, 28, 31, 0, 0)
			return
		}
	} else if max(abs(e.x-n.x), abs(e.y-n.y)) > 1 {
		w.janWalk(e, t, n.x, n.y, 0, 1)
		return
	}
	if i >= janRedGate && i <= janWhiteGate {
		w.face(e, n)
		w.warpmanTalk(e, n, [...]string{"红色月亮的光芒", "蓝色山脉即力量", "白色之风即速度"}[i-janRedGate])
		if e.floor != s.floor+1 {
			stop("山贼守卫未放行")
		}
		return
	}
	r := activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: s.file}
	step := activities.Step{Target: r, DialogueType: "exchange", DialogueEvent: [...]int{0, -1, 20, 20, 20, 21, 22, 21, 0, 21}[p]}
	if p == janAccept || i == janSarah && p == janDaughter {
		step.DialogueType = "request"
	}
	if i == janWife && p == janDaughter {
		step.DialogueEvent = -1
	}
	if i == janLeader {
		step.Target.Action = "battle"
	}
	prize, bagPrize, flute := w.janPrizes(e), w.janBagPrizes(e), w.countItem(e, 2489)
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	if result.refused != "" {
		stop(result.describe("强恩委托未受理"))
		return
	}
	if i == janLeader {
		if e.fight == nil {
			stop("山贼挑战未开始")
			return
		}
		j.challenged = true
		return
	}
	if (i == janWife || i == janFriend && p == janFinish) && result.npc != n.name {
		stop("尚未完成交谈，请核对强恩任务进度")
		return
	}
	if i == janWife {
		j.wifeSpoken = true
		return
	}
	if i == janFriend && p == janFinish {
		j.friendSpoken = true
		return
	}
	if p == janFinish && e.eventDone(21) && !e.eventNow(21) && !w.hasItem(e, 2488) && w.countItem(e, 2489) == flute+1 {
		w.finishPlayerAssistTask(e, "done", "已向吉德交信，获得卡娜的木笛")
		return
	}
	next, _ := w.janProgress(e)
	if next != p+1 || p == janReward && (w.janPrizes(e) != prize+1 || w.janBagPrizes(e) != bagPrize+1) {
		stop("任务未按预期推进，请核对物品和进度")
		return
	}
	j.phase = next
	j.wifeSpoken = false
}
