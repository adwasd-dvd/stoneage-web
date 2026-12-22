package world

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const jotPrice = 2000
const jotShopX, jotShopY = 94, 94
const jotA = playerQuestPrefix + "jot-a"
const jotB = playerQuestPrefix + "jot-b"

type jotRun struct {
	branch, next, point int
	flights             []int
	fly, buy            bool
	guardAttempted      bool
	withoutSpare        bool // explicit last-leg start outside the village, no remaining flight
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

func jotPendingFlight(b, next, floor, x, y int) bool {
	if !jotFlight(b, next) {
		return false
	}
	prev := jotRoutes[b][next-1]
	return floor == prev.floor && max(abs(x-prev.x), abs(y-prev.y)) <= 2
}

func (w *World) jotTicketValid(id int) bool {
	d := w.game.Items[id]
	want := "0 3000 94 97"
	if id == 13043 {
		want = "1 3000 94 97"
	}
	return d != nil && d.UseFunc == "ITEM_useWarp" && strings.Join(strings.Fields(d.Argument), " ") == want
}

// Reserve one return ticket per flight, singles first, then held party
// tickets. Only single tickets can be bought, including the final spare.
func (w *World) jotTickets(e *entity, flights int) ([]int, int) {
	singles, groups := w.countItem(e, 13063), w.countItem(e, 13043)
	tickets := make([]int, flights)
	for i := range tickets {
		tickets[i] = 13063
		if i >= singles && i < singles+groups {
			tickets[i] = 13043
		}
	}
	return tickets, max(0, flights+1-singles-groups)
}

// Reconstruct from the native stone, never from a client-supplied stage.
func (w *World) jotEntry(e *entity) (proto.AssistScript, jotRun) {
	b, next := jotProgress(e)
	r := jotRun{branch: b, next: next}
	a := proto.AssistScript{
		ID:       []string{jotA, jotB}[b],
		Title:    "南岛环岛 · " + []string{"A", "B"}[b],
		Category: "任务", Folder: "版本任务 › 1.82", Native: true,
		Purpose: "从加加村报名，答完十二站，交石领奖。单人出发。优先使用单人羽毛，也可用已有加加村集体羽毛。按缺口补买，最后留一根备用。",
		Steps:   []string{"ＪＯＴ询问台报名", "按任务石继续答题，飞回加加村后缺羽毛才补买", "交最后一颗任务石领取宠物和物品"},
	}
	if b == 0 && next <= 11 {
		a.Purpose += "第十一站途中若近藏守桥，需先打赢再继续。"
	}
	if next < 0 {
		a.Reason = "请先整理重复的环岛任务石"
		return a, r
	}
	stops := &jotRoutes[b]
	stop := &stops[next]
	have := preferredQuestFeather(e, 13063, 13043) >= 0
	r.buy = next == 0 && e.floor == 3000 && !have
	if jotFlight(b, next) {
		r.fly = jotPendingFlight(b, next, e.floor, e.x, e.y)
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
	a.MaterialIDs = []int{2552 + max(0, next-1)}
	a.Materials = []string{"依次交出环岛任务石，最后交石领奖"}
	if flights > 0 || r.buy {
		var purchases int
		r.flights, purchases = w.jotTickets(e, flights)
		a.GoldBudget = purchases * jotPrice
		if (purchases > 0 || slices.Contains(r.flights, 13063)) && !w.jotTicketValid(13063) || w.countItem(e, 13043) > 0 && !w.jotTicketValid(13043) {
			a.Reason = "请核对加加村羽毛的返程落点"
			return a, r
		}
		// One explicit authorization per flight, even for identical tickets.
		a.MaterialIDs = append(a.MaterialIDs, r.flights...)
		if len(r.flights) == 0 {
			a.MaterialIDs = append(a.MaterialIDs, 13063)
		} // final spare only
		for i, id := range r.flights {
			kind := "单人"
			if id == 13043 {
				kind = "集体"
			}
			a.Materials = append(a.Materials, fmt.Sprintf("第 %d 次返村使用加加村%s羽毛 1 根", i+1, kind))
		}
		if purchases > 0 {
			a.Materials = append(a.Materials, fmt.Sprintf("按缺口补买单人羽毛 %d 根，每根 2000 石币，最后留一根备用", purchases))
		}
	}
	r.withoutSpare = next == 13 && !r.fly && !r.buy && !have
	if r.withoutSpare {
		a.Purpose = "只走最后一段交石领奖。当前没有备用羽毛，沿途不会自动补票。"
	}
	a.Progress = w.jotProgressText(r)
	a.Purpose += fmt.Sprintf("本段开始需 1 格宠栏和 %d 格背包。", r.slots())
	if e.party != nil || (flights > 0 || r.buy) && (residentHasFreight(e) || w.automaticWarpBlocked(e)) {
		a.Reason = "请先离队并交清货物和传送会损失的物品"
		return a, r
	}
	a.Reason = w.jotPreparation(e, r, a.GoldBudget, a.Reason)
	return a, r
}

func (r jotRun) slots() int {
	slots := 1
	if r.next == 0 {
		slots++
	}
	if r.buy {
		slots++
	}
	return slots
}

func (w *World) jotProgressText(r jotRun) string {
	stop := jotFact(r.branch, r.next)
	stage := fmt.Sprintf("第 %d/12 站", r.next)
	switch r.next {
	case 0:
		stage = "报名"
	case 13:
		stage = "十二站已完成，交石领奖"
	}
	return fmt.Sprintf("%s · %s（%d，%d）", stage, w.assistFloorName(stop.Floor), stop.X, stop.Y)
}

func (w *World) jotPreparation(e *entity, r jotRun, budget int, reason string) string {
	var gaps []string
	if reason != "" {
		gaps = append(gaps, reason)
	}
	if e.pets.freeCount() < 1 {
		gaps = append(gaps, "宠栏还差 1 格，请先寄存宠物")
	}
	if diff := r.slots() - w.freeBagSlots(e); diff > 0 {
		gaps = append(gaps, fmt.Sprintf("背包需 %d 格，还差 %d 格", r.slots(), diff))
	}
	if len(r.flights) > 0 && !r.buy && preferredQuestFeather(e, 13063, 13043) < 0 {
		gaps = append(gaps, "请携带加加村单人或集体羽毛")
	}
	if diff := budget - e.char.Gold; diff > 0 {
		gaps = append(gaps, fmt.Sprintf("补买 %d 根羽毛需 %d 石币，还差 %d 石币", budget/jotPrice, budget, diff))
	}
	return strings.Join(gaps, "。")
}

// Check the confirmed sequence, not a newly inferred route from a nearby tile.
func (w *World) jotRunGap(e *entity, t *playerAssistTask) (int, string) {
	r := t.jot
	b, next := jotProgress(e)
	if b != r.branch || next != r.next || e.party != nil || (len(r.flights) > 0 || r.buy) && (residentHasFreight(e) || w.automaticWarpBlocked(e)) {
		return 0, "分线、任务石或携带状态改变，请重新确认环岛任务"
	}
	if len(r.flights) == 0 && !r.buy {
		// Never reopen a completed purchase under the previous consent.
		if next == 13 && !r.withoutSpare && preferredQuestFeather(e, 13063, 13043) < 0 {
			return 0, "备用羽毛已移出，请重新确认最后一段"
		}
		return 0, ""
	}
	tickets, cost := w.jotTickets(e, len(r.flights))
	if !slices.Equal(tickets, r.flights) || cost*jotPrice > t.goldRemaining {
		return 0, "羽毛或补货预算已变化，请重新确认"
	}
	return cost * jotPrice, ""
}

func (w *World) stepJOT(e *entity, t *playerAssistTask) {
	r := t.jot
	stop := func(reason string) { w.finishPlayerAssistTask(e, "stopped", reason) }
	if _, why := w.jotRunGap(e, t); why != "" {
		stop(why)
		return
	}
	b, next := r.branch, r.next
	if r.fly {
		slot := preferredQuestFeather(e, 13063, 13043)
		prev := jotRoutes[b][next-1]
		if slot < 0 || len(r.flights) == 0 || e.inv[slot].ID != r.flights[0] || !w.jotTicketValid(r.flights[0]) || e.floor != prev.floor || max(abs(e.x-prev.x), abs(e.y-prev.y)) > 2 {
			stop("请在答题点重新确认返村羽毛")
			return
		}
		w.itemUse(e, slot, 0)
		if e.floor != 3000 || e.x != 94 || e.y != 97 {
			stop("未能飞回加加村")
			return
		}
		r.flights = r.flights[1:]
		r.fly, r.buy = false, true
		return
	}
	if r.buy {
		if preferredQuestFeather(e, 13063, 13043) < 0 {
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
		if p == jotSouthBank {
			// Keep the south bank pending until we really cross. A two-tile
			// tolerance here would count the north bank as the destination.
			goal.radius = 0
			if e.y < kinzoBattle.point[1] && w.jotBridgeGuard(e, t) {
				return
			}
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

func (w *World) jotBridgeGuard(e *entity, t *playerAssistTask) bool {
	b := kinzoBattle
	guard := b.guard(w, e, b.point)
	if guard == nil {
		return false
	}
	if (activities.Point{e.x, e.y}) != b.approach {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: b.floor, At: b.approach}, aiWaypoint{x: b.approach[0], y: b.approach[1]})
	} else if !isResident(e) {
		w.pausePlayerAssistTaskFor(e, assistReasonUser, b.prompt)
	} else if w.npcEnemyBusy(guard) {
		w.waitForAssistGuard(e, guard)
	} else if !b.challenge(w, e, guard, &t.jot.guardAttempted) {
		w.pausePlayerAssistTaskFor(e, assistReasonUser, b.wait)
	}
	return true
}

func (w *World) buyJOTFeather(e *entity, t *playerAssistTask) bool {
	if !w.jotTicketValid(13063) || t.goldRemaining < jotPrice || e.char.Gold < jotPrice || e.aiActor != nil && w.residentDiscretionaryGold(e) < jotPrice || w.freeBagSlots(e) < 1 {
		return false
	}
	for _, n := range w.floors[3000] {
		if n.npc == nil || n.hidden() || n.npc.Function != "ItemShop" || n.x != jotShopX || n.y != jotShopY {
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
		return w.countItem(e, 13063) > 0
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
