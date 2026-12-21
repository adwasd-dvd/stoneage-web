package world

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	haroID   = playerQuestPrefix + "haro-herb"
	haroFare = 2000
)

type haroPhase int

const (
	haroBuy haroPhase = iota + 1
	haroRequest
	haroCollect
	haroReturn
	haroDeliver
)

// 塔姆塔姆的草药 (s2-f3bc5f1b10cd). These are walk hints, not warps.
var haroAscent = map[int]activities.Route{
	3110:  {Floor: 3110, At: activities.Point{15, 21}, To: 3100},
	3100:  {Floor: 3100, At: activities.Point{85, 79}, To: 200, Checkpoints: []activities.Point{{52, 59}, {59, 69}, {68, 83}, {78, 79}}},
	200:   {Floor: 200, At: activities.Point{452, 163}, To: 20101, Checkpoints: []activities.Point{{487, 94}, {470, 106}, {465, 128}, {457, 148}}},
	20101: {Floor: 20101, At: activities.Point{13, 4}, To: 20102, Checkpoints: []activities.Point{{23, 61}, {17, 46}, {19, 34}, {28, 30}, {28, 15}, {19, 9}}},
	20102: {Floor: 20102, At: activities.Point{20, 8}, To: 20103, Checkpoints: []activities.Point{{14, 41}, {19, 26}}},
	20103: {Floor: 20103, At: activities.Point{14, 32}, To: 20104, Checkpoints: []activities.Point{{27, 11}, {24, 21}, {25, 28}, {20, 38}}},
	20104: {Floor: 20104, At: activities.Point{23, 19}, To: 20105, Checkpoints: []activities.Point{{27, 18}, {30, 9}, {21, 8}, {13, 15}, {20, 21}}},
}

// 南岛合集 35, lines 2558–2673. Use the eastern village gate, not
// the ring quest's western gate. The old buy/request phases still own the
// ticket decision; these two walking legs cannot spend any materials.
var haroRoad = map[int]activities.Route{
	3000: {Floor: 3000, At: activities.Point{73, 57}, To: 200, Checkpoints: []activities.Point{{87, 88}, {86, 73}, {79, 59}}},
	200:  {Floor: 200, At: activities.Point{480, 94}, To: 3100, Checkpoints: []activities.Point{{579, 314}, {570, 310}, {552, 309}, {537, 305}, {538, 286}, {546, 272}, {541, 253}, {530, 234}, {515, 216}, {505, 202}, {491, 185}, {484, 162}, {470, 146}, {461, 134}, {474, 115}, {478, 106}, {487, 99}}},
}

func (w *World) haroAfterDragon(e *entity) bool {
	road, ok := haroRoad[e.floor]
	if !ok || !e.eventDone(17) || e.eventNow(1) || e.eventDone(1) || !(w.hasItem(e, 2460) || w.hasItem(e, 2461) || w.hasItem(e, 2462)) {
		return false
	}
	for _, p := range road.Checkpoints {
		if max(abs(e.x-p[0]), abs(e.y-p[1])) <= 20 {
			return true
		}
	}
	return false
}

func haroInVillage(e *entity) bool { return e.floor == 3100 || e.floor == 3110 }

func (w *World) haroFeather(e *entity) int {
	return preferredQuestFeather(e, 13069, 13049)
}

// Only the single ticket is sold by the approved 2000-stone offer.
func (w *World) haroTicket(e *entity) int {
	if i := w.haroFeather(e); i >= 0 {
		return e.inv[i].ID
	}
	return 13069
}

