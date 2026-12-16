package world

import (
	"crypto/sha256"
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	radishID       = playerQuestPrefix + "eden-white-radish"
	radishTitle    = "动物园 · 借铲子挖一次白萝卜"
	gardenerShovel = 19701
)

func radishEntry() proto.AssistScript {
	return proto.AssistScript{ID: radishID, Title: radishTitle, Category: "任务", Folder: "版本任务 › 3.0 › 动物园任务", Native: true,
		Purpose: "伊甸园内单人出发，先推进动物园剧情。留两格背包，已有伯特的铲子只需一格。挖一次后带回园丁身边，保留铲子和萝卜。",
		Steps:   []string{"缺铲子时按园丁当前位置借铲子", "到白萝卜（176,73）挖取，品质由原生任务决定", "返回园丁身边，自行决定是否对话"}}
}

// Mirrors the shovel and white radish branches of event83_2a and event83_9.
// A carried vegetable or quest reward can select an earlier dialogue branch.
func (w *World) radishGap(e *entity) string {
	switch {
	case e.floor != 7000:
		return "请先到伊甸园（地图 7000）"
	case e.party != nil:
		return "请单人进行挖萝卜任务"
	case e.eventDone(82):
		return "动物园任务已结束"
	case !e.eventNow(71) || !e.eventDone(81) || !e.eventNow(82) || (!e.eventNow(83) && !e.eventDone(83)):
		return "请先推进动物园任务，接到园丁相关委托后再来"
	}
	for id := 19702; id <= 19715; id++ {
		if w.hasItem(e, id) {
			return "已有白萝卜或后续任务物品，请先核对进度，不会自动丢弃"
		}
	}
	if w.freeBagSlots(e) < 1 {
		return "挖白萝卜需要一个背包空位"
	}
	if !w.hasItem(e, gardenerShovel) && w.freeBagSlots(e) < 2 {
		return "借铲子和挖白萝卜共需两个背包空位"
	}
	return ""
}

func radishQuestItem(id int) bool { return id == gardenerShovel || id == 19702 || id == 19703 }

func (w *World) hasWhiteRadish(e *entity) bool { return w.hasItem(e, 19702) || w.hasItem(e, 19703) }

func (w *World) stepRadish(e *entity, t *playerAssistTask) {
	stop := func(reason string) { w.finishPlayerAssistTask(e, "stopped", reason) }
	if t.radishPicked {
		if e.floor != 7000 || e.party != nil || !w.hasWhiteRadish(e) {
			stop("已挖取，位置或物品发生变化，请手动确认")
			return
		}
	} else if reason := w.radishGap(e); reason != "" {
		stop(reason)
		return
	}
	borrow := !w.hasItem(e, gardenerShovel)
	route := activities.Route{Floor: 7000, At: activities.Point{176, 73}, Action: "exchange", NPC: "add80/eden1/zoo2/event83_9"}
	keyword, detail := "", "前往菜地挖一根白萝卜"
	// Pin the reviewed argument files so a different exchange cannot be accepted.
	digest := "62437515c87db6f587391940a09b24d2d46463fa9087bb23384231f19bc4db29"
	if borrow || t.radishPicked {
		route.Mobile, route.NPC = true, "add80/eden1/zoo2/event83_2a"
		keyword, detail = "铲子", "前往园丁处借伯特的铲子"
		digest = "5ea519176b071aca714ab2c904f1f8e2d06357fd8e904e3933cf340cf7855314"
	}
	n := w.residentActivityNPC(route)
	if n == nil {
		stop("未找到园丁或白萝卜，请核对任务位置")
		return
	}
	route.At = activities.Point{n.x, n.y}
	if t.radishPicked {
		detail = "已挖到白萝卜，返回园丁身边"
	}
	t.sendStatus(e, "running", detail, false)
	goal := aiWaypoint{x: route.At[0], y: route.At[1], radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, route, goal)
		return
	}
	if t.radishPicked {
		w.finishPlayerAssistTask(e, "done", "已回到园丁身边，铲子和白萝卜均已保留。请自行决定是否对话。")
		return
	}
	actual := fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg)))
	// The original table differs from the packaged gardener only in AcceptMsg text.
	if actual != digest && !(borrow && actual == "05b3e3d0456e09d74f2d82f50281b7917de494f9f5fb499bcd81a3df75e7fa29") {
		stop("园丁或白萝卜的任务配置有变化，请手动确认")
		return
	}
	t.answering = true
	defer func() { t.answering = false }()
	w.face(e, n)
	w.exchangeTalk(e, n, keyword)
	for range 6 {
		win := e.window
		if win == nil || win.npc != n.id {
			break
		}
		if borrow {
			button := activityReply(activities.Step{Target: route, DialogueType: "exchange"}, 0, win)
			if button != 0 {
				w.npcWindowReply(e.id, n.id, win.seq, button, "")
				continue
			}
		}
		w.dismissWindow(e)
		break
	}
	if borrow {
		if !w.hasItem(e, gardenerShovel) {
			stop("未借到伯特的铲子，请核对园丁对话")
		}
		return
	}
	if w.hasWhiteRadish(e) {
		t.radishPicked = true
		return
	}
	stop("没有取得白萝卜，请检查菜地和任务进度")
}

func (w *World) residentRadishReady(e *entity) bool {
	if e.floor != 7000 || !e.eventNow(82) {
		return false
	}
	a := e.aiActor
	r := a.resident
	return w.aiActors.adaptiveTraining && a.owner == nil && a.commission.State != "accepted" && !r.returning && r.prepTrip == nil && r.afterSupply == nil && r.script == nil && r.sharedAssist == nil && e.assistTask == nil && !e.busy() && e.window == nil &&
		!(r.lastScript == radishID && w.now().Before(r.lastScriptUntil)) && !w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: radishID}) && w.radishGap(e) == ""
}
