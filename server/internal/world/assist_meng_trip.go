package world

import (
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const mengID = playerQuestPrefix + "meng-cave"

type mengRun struct {
	legs      []gemLeg
	signature string
	guard     *entity
}

func (m *mengRun) advance() { m.legs = m.legs[1:] }

// Compare the re-planned consumables with the actual unspent legs. A
// manual move during a pause cannot add a flight or replay a spent one.
func (m *mengRun) remainingItems() []int {
	var items []int
	for _, l := range m.legs {
		switch l.route.Action {
		case "feather":
			items = append(items, l.feather)
		case "exchange":
			if l.feather == 11 {
				items = append(items, 2420)
			}
			if l.feather == 10 {
				items = append(items, 2419)
			}
		}
	}
	return items
}
func mengReserved(e *entity, id int) bool {
	switch id {
	case 2419, 2420:
		return true
	case 13061, 13070, 13072, 13052, 13062, 1052, 2421:
		return e != nil && (e.eventNow(9) || e.assistTask != nil && e.assistTask.meng != nil)
	}
	return false
}
func (w *World) mengHash(e *entity) string {
	key := fmt.Sprintf("meng:%t%t%t%t%t%t%t%t/%d/%d/%d/%d/%d/%d", e.eventNow(9), e.eventNow(10), e.eventNow(11), e.eventNow(12), e.eventDone(9), e.eventDone(10), e.eventDone(11), e.eventDone(12), w.countItem(e, 2419), w.countItem(e, 2420), w.countItem(e, 13070), w.countItem(e, 13052), w.countItem(e, 13062), w.countItem(e, 13072))
	// Marina checkpoints predate the Samugir route. Keep their signature
	// byte-for-byte even if the player also owns an unrelated Samugir fare.
	// After the last flight neither route needs another ticket.
	if n := w.countItem(e, 13061); n > 0 && (!e.eventDone(10) || e.floor == 1300) && w.mengFromSamugir(e) {
		key += fmt.Sprintf("/sa%d", n)
	}
	return key
}
func (w *World) mengEntry(e *entity) proto.AssistScript { a, _ := w.mengPlan(e); return a }
func (w *World) residentMeng(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	sa := e.floor == 1000 && e.eventDone(38) && (w.hasItem(e, 2415) || w.hasItem(e, 2414))
	if e.floor != 2000 && !sa && !e.eventNow(9) || !w.residentIslandQuestReady(e) {
		return none, 0
	}
	r := e.aiActor.resident
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || pet.HP <= 0 || r.lastScript == mengID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: mengID}) {
		return none, 0
	}
	if !e.eventNow(9) && w.mmCavePriority(e) {
		return none, 0
	}
	a := w.mengEntry(e)
	if a.Reason != "" || a.GoldBudget > w.residentDiscretionaryGold(e) {
		return none, 0
	}
	// Never start a new Meng expedition while an owned spirit is in a
	// dedicated training campaign. Existing quests retain their priority.
	if !e.eventNow(9) && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && e.eventDone(70) && !e.eventNow(71) && e.pets != nil && e.inv != nil && w.hasItem(e, 19624) {
		if _, m, why := journeyPet(e); why == "" && m != nil && m.Owner == e.char.ID && m.Level < 79 {
			return none, 0
		}
	}
	// Keep an active commission ahead of fresh departures. An
	// unprepared new hunt should not displace a viable Shinzo route.
	if !e.eventNow(9) {
		// North 37 returns here with the flower. A quest-oriented resident
		// can carry on to Meng before starting an equally valued fresh mine.
		// Never divert paid mining work or an active Shinzo route.
		if sa && r.disposition.Style == "做任务" && e.eventDone(2) && w.hasItem(e, 2415) && w.hasItem(e, 2697) &&
			!e.eventNow(69) && !e.eventNow(70) && !w.hasItem(e, 2474) && !w.hasItem(e, 2477) && !w.hasItem(e, 2471) &&
			!residentHasFreight(e) && w.residentReadyForDangerRetry(e) && w.north37MengGuardsReady(e) {
			return a, 5
		}
		if !w.residentHuntEquipped(e) {
			if e.floor == 2000 && w.north34MengPrepared(e) && w.mengGuardsReady(e, false) {
				return a, 4.5
			}
			return a, 3
		}
		if e.eventNow(69) || e.eventNow(70) {
			return a, 3
		}
		return a, 4.5
	}
	return a, 6
}

