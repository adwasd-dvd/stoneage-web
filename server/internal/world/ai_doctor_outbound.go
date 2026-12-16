package world

import (
	"time"

	"sa/server/internal/data"
)

// Reverse the original route from Haru. The shop in the fishing village
// sells the party feather to Uru, usable alone, not the cheaper solo one.
var doctorExitTrail = []struct{ floor, x, y, to int }{
	{11006, 43, 3, 11005}, {11005, 45, 30, 11004}, {11004, 38, 41, 0}, {11004, 16, 33, 0}, {11004, 7, 5, 11003},
	{11003, 42, 3, 11002}, {11002, 46, 42, 11001}, {11001, 0, 43, 100},
	{100, 300, 611, 0}, {100, 245, 611, 0}, {100, 191, 611, 0}, {100, 158, 650, 0}, {100, 113, 662, 2000},
}

type doctorOutbound struct {
	leg, stalls int
	until       time.Time
}

func (w *World) doctorUruTicket(e *entity) int {
	for _, id := range []int{13071, 13051} {
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if it := e.inv[i]; it != nil && it.ID == id {
				def := w.itemDef(it)
				if def != nil && def.UseFunc == "ITEM_useWarp" && ((id == 13071 && def.Argument == "0 3300 69 51") || (id == 13051 && def.Argument == "1 3300 69 51")) {
					return i
				}
			}
		}
	}
	return -1
}

func (w *World) doctorOutboundReady(e *entity) bool {
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.party != nil || e.bus != nil ||
		!e.eventDone(15) || !e.eventNow(16) || e.eventDone(16) || e.char.Level < 30 || r.doctorPet != nil || r.doctorTraining != nil ||
		r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || r.trainingRoute != nil || r.nativeRouteID != "" || r.practicePet != nil || r.captureStorage != nil ||
		r.prepTrip != nil || r.afterSupply != nil || residentHasFreight(e) || w.residentTrainingFeatherHazard(e) || w.belowEncounterHP(e, 65) || e.char.Charm < 50 || !w.Rules.ShareExp || w.Rules.EncounterRate <= 0 {
		return false
	}
	vacancy := e.pets.free()
	if vacancy < 0 {
		return false
	}
	condition := parseExPet(doctorPayment)
	for i, p := range e.pets.Pets {
		if i < vacancy && condition.match(p, "", false) {
			return false
		}
	}
	if _, ok := w.playerTrainingDestination(doctorReturn); !ok {
		return false
	}
	spot, _, ok := w.playerCaptureDestination(doctorCapture)
	if !ok {
		return false
	}
	// Check both the village exit and the field. Repellent rules can differ.
	preview := *e
	preview.floor, preview.x, preview.y = 3300, 69, 51
	if code, _ := w.playerCaptureCheck(&preview, spot, false); code != "" {
		return false
	}
	route := spot.huntRoute()
	preview.floor, preview.x, preview.y = route.Floor, route.At[0], route.At[1]
	if code, _ := w.playerCaptureCheck(&preview, spot, false); code != "" {
		return false
	}
	meds := max(0, 40-w.countItem(e, 1501))
	tickets := max(0, 2-w.countItem(e, 13062))
	fare := 0
	if w.doctorUruTicket(e) < 0 {
		fare = 7500
	}
	return w.freeBagSlots(e) >= meds+tickets && w.residentDiscretionaryGold(e) >= fare+tickets*2000+meds*50
}

func (w *World) stepDoctorOutbound(e *entity) bool {
	r := e.aiActor.resident
	d := r.doctorOut
	if d == nil {
		return false
	}
	if e.fight != nil {
		return true
	}
	stop := func(reason string) bool {
		r.doctorOut = nil
		r.nextDoctor = w.now().Add(20 * time.Minute)
		r.path = nil
		w.recordAIProfile(e.aiActor, "恐龙博士②", reason)
		return true
	}
	if !w.now().Before(d.until) || e.busy() || e.window != nil || !w.doctorOutboundReady(e) {
		return stop("去程条件变化，暂停抓捕")
	}
	if d.leg < len(doctorExitTrail) {
		return w.walkDoctorExit(e, d, stop)
	}
	if e.floor != 2000 {
		return stop("未抵达渔村")
	}
	slot := w.doctorUruTicket(e)
	if w.doctorFeather(e) < 0 || slot < 0 {
		goal := aiWaypoint{x: 67, y: 62, radius: 2, counter: true}
		if !goal.reached(e.x, e.y) {
			return w.walkDoctorLeg(e, d, goal, stop)
		}
		id, price := 13051, 7500
		if w.doctorFeather(e) < 0 {
			if w.countItem(e, 13062) > 0 {
				return stop("回程羽毛不可用")
			}
			id, price = 13062, 2000
		}
		if w.hasItem(e, id) || w.freeBagSlots(e) < 1 {
			return stop("无法补充羽毛")
		}
		if w.buyDoctorGoods(e, 67, 62, id, 1, price) {
			return true
		}
		return stop("巫女未出售所需羽毛")
	}
	w.useWarp(e, slot, w.itemDef(e.inv[slot]))
	r.doctorOut = nil
	if e.floor != 3300 || !w.startResidentDoctor(e) {
		return stop("未能在乌鲁力村启动抓捕")
	}
	return true
}

func (w *World) walkDoctorLeg(e *entity, d *doctorOutbound, goal aiWaypoint, stop func(string) bool) bool {
	f, x, y := e.floor, e.x, e.y
	w.walkAIResident(e, goal)
	if e.floor == f && e.x == x && e.y == y {
		d.stalls++
		if d.stalls >= 6 {
			return stop("去程受阻，暂停抓捕")
		}
	} else {
		d.stalls = 0
	}
	return true
}

func (w *World) walkDoctorExit(e *entity, d *doctorOutbound, stop func(string) bool) bool {
	l := doctorExitTrail[d.leg]
	if e.floor != l.floor {
		return stop("偏离去程")
	}
	w.walkDoctorLeg(e, d, aiWaypoint{x: l.x, y: l.y, exitFloor: l.to}, stop)
	if l.to != 0 && e.floor == l.to || l.to == 0 && e.x == l.x && e.y == l.y {
		d.leg++
	}
	return true
}
