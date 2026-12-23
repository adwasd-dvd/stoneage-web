package world

import (
	"slices"

	"sa/server/internal/activities"
)

// Only the mining stages need this approach. Keep their original inventory,
// pet and budget checks in Plan.Next and the two normal activity executors.
func (w *World) heroMineDeparture(e *entity, target int) (activities.Route, bool) {
	if target != fishingOutskirts && target != 10603 && target != 10605 {
		return activities.Route{}, false
	}
	var door aiWaypoint
	switch e.floor {
	case fishingElderHouse, fishingClinic:
		door, _ = w.recruitFishingExit(e)
	case 2009:
		door = aiWaypoint{x: 10, y: 26, exitFloor: fishingVillage}
	case fishingVillage:
		door = fishingCircuit.leaveVillage[0]
	default:
		return activities.Route{}, false
	}
	warp, ok := w.game.WarpAt(e.floor, door.x, door.y)
	if !ok || warp.Free != "" || warp.ToFloor != door.exitFloor || w.warpClosedReason(warp) != "" ||
		e.floor == fishingVillage && (warp.ToX != 114 || warp.ToY != 662) {
		return activities.Route{}, false
	}
	return activities.Route{Floor: e.floor, At: activities.Point{door.x, door.y}, To: door.exitFloor, Action: "walk"}, true
}

// The shop and the single-player gate are two tiles apart. Both starts on
// Sainas need the same road even when the mining right is already in the bag.
func (w *World) heroMineRoad(e *entity, plan activities.Plan, route *activities.Route) bool {
	gate := w.mineGate()
	if gate == nil || gate.hidden() || gate.npc.Function != "WarpMan" || e.party != nil ||
		route.Action == "buy" && w.hasItem(e, 2477) {
		return false
	}
	if route.Action == "gate" && w.residentActivityNPC(*route) != gate {
		return false
	}
	for _, stage := range plan.Stage {
		shop := stage.Target
		if shop.Action != "buy" || shop.Item != 2477 || shop.Floor != fishingOutskirts {
			continue
		}
		route.Checkpoints = shop.Checkpoints
		break
	}
	if len(route.Checkpoints) == 0 {
		return false
	}
	route.StartRadius = 40
	at := activities.Point{e.x, e.y}
	if route.AllowsStart(at) {
		return true
	}

	// Follow the fishing freight road to (429,430), then join the existing
	// Samugir approach at (453,400). Never append to a shared plan slice.
	join := slices.Index(route.Checkpoints, activities.Point{453, 400})
	if join < 0 {
		return false
	}
	var west []activities.Point
	for _, p := range freightToSamugir {
		west = append(west, activities.Point{p.x, p.y})
		if p.x == 429 && p.y == 430 {
			route.Checkpoints = append(west, route.Checkpoints[join:]...)
			route.ExactCheckpoints = true
			return route.AllowsStart(at)
		}
	}
	return false
}
