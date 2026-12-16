package world

import (
	"fmt"
	"math"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const jotPrice = 2000
const jotA = playerQuestPrefix + "jot-a"
const jotB = playerQuestPrefix + "jot-b"

type jotRun struct {
	branch, next, point int
	fly, buy            bool
}

func jotProgress(e *entity) (branch, next int) {
	if e.eventDone(2) {
		branch = 1
	}
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && it.ID >= 2552 && it.ID <= 2564 {
			if next != 0 || it.Pile > 1 {
				return branch, -1
			}
			next = it.ID - 2551
		}
	}
	return
}

func jotFlight(b, next int) bool {
	return next == 13 || b == 0 && (next == 4 || next == 5 || next == 11) || b == 1 && next == 12
}

func (w *World) jotFeather(e *entity) int {
	d := w.game.Items[13063]
	if d != nil && d.UseFunc == "ITEM_useWarp" && strings.Join(strings.Fields(d.Argument), " ") == "0 3000 94 97" {
		for i, it := range e.inv[data.EquipSlots:] {
			if it != nil && it.ID == 13063 {
				return i + data.EquipSlots
			}
		}
	}
	return -1
}

// Reconstruct from the native stone, never from a client-supplied stage.
func (w *World) jotEntry(e *entity) (proto.AssistScript, jotRun) {
	b, next := jotProgress(e)
	r := jotRun{branch: b, next: next}
	a := proto.AssistScript{
		ID:       []string{jotA, jotB}[b],
		Title:    "南岛环岛 · " + []string{"A", "B"}[b],
		Category: "任务", Folder: "版本任务 › 1.82", Native: true,
		Purpose: "从加加村报名，答完十二站，交石领奖。单人出发，预留一格宠栏和两格背包。请先确认补货预算才能出发。",
		Steps:   []string{"ＪＯＴ询问台报名", "按任务石继续答题，飞回加加村后缺羽毛才补买", "交最后一颗任务石领取宠物和物品"},
	}
	if next < 0 {
		a.Reason = "请先整理重复的环岛任务石"
		return a, r
	}
	stops := &jotRoutes[b]
	stop := &stops[next]
	have := w.jotFeather(e) >= 0
	if jotFlight(b, next) {
		prev := stops[next-1]
		r.fly = e.floor == prev.floor && max(abs(e.x-prev.x), abs(e.y-prev.y)) <= 2
		r.buy = e.floor == 3000 && !have
	}
	if !r.fly && !r.buy {
		best := math.MaxInt
		if stop.floor == e.floor {
			best = max(abs(e.x-stop.x), abs(e.y-stop.y))
			r.point = len(stop.path)
		}
		for i, p := range stop.path {
			if d := max(abs(e.x-p.x), abs(e.y-p.y)); p.floor == e.floor && d < best {
				r.point, best = i, d
			}
		}
		if best > 90 && !(next == 0 && e.floor == 3000) {
			a.Reason = "请回到加加村报名或当前任务石的环岛路线"
		}
	}
	flights := 0
	for i := next + 1; i <= 13; i++ {
		if jotFlight(b, i) {
			flights++
		}
	}
	if r.fly {
		flights++
	}
	a.GoldBudget = flights * jotPrice
	if r.buy {
		a.GoldBudget += jotPrice
	}
	a.MaterialIDs = []int{2552 + max(0, next-1)}
	a.Materials = []string{"依次交出环岛任务石，最后交石领奖"}
	if a.GoldBudget > 0 {
		a.MaterialIDs = append(a.MaterialIDs, 13063)
		a.Materials = append(a.Materials, fmt.Sprintf("使用加加村单人羽毛 %d 次，飞回后缺货补一根（含最后备用），每根 2000 石币", flights))
	}
	slots := 1
	if next == 0 || r.buy {
		slots++
	}
	switch {
	case e.party != nil || a.GoldBudget > 0 && (residentHasFreight(e) || w.automaticWarpBlocked(e)):
		a.Reason = "请先离队并交清货物和传送会损失的物品"
	case e.pets.freeCount() < 1 || w.freeBagSlots(e) < slots:
		a.Reason = "请预留一格宠栏及任务石、领奖和补货空间"
	case flights > 0 && !have && !r.buy:
		a.Reason = "请携带加加村单人羽毛"
	case e.char.Gold < a.GoldBudget:
		a.Reason = "请备足羽毛补货费用"
	}
	return a, r
}

