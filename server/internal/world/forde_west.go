package world

import "sa/server/internal/activities"

// The original route cursor points directly at the warp. Keep that cursor
// across the same-map gate so saved routes still refer to the same steps.
func fordeWestEntrance(route *activities.NativeRoute, step activities.NativeRouteStep) bool {
	return route != nil && route.ID == "giiru-forde-training" && step.Action == activities.RouteWarp &&
		step.Floor == 300 && step.To == 30701 && step.At == (activities.Point{122, 170})
}

func (w *World) fordeWestBlocked(e *entity, route *activities.NativeRoute) bool {
	return route != nil && route.ID == "giiru-forde-training" && w.mmDoorBlock(e, mmDoor) != ""
}

var fordeWestApproach = aiWaypoint{x: 117, y: 171}
