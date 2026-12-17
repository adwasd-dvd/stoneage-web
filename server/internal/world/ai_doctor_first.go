package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const doctorFirstPool = "1350,1351,1352,1354,700,1455,1102,1122"

// The NPC consumes the first eligible pet. Keep the actual catch only in
// this session, and do not hunt again with an unverified eligible pet.
type doctorFirstTrip struct {
	doctorOutbound
	next      time.Time
	caught    *Pet
	returning bool
	katan     bool
}

var doctorFirstTrail = [...]aiWaypoint{
	{x: 23, y: 63, exitFloor: 100}, {x: 596, y: 172}, {x: 571, y: 147}, {x: 546, y: 132},
}

func (w *World) doctorFirstHuntReady(e *entity) bool {
	if w.game.Battle == nil || e.pets.freeCount() < 2 || w.Rules.EncounterRate <= 0 || w.residentTrainingFeatherHazard(e) || w.belowEncounterHP(e, 65) || e.char.Charm < 50 {
		return false
	}
	for _, p := range e.pets.Pets {
		if p != nil && p.TempNo == 74 && p.Level >= 15 {
			return false
		}
	}
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.petLoyalty(e, pet) < 80 {
		return false
	}
	mercy := false
	for _, id := range pet.Skills {
		if skill := w.game.Battle.Skills[id]; skill != nil && skill.Func == "PETSKILL_ShowMercy" && skill.Field != 2 {
			mercy = true
			break
		}
	}
	if !mercy {
		return false
	}
	if t := e.aiActor.resident.doctorFirst; t != nil && t.leg > len(doctorExitTrail) {
		if t.katan {
			return w.doctorKatanOpen(e)
		}
	} else if w.preferDoctorKatan(e) {
		return w.doctorKatanOpen(e)
	}
	exit, ok := w.game.WarpAt(1300, 23, 63)
	return ok && exit.Free == "" && exit.ToFloor == 100 && exit.ToX == 621 && exit.ToY == 194 && w.doctorAreaReady(e, babyHuntSpot{floor: 100, x: 546, y: 132, temp: 74, area: 47})
}

func (w *World) doctorHotterTicket(e *entity) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if it := e.inv[i]; it != nil && (it.ID == 13052 || it.ID == 13072) {
			if def := w.itemDef(it); def != nil && def.UseFunc == "ITEM_useWarp" && (def.Argument == "1 1300 27 23" || def.Argument == "0 1300 27 23") {
				return i
			}
		}
	}
	return -1
}

func (w *World) firstDoctorBudget(e *entity) bool {
	cost, slots := 0, 1
	if w.doctorFeather(e) < 0 {
		cost += 2000
		slots++
	}
	if w.doctorHotterTicket(e) < 0 && !w.preferDoctorKatan(e) {
		cost += 7500
		slots++
	}
	return w.residentDiscretionaryGold(e) >= cost && w.freeBagSlots(e) >= slots
}

func (w *World) firstDoctorChoice(e *entity) residentChoice {
	r := e.aiActor.resident
	if e.eventNow(16) || r.doctorFirst != nil || r.trainingRoute != nil || r.nativeRouteID != "" || r.practicePet != nil || r.captureStorage != nil || r.marlon != nil || r.marlonPrep != nil || residentHasFreight(e) || e.bus != nil || !w.firstDoctorBudget(e) || !w.doctorFirstHuntReady(e) {
		return residentChoice{}
	}
	if _, ok := w.playerTrainingDestination(doctorReturn); !ok {
		return residentChoice{}
	}
	local := e.floor == 1400 && e.eventNow(15) && w.doctorFeather(e) >= 0
	if n := w.doctorNPC(); n == nil || (!local && e.floor != 2000 && (e.floor != 11006 || chebyshev(e, n) != 1)) {
		return residentChoice{}
	}
	return residentChoice{"quest", "为哈鲁捕捉至少 15 级的鲁尼帖斯", 4.2}
}

func (w *World) startFirstDoctor(e *entity) bool {
	r := e.aiActor.resident
	t := &doctorFirstTrip{doctorOutbound: doctorOutbound{until: w.now().Add(2 * time.Hour)}}
	if e.floor == 1400 {
		if !e.eventNow(15) || w.doctorFeather(e) < 0 || !w.doctorKatanOpen(e) {
			return false
		}
		t.katan, t.leg = true, len(doctorExitTrail)+1
	} else if e.floor == 2000 {
		if e.eventNow(15) {
			t.leg = len(doctorExitTrail)
		} else if !w.startResidentSharedAssist(e, doctorReturn, "向哈鲁接取恐龙研究委托") {
			return false
		}
	}
	r.doctorFirst = t
	return true
}

