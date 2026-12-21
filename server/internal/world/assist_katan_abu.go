package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	fishAbuWalk   = "quest:katan-abu"
	fishAbuFlight = "quest:katan-flight"
)

type fishTrip struct {
	site   *katanCatch
	ticket *Item
	floor  int
	road   []aiWaypoint
	until  time.Time
}

func (w *World) hasFishToTrain(e *entity) bool {
	if e.aiActor != nil || !e.eventNow(35) || e.eventDone(35) {
		return false
	}
	for _, p := range e.pets.Pets {
		if !katanProspect(p) || p.Level >= 25 || p.Away || p.Guard || p.CommissionID != 0 || petMaxLevel(p) < 25 {
			continue
		}
		for _, k := range katanHunts {
			if p.TempNo == k.temp && w.currentFish(e, k) {
				return true
			}
		}
	}
	return false
}

func (w *World) fishAbuEntry(e *entity, flight bool) proto.AssistScript {
	a := proto.AssistScript{ID: fishAbuWalk, Title: "卡坦捉鱼 · 步行到阿布练宠区", Native: true, Category: "任务", Folder: "版本任务 › 1.82",
		Purpose: "单人步行。奇喀喀外经海底洞窟需通行证 2422，洞窟一层经柯奥无需通行证。", Steps: []string{"不切换宠物，沿路有野怪。", "到阿布一层（40,7）停止。先回复，再将待练鱼设为战宠，刷新目录。"}}
	if flight {
		a.ID = fishAbuFlight
		a.Title = "卡坦捉鱼 · 飞渔村再去阿布"
		a.Ticket = "渔村单人羽毛 13062"
		a.Purpose = "从奇喀喀外单人飞渔村，再经北门步行到阿布。仅使用一张羽毛。"
	}
	a.Reason = w.fishTripBlock(e, flight)
	return a
}

func (w *World) fishGate(e *entity, out bool) *entity {
	y, destination := 32, "10202,21,27"
	if out {
		y, destination = 28, "10202,21,33"
	}
	g := w.residentActivityNPC(activities.Route{Floor: 10202, At: activities.Point{22, y}, To: 10202, Action: "gate"})
	if g == nil || !assistGateWithoutCostsOrActions(g.npc.Arg) {
		return nil
	}
	dest, _ := data.ArgField(g.npc.Arg, "WARP")
	free, _ := data.ArgField(g.npc.Arg, "FREE")
	if dest != destination || free != "ITEM=2422" || !w.passCheck(e, free) {
		return nil
	}
	return g
}

func (w *World) fishTripBlock(e *entity, flight bool) string {
	if !w.hasFishToTrain(e) {
		return "请核对卡坦凭证和当前批次待练的鱼"
	}
	if e.party != nil || e.bus != nil {
		return "请单人前往阿布"
	}
	for _, slot := range []int{e.pets.Battle, e.pets.Ride} {
		if katanProspect(w.petAt(e, slot)) {
			return "请让待交的鱼休息，抵达阿布后再出战"
		}
	}
	if flight {
		if e.floor != 200 || !w.doctorMarinaExit() {
			return "请在奇喀喀村外核对渔村航线"
		}
		if w.automaticWarpBlocked(e) || residentHasFreight(e) {
			return automaticWarpAdvice
		}
		if w.marefiaSoloFeather(e, 13062, "0 2000 65 58") < 0 {
			return "缺少渔村单人羽毛 13062"
		}
		return ""
	}
	switch e.floor {
	case 200, 10203:
		if w.fishGate(e, false) == nil {
			return "请备好海底洞窟通行证 2422，或在奇喀喀外选择飞渔村"
		}
	case 10202, 10201, 1100, 2000, 100, 10001:
	default:
		return "请先回到海底洞窟、柯奥或阿布沿线"
	}
	return ""
}