// Do not infer authorization from the herb alone. It also belongs to salt86_01.
func (w *World) haroProgress(e *entity) (haroPhase, string) {
	switch {
	case e.eventDone(1):
		return 0, "已完成村庄小姑娘的委托"
	case e.party != nil || (!(haroInVillage(e) && w.hasItem(e, 2401)) && (residentHasFreight(e) || w.automaticWarpBlocked(e))):
		return 0, "请先离队并处理货物与传送会丢失的物品"
	case e.eventNow(87) || e.eventDone(87) && !w.hasItem(e, 20122):
		return 0, "盐矿任务也使用香草，请手动确认用途"
	case w.hasItem(e, 2401):
		if !e.eventNow(1) || w.countItem(e, 2401) != 1 {
			return 0, "请先核对委托和香草数量"
		}
		if haroInVillage(e) {
			return haroDeliver, ""
		}
		if e.floor != 20105 || w.haroFeather(e) < 0 {
			return 0, "请携香草回到塔姆塔姆村"
		}
		return haroReturn, ""
	case w.hasItem(e, 1984) || w.hasItem(e, 1982) && w.hasItem(e, 1983):
		return 0, "请先处理医生的药粉任务"
	case !e.eventNow(1) && !haroInVillage(e) && !w.haroAfterDragon(e):
		return 0, "请先到塔姆塔姆村"
	case w.haroFeather(e) < 0:
		if e.floor != 3100 && !w.haroAfterDragon(e) {
			return 0, "请先回塔姆塔姆村备好单人或集体羽毛"
		}
		if w.freeBagSlots(e) < 2 || e.char.Gold < haroFare {
			return 0, "请预留两格背包和 2000 石币"
		}
		return haroBuy, ""
	case w.freeBagSlots(e) < 1:
		return 0, "请为香草留一格背包"
	case !e.eventNow(1):
		return haroRequest, ""
	}
	if _, ok := haroAscent[e.floor]; !ok && e.floor != 20105 || e.floor == 200 && max(abs(e.x-470), abs(e.y-128)) > 85 {
		return 0, "请回到塔姆塔姆村或哈罗山路线"
	}
	return haroCollect, ""
}

func (w *World) haroEntry(e *entity) (proto.AssistScript, haroPhase) {
	phase, reason := w.haroProgress(e)
	a := proto.AssistScript{ID: haroID, Title: "塔姆塔姆的草药 · 上山取药与交付", Category: "任务", Folder: "版本任务 › 1.82", Native: true, Reason: reason,
		Purpose: "单人从塔姆塔姆村出发，取药后飞回交给小姑娘。不要指定香草补血。", Steps: []string{"备好单人或集体羽毛，向小姑娘接取委托", "上哈罗山五层找医生取药", "回村交药，领取老爷爷的护身符"},
		MaterialIDs: []int{2401}, Materials: []string{"交出哈罗的香草 1 株"}}
	if phase != 0 && w.haroAfterDragon(e) {
		a.Purpose = "龙洞领奖返加加后，步行到塔姆塔姆村接委托。取药后用塔姆塔姆村羽毛返村交药。"
		a.Steps = append([]string{"从加加村经南岛步行至塔姆塔姆村"}, a.Steps...)
	}
	if phase == haroBuy {
		a.GoldBudget = haroFare
		a.Ticket = "塔姆塔姆村单人羽毛"
	}
	if phase != haroDeliver {
		id := w.haroTicket(e)
		a.MaterialIDs = append(a.MaterialIDs, id)
		label := "使用塔姆塔姆村单人羽毛 1 根"
		if id == 13049 {
			label = "使用塔姆塔姆村集体羽毛 1 根"
		} else if phase == haroBuy {
			label += "（先在村里花 2000 石币购买）"
		}
		a.Materials = append(a.Materials, label)
	}
	return a, phase
}

func (w *World) haroNPC(doctor bool) (activities.Route, *entity) {
	r := activities.Route{Floor: 3110, At: activities.Point{16, 15}, Action: "exchange", NPC: "jaruga/event/event01_1"}
	digest := "5796e1959818c93de976f5d59800cbe8f4b1ec6fd54efc1cc931b593c1a28e7c"
	if doctor {
		r = activities.Route{Floor: 20105, At: activities.Point{16, 20}, Action: "exchange", NPC: "jaruga/event/event01_2"}
		digest = "0262c80de283e7226bffaca13b4f3bb2045cbc7c6c1886b34c0c861067306036"
	}
	n := w.residentActivityNPC(r)
	if n == nil || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != digest {
		return r, nil
	}
	return r, n
}

