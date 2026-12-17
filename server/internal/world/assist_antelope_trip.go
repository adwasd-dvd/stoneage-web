package world

import (
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const antelopeTitle = "黄金羚羊"
const antelopeID = playerQuestPrefix + "golden-antelope"

func antelopeReserved(e *entity, id int) bool {
	switch id {
	case 2547, 2532, 2548, 2549:
		return true
	case 13065, 13067, 13045, 13047:
		return e != nil && (e.aiActor != nil && e.aiActor.goal == "辅助 · "+antelopeTitle || e.eventNow(30) || e.eventNow(54) || e.assistTask != nil && e.assistTask.start.ID == antelopeID)
	}
	return false
}

// Before the survey is accepted there is no native event to resume from.
// Only a previously selected approach with its return ticket is resumable.
func antelopeFirstApproach(e *entity) bool {
	if e.aiActor.goal != "辅助 · "+antelopeTitle || e.eventNow(30) || e.eventNow(54) || e.eventDone(30) || e.eventDone(54) || preferredQuestFeather(e, 13065, 13045) < 0 {
		return false
	}
	switch e.floor {
	case 5000, 5001, 5106, 300, 30104, 30103, 30105, 5100, 30201, 30202, 30203, 30204, 30205, 31901, 31902:
		return true
	}
	return false
}

func (w *World) residentAntelope(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	active := e.eventNow(30) || e.eventNow(54) || antelopeFirstApproach(e)
	if !active && e.floor != 5000 && e.floor != 5001 && e.floor != 5106 && e.floor != 31706 || !w.residentIslandQuestReady(e) || !w.hasItem(e, 2548) && !e.eventNow(29) && !e.eventDone(29) && (!w.residentHuntReady(e, 1) || w.residentDownBlocked(e, 373) || w.residentSharedTrainingDanger(e, 373)) {
		return none, 0
	}
	r := e.aiActor.resident
	if r.lastScript == antelopeID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: antelopeID}) {
		return none, 0
	}
	a, _ := w.antelopePlan(e)
	if a.Reason != "" || a.GoldBudget > w.residentDiscretionaryGold(e) {
		return none, 0
	}
	if active {
		return a, 6
	}
	return a, 4.5
}
func (w *World) antelopeHash(e *entity) string {
	return w.antelopeInventory(e, w.countItem(e, 2548))
}
func (w *World) antelopeInventory(e *entity, eyes int) string {
	hash := fmt.Sprintf("antelope:%t%t%t%t%t%t/%d/%d/%d/%d/%d/%d", e.eventNow(29), e.eventDone(29), e.eventNow(30), e.eventDone(30), e.eventNow(54), e.eventDone(54), w.countItem(e, 2547), w.countItem(e, 2532), w.countItem(e, 2549), w.countItem(e, 13065), w.countItem(e, 13067), eyes)
	// Keep the old fingerprint when neither group ticket is present.
	if ford, dana := w.countItem(e, 13045), w.countItem(e, 13047); ford+dana > 0 {
		hash += fmt.Sprintf("/group/%d/%d", ford, dana)
	}
	return hash
}
func (w *World) antelopeCatalog(e *entity) proto.AssistScript {
	a, _ := w.antelopePlan(e)
	if !e.eventDone(29) {
		w.addAssistProduct(&a, 2551)
	}
	return a
}

var antelopeTickets = map[int]string{13065: "福村单人羽毛", 13045: "福村集体羽毛", 13067: "达那单人羽毛", 13047: "达那集体羽毛"}

func antelopeItems(legs []gemLeg) []int {
	var ids []int
	for _, l := range legs {
		switch {
		case l.route.Action == "feather":
			ids = append(ids, l.feather)
		case l.route.Action == "gate" && l.route.To == 31911:
			ids = append(ids, 2548)
		case l.route.Action == "exchange" && l.route.Item == 54:
			ids = append(ids, 2547)
		}
	}
	return ids
}

// Event 31 is common to all five reward choices. The manuscript checks
// one particular ring, which would exclude the other four exchanges.
func antelopeAfterBrothers(e *entity) bool {
	return e.eventDone(31) && !e.eventNow(31) && !e.eventNow(30) && !e.eventDone(30) && !e.eventNow(54) && !e.eventDone(54)
}

