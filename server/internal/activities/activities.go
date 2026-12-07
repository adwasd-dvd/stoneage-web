// Package activities describes native game flows without depending on a
// controller, inventory slot layout, or the legacy scripting engine.
package activities

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed flows.json
var compiled []byte

type Point [2]int

type Plan struct {
	ID, Title, Source string
	Event, Level      int
	RunMinutes        int
	EntryFeathers     []int
	StartFeather      int
	RepeatTripAfter   int
	EntryEvent        int
	PetSlots          int
	Item, Quantity    int
	EscapeWild        bool
	Stage             []Stage
	Travel            []Route
	Exit              []Route
	Reward            Reward
}

type Reward struct {
	Item, SpendPet, Minutes int
	Pets                    []string
	Unlock                  string
}

type Stage struct {
	Phase, Title                     string
	FreeBag, FreePets, DialogueEvent int
	Require                          Requirement
	Target                           Route
	Travel                           []Route
}

type Requirement struct {
	Active, Finished, NotActive, NotFinished, MissingItem int
	ActiveEvents                                          []int
	Floor, MinY, MaxY                                     int
	MaxX                                                  int
	NotReachable                                          *Point
	NPCPosition                                           *[3]int
	NPCFile                                               string
	Item, PetTemplate, PetLevel                           int
}

type Route struct {
	Floor, To, StartRadius int
	At                     Point
	Action, NPC, Keyword   string
	Checkpoints            []Point
	ExactCheckpoints       bool
	Mobile                 bool
	ApproachGuard          string
}

type State struct {
	Floor, Level, FreeBag, FreePets, Items int
	At                                     Point
	Started, Complete                      bool
	EventActive, EventFinished, HasItem    func(int) bool
	HasPet                                 func(template, level int) bool
	HasFeather                             func(floor int) bool
	NPCAt                                  func(int, Point, string) bool
	Reaches                                func(Point) bool
	Approach                               func(target int, routes []Route) (Route, bool)
}

type Step struct {
	Plan, Task, Phase, Blocked string
	DialogueEvent              int
	Target                     Route
}

// Plans decodes the bundled, reviewed procedures. It returns a fresh copy so
// the resident controller and a future human task view can share the schema.
func Plans() ([]Plan, error) {
	var plans []Plan
	if err := json.Unmarshal(compiled, &plans); err != nil {
		return nil, fmt.Errorf("read activity plans: %w", err)
	}
	return plans, nil
}

// Next resumes from actual quest state and inventory rather than a persisted
// program counter. It also provides the current preparation requirement.
func (p Plan) Next(s State) (Step, bool) {
	if s.Complete {
		for _, route := range p.Exit {
			if route.Floor == s.Floor {
				return Step{Plan: p.Title, Task: "离开任务地点", Target: route}, true
			}
		}
		return Step{}, false
	}
	if s.Level < p.Level {
		return Step{}, false
	}
	phase := "accept"
	if s.Started {
		phase = "collect"
		if s.Items >= p.Quantity {
			phase = "submit"
		}
	}
	if phase == "accept" && p.EntryEvent > 0 && (s.EventFinished == nil || !s.EventFinished(p.EntryEvent)) {
		return Step{}, false
	}
	for _, stage := range p.Stage {
		if stage.Phase != "" && stage.Phase != phase || !stage.Require.matches(s) {
			continue
		}
		route := stage.Target
		if route.Floor != s.Floor {
			var found bool
			route, found = nextRoute(s, route.Floor, stage.Travel, p.Travel)
			if !found && s.Approach != nil {
				routes := slices.Concat(stage.Travel, p.Travel)
				route, found = s.Approach(stage.Target.Floor, routes)
			}
			if !found {
				return Step{}, false
			}
		}
		if !route.allowsStart(s.At) {
			return Step{}, false
		}
		step := Step{Plan: p.Title, Task: stage.Title, Phase: stage.Phase, DialogueEvent: stage.DialogueEvent, Target: route}
		petSlots := max(p.PetSlots, stage.FreePets)
		switch {
		case s.FreePets < petSlots:
			step.Blocked = fmt.Sprintf("需要 %d 格宠物栏空位，当前 %d 格", petSlots, s.FreePets)
		case s.FreeBag < stage.FreeBag:
			step.Blocked = fmt.Sprintf("需要 %d 格道具栏空位，当前 %d 格", stage.FreeBag, s.FreeBag)
		}
		if step.Blocked == "" && stage.Phase == "accept" {
			for _, floor := range p.EntryFeathers {
				if s.HasFeather == nil || !s.HasFeather(floor) {
					step.Blocked = fmt.Sprintf("需要先准备飞往地图 %d 的羽毛", floor)
					break
				}
			}
		}
		if step.Blocked == "" && route.Action == "feather" && (s.HasFeather == nil || !s.HasFeather(route.To)) {
			step.Blocked = fmt.Sprintf("需要飞往地图 %d 的羽毛", route.To)
		}
		return step, true
	}
	return Step{}, false
}