func (w *World) haroReady(e *entity, phase haroPhase) bool {
	if _, n := w.haroNPC(false); n == nil {
		return false
	}
	if phase == haroDeliver {
		return true
	}
	id := w.haroTicket(e)
	d := w.game.Items[id]
	want := "0 3100 81 70"
	if id == 13049 {
		want = "1 3100 81 70"
	}
	if d == nil || d.UseFunc != "ITEM_useWarp" || strings.Join(strings.Fields(d.Argument), " ") != want {
		return false
	}
	_, n := w.haroNPC(true)
	return n != nil
}

func (w *World) buyHaroFeather(e *entity, t *playerAssistTask) bool {
	if t.goldRemaining < haroFare || e.aiActor != nil && w.residentDiscretionaryGold(e) < haroFare {
		return false
	}
	for _, n := range w.floors[3100] {
		if n.npc == nil || n.hidden() || n.npc.Function != "ItemShop" || n.x != 83 || n.y != 72 {
			continue
		}
		goods := w.buyerShopGoods(e, n)
		if len(goods) == 0 || goods[0].def == nil || goods[0].def.ID != 13069 || goods[0].price != haroFare || goods[0].fame > 0 {
			return false
		}
		w.face(e, n)
		if !w.shopBuy(e, n, "1|1") {
			return false
		}
		t.goldRemaining = 0
		return w.haroFeather(e) >= 0
	}
	return false
}

