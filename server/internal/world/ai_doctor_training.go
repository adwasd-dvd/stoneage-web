package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The field trip is session-local like the catch. Never recover a pet by
// slot after a reconnect. The request and the actual pets remain saved.
type doctorTraining struct {
	pet                                *Pet
	slot, leg, stalls, dry, level, exp int
	previous                           *Pet
	until, nextEncounter               time.Time
	atCamp, refilled                   bool
}

type doctorLeg struct{ floor, x, y, to, area, level int }

// 恐龙博士②, original Abu camps and transitions. Short legs keep the
// ordinary resident pathfinder within its per-tick search budget.
var doctorTrail = []doctorLeg{
	{2000, 74, 34, 100, 0, 0},
	{100, 88, 567, 0, 0, 0}, {100, 119, 536, 0, 0, 0}, {100, 119, 457, 0, 0, 0},
	{100, 157, 419, 0, 0, 0}, {100, 185, 371, 0, 0, 0}, {100, 191, 365, 10001, 0, 0},
	{10001, 35, 10, 0, 72, 20}, {10001, 25, 42, 10002, 0, 0},
	{10002, 8, 18, 10003, 0, 0}, {10003, 36, 3, 10004, 0, 0}, {10004, 24, 33, 10005, 0, 0},
	{10005, 40, 27, 0, 77, 25}, {10005, 19, 26, 10006, 0, 0}, {10006, 21, 91, 0, 78, 30},
}

const doctorReturn = "s2-97af12c2955a"

func (w *World) doctorFeather(e *entity) int {
	slot, it := w.residentScriptNamedItem(e, "feather:2000")
	if it != nil && it.ID == 13062 && !w.residentTrainingFeatherHazard(e) {
		return slot
	}
	return -1
}

func (w *World) planDoctorTraining(e *entity) *doctorTraining {
	r := e.aiActor.resident
	pet := r.doctorPet
	if !doctorRecruit(e, pet) || pet.Level >= 30 || !w.Rules.ShareExp || w.Rules.EncounterRate <= 0 ||
		w.belowEncounterHP(e, 65) || w.petLoyalty(e, pet) < residentSafeBattleLoyalty || w.doctorFeather(e) < 0 ||
		r.trainingRoute != nil || r.nativeRouteID != "" || r.practicePet != nil || r.captureStorage != nil || residentHasFreight(e) {
		return nil
	}
	if _, ok := w.playerTrainingDestination(doctorReturn); !ok {
		return nil
	}
	meds := max(0, 40-w.countItem(e, 1501))
	tickets := max(0, 2-w.countItem(e, 13062))
	if w.freeBagSlots(e) < meds+tickets || w.residentDiscretionaryGold(e) < meds*50+tickets*2000 {
		return nil
	}
	for slot, p := range e.pets.Pets {
		if p == pet && w.residentBattlePetAvailable(e, slot) {
			return &doctorTraining{pet: pet, slot: slot, leg: -4, previous: w.petAt(e, e.pets.Battle), until: w.now().Add(3 * time.Hour)}
		}
	}
	return nil
}

func (w *World) doctorAtCamp(e *entity, area *data.EncountArea) bool {
	if !isResident(e) || area == nil {
		return false
	}
	d := e.aiActor.resident.doctorTraining
	if d == nil || !d.atCamp || d.leg < 0 || d.leg >= len(doctorTrail) || !doctorRecruit(e, d.pet) || e.pets.Battle != d.slot || w.petAt(e, d.slot) != d.pet {
		return false
	}
	leg := doctorTrail[d.leg]
	return leg.area == area.Index && area.Floor == leg.floor && e.floor == leg.floor && e.x == leg.x && e.y == leg.y && d.pet.Level < leg.level
}

func (w *World) restDoctorPet(e *entity, d *doctorTraining) {
	d.atCamp = false
	if e.pets.Battle != d.slot || w.petAt(e, e.pets.Battle) != d.pet {
		return
	}
	w.requestPetState(e, d.slot, "rest")
	for i, p := range e.pets.Pets {
		if p != nil && p != d.pet && p == d.previous && w.residentBattlePetAvailable(e, i) {
			w.requestPetState(e, i, "battle")
			break
		}
	}
}

