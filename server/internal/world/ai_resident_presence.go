package world

import "time"

const residentScreenRadius = ViewRadius - 4

// Consider a short detour through the edge of a player's screen, then rejoin
// the original route. The waypoint is fixed once chosen, even if the player moves.
func (w *World) considerResidentPass(e *entity) {
	r := e.aiActor.resident
	now := w.now()
	const midpoint, rejoin = 4, 8
	if len(r.path) <= rejoin || now.Before(r.nextPassCheck) {
		return
	}
	r.nextPassCheck = now.Add(8 * time.Second)
	var points [rejoin + 1]aiWaypoint
	x, y := e.x, e.y
	points[0] = aiWaypoint{x: x, y: y}
	for i, dir := range r.path[:rejoin] {
		x, y = x+MOVE[dir][0], y+MOVE[dir][1]
		points[i+1] = aiWaypoint{x: x, y: y}
	}
	for range 3 {
		player := w.playerForResidentPass(e.floor, points[midpoint], now)
		if player == nil {
			return
		}
		if w.routeResidentPast(e, player, points[:], midpoint) {
			player.aiResidentPass = now.Add(25 * time.Second)
			return
		}
		player.aiResidentPass = now.Add(8 * time.Second)
	}
}

func (w *World) routeResidentPast(e, player *entity, points []aiWaypoint, midpoint int) bool {
	for _, point := range points {
		if max(abs(player.x-point.x), abs(player.y-point.y)) <= residentScreenRadius {
			return true
		}
	}
	along := points[midpoint]
	waypoint := aiWaypoint{x: along.x + clamp(player.x-along.x, -3, 3), y: along.y + clamp(player.y-along.y, -3, 3)}
	if !w.aiWalkable(e.floor, waypoint.x, waypoint.y) || max(abs(player.x-waypoint.x), abs(player.y-waypoint.y)) > residentScreenRadius {
		return false
	}
	const additionalSteps = 4
	start, end := midpoint-2, len(points)-1
	from := points[start]
	out := w.searchAIResidentPath(e, from.x, from.y, waypoint, 5)
	if len(out) == 0 {
		return false
	}
	back := w.searchAIResidentPath(e, waypoint.x, waypoint.y, points[end], 7)
	if len(back) == 0 || len(out)+len(back) > end-start+additionalSteps {
		return false
	}
	r := e.aiActor.resident
	var path []int
	path = append(path, r.path[:start]...)
	path = append(path, out...)
	path = append(path, back...)
	r.path = append(path, r.path[end:]...)
	r.nextPassCheck = w.now().Add(70 * time.Second)
	return true
}

func (w *World) playerForResidentPass(floor int, along aiWaypoint, now time.Time) *entity {
	var best *entity
	bestDistance := 0
	for _, player := range w.players {
		if player.floor != floor || player.aiActor != nil || player.hidden() || player.busy() {
			continue
		}
		distance := max(abs(player.x-along.x), abs(player.y-along.y))
		if distance > residentScreenRadius+3 {
			continue
		}
		visible := false
		for _, profile := range w.aiActors.profiles {
			if actor := profile.entity; actor != nil && !actor.hidden() && chebyshev(player, actor) <= residentScreenRadius {
				visible = true
				break
			}
		}
		if visible {
			player.aiResidentSeen = now
			continue
		}
		if now.Before(player.aiResidentPass) || (!player.aiResidentSeen.IsZero() && now.Sub(player.aiResidentSeen) < 30*time.Second) {
			continue
		}
		if best == nil || player.aiResidentSeen.Before(best.aiResidentSeen) ||
			(player.aiResidentSeen.Equal(best.aiResidentSeen) && (distance < bestDistance || distance == bestDistance && player.id < best.id)) {
			best, bestDistance = player, distance
		}
	}
	return best
}
