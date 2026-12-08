package world

import (
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

var residentFishingRetreatRoads = func() [3][]aiWaypoint {
	var koao []aiWaypoint
	if route := residentNativeRouteByID("jaruga-namida-training"); route != nil {
		for _, step := range route.Steps {
			if step.Floor != fishingOutskirts || step.Action != activities.RouteWalk {
				break
			}
			koao = append(koao, nativeRouteWaypoint(step))
		}
	}
	abu := residentDungeons[1].approach
	abu = slices.Clone(abu[:len(abu)-1]) // Public approach, without entering the cave.
	sea := residentDungeons[2].approach
	sea = slices.Clone(sea[:len(sea)-1])
	slices.Reverse(koao)
	slices.Reverse(abu)
	slices.Reverse(sea)
	return [3][]aiWaypoint{koao, abu, sea}
}()

var residentSamugirSeaRetreat = func() []aiWaypoint {
	road := residentDungeons[2].samugir
	road = slices.Clone(road[:len(road)-1])
	slices.Reverse(road)
	return road
}()

func (w *World) walkResidentFishingRetreat(e *entity) bool {
	r := e.aiActor.resident
	village := r.circuit.villageFloor
	if e.floor != fishingOutskirts || village != fishingVillage && village != samugirCircuit.villageFloor ||
		e.party != nil || residentHasFreight(e) {
		r.fishingRetreatWaypoints = nil
		return false
	}
	door := r.circuit.returnVillage[r.doorOffset]
	if len(r.fishingRetreatWaypoints) == 0 {
		if max(abs(e.x-door.x), abs(e.y-door.y)) <= 50 ||
			!w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout }) {
			return false
		}
		distance := 56
		roads := residentFishingRetreatRoads[:]
		if village == samugirCircuit.villageFloor {
			roads = [][]aiWaypoint{residentSamugirSeaRetreat}
		}
		for _, road := range roads {
			for i, point := range road {
				d := max(abs(e.x-point.x), abs(e.y-point.y))
				if d < distance && (point.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, point, 72)) > 0) {
					r.fishingRetreatWaypoints, distance = road[i:], d
				}
			}
		}
		if len(r.fishingRetreatWaypoints) == 0 {
			return false
		}
		r.fishingRetreatWaypoints = append(slices.Clone(r.fishingRetreatWaypoints), door)
		w.recordResidentTravel(e, "任务道具限制回记录点，沿原生山路步行回村")
	}
	route := r.fishingRetreatWaypoints
	for len(route) > 1 && route[0].reached(e.x, e.y) {
		route = route[1:]
	}
	r.fishingRetreatWaypoints = route
	e.aiActor.goal = "沿原生山路回村补给"
	w.walkAIResident(e, route[0])
	if e.floor == village {
		r.fishingRetreatWaypoints = nil
		w.recordResidentTravel(e, "已沿原生山路抵达本村，保留任务物品")
	}
	return true
}