func (w *World) firstDoctorTalk(e *entity, t *doctorFirstTrip) bool {
	n := w.doctorNPC()
	if n == nil || e.floor != 11006 || chebyshev(e, n) != 1 {
		return false
	}
	result := e.captureResidentNPC()
	defer func() { e.window = nil; e.residentNPC = nil }()
	step := activities.Step{DialogueType: "request", DialogueEvent: 15, Target: activities.Route{Action: "exchange"}}
	if t.caught != nil {
		result.doctor = n
		result.handIn = t.caught
		step.DialogueType = "exchange"
	}
	w.talkNPC(e, n)
	for range 6 {
		win := e.window
		if result.refused != "" || win == nil || win.npc != n.id {
			break
		}
		button := activityReply(step, 15, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if t.caught != nil {
		return e.eventDone(15) && !e.eventNow(15)
	}
	return e.eventNow(15)
}

func (w *World) stepFirstDoctor(e *entity) bool {
	a := e.aiActor
	r := a.resident
	t := r.doctorFirst
	if t == nil {
		return false
	}
	if e.fight != nil {
		return true
	}
	stop := func(why string) bool {
		r.doctorFirst = nil
		r.path = nil
		r.nextDoctor = w.now().Add(20 * time.Minute)
		w.recordAIProfile(a, "恐龙博士①", why)
		return true
	}
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || r.returning || r.script != nil || e.party != nil || e.bus != nil || e.busy() || e.window != nil || !w.now().Before(t.until) || e.eventDone(15) || e.eventNow(16) || e.eventDone(16) || w.freeBagSlots(e) < 1 || residentHasFreight(e) || w.residentTrainingFeatherHazard(e) {
		return stop("委托条件改变")
	}
	if t.caught != nil {
		if !e.eventNow(15) {
			return stop("委托中断")
		}
		if !t.returning {
			slot := w.doctorFeather(e)
			if e.floor != 100 || slot < 0 {
				return stop("无法返回渔村")
			}
			w.useWarp(e, slot, w.itemDef(e.inv[slot]))
			if e.floor != 2000 || !w.startResidentSharedAssist(e, doctorReturn, "向哈鲁交付鲁尼帖斯") {
				return stop("回程带路未启动")
			}
			t.returning = true
			return true
		}
		if !w.firstDoctorTalk(e, t) {
			return stop("未交付，保留任务宠")
		}
		r.doctorFirst = nil
		r.nextDoctor = time.Time{}
		w.recordAIProfile(a, "恐龙博士①", "已向哈鲁交付本次捕获的鲁尼帖斯")
		w.startResidentDoctor(e)
		return true
	}
	if !w.doctorFirstHuntReady(e) {
		return stop("抓捕条件改变")
	}
	if !e.eventNow(15) {
		if t.leg != 0 || !w.firstDoctorTalk(e, t) {
			return stop("未能接取委托")
		}
		return true
	}
	if t.leg < len(doctorExitTrail) {
		return w.walkDoctorExit(e, &t.doctorOutbound, stop)
	}
	if t.leg == len(doctorExitTrail) {
		if e.floor != 2000 || w.doctorNPC() == nil || !w.firstDoctorBudget(e) {
			return stop("去程费用不足")
		}
		slot := w.doctorHotterTicket(e)
		t.katan = w.preferDoctorKatan(e)
		if t.katan {
			slot = w.doctorKatanTicket(e)
		}
		if slot < 0 || w.doctorFeather(e) < 0 {
			goal := aiWaypoint{x: 67, y: 62, radius: 2, counter: true}
			if !goal.reached(e.x, e.y) {
				return w.walkDoctorLeg(e, &t.doctorOutbound, goal, stop)
			}
			id, price := 13052, 7500
			if w.doctorFeather(e) < 0 {
				id, price = 13062, 2000
			}
			if w.hasItem(e, id) || !w.buyDoctorGoods(e, 67, 62, id, 1, price) {
				return stop("购票未完成")
			}
			return true
		}
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if t.katan && e.floor != 1400 || !t.katan && e.floor != 1300 {
			return stop("未抵达抓宠出发村")
		}
		t.leg++
		return true
	}
	i := t.leg - len(doctorExitTrail) - 1
	village, trail := 1300, doctorFirstTrail[:]
	if t.katan {
		village, trail = 1400, doctorKatanTrail
	}
	if w.doctorFeather(e) < 0 || i == 0 && e.floor != village || i > 0 && e.floor != 100 {
		return stop("偏离抓捕路线")
	}
	if i < len(trail) {
		goal := trail[i]
		w.walkDoctorLeg(e, &t.doctorOutbound, goal, stop)
		if i == 0 && e.floor == 100 || i > 0 && goal.reached(e.x, e.y) {
			t.leg++
		}
		return true
	}
	if !trail[len(trail)-1].reached(e.x, e.y) {
		return stop("偏离抓捕区域")
	}
	w.assistStationary(e, &t.next)
	return true
}

func (w *World) doctorFirstEnemy(e *entity) int {
	t := e.aiActor.resident.doctorFirst
	ft := e.fight
	if t == nil || t.caught != nil || !w.now().Before(t.until) || !e.eventNow(15) || e.floor != 100 || ft.room.practiceArea == nil || ft.room.practiceArea.Index != t.huntArea() || ft.room.npc != nil || ft.room.pvp || ft.room.onEnd != nil || len(ft.room.members) != 1 || e.party != nil {
		return -1
	}
	for i, f := range ft.b.F {
		if f.Alive() && f.Enemy() && f.Level >= 15 && f.Seed != nil && f.Seed.TempNo == 74 && f.Seed.Capture && w.canCapture(e, f) {
			return i
		}
	}
	return -1
}
