package world

import "sa/server/internal/activities"

// Follow the public southern approach to Danna in reverse when the support
// that admitted the party to the route is no longer present.
var residentFordeSupportReturnRoad = func() []aiWaypoint {
	route := residentNativeRouteByID("giiru-danna-training")
	var road []aiWaypoint
	for i := len(route.Steps) - 1; i >= 0; i-- {
		step := route.Steps[i]
		if step.Floor == 300 && step.Action == activities.RouteWalk && step.At[1] >= 240 {
			road = append(road, nativeRouteWaypoint(step))
		}
	}
	return append(road, aiWaypoint{x: 263, y: 417, exitFloor: 5000})
}()

func (w *World) endResidentFordeSupportPair(leader *entity) {
	r := leader.aiActor.resident
	peer := r.supportPeers[0]
	r.supportPeers, r.supportRoute, r.supportPracticeArea = [2]*entity{}, "", nil
	w.prepareResidentFordeSupportReturn(leader)
	if peer != nil && w.players[peer.id] == peer && peer.floor == leader.floor && peer.party == nil &&
		(peer.aiActor.owner == nil || peer.aiActor.owner == leader) {
		w.prepareResidentFordeSupportReturn(peer)
	}
}

func (w *World) prepareResidentFordeSupportReturn(e *entity) {
	r := e.aiActor.resident
	if e.floor != 300 {
		return
	}
	w.pauseResidentTraining(e)
	r.returning = true
	r.training.assigned, r.training.replacementFloor = false, 0
	r.path, r.nativeRouteID, r.trainingRoute = nil, "", nil
	if e.y >= 240 {
		road := residentFordeSupportReturnRoad
		index := nearestResidentWaypoint(road, e.x, e.y)
		goal := road[index]
		if goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 60)) != 0 {
			r.fordeSupportReturnStep = index + 1
		}
	}
	w.recordAIProfile(e.aiActor, "路线恢复", "原班队伍已散，先撤回补给，按现有战力复查")
	w.saveAIActor(e)
}

func (w *World) stepResidentFordeSupportReturn(e *entity) bool {
	r := e.aiActor.resident
	if r.fordeSupportReturnStep == 0 {
		return false
	}
	if e.floor != 300 || e.party != nil {
		r.fordeSupportReturnStep = 0
		return false
	}
	road := residentFordeSupportReturnRoad
	goal := road[r.fordeSupportReturnStep-1]
	if goal.exitFloor == 0 && goal.reached(e.x, e.y) {
		r.fordeSupportReturnStep++
		goal = road[r.fordeSupportReturnStep-1]
	}
	const reason = "队友已离队，沿原生道路退回福尔德"
	if goal.exitFloor != 0 {
		if w.walkPublicResidentExit(e, goal, reason) {
			if e.floor == goal.exitFloor {
				r.fordeSupportReturnStep = 0
				r.returning = false
				w.recordAIProfile(e.aiActor, "路线恢复", "原班队伍离散后安全回到福尔德")
				w.saveAIActor(e)
			}
			return true
		}
	} else if r.destination == goal && len(r.path) != 0 || len(w.aiResidentPath(e, goal)) != 0 {
		e.aiActor.goal = reason
		w.walkAIResident(e, goal)
		return true
	}
	r.fordeSupportReturnStep = 0
	return false
}