func mengReward(event int) int {
	return map[int]int{11: 1052, 10: 2421, 9: 1357, 12: 2419}[event]
}

// Native commissions can be accepted and returned in either order.
// The catalog lists outstanding gifts even when the next step is manual.
// Event 12 gives temporary stones, never a final gift.
func (w *World) mengCatalogEntry(e *entity) proto.AssistScript {
	a := w.mengEntry(e)
	if k := w.mengKnowledge(e, a); k.Phase == "done" || k.Phase == "partial" || k.Phase == "unconfirmed" || k.Phase == "route" && e.assistTask != nil && e.assistTask.start.ID == mengID {
		a.Purpose = k.Next
	}
	if !e.eventDone(9) {
		for _, event := range []int{11, 10, 9} {
			if !e.eventDone(event) {
				w.addAssistProduct(&a, mengReward(event))
			}
		}
	}
	return a
}

func (w *World) mengFromSamugir(e *entity) bool {
	// A confirmed return takes precedence even if the player has moved
	// to a different departure village since collecting both stones.
	var remaining []int
	if task := e.assistTask; task != nil && task.meng != nil {
		remaining = task.meng.remainingItems()
	} else if cp := e.assistOffer; cp != nil && cp.Assist != nil && cp.Program == mengID {
		remaining = cp.Assist.Command.ConfirmItems
	}
	for _, id := range remaining {
		if id == 13061 || id == 13062 {
			return id == 13061
		}
	}
	if e.floor == 1000 || e.floor == 2000 {
		return e.floor == 1000
	}
	return w.hasItem(e, 13061) && (!w.hasItem(e, 13062) || e.eventDone(38) && (w.hasItem(e, 2414) || w.hasItem(e, 2415)))
}

