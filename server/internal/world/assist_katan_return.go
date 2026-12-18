package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const katanWalkID = "quest:katan-contact"

type katanVisit struct {
	npc   *entity
	offer exchangeOffer
	proof *Item
}
type katanWalk struct {
	visit katanVisit
	road  []aiWaypoint
	until time.Time
}

func (w *World) katanVisitEntry(e *entity) proto.AssistScript {
	title := "卡坦捉鱼 · 找卡坦接委托"
	if e.eventNow(35) {
		title = "卡坦捉鱼 · 带两只鱼回去找卡坦"
	}
	_, reason := w.playerKatanVisit(e)
	return proto.AssistScript{ID: katanWalkID, Title: title, Category: "任务", Folder: "版本任务 › 1.82", Native: true, Reason: reason,
		Purpose: "单人从阿布洞窟一层或地图 100 步行找卡坦。到身旁停止，请自行对话。", Steps: []string{"愿藏守桥时手动挑战再继续。", "交付前让两只 25 级鱼休息。核对原生对话中的宠物格位，确认后才交宠。"}}
}

// Snapshot the same pet selection that the original event would offer.
// This is only a destination check, never an exchange authorization.
func (w *World) playerKatanVisit(e *entity) (katanVisit, string) {
	var v katanVisit
	if e.aiActor != nil || e.party != nil || e.bus != nil || e.eventDone(35) {
		return v, "请单人核对卡坦捉鱼进度"
	}
	switch e.floor {
	case 10001:
		if warp, ok := w.game.WarpAt(10001, 40, 3); !ok || warp.ToFloor != 100 || warp.Free != "" {
			return v, "请核对阿布一层出口"
		}
	case 100:
	default:
		return v, "请先到阿布洞窟一层或地图 100"
	}
	n := w.katanCollector()
	if n == nil {
		return v, "暂时找不到卡坦"
	}
	v.npc = n
	for i, it := range e.inv {
		if it == nil || it.ID != 2607 {
			continue
		}
		if i < data.EquipSlots || it.count() != 1 || v.proof != nil || !e.eventNow(35) {
			return v, "请先核对捕获证明 2607 的数量和位置"
		}
		if it.Inlay != "" || it.Merged || it.Name != "" || it.Magic != nil || it.InlaidDamage != nil {
			return v, "捕获证明有改造或自定义属性，请先核对原件"
		}
		v.proof = it
	}
	block, b, _, group, ok := w.exSelect(e, n, 0)
	if !ok {
		return v, "卡坦当前无法受理"
	}
	v.offer = currentExchangeOffer(e, n, block, b, group)
	if !e.eventNow(35) {
		return v, ""
	}
	matches := 0
	for i, p := range v.offer.pets {
		if p == nil {
			continue
		}
		if i == e.pets.Battle || i == e.pets.Ride || e.pets.Standby&(1<<i) != 0 || p.Guard || p.Away || p.CommissionID != 0 {
			return v, "请先让待交的两只鱼休息，核对格位"
		}
		for _, item := range p.Items {
			if item != nil {
				return v, "请先取下待交宠物携带的道具"
			}
		}
		matches++
	}
	if matches != 2 {
		return v, "请备齐当前批次两只恰好 25 级的鱼"
	}
	if v.proof == nil && w.freeBagSlots(e) < 1 {
		return v, "请给捕获证明留一格背包"
	}
	return v, ""
}

func (w *World) stepKatanWalk(e *entity, t *playerAssistTask) {
	r := t.katanWalk
	if e.busy() || e.window != nil {
		w.pausePlayerAssistTask(e, "请完成当前交互后继续")
		return
	}
	if !w.now().Before(r.until) {
		w.finishPlayerAssistTask(e, "stopped", "找卡坦已超时，请重新核对位置")
		return
	}
	v, reason := w.playerKatanVisit(e)
	if reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	if v != r.visit {
		w.finishPlayerAssistTask(e, "stopped", "卡坦委托或交付对象已变更，请刷新目录")
		return
	}
	walk := func(goal aiWaypoint) {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, To: goal.exitFloor, Action: "walk"}, goal)
	}
	if e.floor == 10001 {
		r.road = nil
		t.sendStatus(e, "running", "从阿布一层出口去找卡坦", false)
		walk(aiWaypoint{x: 40, y: 3, exitFloor: 100})
		return
	}
	n := v.npc
	if chebyshev(e, n) <= 1 {
		w.face(e, n)
		w.finishPlayerAssistTask(e, "done", "已到卡坦身旁。请自行对话，交宠前核对名字、等级和格位")
		return
	}
	t.sendStatus(e, "running", "步行寻找移动的卡坦", false)
	for len(r.road) > 0 && r.road[0].reached(e.x, e.y) {
		r.road = r.road[1:]
	}
	if chebyshev(e, n) <= 12 {
		walk(aiWaypoint{x: n.x, y: n.y, radius: 1})
		return
	}
	if len(r.road) == 0 {
		var guarded bool
		r.road, guarded = w.residentFieldRouteTo(100, e.x, e.y, []aiWaypoint{{x: n.x, y: n.y}}, 0)
		if guarded && w.blockingBridgeGuard(100, 472, 297) != nil {
			if e.x == 472 && e.y == 298 {
				w.pausePlayerAssistTaskFor(e, assistReasonUser, bridgePrompt)
				r.road = nil
				return
			}
			r.road, _ = w.residentFieldRouteTo(100, e.x, e.y, []aiWaypoint{{x: 472, y: 298}}, 0)
			if len(r.road) > 0 {
				r.road[len(r.road)-1].radius = 0
			}
		}
		if len(r.road) == 0 {
			w.pausePlayerAssistTask(e, "未找到通往卡坦的道路")
			return
		}
	}
	walk(r.road[0])
}