func (w *World) endDoctorTraining(e *entity, why string) bool {
	r := e.aiActor.resident
	d := r.doctorTraining
	w.restDoctorPet(e, d)
	r.doctorTraining = nil
	r.nextDoctor = w.now().Add(20 * time.Minute)
	r.path = nil
	w.recordAIProfile(e.aiActor, "恐龙博士②", why)
	return true
}

func (w *World) walkDoctor(e *entity, d *doctorTraining, goal aiWaypoint) bool {
	x, y, f := e.x, e.y, e.floor
	w.walkAIResident(e, goal)
	if e.floor == f && x == e.x && y == e.y {
		d.stalls++
		if d.stalls >= 6 {
			return w.endDoctorTraining(e, "前路受阻，保留任务宠")
		}
	} else {
		d.stalls = 0
	}
	if goal.exitFloor != 0 && e.floor == goal.exitFloor {
		d.leg++
	}
	return true
}

func (w *World) doctorPurchase(e *entity, d *doctorTraining, x, y, id, count, price int) bool {
	if count <= 0 {
		d.leg++
		return true
	}
	goal := aiWaypoint{x: x, y: y, radius: 2, counter: true}
	if !goal.reached(e.x, e.y) {
		return w.walkDoctor(e, d, goal)
	}
	if w.buyDoctorGoods(e, x, y, id, count, price) {
		d.leg++
		return true
	}
	return w.endDoctorTraining(e, "商店或余款变化，停止采购")
}

func (w *World) buyDoctorGoods(e *entity, x, y, id, count, price int) bool {
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.hidden() || n.x != x || n.y != y || n.npc.Function != "ItemShop" {
			continue
		}
		for i, g := range w.buyerShopGoods(e, n) {
			if g.def.ID != id || g.price != price || g.fame > 0 || w.freeBagSlots(e) < count || w.residentDiscretionaryGold(e) < price*count {
				continue
			}
			w.face(e, n)
			if !faceToFace(n, e, 2) && chebyshev(e, n) > 1 {
				continue
			}
			if w.shopBuy(e, n, fmt.Sprintf("%d|%d", i+1, count)) {

				return true
			}
		}
	}
	return false
}

