package world

import "time"

const (
	fishingElderHouse = 2006
	fishingVillage    = 2000
	fishingOutskirts  = 100
)

type aiResident struct {
	doorOffset, trainingSteps int
	returning                 bool
	resupplied                bool
	path                      []int
	pathFloor, pathX, pathY   int
	destination               aiWaypoint
}

type aiWaypoint struct {
	x, y, radius int
	exitFloor    int
}

func newAIResident(index int) *aiResident {
	return &aiResident{doorOffset: index}
}

func (w *World) startAIResident(p *aiActorProfile) {
	p.nextStep = w.now().Add(4 * time.Second)
	if p.char.Floor != 0 {
		if f := w.game.Floors[p.char.Floor]; w.game.Tiles.Walkable(f, p.char.X, p.char.Y) {
			if w.aiWalkable(p.char.Floor, p.char.X, p.char.Y) {
				w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
				return
			}
			w.spawnAIActor(p, &entity{floor: p.char.Floor, x: p.char.X, y: p.char.Y}, 1)
			return
		}
	}
	home := fishingHome
	w.spawnAIActor(p, &entity{floor: fishingElderHouse, x: home.x + 2*p.resident.doorOffset, y: home.y}, 2)
}

var fishingHome = aiWaypoint{x: 20, y: 16, radius: 2}
var fishingCounter = aiWaypoint{x: 67, y: 62, radius: 1}

func (w *World) stepAIResident(e *entity) {
	p, r := e.aiActor, e.aiActor.resident
	if w.tendAIActor(e) {
		return
	}
	var goal aiWaypoint
	side := r.doorOffset
	switch e.floor {
	case fishingElderHouse:
		if r.returning {
			goal = fishingHome
			if goal.reached(e.x, e.y) {
				r.returning, r.trainingSteps = false, 0
				r.resupplied = false
				spendResidentPoints(e, side)
				p.goal, p.nextStep = "rest", w.now().Add(12*time.Second)
				w.saveAIActor(e)
				return
			}
		} else {
			goal = aiWaypoint{x: 20 + side, y: 21, exitFloor: fishingVillage}
		}
	case fishingVillage:
		goal = aiWaypoint{x: 108, y: 81 + side, exitFloor: fishingOutskirts}
		if r.returning {
			goal = aiWaypoint{x: 56 + side, y: 48, exitFloor: fishingElderHouse}
		} else if !r.resupplied {
			goal = fishingCounter
			if goal.reached(e.x, e.y) {
				r.resupplied = true
				p.nextStep = w.now().Add(6 * time.Second)
				w.saveAIActor(e)
				return
			}
		}
	case fishingOutskirts:
		if r.returning {
			goal = aiWaypoint{x: 113, y: 662 + side, exitFloor: fishingVillage}
		} else {
			goal = aiWaypoint{x: 118 + 4*side, y: 663 + 3*side, radius: 2}
			if goal.reached(e.x, e.y) || r.trainingSteps > 0 {
				r.trainingSteps++
				if r.trainingSteps >= 48+side*8 {
					r.returning = true
					w.saveAIActor(e)
					return
				}
				p.goal = "train"
				// An injured resident can take a model-suggested break when a player is around.
				if hp, _ := w.maxHPMP(e); e.char.HP > 0 && e.char.HP*4 < hp*3 {
					for _, other := range w.floors[e.floor] {
						if other.kind == "player" && other.aiActor == nil && near(e, other) {
							w.planAIActor(e)
							break
						}
					}
				}
				w.residentTrain(e, goal)
				return
			}
		}
	default:
		// A player may leave a former companion on another map. Resume local activity there.
		w.roamAIActor(e)
		return
	}
	p.goal = "explore"
	w.walkAIResident(e, goal)
}

func spendResidentPoints(e *entity, side int) {
	points := e.char.Points
	secondary := points / 3
	if side == 0 {
		e.char.Str += secondary
	} else {
		e.char.Vital += secondary
	}
	points -= secondary
	e.char.Tgh += points / 2
	e.char.Dex += points - points/2
	e.char.Points = 0
}

func (goal aiWaypoint) reached(x, y int) bool {
	return max(abs(goal.x-x), abs(goal.y-y)) <= goal.radius
}

func (w *World) residentTrain(e *entity, anchor aiWaypoint) {
	if w.game.Battle == nil {
		return
	}
	start := w.rnd.IntN(len(MOVE))
	for i := range MOVE {
		dir := (start + i) % len(MOVE)
		x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
		a := w.game.Battle.AreaAt(e.floor, x, y)
		if max(abs(x-anchor.x), abs(y-anchor.y)) <= 5 && a != nil && a.ProbMax > 0 && w.aiWalkable(e.floor, x, y) {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
	w.walkAIResident(e, anchor)
}

func (w *World) walkAIResident(e *entity, goal aiWaypoint) {
	r := e.aiActor.resident
	if goal != r.destination || e.floor != r.pathFloor || e.x != r.pathX || e.y != r.pathY {
		r.destination, r.path = goal, nil
	}
	if len(r.path) == 0 {
		r.path = w.aiResidentPath(e, goal)
	}
	if len(r.path) == 0 {
		e.aiActor.nextStep = w.now().Add(5 * time.Second)
		return
	}
	dir := r.path[0]
	x, y := e.x+MOVE[dir][0], e.y+MOVE[dir][1]
	wp, warp := w.game.WarpAt(e.floor, x, y)
	if (!warp && !w.aiWalkable(e.floor, x, y)) || (warp && (!goal.reached(x, y) || wp.ToFloor != goal.exitFloor || wp.Free != "")) {
		r.path = nil
		return
	}
	floor := e.floor
	w.movePlayer(e, e.x, e.y, dir)
	r.path = r.path[1:]
	r.pathFloor, r.pathX, r.pathY = floor, x, y
	if e.floor != floor {
		w.saveAIActor(e)
	}
}

// Plan through ordinary walkable tiles and allow only the expected public exit at the destination.
func (w *World) aiResidentPath(e *entity, goal aiWaypoint) []int {
	f := w.game.Floors[e.floor]
	if f == nil {
		return nil
	}
	type node struct{ x, y, prev, dir int }
	queue := []node{{x: e.x, y: e.y, prev: -1}}
	seen := map[[2]int]bool{{e.x, e.y}: true}
	for _, o := range w.floors[e.floor] {
		if o != e && !o.hidden() {
			seen[[2]int{o.x, o.y}] = true
		}
	}
	const maxVisited = 22000
	for i := 0; i < len(queue) && i < maxVisited; i++ {
		at := queue[i]
		if goal.reached(at.x, at.y) {
			var path []int
			for n := at; n.prev >= 0; n = queue[n.prev] {
				path = append(path, n.dir)
			}
			for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
				path[left], path[right] = path[right], path[left]
			}
			return path
		}
		for dir, offset := range MOVE {
			x, y := at.x+offset[0], at.y+offset[1]
			point := [2]int{x, y}
			wp, warp := w.game.WarpAt(e.floor, x, y)
			exit := warp && goal.exitFloor != 0 && goal.reached(x, y) && wp.Free == "" && wp.ToFloor == goal.exitFloor
			if seen[point] || !w.game.Tiles.Walkable(f, x, y) || (!exit && (warp || (goal.exitFloor != 0 && goal.reached(x, y)))) {
				continue
			}
			seen[point] = true
			queue = append(queue, node{x: x, y: y, prev: i, dir: dir})
		}
	}
	return nil
}
