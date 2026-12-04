package world

import (
	"time"

	"sa/server/internal/data"
)

const (
	fishingElderHouse = 2006
	fishingVillage    = 2000
	fishingOutskirts  = 100
	fishingClinic     = 2005
)

type aiResident struct {
	doorOffset, trainingSteps int
	index                     int
	circuit                   *aiResidentCircuit
	nextPassCheck             time.Time
	returning                 bool
	defeats                   int
	criticalSince             time.Time
	lastProgress              time.Time
	review                    string
	resupplied                bool
	clinicVisited             bool
	alternateSpot             bool
	path                      []int
	pathFloor, pathX, pathY   int
	destination               aiWaypoint
}

type aiWaypoint struct {
	x, y, radius int
	exitFloor    int
}

type aiRouteNode struct{ x, y, prev, dir, depth int }

// The world processes path searches serially, so resident routes can reuse one search buffer.
type aiRouteSearch struct {
	queue []aiRouteNode
	seen  map[[2]int]bool
}

type aiResidentCircuit struct {
	homeFloor, villageFloor, clinicFloor                                                   int
	home, counter, nurse                                                                   aiWaypoint
	leaveHome, leaveVillage, returnVillage, returnHome, enterClinic, leaveClinic, training [2]aiWaypoint
}

var fishingCircuit = aiResidentCircuit{
	homeFloor: fishingElderHouse, villageFloor: fishingVillage, clinicFloor: fishingClinic,
	home: aiWaypoint{x: 20, y: 16, radius: 2}, counter: aiWaypoint{x: 67, y: 62, radius: 1},
	nurse:         aiWaypoint{x: 11, y: 8, radius: 2},
	leaveHome:     [2]aiWaypoint{{x: 20, y: 21, exitFloor: fishingVillage}, {x: 21, y: 21, exitFloor: fishingVillage}},
	leaveVillage:  [2]aiWaypoint{{x: 108, y: 81, exitFloor: fishingOutskirts}, {x: 108, y: 82, exitFloor: fishingOutskirts}},
	returnVillage: [2]aiWaypoint{{x: 113, y: 662, exitFloor: fishingVillage}, {x: 113, y: 663, exitFloor: fishingVillage}},
	returnHome:    [2]aiWaypoint{{x: 56, y: 48, exitFloor: fishingElderHouse}, {x: 57, y: 48, exitFloor: fishingElderHouse}},
	enterClinic:   [2]aiWaypoint{{x: 73, y: 92, exitFloor: fishingClinic}, {x: 73, y: 92, exitFloor: fishingClinic}},
	leaveClinic:   [2]aiWaypoint{{x: 0, y: 15, exitFloor: fishingVillage}, {x: 0, y: 15, exitFloor: fishingVillage}},
	training:      [2]aiWaypoint{{x: 118, y: 663, radius: 2}, {x: 122, y: 666, radius: 2}},
}

var samugirCircuit = aiResidentCircuit{
	homeFloor: 1006, villageFloor: 1000, clinicFloor: 1005,
	home: aiWaypoint{x: 15, y: 22, radius: 2}, counter: aiWaypoint{x: 64, y: 112, radius: 1},
	nurse:         aiWaypoint{x: 17, y: 13, radius: 2},
	leaveHome:     [2]aiWaypoint{{x: 10, y: 20, exitFloor: 1000}, {x: 10, y: 21, exitFloor: 1000}},
	leaveVillage:  [2]aiWaypoint{{x: 49, y: 117, exitFloor: fishingOutskirts}, {x: 49, y: 118, exitFloor: fishingOutskirts}},
	returnVillage: [2]aiWaypoint{{x: 638, y: 492, exitFloor: 1000}, {x: 638, y: 493, exitFloor: 1000}},
	returnHome:    [2]aiWaypoint{{x: 98, y: 44, exitFloor: 1006}, {x: 98, y: 45, exitFloor: 1006}},
	enterClinic:   [2]aiWaypoint{{x: 80, y: 66, exitFloor: 1005}, {x: 81, y: 66, exitFloor: 1005}},
	leaveClinic:   [2]aiWaypoint{{x: 15, y: 21, exitFloor: 1000}, {x: 16, y: 21, exitFloor: 1000}},
	training:      [2]aiWaypoint{{x: 633, y: 492, radius: 2}, {x: 633, y: 496, radius: 2}},
}