func (w *World) stepDoctorTraining(e *entity) bool {
	a := e.aiActor
	r := a.resident
	d := r.doctorTraining
	if d == nil {
		return false
	}
	if e.fight != nil {
		return true
	}
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.party != nil ||
		e.busy() || e.window != nil || r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil ||
		!w.now().Before(d.until) || !doctorRecruit(e, d.pet) || w.petAt(e, d.slot) != d.pet ||
		!w.residentBattlePetAvailable(e, d.slot) || !w.Rules.ShareExp || w.Rules.EncounterRate <= 0 {
		return w.endDoctorTraining(e, "培养条件改变，保留任务宠")
	}
	if d.leg == len(doctorTrail) {
		slot := w.doctorFeather(e)
		if d.pet.Level < 30 || slot < 0 || e.floor != 10006 {
			return w.endDoctorTraining(e, "无法返回渔村")
		}
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != 2000 || !w.startResidentSharedAssist(e, doctorReturn, "返回哈鲁身边") {
			return w.endDoctorTraining(e, "回程带路未启动")
		}
		r.sharedAssist.doctorHome = d
		r.doctorTraining = nil
		r.nextDoctor = time.Time{}
		return true
	}
	if d.leg < 0 {
		if d.leg == -2 {
			if e.floor != 2005 {
				return w.endDoctorTraining(e, "未抵达诊所")
			}
			return w.doctorPurchase(e, d, 15, 7, 1501, 40-w.countItem(e, 1501), 50)
		}
		if d.leg == -4 {
			if e.floor != 2000 {
				return w.endDoctorTraining(e, "未抵达渔村")
			}
			return w.doctorPurchase(e, d, 67, 62, 13062, 1-w.countItem(e, 13062), 2000)
		}
		goal := aiWaypoint{x: 66, y: 82, exitFloor: 2005}
		if d.leg == -1 {
			goal = aiWaypoint{x: 10, y: 15, exitFloor: 2000}
		}
		if w.game.FishingMarket == nil {
			if d.leg == -1 {
				goal.x = 0
			} else {
				goal.x, goal.y = 73, 92
			}
		}
		if warp, ok := w.game.WarpAt(e.floor, goal.x, goal.y); !ok || warp.ToFloor != goal.exitFloor {
			return w.endDoctorTraining(e, "诊所出口不符")
		}
		return w.walkDoctor(e, d, goal)
	}
	leg := doctorTrail[d.leg]
	if leg.floor != e.floor {
		return w.endDoctorTraining(e, "偏离阿布路线")
	}
	goal := aiWaypoint{x: leg.x, y: leg.y, exitFloor: leg.to}
	if leg.area == 0 && leg.to == 0 {
		goal.radius = 2
	}
	if leg.to != 0 || !goal.reached(e.x, e.y) {
		return w.walkDoctor(e, d, goal)
	}
	if leg.area == 0 || d.pet.Level >= leg.level {
		w.restDoctorPet(e, d)
		d.leg++
		d.dry = 0
		d.nextEncounter = time.Time{}
		return true
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.Index != leg.area || w.residentDownBlocked(e, leg.area) ||
		!w.activityEncounterEnabled(e, activities.Route{Floor: e.floor, At: activities.Point{e.x, e.y}, Encounter: leg.area}) ||
		w.petLoyalty(e, d.pet) < residentSafeBattleLoyalty {
		return w.endDoctorTraining(e, "暂停危险区域的培养")
	}
	if !d.atCamp {
		if e.pets.Battle != d.slot && !w.requestPetState(e, d.slot, "battle") {
			return w.endDoctorTraining(e, "任务宠无法出战")
		}
		d.atCamp = true
	}
	if !w.doctorAtCamp(e, area) {
		return w.endDoctorTraining(e, "任务宠已被换下")
	}
	// One extra clinic trip is permitted only after gaining experience.
	// Recheck the reserve and bag space before using the return feather.
	if !d.refilled && d.pet.Level > 1 && w.countItem(e, 1501) == 0 {
		ticket := w.doctorFeather(e)
		if ticket >= 0 && w.freeBagSlots(e) >= 40 && w.residentDiscretionaryGold(e) >= 4000 {
			w.restDoctorPet(e, d)
			w.useWarp(e, ticket, w.itemDef(e.inv[ticket]))
			if e.floor != 2000 {
				return w.endDoctorTraining(e, "未能回村补给")
			}
			d.refilled = true
			d.leg = -4
			d.dry = 0
			return true
		}
	}
	if w.recoverWithAssist(e, fieldRecovery{medicine: true, healHP: 75, petHP: 75}) {
		return true
	}
	if w.belowEncounterHP(e, 60) {
		return w.endDoctorTraining(e, "需要治疗，暂停培养")
	}
	// Use the same ten-second encounter clock and equipment checks as
	// ordinary stationary hunting. Waiting for the next roll is not a loss.
	if !d.nextEncounter.IsZero() && w.now().Before(d.nextEncounter) {
		return true
	}
	if d.level == d.pet.Level && d.exp == d.pet.Exp {
		d.dry++
	} else {
		d.dry = 0
	}
	d.level, d.exp = d.pet.Level, d.pet.Exp
	if d.dry >= 8 {
		return w.endDoctorTraining(e, "任务宠连续未获得经验")
	}
	w.assistStationary(e, &d.nextEncounter)
	return true
}

// Return encounters may reselect the trainee. Release only the original
// battle pet, then let the normal quest checks and native NPC select again.
func (w *World) finishDoctorReturn(e *entity, d *doctorTraining) {
	if e.floor != 11006 || !doctorRecruit(e, d.pet) || w.petAt(e, d.slot) != d.pet || d.pet.Level < 30 ||
		e.party != nil || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.pets.Ride == d.slot || e.pets.Standby&(1<<d.slot) != 0 || e.busy() || e.window != nil {
		return
	}
	w.restDoctorPet(e, d)
	w.startResidentDoctor(e)
}