func (w *World) antelopePlan(e *entity) (proto.AssistScript, *gemTrip) {
	a := proto.AssistScript{ID: antelopeID, Native: true, Title: antelopeTitle, Category: "任务", Folder: "版本任务 › 1.82", Purpose: "五兄弟领奖后可带达那和福村羽毛飞往达那。也可单人从福村步行去达那，或带福村羽毛从达那巫女处出发。优先用单人羽毛，也可用同村集体羽毛，缺少时按需购买单人羽毛，每根 2000 石币。借原镜打真实之眼，交眼领衣，还镜领摩娜西普。", Steps: []string{"调查采石场", "借镜与七层狩猎", "领衣还镜换宠"}}
	fail := func(s string) (proto.AssistScript, *gemTrip) { a.Reason = s; return a, nil }
	if e.eventDone(54) {
		return fail("已完成还镜")
	}
	if e.party != nil || !e.eventDone(4) {
		return fail("请完成成人礼后单人出发")
	}
	if e.eventNow(69) && w.exBagEntries(e, 19621) == 0 {
		return fail("库伊会先发护身符，请先处理另一项委托")
	}
	if e.pets.freeCount() < 1 {
		return fail("请为摩娜西普留一个宠物空位")
	}
	eye, key := w.countItem(e, 2548), w.countItem(e, 2549)
	if w.hasItem(e, 2532) || w.countItem(e, 2547) > 1 || w.hasItem(e, 2547) != e.eventDone(30) {
		return fail("请核对借镜进度，仅原镜可换宠")
	}
	if !e.eventNow(30) && !e.eventDone(30) && (key > 0 || e.floor >= 31903 && e.floor <= 31909) || eye > 1 || key > 1 || e.eventNow(54) && !e.eventNow(30) && !e.eventDone(30) || e.eventDone(30) && !e.eventNow(54) || (e.eventNow(29) || e.eventDone(29)) && !e.eventDone(30) {
		return fail("请核对采石场委托和物品")
	}
	// Plan the peak number of occupied slots. A full bag after borrowing
	// or winning the eye is fine when the next hand-in releases a slot.
	slots := w.freeBagSlots(e)
	takeSlot := func() {
		slots--
		if slots < 0 {
			a.Reason = "请为黄金羚羊任务物资留出背包空间"
		}
	}
	m := &gemTrip{antelopeState: w.antelopeHash(e)}
	f := e.floor
	action := func(name, title string, id, x, y, to int) {
		l := gemLeg{title: title, route: activities.Route{Action: name, Floor: f, At: activities.Point{x, y}, To: to, Item: id}}
		if name == "feather" {
			l.feather = id
		}
		m.legs = append(m.legs, l)
		if to != 0 {
			f = to
		}
	}
	walk := func(id string) {
		legs := w.gemRoad(id)
		for len(legs) > 0 {
			r := legs[0].route
			if r.Floor == f && (f != 300 || id != antelopeManager || e.floor != 300 || e.x > 350 || r.To == 31901) && (f != 300 || id != "gems-dana-walk" || e.y >= 235 || r.To == 5100) {
				break
			}
			legs = legs[1:]
		}
		if len(legs) == 0 {
			a.Reason = "请核对所在地图和黄金羚羊路线"
			return
		}
		for _, l := range legs {
			if id == "gems-dana-walk" && l.route.Floor == 5100 {
				break
			}
			m.legs = append(m.legs, l)
			if l.route.To != 0 {
				f = l.route.To
			}
		}
	}
	door := func(x, y, to int) {
		g := w.game.Warps[f][[2]int{x, y}]
		if g.ToFloor != to || g.Period != "" || g.Free != "" {
			a.Reason = "请核对村庄入口"
		}
		action("walk", "前往羽毛商店", 0, x, y, to)
	}
	// Match useUp and the executor's bag order, including stacked tickets.
	stock := map[int][]int{}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if it := e.inv[slot]; it != nil && antelopeTickets[it.ID] != "" {
			stock[it.ID] = append(stock[it.ID], it.count())
		}
	}
	held := func(single int) int {
		if len(stock[single]) > 0 {
			return single
		}
		group := 13045
		if single == 13067 {
			group = 13047
		}
		if len(stock[group]) > 0 {
			return group
		}
		return 0
	}
	buy := func(id, x, y int) {
		if held(id) == 0 {
			takeSlot()
			action("buy", "购买单人羽毛", id, x, y, 0)
			a.GoldBudget += 2000
			stock[id] = []int{1}
		}
	}
	ford := func() {
		if f == 5000 && held(13065) == 0 {
			door(52, 30, 5001)
		}
		if f == 5001 {
			buy(13065, 25, 12)
			door(10, 15, 5000)
		}
	}
	fly := func(single, to int, village string) {
		id := held(single)
		if id == 0 || !playerFeatherFits(e, w.game.Items[id], to) {
			a.Reason = "请备好" + village + "单人或集体羽毛"
			return
		}
		if residentHasFreight(e) || w.automaticWarpBlocked(e) {
			a.Reason = "请先处理货物和飞行限制"
			return
		}
		stock[id][0]--
		if stock[id][0] == 0 {
			slots++
			stock[id] = stock[id][1:]
		}
		action("feather", antelopeTickets[id], id, 0, 0, to)
	}
	if f == 31706 {
		if !antelopeAfterBrothers(e) {
			return fail("请先完成五兄弟领奖，已有采石场委托请从原路线继续")
		}
		if held(13067) == 0 || held(13065) == 0 {
			return fail("请备好达那和福村羽毛后再从五兄弟领奖处出发")
		}
		fly(13067, 5106, "达那")
		if a.Reason != "" {
			return fail(a.Reason)
		}
		a.Steps = append([]string{"五兄弟领奖后飞往达那巫女处"}, a.Steps...)
	}
	quarry := func(first bool) {
		if f >= 31904 && f <= 31909 {
			return
		}
		if f != 31903 {
			if f != 31902 && (f != 31901 || key == 0) {
				walk(antelopeManager)
			}
			if key == 0 {
				takeSlot()
				if first && !e.eventNow(30) {
					action("request", "接采石场调查", 30, 9, 7, 0)
				} else {
					action("exchange", "补领钥匙", 0, 9, 7, 0)
				}
				key = 1
			}
			walk(antelopeDoor)
		}
		action("gate", "通过看门者", 0, 39, 4, 31904)
	}
	if !e.eventNow(54) {
		if !e.eventNow(30) {
			ford()
			if f == 5000 || f == 30104 || f == 30103 || f == 30105 || f == 300 && (held(13067) == 0 || e.y >= 235) {
				walk("gems-dana-walk")
			}
			if f == 5100 && held(13067) == 0 {
				door(22, 31, 5106)
			}
		}
		if f == 5106 {
			buy(13067, 16, 12)
		}
		quarry(true)
		walk(antelopeFirst)
		action("request", "接真实之眼委托", 54, 10, 8, 0)
	}
	if !e.eventDone(30) {
		if f == 31909 {
			fly(13065, 5000, "福村")
		}
		ford()
		walk(antelopeElder)
		takeSlot()
		action("exchange", "向库伊借原镜", 30, 15, 10, 0)
	}
	if !e.eventDone(29) {
		if !e.eventNow(29) {
			if f == 30600 {
				fly(13067, 5106, "达那")
			}
			quarry(false)
			if f <= 31907 {
				walk(antelopeEye)
				if eye == 0 {
					takeSlot()
					s := &gemSite{31907, 22, 25, 373, 1060, 2548, "真实之眼"}
					m.legs = append(m.legs, gemLeg{title: "七层挑战精灵的使者", site: s, route: activities.Route{Action: "encounter", Floor: s.floor, At: activities.Point{s.x, s.y}, Encounter: s.area}})
					eye = 1
				}
			}
			walk(antelopeReturn)
			action("request", "向精灵之石出示真实之眼", 29, 10, 8, 0)
		}
		if f != 31911 {
			if eye != 1 {
				return fail("请核对真实之眼")
			}
			if f != 31910 {
				walk(antelopeHahn)
				action("gate", "进入真知之间", 0, 11, 3, 31910)
			}
			walk(antelopeTruth)
			slots++
			action("gate", "交真实之眼", 0, 8, 9, 31911)
		} else if eye != 0 {
			return fail("请核对交眼进度")
		}
		walk(antelopeTree)
		takeSlot()
		action("exchange", "向精灵之木领衣", 29, 10, 6, 0)
	}
	if f == 31911 {
		fly(13065, 5000, "福村")
	}
	walk(antelopeElder)
	action("exchange", "归还原镜领摩娜西普", 54, 15, 10, 0)
	if a.Reason != "" {
		return fail(a.Reason)
	}
	if a.GoldBudget > e.char.Gold {
		return fail("购买单人羽毛石币不足")
	}
	a.MaterialIDs = antelopeItems(m.legs)
	for _, id := range a.MaterialIDs {
		name := antelopeTickets[id]
		switch id {
		case 2548:
			name = "真实之眼"
		case 2547:
			name = "心性之镜（原镜）"
		}
		a.Materials = append(a.Materials, name)
	}
	return a, m
}