// Only the ordered three-commission path is automatic. Other valid legacy
// combinations are left to the individual guides.
func (w *World) mengPlan(e *entity) (proto.AssistScript, *mengRun) {
	a := proto.AssistScript{ID: mengID, Native: true, Title: "梦德洞窟", Category: "任务", Folder: "版本任务 › 1.82", Purpose: "单人从渔村或萨村接三村委托，步行过桥需挑战愿藏，七层挑战悟，向族长取两块保护石，按卡坦、霍特尔、柯尔克顺序回村领奖。", Steps: []string{"三村委托", "盗贼基地七层", "返还保护石并领奖"}}
	fail := func(s string) (proto.AssistScript, *mengRun) { a.Reason = s; return a, nil }
	if e.party != nil || e.char.Level < 30 || !e.eventDone(4) {
		return fail("请单人完成成人仪式并达到30级")
	}
	if e.eventDone(9) {
		return fail("已领柯尔克谢礼")
	}
	h, k := w.countItem(e, 2419), w.countItem(e, 2420)
	phase := 0
	switch {
	case e.eventDone(10) && e.eventDone(11) && e.eventDone(12) && e.eventNow(9) && h+k == 0:
		phase = 6
	case e.eventDone(11) && e.eventNow(9) && e.eventNow(10) && h == 1 && k == 0:
		phase = 5
	case e.eventDone(10) || e.eventDone(11) || e.eventDone(12):
		return fail("请按分段指引核对交件顺序")
	case e.eventNow(11) && e.eventNow(10) && e.eventNow(9) && h == 1 && k == 1:
		phase = 4
	case h+k != 0:
		return fail("请核对两块保护石，避免重复交付")
	case e.eventNow(11) && e.eventNow(10) && e.eventNow(9):
		phase = 3
	case e.eventNow(11):
		return fail("请核对卡坦委托")
	case e.eventNow(10) && e.eventNow(9):
		phase = 2
	case e.eventNow(10):
		return fail("请核对霍特尔委托")
	case e.eventNow(9):
		phase = 1
	}
	a.Progress = [...]string{4: "归还两块保护石", 5: "归还霍特尔保护石", 6: "领取柯尔克谢礼"}[phase]
	m := &mengRun{signature: w.mengHash(e)}
	f := e.floor
	walk := func(id string) {
		legs := w.gemRoad(id)
		for len(legs) > 0 && legs[0].route.Floor != f {
			legs = legs[1:]
		}
		if len(legs) == 0 {
			a.Reason = "请核对梦德路线和所在地图"
			return
		}
		m.legs = append(m.legs, legs...)
		f = legs[len(legs)-1].route.Floor
	}
	action := func(name, title string, id, x, y, to int) {
		m.legs = append(m.legs, gemLeg{title: title, feather: id, route: activities.Route{Action: name, Floor: f, At: activities.Point{x, y}, To: to}})
		if to != 0 {
			f = to
		}
	}
	// Price replacements against the remaining bag, including slots freed
	// by outbound flights. A stacked ticket occupies its slot until the last use.
	sa := w.mengFromSamugir(e)
	bag := *e.inv
	probe := *e
	probe.inv = &bag
	buy := func(id, shop, x, y, price int) {
		if w.countItem(&probe, id) > 0 {
			return
		}
		if f != shop {
			a.Reason = "请先到对应村庄备齐返程羽毛"
			return
		}
		if sa && w.sotReplacement(e, sotShop(9, shop)).shop == nil {
			a.Reason = "请核对单人羽毛柜台与售价"
			return
		}
		if w.addItem(&bag, &Item{ID: id, Pile: 1}) < 0 {
			a.Reason = "请为返程羽毛腾出背包空间"
			return
		}
		a.GoldBudget += price
		action("buy", "补齐返程羽毛", id, x, y, 0)
	}
	fly := func(id, to int, name string) {
		if f == to {
			return
		}
		if reason := w.protectPlayerQuestFeather(e, activities.Step{Target: activities.Route{Action: "feather", To: to}}).Blocked; reason != "" {
			a.Reason = reason
			return
		}
		if !playerFeatherFits(e, w.game.Items[id], to) {
			a.Reason = "请核对返程羽毛资料"
			return
		}
		a.Materials = append(a.Materials, name)
		a.MaterialIDs = append(a.MaterialIDs, id)
		action("feather", name, id, 0, 0, to)
		if slot := residentFreightFeatherItemSlot(&probe, id); slot >= 0 {
			previewFeatherUse(&bag, slot)
		} else {
			a.Reason = "请核对返程羽毛和背包空间"
		}
	}
	// A foot return begins after reaching Katan, or after the chief
	// if the character holds the first flight. It never replaces an
	// approved ticket purchase on the outbound journey.
	returning := phase == 4 && (f == 1400 || f == 11107 && w.hasItem(e, 13070)) ||
		phase == 5 && (f == 1400 || f == 1300 || f == 100 && e.y <= 296) ||
		phase == 6 && (f == 1300 || f == 100 && e.y <= 296)
	walkHome := returning && (phase == 6 && f == 100 || !w.hasItem(e, 13061) && !w.hasItem(e, 13062))
	walkHotter := returning && f != 1300 && phase <= 5 && !w.hasItem(e, 13072) && (sa || !w.hasItem(e, 13052))
	if !walkHome && (phase <= 5 || f == 1300) {
		if sa {
			buy(13061, 1000, 94, 101, 2000)
		} else {
			buy(13062, 2000, 67, 62, 2000)
		}
	}
	hotter, name := 13052, "霍特尔全队羽毛（单人使用）"
	if sa || w.hasItem(e, 13072) {
		hotter, name = 13072, "霍特尔单人羽毛"
	} else if !walkHotter && (phase < 5 || phase == 5 && f != 1300) {
		buy(13052, 2000, 67, 62, 7500)
	}
	if !walkHotter && sa && phase >= 2 && (phase < 5 || phase == 5 && f != 1300) && !w.hasItem(e, 13072) {
		return fail("请先备好霍特尔单人羽毛")
	}
	if phase == 0 && f != 1000 && f != 2000 && f != 100 && f != 1200 && (f < 10101 || f > 10103) {
		return fail("请从渔村或萨村出发")
	}
	kirk := func() {
		if f == 1000 || f == 100 && (sa || e.x > 318) {
			walk("meng-samugir")
		} else {
			walk("meng-marina")
		}
	}
	if phase == 0 {
		kirk()
		walk(mengKirk)
		action("request", "柯尔克村姑", 9, 97, 75, 0)
	}
	if phase <= 1 {
		if sa && f == 1200 && w.hasItem(e, 13072) {
			fly(13072, 1300, "霍特尔单人羽毛")
		}
		if f != 1300 && !(sa && f == 1302) {
			if f != 100 || e.y >= 297 {
				walk("meng-bridge")
				action("battle", "愿藏桥", 0, 472, 297, 0)
			}
			walk("meng-hotter")
		}
		if sa {
			if f == 1302 || !w.hasItem(&probe, 13072) {
				if !w.sotCHotelDoors() {
					return fail("请核对霍特尔商店出入口")
				}
				if f != 1302 {
					action("walk", "进入霍特尔商店", 0, 33, 42, 1302)
				}
				buy(13072, 1302, 14, 15, 2000)
				action("walk", "返回霍特尔村", 0, 15, 21, 1300)
			}
			walk("meng-hotter-local")
		}
		action("request", "霍特尔村姑", 10, 65, 65, 0)
	}
	if phase <= 2 {
		if sa && f == 1300 && w.hasItem(e, 13070) {
			fly(13070, 1400, "卡坦单人羽毛")
		} else {
			walk("meng-katan")
		}
		buy(13070, 1400, 75, 102, 2000)
		walk(mengYouth)
		action("request", "卡坦年轻人", 11, 71, 76, 0)
	}
	if phase <= 3 {
		if phase == 3 {
			buy(13070, 1400, 75, 102, 2000)
		}
		if f == 1400 || f == 100 {
			walk("meng-desert")
			walk(mengThief)
			action("gate", "在卡坦有梦德", 0, 443, 127, 11101)
		}
		if f != 11107 || e.y >= 41 {
			walk("meng-base")
			action("battle", "挑战悟", 0, 22, 41, 0)
		}
		walk("meng-chief")
		action("exchange", "梦德族长", 12, 24, 6, 0)
		if w.addItem(&bag, &Item{ID: 2419}) < 0 || w.addItem(&bag, &Item{ID: 2420}) < 0 {
			return fail("请为两块保护石腾出背包空间")
		}
	}
	if phase == 4 && f != 1400 && !w.hasItem(e, 13070) {
		return fail("请备齐卡坦羽毛或自行到卡坦")
	}
	if phase <= 4 {
		fly(13070, 1400, "卡坦单人羽毛")
		if w.freeBagSlots(&probe) < 1 {
			return fail("请为谢礼腾出背包空间")
		}
		walk(mengYouth)
		action("exchange", "归还卡坦保护石", 11, 71, 76, 0)
		a.Materials = append(a.Materials, "卡坦保护石")
		a.MaterialIDs = append(a.MaterialIDs, 2420)
	}
	if phase <= 5 {
		if walkHotter {
			if !w.mengReturnWalk(e, m, f, 1300) {
				return fail("请核对卡坦至霍特尔道路")
			}
			f = 1300
		} else {
			fly(hotter, 1300, name)
		}
		if w.freeBagSlots(&probe) < 1 {
			return fail("请为谢礼腾出背包空间")
		}
		walk("meng-hotter-local")
		action("exchange", "归还霍特尔保护石", 10, 65, 65, 0)
		a.Materials = append(a.Materials, "霍特尔保护石")
		a.MaterialIDs = append(a.MaterialIDs, 2419)
	}
	if walkHome {
		if !w.mengReturnWalk(e, m, f, 1200) {
			return fail("请核对返村道路和愿藏桥战力")
		}
		f = 1200
	} else if f == 1300 {
		if sa {
			fly(13061, 1000, "萨姆吉尔单人羽毛")
		} else {
			fly(13062, 2000, "渔村单人羽毛")
		}
	}
	if w.freeBagSlots(&probe) < 1 {
		return fail("请为谢礼腾出背包空间")
	}
	if f != 1200 {
		kirk()
	}
	walk(mengKirk)
	action("exchange", "柯尔克谢礼", 9, 97, 75, 0)
	if a.Reason != "" {
		return a, nil
	}
	if e.char.Gold < a.GoldBudget {
		return fail(fmt.Sprintf("补齐羽毛需要 %d 石币", a.GoldBudget))
	}
	a.Steps[0] = m.legs[0].title
	if phase >= 4 {
		if walkHotter {
			a.Progress += " · 步行到霍特尔"
		}
		if walkHome {
			a.Progress += " · 步行过愿藏桥返村"
		}
	}
	return a, m
}