func (w *World) stepJOT(e *entity, t *playerAssistTask) {
	r := t.jot
	b, next := jotProgress(e)
	stop := func(reason string) { w.finishPlayerAssistTask(e, "stopped", reason) }
	if b != r.branch || next != r.next || e.party != nil || (r.fly || r.buy || t.goldRemaining > 0) && (residentHasFreight(e) || w.automaticWarpBlocked(e)) {
		stop("分线、任务石或携带状态改变，请重新确认环岛任务")
		return
	}
	if r.fly {
		slot := w.jotFeather(e)
		prev := jotRoutes[b][next-1]
		if slot < 0 || e.floor != prev.floor || max(abs(e.x-prev.x), abs(e.y-prev.y)) > 2 {
			stop("请在答题点检查单人羽毛")
			return
		}
		w.itemUse(e, slot, 0)
		if e.floor != 3000 || e.x != 94 || e.y != 97 {
			stop("未能飞回加加村")
			return
		}
		r.fly, r.buy = false, true
		return
	}
	if r.buy {
		if w.jotFeather(e) < 0 {
			if e.floor != 3000 {
				stop("请回加加村补货")
				return
			}
			goal := aiWaypoint{x: 93, y: 94}
			if !goal.reached(e.x, e.y) {
				w.walkPlayerAssistRoute(e, t, activities.Route{Floor: 3000, At: activities.Point{93, 94}}, goal)
				return
			}
			if !w.buyJOTFeather(e, t) {
				stop("补货条件或价格变化，请检查预算和背包")
				return
			}
		}
		r.buy = false
		return
	}
	target := &jotRoutes[b][next]
	detail := "前往加加村ＪＯＴ询问台报名"
	if next == 13 {
		detail = "十二站已完成，前往终点交石领奖"
	} else if next > 0 {
		detail = fmt.Sprintf("前往第 %d/12 站（%d，%d）", next, target.x, target.y)
	}
	t.sendStatus(e, "running", detail, false)
	for r.point < len(target.path) {
		p := target.path[r.point]
		goal := aiWaypoint{x: p.x, y: p.y, radius: 2}
		if p.to != 0 {
			goal.radius, goal.exitFloor = 0, p.to
		}
		if e.floor != p.floor {
			stop("已离开环岛路线，请按任务石重新开始")
			return
		}
		if p.to == 0 && goal.reached(e.x, e.y) {
			r.point++
			continue
		}
		w.walkPlayerAssistRouteStep(e, t, activities.Route{Floor: p.floor, At: activities.Point{p.x, p.y}, To: p.to}, goal, func() {
			if p.to != 0 && e.floor == p.to {
				r.point++
			}
		})
		return
	}
	route := activities.Route{Floor: target.floor, At: activities.Point{target.x, target.y}, Action: "exchange", NPC: "jaruga/event/oev_" + target.key}
	goal := aiWaypoint{x: target.x, y: target.y, radius: 1}
	if e.floor != target.floor || !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, route, goal)
		return
	}
	n := w.residentActivityNPC(route)
	if n == nil || w.freeBagSlots(e) < 1 || e.pets.freeCount() < 1 {
		stop("请检查答题员、背包及宠物空位")
		return
	}
	before := e.pets.freeCount()
	w.exchangeIslandStop(e, t, n, route, target.answer, next == 0)
	_, after := jotProgress(e)
	if next == 13 && after == 0 && e.pets.freeCount() == before-1 {
		w.finishPlayerAssistTask(e, "done", "南岛环岛十二站领奖完成")
		return
	}
	if after != next+1 {
		stop("环岛任务石未按预期更换，请检查对话条件")
		return
	}
	r.next, r.point, r.fly = after, 0, jotFlight(b, after)
}

func (w *World) buyJOTFeather(e *entity, t *playerAssistTask) bool {
	if t.goldRemaining < jotPrice || e.char.Gold < jotPrice || e.aiActor != nil && w.residentDiscretionaryGold(e) < jotPrice || w.freeBagSlots(e) < 1 {
		return false
	}
	for _, n := range w.floors[3000] {
		if n.npc == nil || n.hidden() || n.npc.Function != "ItemShop" || n.x != 94 || n.y != 94 {
			continue
		}
		goods := w.buyerShopGoods(e, n)
		if len(goods) == 0 || goods[0].def == nil || goods[0].def.ID != 13063 || goods[0].price != jotPrice || goods[0].fame > 0 {
			return false
		}
		w.face(e, n)
		if !w.shopBuy(e, n, "1|1") {
			return false
		}
		t.goldRemaining -= jotPrice
		return w.jotFeather(e) >= 0
	}
	return false
}

// Only self-directed residents with travel supplies bid. Recheck on dispatch,
// since a stored ranking can outlive its inventory and cash reserve.
func (w *World) residentIslandQuestReady(e *entity) bool {
	return w.residentIslandQuestAvailable(e) && !w.belowEncounterHP(e, 65)
}

// Check ownership and competing work independently of combat readiness.
func (w *World) residentIslandQuestAvailable(e *entity) bool {
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil ||
		e.assistTask != nil || e.busy() || e.window != nil || e.char.Level < 60 ||
		w.now().Before(r.nextPetQuest) || w.fixedResidentReadyForRebirth(e) {
		return false
	}
	return true
}

func (w *World) residentJOT(e *entity) (proto.AssistScript, float64) {
	if !w.residentIslandQuestReady(e) {
		return proto.AssistScript{}, 0
	}
	r := e.aiActor.resident
	_, next := jotProgress(e)
	if next < 0 || next == 0 && e.floor != 3000 {
		return proto.AssistScript{}, 0
	}
	entry, _ := w.jotEntry(e)
	if entry.Reason != "" || w.residentDiscretionaryGold(e) < entry.GoldBudget ||
		r.lastScript == entry.ID && w.now().Before(r.lastScriptUntil) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: entry.ID}) {
		return proto.AssistScript{}, 0
	}
	if next > 0 {
		return entry, 5.5
	}
	return entry, 3.4
}

func (w *World) startResidentJOT(e *entity, id string) bool {
	entry, value := w.residentJOT(e)
	return value > 0 && entry.ID == id && w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: id, ConfirmItems: entry.MaterialIDs}, entry.Title, nil)
}

func (w *World) exchangeIslandStop(e *entity, t *playerAssistTask, n *entity, route activities.Route, answer string, register bool) {
	t.answering = true
	e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.face(e, n)
	w.exchangeTalk(e, n, answer)
	for range 6 {
		win := e.window
		if win == nil || win.npc != n.id {
			break
		}
		if register && win.seq == seqExReqMain {
			if button := activityReply(activities.Step{Target: route, DialogueType: "request"}, 0, win); button != 0 {
				w.npcWindowReply(e.id, n.id, win.seq, button, "")
				continue
			}
		}
		w.dismissWindow(e)
		break
	}
}