var antelopeNPCs = map[[3]int]string{
	{30600, 15, 10}: "55ac1d8b1daf75e0b784c6c269528643915fc4f60fdae9ff772e1b59f5c7fe4b",
	{31902, 9, 7}:   "bc98b16aac68ce4c274492e0382fb1ad6460caeda7f2258206c39d4387dcbc82",
	{31903, 39, 4}:  "7ce04567a614706b2c97fc360b3a102bd0d8d6d840210d0aa8cd1d0e60f4aa27",
	{31909, 10, 8}:  "07b880fbed7578469d089c96cef6dbee718832d9d59c741a2be51066d5879748",
	{31909, 11, 3}:  "5ae59aee788064f8453a14623ec2de2e7c43f313deadb068d8c74a5fc4312f47",
	{31910, 8, 9}:   "e32e6e190cda755bacc4caa987667e9defca23a6c6d3aad746ee2c9714a1dfa8",
	{31911, 10, 6}:  "a73c4e9d7088b8ea160b0ac050dff5ab0a0e89b83acd19e0a73d0fd2f6b3cf8c",
}

func (w *World) antelopeMatches(e *entity, m *gemTrip) bool {
	if m == nil || len(m.legs) == 0 {
		return false
	}
	hash := w.antelopeHash(e)
	return m.antelopeState == hash || m.legs[0].site != nil && w.countItem(e, 2548) == 1 && m.antelopeState == w.antelopeInventory(e, 0)
}
func (w *World) stepAntelope(e *entity, t *playerAssistTask) {
	m := t.gems
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	if e.floor == 31706 && !antelopeAfterBrothers(e) || !w.antelopeMatches(e, m) || e.party != nil || e.pets.freeCount() < 1 {
		stop("请重新核对原镜、委托和宠物空位")
		return
	}
	l := m.legs[0]
	r := l.route
	id := r.Item
	if e.floor != r.Floor {
		stop("请重新确认黄金羚羊路线")
		return
	}
	if residentHasFreight(e) || w.automaticWarpBlocked(e) {
		for _, leg := range m.legs {
			if leg.route.Action == "feather" {
				stop("请先处理货物和飞行限制")
				return
			}
		}
	}
	t.sendStatus(e, "running", l.title, false)
	if w.tickFieldRecovery(e) {
		return
	}
	if p, s := e.fieldRecoveryPolicy(); s.paused {
		w.pausePlayerAssistUntil(e, s.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: p.resumeAt})
		return
	}
	next := func() { m.antelopeState = w.antelopeHash(e); m.advance() }
	x, y := r.At[0], r.At[1]
	goal := aiWaypoint{x: x, y: y, radius: 1}

	switch r.Action {
	case "walk", "encounter":
		w.stepJadeRoute(e, t, 2548)
		if l.site != nil && w.hasItem(e, 2548) {
			m.antelopeState = w.antelopeHash(e)
		}
		return
	case "buy":
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, t, r, goal)
			return
		}
		o := w.activityShopOffer(activities.Route{Floor: e.floor, At: r.At, NPC: fmt.Sprintf("genout/ss_%d_%d_%d", e.floor, x, y), Item: id})
		cost := 2000

		gold := e.char.Gold
		if o.shop == nil || o.good.price != cost || t.goldRemaining < cost || w.hasItem(e, id) || isResident(e) && w.residentDiscretionaryGold(e) < cost || !w.buyActivityShopItem(e, o) || !w.hasItem(e, id) || e.char.Gold != gold-cost {
			stop("无法按确认价格购买羽毛")
			return
		}
		t.goldRemaining -= cost
		next()
		return
	case "feather":
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			it := e.inv[i]
			if it != nil && it.ID == id && playerFeatherFits(e, w.itemDef(it), r.To) {
				w.useWarp(e, i, w.itemDef(it))
				if e.floor == r.To {
					next()
					return
				}
				break
			}
		}
		stop("请核对返程羽毛和飞行条件")
		return
	}

	n := w.mineNPC(e, x, y, antelopeNPCs[[3]int{e.floor, x, y}])
	if n == nil || n.hidden() || max(abs(e.x-x), abs(e.y-y)) > 2 {
		stop("请核对采石场任务人物")
		return
	}
	// Several unrelated commissions on the same pinned NPC use EventNo -1.
	// Check the first eligible block before talking, even if it changed en route.
	if r.Action == "exchange" || r.Action == "request" {
		_, block, event, _, ok := w.exSelect(e, n, 0)
		if r.Action == "request" {
			ok = ok && event == id
		} else {
			field, want := "GetItem", map[int]string{0: "2549", 30: "2547", 29: "2551"}[id]
			if id == 54 {
				field, want = "GetPet", "355"
			}
			got, _ := data.ArgField(block, field)
			ok = ok && event == -1 && want != "" && got == want
		}
		if !ok {
			stop("当前对话属于其他委托，请先核对：" + l.title)
			return
		}
	}
	step := activities.Step{Target: r, DialogueType: r.Action, DialogueEvent: id}
	switch r.Action {
	case "request":
		step.Target.Action = "exchange"
	case "exchange":
		step.DialogueEvent = -1
	}
	if (id == 30 || id == 0 && r.Action == "exchange" || id == 29 && r.Action == "exchange") && w.freeBagSlots(e) < 1 {
		stop("请留出任务物品空位")
		return
	}
	before := e.pets.Pets
	clothes := w.countItem(e, 2551)
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if win := e.window; r.To == 31910 && win != nil && win.npc == n.id && win.seq == seqNewWarpMan && win.cost == -1 && win.buttons == BtnYesNo && win.event == 1 {
		w.npcWindowReply(e.id, n.id, win.seq, BtnYes, "")
	}
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	ok := false
	switch r.Action {
	case "gate":
		ok = e.floor == r.To && (r.To != 31911 || !w.hasItem(e, 2548))
	case "request":
		ok = e.eventNow(id) && (id != 30 || w.hasItem(e, 2549))
	case "exchange":
		switch id {
		case 0:
			ok = w.hasItem(e, 2549)
		case 30:
			ok = e.eventDone(30) && w.countItem(e, 2547) == 1
		case 29:
			ok = e.eventDone(29) && w.countItem(e, 2551) == clothes+1
		case 54:
			for i, p := range e.pets.Pets {
				if before[i] == nil && p != nil && p.EnemyID == 355 && e.eventDone(54) && !w.hasItem(e, 2547) {
					w.finishPlayerAssistTask(e, "done", "已还原镜并领取摩娜西普")
					return
				}
			}
		}
	}
	if !ok {
		stop("请核对任务进度：" + l.title)
		return
	}
	next()
}

// Preview the next decision without the completed script occupying the
// resident. Keep the normal walking exit if a departure is unavailable.
func (w *World) canDepartBrothers(e *entity) bool {
	probe, actor, resident := *e, *e.aiActor, *e.aiActor.resident
	probe.aiActor, actor.resident, resident.script = &actor, &resident, nil
	_, score := w.residentAntelope(&probe)
	return score > 0
}