var mengNPCs = map[[3]int]string{
	{100, 443, 127}: "ebcab43d85d0d115337fdfcaae3f97b37c7ac2bab3dfbf3783f94403a15bbacf",
	{100, 472, 297}: "f20eccc284ff013195f52a5d011f4a2d999044c5ad887abc46cde0b9fbfa78b3",
	{1200, 97, 75}:  "b33a044fca11a111486b5f768d341d6d02c69d7d55c6ac7f59dd85ce6ba1a1d3",
	{1300, 65, 65}:  "a0fcb73023f01f020d0ec2db09e12bb9544a77987a1c9342b7fc2399d651ab6f",
	{1400, 71, 76}:  "ce51ecf77acd1553999e061eff20ccd1b724e205378502df49fc6eb4cf86c0e9",
	{11107, 24, 6}:  "5507571dd0d5cd12e044781a9ed40b612dffe398adbdd387ca1e8939fb3e7f3c",
	{11107, 22, 41}: "ffe0439bb3f4a7a875a4d66a95ea4470a386fbc4a8393d7dddcf57f7e0233301",
	{11107, 23, 41}: "de72e014e2fe3240f4d69b3b2c1db1441a2166be513e2527cb57564133668ffb",
}

func (w *World) stepMeng(e *entity, t *playerAssistTask) {
	m := t.meng
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	signature := w.mengHash
	if t.start.ID == yamTripID {
		signature = w.yamTripHash
	}
	if len(m.legs) == 0 || e.party != nil || signature(e) != m.signature {
		stop("委托或物资变化，请重新确认")
		return
	}
	l := m.legs[0]
	r := l.route
	id := l.feather
	if e.floor != r.Floor {
		stop("请重新确认梦德路线")
		return
	}
	if residentHasFreight(e) || w.automaticWarpBlocked(e) {
		for _, leg := range m.legs {
			if leg.route.Action == "feather" {
				stop(w.protectPlayerQuestFeather(e, activities.Step{Target: leg.route}).Blocked)
				return
			}
		}
	}
	t.sendStatus(e, "running", l.title, false)
	if w.tickGuardRecovery(e, t) {
		return
	}
	if p, s := e.fieldRecoveryPolicy(); s.paused {
		w.pausePlayerAssistUntil(e, s.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: p.resumeAt})
		return
	}
	next := func() { m.signature = signature(e); m.advance() }
	x, y := r.At[0], r.At[1]
	goal := aiWaypoint{x: x, y: y, radius: 1}
	switch r.Action {
	case "arrive":
		w.finishPlayerAssistTask(e, "done", l.title)
		return
	case "walk":
		if r.To == 0 && e.x == x && e.y == y {
			m.advance()
			return
		}
		w.walkPlayerAssistRouteStep(e, t, r, aiWaypoint{x: x, y: y, exitFloor: r.To}, func() {
			if r.To != 0 && e.floor == r.To {
				m.advance()
			}
		})
		return
	case "buy":
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, t, r, goal)
			return
		}
		o := w.activityShopOffer(activities.Route{Floor: e.floor, At: r.At, NPC: fmt.Sprintf("genout/ss_%d_%d_%d", e.floor, x, y), Item: id})
		if id == 13061 || id == 13072 || t.start.ID == yamTripID {
			o = w.sotReplacement(e, sotShop(9, e.floor))
		}
		cost := 2000
		if id == 13052 {
			cost = 7500
		}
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
	n := w.mineNPC(e, x, y, mengNPCs[[3]int{e.floor, x, y}])
	// The reference event12 says 风之竖琴 instead of 风的竖琴 in
	// a separate quest. Pin both files without relaxing the exchange.
	if n == nil && e.floor == 11107 && x == 24 && y == 6 && id == 12 {
		n = w.mineNPC(e, x, y, "6853b6ab3725abdd74c3a5022fb37af730118e954a6242ecd3de1a157050cb9c")
	}
	if n == nil {
		stop("请核对梦德任务人物")
		return
	}
	if r.Action == "battle" && n.hidden() {
		m.advance()
		return
	}
	if n.hidden() {
		stop("任务人物暂时不在")
		return
	}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	step := activities.Step{Target: r, DialogueEvent: id, DialogueType: r.Action}
	reward := mengReward(id)
	before := w.countItem(e, reward)
	switch r.Action {
	case "battle":
		if w.npcEnemyBusy(n) {
			w.waitForAssistGuard(e, n)
			return
		}
		if w.belowEncounterHP(e, 65) {
			w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 65), "请先恢复体力", assistResumeCondition{encounterHP: 65})
			return
		}
		m.guard = n
	case "gate":
		step.Target.Keyword = "在卡坦有梦德"
	case "request":
		step.Target.Action = "exchange"
	case "exchange":
		if w.freeBagSlots(e) < 1 || id == 12 && w.freeBagSlots(e) < 2 {
			stop("请为奖励腾出背包空间")
			return
		}
	}
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	switch r.Action {
	case "battle":
		if e.fight == nil || e.fight.room.npc != n {
			stop("未能发起挑战")
		}
		return
	case "gate":
		if e.floor != 11101 {
			stop("未能进入盗贼基地")
			return
		}
	case "request":
		if !e.eventNow(id) {
			stop("未能接取委托")
			return
		}
	case "exchange":
		if w.countItem(e, reward) != before+1 || id == 12 && w.countItem(e, 2420) != 1 || id != 12 && !e.eventDone(id) || id == 11 && (w.hasItem(e, 2420) || !w.hasItem(e, 2419)) || id == 10 && (w.hasItem(e, 2419) || !e.eventDone(12)) {
			stop("请核对保护石与谢礼")
			return
		}
		if id == 9 {
			w.finishPlayerAssistTask(e, "done", "已领柯尔克谢礼")
			return
		}
	}
	next()
}

