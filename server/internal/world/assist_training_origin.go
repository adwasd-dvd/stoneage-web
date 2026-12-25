package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Before the first fishing trip a resident earns the fare at its actual
// village gate. Never send an unrelated traveller to a different record point.
func (w *World) trainingOrigin(e *entity) int {
	if !isResident(e) {
		return 0
	}
	if task := e.assistTask; task != nil && task.training != nil && task.training.destination.trioVillageTrip() {
		return 0 // This campaign owns a separate, authorised visit.
	}
	home := w.elderPos(e).Floor
	for _, v := range []int{1000, 3000, 4000} {
		if home == v+6 {
			return v
		}
	}
	return 0
}

func (w *World) trainingDoor(from, to int) (data.Warp, bool) {
	var best data.Warp
	for _, door := range w.game.Warps[from] {
		if door.Free != "" || door.ToFloor != to || door.Period == "M" || door.Period == "A" || door.Period == "N" {
			continue
		}
		if best.ToFloor == 0 || door.X < best.X || door.X == best.X && door.Y < best.Y {
			best = door
		}
	}
	return best, best.ToFloor != 0
}

func (w *World) stepTrainingOrigin(e *entity, task *playerAssistTask, v int) {
	t := task.training
	walk := func(goal aiWaypoint) {
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, To: goal.exitFloor, Action: "walk"}, goal)
	}
	door := func(floor int) {
		wp, ok := w.trainingDoor(e.floor, floor)
		if !ok {
			w.pausePlayerAssistTask(e, "缺少通往练级或补给地点的村口")
			return
		}
		walk(aiWaypoint{x: wp.X, y: wp.Y, exitFloor: floor})
	}
	if e.floor == v+6 {
		door(v)
		return
	}
	if e.floor == v+5 {
		if !w.belowEncounterHP(e, 95) {
			door(v)
			return
		}
		nurse := w.careNurse(&aiResidentCircuit{clinicFloor: e.floor})
		if nurse == nil {
			w.pausePlayerAssistTask(e, "找不到本村护士")
			return
		}
		if chebyshev(e, nurse) > min(2, healerRange(nurse)) {
			walk(aiWaypoint{x: nurse.x, y: nurse.y, radius: min(2, healerRange(nurse))})
			return
		}
		w.playerClinicTreatment(e, nurse, max(0, e.char.Gold-e.aiActor.resident.credit.Principal))
		if w.belowEncounterHP(e, 95) {
			w.pausePlayerAssistTask(e, "本村治疗后仍无法安全出发")
		}
		return
	}
	slot := -1
	for i, it := range e.inv[data.EquipSlots:] {
		if it != nil && !it.Merged && !it.QuestReward && playerFeatherFits(e, w.itemDef(it), fishingVillage) {
			slot = i + data.EquipSlots
			break
		}
	}
	offer := w.playerFeatherOfferAt(e, v, fishingVillage)
	low := w.belowEncounterHP(e, 95)
	spare := w.trainingReturnOffer(e)
	if spare.shop == nil || offer.shop == nil {
		w.pausePlayerAssistTask(e, "没有可用的渔村羽毛报价")
		return
	}
	total := spare.good.price
	if slot < 0 {
		total += offer.good.price
	}
	ready := total <= w.residentDiscretionaryGold(e)
	outside := trainingOutskirts(v)
	if e.floor == v {
		switch {
		case low:
			door(v + 5)
		case w.residentTrainingFeatherHazard(e) || w.automaticWarpBlocked(e):
			w.pausePlayerAssistTask(e, automaticWarpAdvice)
		case slot >= 0 && ready:
			w.useWarp(e, slot, w.itemDef(e.inv[slot]))
			if e.floor != fishingVillage {
				w.pausePlayerAssistTask(e, "出发羽毛未送达渔村")
			}
		case ready:
			goal := residentCounter(offer.shop)
			if !goal.reached(e.x, e.y) {
				walk(goal)
				return
			}
			w.face(e, offer.shop)
			if !w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
				w.pausePlayerAssistTask(e, "购买渔村羽毛失败，请检查背包空位")
				return
			}
			w.itemsChanged(e)
		default:
			door(outside)
		}
		return
	}
	if !w.nearTrainingGate(e, v) {
		w.pausePlayerAssistTask(e, "请先回到出生村或渔村")
		return
	}
	if low || ready {
		if block := w.tryReturnHome(e); block != returnHomeAllowed {
			w.pausePlayerAssistTask(e, block.message())
		}
		return
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.ProbMax <= 0 || !w.residentTrainingSpotSafe(e, area) {
		w.pausePlayerAssistTask(e, "村口没有安全的筹资练级点")
		return
	}
	t.destination.floor, t.area = e.floor, area.Index
	task.sendStatus(e, "running", "在本村门口练级，攒渔村羽毛和诊费", false)
	w.assistStationary(e, &t.next)
}

// Visitors without a local record farm within walking distance of the
// fishing gate until the next return ticket and treatment are covered.
func (w *World) visitorFare(e *entity, task *playerAssistTask) bool {
	t, c := task.training, w.fishingResidentCircuit()
	if !t.gate && e.floor != fishingVillage {
		return false
	}
	offer := w.trainingReturnOffer(e)
	if offer.shop == nil {
		w.pausePlayerAssistTask(e, "没有返程羽毛报价")
		return true
	}
	ready := offer.good.price <= w.residentDiscretionaryGold(e)
	walk := func(goal aiWaypoint) {
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, To: goal.exitFloor, Action: "walk"}, goal)
	}
	if e.floor == fishingVillage {
		t.gate = false
		if w.marefiaSoloFeather(e, 13062, "0 2000 65 58") >= 0 || t.clinic {
			return false
		}
		if w.freeBagSlots(e) == 0 {
			w.pausePlayerAssistTask(e, "返程羽毛需要一个空位")
			return true
		}
		if ready {
			return false
		}
		t.gate = true
		walk(c.leaveVillage[0])
		return true
	}
	if e.floor != fishingOutskirts {
		w.pausePlayerAssistTask(e, "返程筹款路线中断")
		return true
	}
	if w.belowEncounterHP(e, 95) {
		t.clinic = true
	}
	if ready || t.clinic {
		walk(c.returnVillage[0])
		return true
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.ProbMax <= 0 || !w.residentTrainingSpotSafe(e, area) {
		w.pausePlayerAssistTask(e, "渔村门口没有安全的筹资练级点")
		return true
	}
	t.destination.floor, t.area = e.floor, area.Index
	w.assistStationary(e, &t.next)
	return true
}

func (w *World) atTrainingOrigin(e *entity) bool {
	v := w.trainingOrigin(e)
	if v == 0 {
		return false
	}
	if e.floor == v || e.floor == v+6 || e.floor == v+5 {
		return true
	}
	if task := e.assistTask; e.floor == fishingOutskirts && task != nil && task.training != nil && task.training.gate {
		return true
	}
	return w.nearTrainingGate(e, v)
}

func (w *World) nearTrainingGate(e *entity, v int) bool {
	wp, ok := w.trainingDoor(v, trainingOutskirts(v))
	return ok && e.floor == wp.ToFloor && max(abs(wp.ToX-e.x), abs(wp.ToY-e.y)) <= 12
}

func trainingOutskirts(v int) int {
	if v == 1000 {
		return 100
	}
	return 200
}
