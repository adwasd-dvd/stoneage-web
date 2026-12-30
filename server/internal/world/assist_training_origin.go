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

// A one-shot redecision for the native visitor fare, not a new task budget.
// It is never materialized in a checkpoint or copied to a replacement task.
type residentPracticeFare struct {
	run         *residentSharedAssist
	goals       *trainingGoals
	target      [1 + PetSlots]int
	pets        [PetSlots]*Pet
	record      data.Hometown
	limit       int
	quote       int // set only at the safe, still-short native funding stop
	shortGold   int
	returnEpoch int
	returned    bool
	fieldEpoch  int
	shortEarned int
	needsEarned bool // after an injury, only this trip's settled earnings can replace the old proof
	care        practiceFareCare
	careGold    int
}

type practiceFareCare uint8

const (
	fareCareNone practiceFareCare = iota
	fareCareGate
	fareCareEntry
	fareCareNurse
	fareCareExit
)

func (f *residentPracticeFare) clearTrip() {
	f.quote, f.shortGold, f.shortEarned, f.fieldEpoch = 0, 0, 0, 0
	f.returned, f.returnEpoch, f.care, f.careGold = false, 0, fareCareNone, 0
}

func (f *residentPracticeFare) coversGate(e *entity, t *playerAssistTraining, price int) bool {
	gain := e.char.Gold - f.shortGold
	return f.fieldEpoch == e.moveEpoch && f.quote == price && price > f.limit && gain > 0 &&
		(!f.needsEarned || gain == t.session.earned-f.shortEarned)
}

// Called only around the owning task's synchronous walking step. An epoch
// alone cannot distinguish the expected native door from another transfer.
func (w *World) practiceFareCrossing(e *entity, from int, goal aiWaypoint, epoch int) bool {
	warp, ok := w.game.WarpAt(from, goal.x, goal.y)
	return ok && warp.Free == "" && goal.exitFloor == e.floor && warp.ToFloor == e.floor &&
		warp.ToX == e.x && warp.ToY == e.y && e.moveEpoch == epoch+1
}

// Only the internal self-choice bid may remember the automatically clamped
// starting allowance. Explicit starts must not infer provenance from gold.
func (w *World) bindResidentPracticeFare(e *entity, task *playerAssistTask) {
	t := task.training
	if !t.destination.selfChosenResidentPractice(e) || !w.residentPracticeOwnsReturn(e, task) || !task.start.ConfirmGold {
		return
	}
	record := w.elderPos(e)
	if v := practiceRecordVillage(record.Floor); v == 0 || v == fishingVillage {
		return
	}
	offer := w.trainingReturnOffer(e)
	limit := task.start.GoldLimit
	if offer.shop == nil || limit != w.residentDiscretionaryGold(e) || limit >= offer.good.price {
		return
	}
	g := t.destination.goals
	t.practiceFare = &residentPracticeFare{
		run: e.aiActor.resident.sharedAssist, goals: g, target: g.target, pets: g.pets, record: record, limit: limit,
	}
}

func (w *World) liveResidentPracticeFare(e *entity, task *playerAssistTask) *residentPracticeFare {
	t := task.training
	f := t.practiceFare
	if f == nil {
		return nil
	}
	g := t.destination.goals
	if !t.destination.selfChosenResidentPractice(e) || !w.residentPracticeOwnsReturn(e, task) || w.players[e.id] != e ||
		f.run != e.aiActor.resident.sharedAssist || f.goals != g || f.target != g.target || f.pets != g.pets || g.check(w, e) != "" ||
		f.record != w.elderPos(e) || !task.start.ConfirmGold || task.start.GoldLimit != f.limit {
		t.practiceFare = nil
		return nil
	}
	if f.returned && (e.floor != fishingVillage || f.returnEpoch != e.moveEpoch || f.careGold != 0 && f.careGold != e.char.Gold) {
		if !f.needsEarned {
			t.practiceFare = nil // unchanged expiry for the ordinary healthy return
			return nil
		}
		f.clearTrip()
	}
	if f.care != fareCareNone {
		floor := fishingClinic
		switch f.care {
		case fareCareGate:
			floor = fishingOutskirts
		case fareCareEntry:
			floor = fishingVillage
		}
		if e.floor != floor || f.returnEpoch != e.moveEpoch || f.careGold != e.char.Gold || t.clinic != (f.care != fareCareExit) {
			f.clearTrip()
		}
	}
	return f
}

// Visitors without a local record farm within walking distance of the
// fishing gate until the next return ticket and treatment are covered.
func (w *World) visitorFare(e *entity, task *playerAssistTask) bool {
	t, c := task.training, w.fishingResidentCircuit()
	fare := w.liveResidentPracticeFare(e, task)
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
		if w.marefiaSoloFeather(e, 13062, "0 2000 65 58") >= 0 {
			t.practiceFare = nil
			return false
		}
		if t.clinic {
			if fare != nil && fare.care != fareCareEntry {
				fare.needsEarned = true
				fare.clearTrip()
			}
			return false
		}
		if w.freeBagSlots(e) == 0 {
			w.pausePlayerAssistTask(e, "返程羽毛需要一个空位")
			return true
		}
		if ready {
			return false
		}
		if fare != nil {
			fare.clearTrip()
		}
		t.gate = true
		goal, epoch := c.leaveVillage[0], e.moveEpoch
		walk(goal)
		if fare != nil && w.practiceFareCrossing(e, fishingVillage, goal, epoch) && w.liveResidentPracticeFare(e, task) == fare {
			fare.fieldEpoch = e.moveEpoch
		}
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
		if fare != nil && t.clinic {
			fare.needsEarned = true
			if !ready || !fare.coversGate(e, t, offer.good.price) {
				// The resident may still heal and start another outing. No
				// village cash or later clinic flag can rearm this one.
				fare.clearTrip()
			} else if fare.care == fareCareNone {
				fare.care, fare.careGold, fare.returnEpoch = fareCareGate, e.char.Gold, e.moveEpoch
			}
		}
		goal, epoch := c.returnVillage[0], e.moveEpoch
		funded := fare != nil && ready && fare.coversGate(e, t, offer.good.price)
		walk(goal)
		if funded && w.practiceFareCrossing(e, fishingOutskirts, goal, epoch) && task.state == "running" &&
			e.assistTask == task && t.practiceFare == fare && fare.quote <= w.residentDiscretionaryGold(e) {
			switch {
			case t.clinic && fare.care == fareCareGate && e.char.Gold == fare.careGold:
				fare.care, fare.returnEpoch = fareCareEntry, e.moveEpoch
			case !t.clinic && fare.care == fareCareNone:
				fare.returned, fare.returnEpoch = true, e.moveEpoch
			}
			w.liveResidentPracticeFare(e, task)
		}
		return true
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.ProbMax <= 0 || !w.residentTrainingSpotSafe(e, area) {
		w.pausePlayerAssistTask(e, "渔村门口没有安全的筹资练级点")
		return true
	}
	t.destination.floor, t.area = e.floor, area.Index
	next, gold, earned := t.next, e.char.Gold, t.session.earned
	w.assistStationary(e, &t.next)
	if fare != nil && fare.fieldEpoch == e.moveEpoch && offer.good.price > fare.limit && !t.next.Equal(next) &&
		w.liveResidentPracticeFare(e, task) == fare {
		fare.quote, fare.shortGold, fare.shortEarned = offer.good.price, gold, earned
	}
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