func (w *World) haroKnowledge(e *entity) *questKnowledge {
	a, phase := w.haroEntry(e)
	k := &questKnowledge{Quest: a.Title, Phase: "unconfirmed", Next: a.Reason, Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	if phase == 0 {
		if e.eventDone(1) {
			k.Phase = "done"
		}
		return k
	}
	k.NeedFree = 1
	switch phase {
	case haroBuy:
		k.Phase, k.Next, k.NeedFree = "buy", "在塔姆塔姆村找少女，用 2000 石币买一张单人羽毛", 2
	case haroRequest:
		k.Phase, k.Next = "request", "进屋找小姑娘接委托，留好回村羽毛"
	case haroCollect:
		k.Phase, k.Next = "collect", "上哈罗山五层向医生领取香草"
	case haroReturn:
		k.Phase, k.Next, k.NeedFree = "return", "用羽毛飞回塔姆塔姆村，保留香草交药", 0
	case haroDeliver:
		k.Phase, k.Next, k.NeedFree = "deliver", "向小姑娘交出一株香草，领取老爷爷的护身符", 0
	}
	if w.haroAfterDragon(e) {
		k.Phase = "walk"
		if e.floor == 3000 {
			k.Next = "从加加村（73,57）出村，经南岛步行到塔姆塔姆村。" + k.Next
		} else {
			k.Next = "沿南岛步行到塔姆塔姆村东门（480,94）。" + k.Next
		}
	}
	return k
}

func (w *World) stepHaro(e *entity, t *playerAssistTask) {
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	phase, reason := w.haroProgress(e)
	if reason != "" {
		stop(reason)
		return
	}
	if phase != t.haro || phase != haroDeliver && countIntValue(t.start.ConfirmItems, w.haroTicket(e)) != 1 {
		stop("委托或物品已变化，请重新确认草药任务")
		return
	}
	if (phase == haroBuy || phase == haroRequest) && w.haroAfterDragon(e) {
		r := haroRoad[e.floor]
		t.sendStatus(e, "running", "步行前往塔姆塔姆村接草药委托", false)
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To})
		return
	}
	t.sendStatus(e, "running", [...]string{"", "向少女购买回村羽毛", "向小姑娘接取委托", "前往哈罗山五层取药", "使用羽毛返回塔姆塔姆村", "向小姑娘交药"}[phase], false)
	if phase == haroCollect && e.floor != 20105 || e.floor == 3100 && (phase == haroRequest || phase == haroDeliver) {
		r := haroAscent[e.floor]
		if phase != haroCollect {
			r = activities.Route{Floor: 3100, At: activities.Point{44, 55}, To: 3110, Checkpoints: []activities.Point{{69, 76}, {55, 74}, {52, 60}}}
		}
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To})
		return
	}
	if phase == haroBuy {
		goal := aiWaypoint{x: 82, y: 72}
		if !goal.reached(e.x, e.y) {
			w.walkPlayerAssistRoute(e, t, activities.Route{Floor: 3100, At: activities.Point{82, 72}}, goal)
			return
		}
		if !w.haroReady(e, phase) || !w.buyHaroFeather(e, t) {
			stop("羽毛补给条件或任务数据已变化")
			return
		}
		t.haro = haroRequest
		if e.eventNow(1) {
			t.haro = haroCollect
		}
		return
	}
	if phase == haroReturn {
		if !w.haroReady(e, phase) {
			stop("返程数据已变化")
			return
		}
		w.itemUse(e, w.haroFeather(e), 0)
		if e.floor != 3100 || e.x != 81 || e.y != 70 {
			stop("未能飞回塔姆塔姆村")
			return
		}
		t.haro = haroDeliver
		return
	}
	route, n := w.haroNPC(phase == haroCollect)
	if n == nil {
		stop("委托人或医生的对话已变化")
		return
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, route, goal)
		return
	}
	step := activities.Step{Target: route, DialogueType: "exchange", DialogueEvent: 1}
	if phase == haroRequest {
		step.DialogueType = "request"
	}
	if phase == haroCollect {
		step.DialogueEvent = -1
	}
	before := w.countItem(e, 2427)
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	if result.refused != "" {
		stop(result.describe("委托未受理"))
		return
	}
	switch {
	case phase == haroRequest && e.eventNow(1):
		t.haro = haroCollect
	case phase == haroCollect && w.countItem(e, 2401) == 1:
		t.haro = haroReturn
	case phase == haroDeliver && e.eventDone(1) && !w.hasItem(e, 2401) && w.countItem(e, 2427) == before+1:
		msg := "已交药并获得老爷爷的护身符"
		if !isResident(e) && !e.eventDone(6) && !e.eventDone(20) && !e.eventDone(21) && janFeather(e) < 0 && w.poolItemCount(e, activities.ContractItem{ID: 13066}) > 0 {
			const tip = "若打算从哥亚山接牧场和强恩，取卡鲁票时可一并取出寄放的奇喀喀羽毛。训练手镯会阻止回记录点"
			msg += "。" + tip
			w.sysMsg(e, tip, colorYellow)
		}
		w.finishPlayerAssistTask(e, "done", msg)
	default:
		stop("草药委托未按预期推进，请检查对话和背包")
	}
}

func dragonReturnLanding(floor, x, y int) bool {
	return floor == 3000 && x == 94 && y == 97
}

func (w *World) residentHaro(e *entity) (proto.AssistScript, float64) {
	// Only bid at the actual feather landing. Do not redirect residents
	// on unrelated trips across the island.
	landing := dragonReturnLanding(e.floor, e.x, e.y) && e.aiActor.resident.lastScript == dragonReturnID && w.now().Before(e.aiActor.resident.followUpUntil) && w.haroAfterDragon(e)
	if !haroInVillage(e) && !e.eventNow(1) && !landing || !w.residentIslandQuestReady(e) {
		return proto.AssistScript{}, 0
	}
	a, phase := w.haroEntry(e)
	r := e.aiActor.resident
	if phase == 0 || !w.haroReady(e, phase) || w.residentDiscretionaryGold(e) < a.GoldBudget ||
		r.lastScript == haroID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: haroID}) {
		return proto.AssistScript{}, 0
	}
	if e.eventNow(1) {
		return a, 5.5
	}
	return a, 3.4
}