func (r Requirement) matches(s State) bool {
	return (r.Floor == 0 || s.Floor == r.Floor) &&
		(r.MaxX == 0 || s.At[0] <= r.MaxX) &&
		(r.NotReachable == nil || s.Reaches != nil && !s.Reaches(*r.NotReachable)) &&
		(r.NPCPosition == nil || s.NPCAt != nil && s.NPCAt(r.NPCPosition[0], Point{r.NPCPosition[1], r.NPCPosition[2]}, r.NPCFile)) &&
		(r.MinY == 0 || s.At[1] >= r.MinY) &&
		(r.MaxY == 0 || s.At[1] <= r.MaxY) &&
		(r.Active == 0 || s.EventActive != nil && s.EventActive(r.Active)) &&
		!slices.ContainsFunc(r.ActiveEvents, func(event int) bool { return s.EventActive == nil || !s.EventActive(event) }) &&
		(r.Finished == 0 || s.EventFinished != nil && s.EventFinished(r.Finished)) &&
		(r.NotActive == 0 || s.EventActive != nil && !s.EventActive(r.NotActive)) &&
		(r.NotFinished == 0 || s.EventFinished != nil && !s.EventFinished(r.NotFinished)) &&
		(r.MissingItem == 0 || s.HasItem != nil && !s.HasItem(r.MissingItem)) &&
		(r.Item == 0 || s.HasItem != nil && s.HasItem(r.Item)) &&
		(r.PetTemplate == 0 || s.HasPet != nil && s.HasPet(r.PetTemplate, r.PetLevel))
}

func (r Route) allowsStart(at Point) bool {
	return r.StartRadius <= 0 || distance(r.At, at) <= r.StartRadius ||
		slices.ContainsFunc(r.Checkpoints, func(point Point) bool { return distance(point, at) <= r.StartRadius })
}

func nextRoute(s State, destination int, stage, shared []Route) (Route, bool) {
	start := s.Floor
	onFloor := func(route Route) bool { return route.Floor == start }
	if !slices.ContainsFunc(stage, onFloor) && !slices.ContainsFunc(shared, onFloor) {
		return Route{}, false
	}
	type visit struct {
		floor int
		first Route
	}
	seen := map[int]bool{start: true}
	queue := []visit{{floor: start}}
	for i := 0; i < len(queue); i++ {
		at := queue[i]
		for _, candidates := range [][]Route{stage, shared} {
			for _, route := range candidates {
				if route.Floor != at.floor || seen[route.To] || i == 0 && !route.allowsStart(s.At) {
					continue
				}
				first := at.first
				if i == 0 {
					first = route
				}
				if route.To == destination {
					return first, true
				}
				seen[route.To] = true
				queue = append(queue, visit{floor: route.To, first: first})
			}
		}
	}
	return Route{}, false
}

func distance(a, b Point) int {
	dx, dy := a[0]-b[0], a[1]-b[1]
	return max(max(dx, -dx), max(dy, -dy))
}