func (w *World) stepFishTrip(e *entity, t *playerAssistTask) {
	f := t.fishTrip
	if !w.now().Before(f.until) {
		w.finishPlayerAssistTask(e, "stopped", "行程超时，请按位置重选")
		return
	}
	if e.busy() || e.window != nil {
		w.pausePlayerAssistTask(e, "请先结束交互")
		return
	}
	var why string
	if f.site != nil {
		why = w.fishSiteBlock(e, *f.site)
	} else {
		why = w.fishTripBlock(e, f.ticket != nil)
	}
	if why != "" {
		w.pausePlayerAssistTask(e, why)
		return
	}
	if f.ticket != nil {
		slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58")
		if slot < 0 || e.inv[slot] != f.ticket {
			w.finishPlayerAssistTask(e, "stopped", "羽毛有变，请重新确认")
			return
		}
		f.ticket = nil
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != 2000 {
			w.finishPlayerAssistTask(e, "stopped", "未抵达渔村，请核对羽毛")
		}
		return
	}
	if e.floor != f.floor {
		f.road = nil
		f.floor = e.floor
	}
	walk := func(goal aiWaypoint) {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, To: goal.exitFloor, Action: "walk"}, goal)
	}
	var exit aiWaypoint
	if k := f.site; k != nil {
		if k.at(e) {
			w.finishPlayerAssistTask(e, "done", "已到"+k.pet+"捕获点，请刷新目录后选择抓宠")
			return
		}
		t.sendStatus(e, "running", "步行前往"+k.pet+"捕获点", false)
		if e.floor == k.floor {
			exit = aiWaypoint{x: k.x, y: k.y}
		} else if k.floor == 10201 && fishSeaReturn(e.floor).exitFloor != 0 {
			exit = fishSeaReturn(e.floor)
		} else {
			exit = fishSiteExit(e.floor)
		}
	} else {
		t.sendStatus(e, "running", "前往阿布一层练宠区", false)

		switch e.floor {
		case 200, 10203, 10202:
			exit = fishSeaReturn(e.floor)
		case 10201:
			exit = aiWaypoint{x: 6, y: 4, exitFloor: 1100}
		case 1100:
			exit = aiWaypoint{x: 65, y: 34, exitFloor: 100}
		case 2000:
			exit = aiWaypoint{x: 74, y: 34, exitFloor: 100}
		case 100:
			exit = aiWaypoint{x: 191, y: 365, exitFloor: 10001}
		case 10001:
			if e.x == 40 && e.y == 7 {
				w.finishPlayerAssistTask(e, "done", "已到阿布一层，请先回复，选待练鱼出战后刷新目录")
				return
			}
			walk(aiWaypoint{x: 40, y: 7})
			return
		}
	}
	if e.floor == 10202 {
		out := exit.exitFloor == 10203
		y := 27
		if out {
			y = 33
		}
		if !exit.reached(e.x, e.y) && len(w.findAIResidentPath(e, e.x, e.y, exit, 0, false)) == 0 {
			gate := w.fishGate(e, out)
			if gate == nil {
				w.pausePlayerAssistTask(e, "请核对海底洞窟通行证 2422 和关卡")
				return
			}
			goal := aiWaypoint{x: gate.x, y: gate.y, radius: 1}
			if !goal.reached(e.x, e.y) {
				walk(goal)
				return
			}
			w.face(e, gate)
			w.talkNPC(e, gate)
			if win := e.window; win != nil && win.npc == gate.id && win.seq == seqWarpMan && win.cost == -1 && win.buttons&BtnYes != 0 {
				w.npcWindowReply(e.id, gate.id, win.seq, BtnYes, "")
			}
			if e.floor != 10202 || e.x != 21 || e.y != y {
				w.pausePlayerAssistTask(e, "请手动核对海底关卡")
			}
			return
		}
	}
	if exit.exitFloor != 0 {
		warp, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
		if !ok || warp.ToFloor != exit.exitFloor || warp.Free != "" {
			w.pausePlayerAssistTask(e, "原生出口已变化，请核对路线")
			return
		}
	}
	if e.floor == 200 || e.floor == 100 {
		for len(f.road) > 0 && f.road[0].exitFloor == 0 && f.road[0].reached(e.x, e.y) {
			f.road = f.road[1:]
		}
		if len(f.road) == 0 {
			road, guard := w.residentFieldRouteTo(e.floor, e.x, e.y, []aiWaypoint{exit}, exit.exitFloor)
			if guard && e.floor == 100 && w.blockingBridgeGuard(100, 472, 297) != nil {
				if f.site == nil {
					w.pausePlayerAssistTask(e, "请先手动过桥")
					return
				}
				if e.x == 472 && e.y == 296 {
					w.pausePlayerAssistTaskFor(e, assistReasonUser, bridgePrompt)
					return
				}
				road, _ = w.residentFieldRouteTo(100, e.x, e.y, []aiWaypoint{{x: 472, y: 296}}, 0)
			}
			// Both sea-cave directions pass Kinzo. Stop on the near
			// bank for a manual challenge, then plan again after victory.
			if len(road) == 0 && e.floor == kinzoBattle.floor && kinzoBattle.guard(w, e, kinzoBattle.point) != nil {
				bank := aiWaypoint{x: 479, y: 506}
				if exit.y < kinzoBattle.point[1] {
					bank.y = 508
				}
				if bank.reached(e.x, e.y) {
					w.pausePlayerAssistTaskFor(e, assistReasonUser, kinzoBridgePrompt)
					return
				}
				road, _ = w.residentFieldRouteTo(e.floor, e.x, e.y, []aiWaypoint{bank}, 0)
			}
			if len(road) == 0 {
				w.pausePlayerAssistTask(e, "请先回到任务沿线或手动过桥")
				return
			}
			road[len(road)-1].radius = 0
			f.road = road
		}
		exit = f.road[0]
	}
	walk(exit)
}

func fishSeaReturn(floor int) aiWaypoint {
	switch floor {
	case 200:
		return aiWaypoint{x: 174, y: 402, exitFloor: 10203}
	case 10203:
		return aiWaypoint{x: 8, y: 6, exitFloor: 10202}
	case 10202:
		return aiWaypoint{x: 9, y: 7, exitFloor: 10201}
	}
	return aiWaypoint{}
}