func newAIResident(index int) *aiResident {
	return &aiResident{index: index, doorOffset: index % 2, circuit: &fishingCircuit}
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
	circuit := p.resident.circuit
	home := circuit.home
	w.spawnAIActor(p, &entity{floor: circuit.homeFloor, x: home.x + 2*p.resident.doorOffset, y: home.y}, 2+p.resident.index/4)
}

func (w *World) stepAIResident(e *entity) {
	p, r := e.aiActor, e.aiActor.resident
	if w.prepareAIResident(e) {
		return
	}
	var goal aiWaypoint
	side, circuit := r.doorOffset, r.circuit
	switch e.floor {
	case circuit.homeFloor:
		if r.returning && (r.clinicVisited || !w.residentNeedsClinic(e)) {
			goal = circuit.home
			if goal.reached(e.x, e.y) {
				r.returning, r.trainingSteps = false, 0
				r.resupplied, r.clinicVisited = false, false
				r.defeats, r.criticalSince = 0, time.Time{}
				w.distributeResidentPoints(e, e.char.Points, e.char.Level)
				p.goal, p.nextStep = "rest", w.now().Add((12+time.Duration(r.index)*2)*time.Second)
				w.saveAIActor(e)
				return
			}
		} else {
			goal = circuit.leaveHome[side]
		}
	case circuit.villageFloor:
		goal = circuit.leaveVillage[side]
		if r.returning {
			goal = circuit.returnHome[side]
			if w.residentNeedsClinic(e) && !r.clinicVisited {
				goal = circuit.enterClinic[side]
			}
		} else if !r.resupplied {
			goal = circuit.counter
			if goal.reached(e.x, e.y) {
				r.resupplied = true
				p.nextStep = w.now().Add(6 * time.Second)
				w.saveAIActor(e)
				return
			}
		}
	case circuit.clinicFloor:
		goal = circuit.leaveClinic[side]
		if !r.clinicVisited {
			goal = circuit.nurse
			if goal.reached(e.x, e.y) {
				w.residentClinic(e)
				r.clinicVisited = true
				w.saveAIActor(e)
				return
			}
		}
	case fishingOutskirts:
		if r.returning {
			goal = circuit.returnVillage[side]
		} else {
			goal = circuit.training[side]
			if r.alternateSpot {
				goal.y += 3
			}
			if goal.reached(e.x, e.y) || r.trainingSteps > 0 {
				r.trainingSteps++
				if r.trainingSteps >= 48+side*8+(r.index/2)*3 {
					r.returning = true
					w.saveAIActor(e)
					return
				}
				p.goal = "train"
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

// Retain the server's configured number of points while allocating each
// level separately so a multi-level win respects the level breakpoints.
func (w *World) distributeResidentPoints(e *entity, points, level int) {
	c := &e.char
	for i := range min(points, c.Points) {
		switch {
		case level <= 30 && i%3 == 2, level <= 60 && level > 30 && i%3 == 1, level > 60 && i%3 != 0:
			c.Tgh++
		case level > 30 && level <= 60 && i%3 == 2:
			c.Str++
		default:
			c.Dex++
		}
		c.Points--
	}
}

func (w *World) prepareAIResident(e *entity) bool {
	r := e.aiActor.resident
	now := w.now()
	if r.review != "" && w.planAIActor(e, r.review) {
		r.review = ""
	}
	hp, mp := w.maxHPMP(e)
	hurt, depleted := e.char.HP >= 0 && e.char.HP*2 < hp, e.char.MP*5 < mp*2
	if e.floor == fishingOutskirts {
		critical := (e.char.HP >= 0 && e.char.HP*10 < hp*3) || e.char.MP*10 < mp*3
		if !critical {
			r.criticalSince = time.Time{}
		} else if r.criticalSince.IsZero() {
			r.criticalSince = now
		}
		if r.defeats >= 2 || (!r.criticalSince.IsZero() && now.Sub(r.criticalSince) >= 2*time.Minute) || residentFullBag(e) {
			r.returning = true
		}
		if r.trainingSteps > 0 {
			if r.lastProgress.IsZero() {
				r.lastProgress = now
			} else if now.Sub(r.lastProgress) >= 20*time.Minute {
				r.review = "在练级区很久没有经验进展"
				r.lastProgress = now
				r.returning = true
			}
		}
	}
	if hurt || depleted {
		if slot := w.residentRecoverySlot(e, hurt, false); slot >= 0 {
			w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
			return true
		}
		if depleted && hurt {
			if slot := w.residentRecoverySlot(e, false, false); slot >= 0 {
				w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
				return true
			}
		}
	}
	return w.shopAIActor(e)
}

func (w *World) residentNeedsClinic(e *entity) bool {
	hp, mp := w.maxHPMP(e)
	return (e.char.HP >= 0 && e.char.HP < hp) || e.char.MP < mp || w.petsHurt(e)
}

func (w *World) residentClinic(e *entity) {
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.npc.Function != "WindowHealer" || !nearDialogueNPC(e, n) || chebyshev(e, n) > healerRange(n) {
			continue
		}
		if w.residentNeedsClinic(e) {
			hp, mp := w.maxHPMP(e)
			cost := healerCost(e, n, e.char.HP >= 0 && e.char.HP < hp, e.char.MP < mp)
			if e.char.Gold >= cost {
				w.face(e, n)
				w.healerReply(e, n, healAll, BtnYes, "")
				e.window = nil
			}
		}
		return
	}
}

func residentFullBag(e *entity) bool {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			return false
		}
	}
	return true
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
	if !r.returning && (e.floor == r.circuit.villageFloor || e.floor == fishingOutskirts) {
		w.considerResidentPass(e)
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
	return w.searchAIResidentPath(e, e.x, e.y, goal, 0)
}

func (w *World) searchAIResidentPath(e *entity, startX, startY int, goal aiWaypoint, maxSteps int) []int {
	f := w.game.Floors[e.floor]
	if f == nil {
		return nil
	}
	search := &w.aiActors.routeSearch
	search.queue = append(search.queue[:0], aiRouteNode{x: startX, y: startY, prev: -1})
	if search.seen == nil {
		search.seen = make(map[[2]int]bool)
	}
	clear(search.seen)
	seen := search.seen
	seen[[2]int{startX, startY}] = true
	for _, o := range w.floors[e.floor] {
		if o != e && !o.hidden() && !o.isAIActorPet() {
			seen[[2]int{o.x, o.y}] = true
		}
	}
	const maxVisited = 22000
	// A blocked tile near the shore should never make a short route search the island.
	local := e.floor == fishingOutskirts && max(abs(startX-goal.x), abs(startY-goal.y)) <= 24
	xMin, xMax := min(startX, goal.x)-8, max(startX, goal.x)+8
	yMin, yMax := min(startY, goal.y)-8, max(startY, goal.y)+8
	for i := 0; i < len(search.queue) && i < maxVisited; i++ {
		at := search.queue[i]
		if goal.reached(at.x, at.y) {
			var path []int
			for n := at; n.prev >= 0; n = search.queue[n.prev] {
				path = append(path, n.dir)
			}
			for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
				path[left], path[right] = path[right], path[left]
			}
			return path
		}
		if maxSteps > 0 && at.depth == maxSteps {
			continue
		}
		for dir, offset := range MOVE {
			x, y := at.x+offset[0], at.y+offset[1]
			if local && (x < xMin || x > xMax || y < yMin || y > yMax) {
				continue
			}
			point := [2]int{x, y}
			wp, warp := w.game.WarpAt(e.floor, x, y)
			exit := warp && goal.exitFloor != 0 && goal.reached(x, y) && wp.Free == "" && wp.ToFloor == goal.exitFloor
			if seen[point] || !w.game.Tiles.Walkable(f, x, y) || (!exit && (warp || (goal.exitFloor != 0 && goal.reached(x, y)))) {
				continue
			}
			seen[point] = true
			search.queue = append(search.queue, aiRouteNode{x: x, y: y, prev: i, dir: dir, depth: at.depth + 1})
		}
	}
	return nil
}