// North 34 continues from the mine via Marina. Judge the two guards
// on this route separately from the repeated fire hunt.
func (w *World) north34MengPrepared(e *entity) bool {
	return !e.eventNow(69) && !e.eventNow(70) && e.aiActor.resident.disposition.Style == "做任务" &&
		e.eventDone(4) && w.hasItem(e, 2474) && w.hasItem(e, 2477) && !w.hasItem(e, 2471) &&
		!residentHasFreight(e) && w.residentReadyForDangerRetry(e) && w.residentHuntProtection(e) &&
		w.sotBridgeCanPass(e)
}

func (w *World) north37MengGuardsReady(e *entity) bool {
	return w.mengGuardsReady(e, w.hasItem(e, 13072))
}

func (w *World) mengGuardsReady(e *entity, skipBridge bool) bool {
	if _, next := sotProgress(e); next != 0 {
		return false
	}
	for _, at := range [][3]int{{100, 472, 297}, {11107, 22, 41}} {
		if at[0] == 100 && skipBridge {
			continue
		}
		n := w.mineNPC(&entity{floor: at[0]}, at[1], at[2], mengNPCs[at])
		if n == nil || !w.npcEnemyValid(n) || w.guardAttackRisk(e, n, n.name) != "" {
			return false
		}
	}
	return true
}
