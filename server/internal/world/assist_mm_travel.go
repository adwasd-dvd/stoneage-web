package world

import (
	"sa/server/internal/activities"
)

// A village errand from the record point is a short walk, even when
// carrying a feather. Let the normal assist walker handle the real warp
// and re-evaluate the task on the other side before using any item.
func (w *World) mmLeaveElderHouse(e *entity, t *playerAssistTask) bool {
	if e.floor != fishingElderHouse {
		return false
	}
	exit := w.fishingResidentCircuit().leaveHome[0]
	t.sendStatus(e, "running", "从渔村村长家步行出门，接续 MM 行程", false)
	w.walkPlayerAssistRoute(e, t, activities.Route{
		Floor: e.floor, At: activities.Point{exit.x, exit.y}, To: fishingVillage, Action: "walk",
	}, exit)
	return true
}

// Use the same village exits, nursery points and trails as resident MM
// practice. Elsewhere leave the player's chosen encounter area alone.
func (w *World) mmNursery(e *entity, t *playerAssistTask) bool {
	m := t.mm.pet
	if m.TempNo != transPetRebel || m.Level >= m.LimitLevel || m.LimitLevel > 20 {
		return false
	}
	if katanPracticeStage(e, m) {
		w.mmFly(e, t, 1000)
		return true
	}
	// The two trails cross before the camp. Keep following the trail
	// we started until actually entering the next village.
	circuit := t.mm.nursery
	switch {
	case e.floor == fishingElderHouse:
		return w.mmLeaveElderHouse(e, t)
	case e.floor == fishingVillage:
		circuit = &fishingCircuit
	case e.floor == 1000:
		circuit = &samugirCircuit
	case e.floor == fishingOutskirts:
		if circuit == nil {
			circuit = &samugirCircuit
			if m.LimitLevel == 10 && e.x < residentPetTrailAnchor.x {
				circuit = &fishingCircuit
			}
		}
	default:
		return false
	}
	t.mm.nursery = circuit
	if t.mm.slot != e.pets.Battle || t.mm.slot == e.pets.Ride {
		w.pausePlayerAssistTask(e, "请先把本次 MM 单独设为战宠，再出村练宠")
		return true
	}
	trail := circuit.petPracticeTrail()
	goal := residentPetTrailAnchor
	route := activities.Route{Floor: e.floor, Action: "walk"}
	switch {
	case e.floor == circuit.villageFloor:
		goal = circuit.leaveVillage[0]
		route.To = goal.exitFloor
	case m.Level < 6:
		goal = circuit.training[0]
	case m.Level < residentPetTrailLevel:
		goal = trail[0]
	default:
		for _, pt := range trail[:len(trail)-1] {
			route.Checkpoints = append(route.Checkpoints, activities.Point{pt.x, pt.y})
		}
	}
	if goal.exitFloor == 0 && goal.reached(e.x, e.y) {
		return false
	}
	route.At = activities.Point{goal.x, goal.y}
	t.sendStatus(e, "running", "沿村外练宠路线前往 MM 练级点", false)
	w.walkPlayerAssistRoute(e, t, route, goal)
	return true
}

// Offer only the verified solo ticket connecting this actual stage and
// endpoint. Declining or not carrying a ticket leaves manual travel open.
func (w *World) mmTransfer(e *entity, t *playerAssistTask) bool {
	m := t.mm.pet
	if m.TempNo != transPetRebel {
		return false
	}
	to := 0
	if m.Level == m.LimitLevel {
		if m.Level == 70 && w.mmLeaveElderHouse(e, t) {
			return true
		}
		switch {
		case m.Level == 25 && e.floor == 10103:
			to = 5000
		case m.Level == 30 && e.floor == 5540:
			if leg, _ := w.kaluFeather(e); leg == mmKaluViaJaja {
				to = 3000
			} else {
				to = 4000
			}
		case (m.Level == 35 || m.Level == 40) && e.floor == 10103:
			to = 3000
		default:
			if trip := fordTripFor(m.Level); trip != nil && trip.allowed(e) && (e.floor == trip.site().floor || m.Level == 70 && e.floor == fishingVillage) && w.importedAssistRoutes[trip.walk].script != nil {
				to = trip.start
			}
		}
	} else if kelReturnStage(e, m) && (e.floor == 4000 || e.floor == 20301) {
		to = 1000
	} else if fordStage(e, m) {
		trip := practiceTripFor(m.LimitLevel)
		site := trip.site()
		if e.floor == trip.previous() && w.importedAssistRoutes[site.walk].script != nil {
			to = site.village
		}
	}
	if to == 0 || to == e.floor {
		return false
	}
	w.mmFly(e, t, to)
	return true
}
