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

const WaitForDaylightReason = "原生制作只在白天开放，请等到白天后继续"

type Plan struct {
	ID, Title, Source string
	Event, Level      int
	CompletionFloor   int
	RunMinutes        int
	EntryFeathers     []int
	RecordFloors      []int
	StartFeather      int
	RepeatTripAfter   int
	EntryEvent        int
	EntryAnyEvents    []int
	PetSlots          int
	Item, Quantity    int
	CompletionItem    int
	EscapeWild        bool
	RequirementPhases bool
	Solo              bool
	Stage             []Stage
	Travel            []Route
	Exit              []Route
	Reward            Reward
}

type Reward struct {
	Item, SpendPet, Minutes int
	SpendItems              []int
	Pets                    []string
	Unlock                  string
}

type Stage struct {
	Phase, Title, MissingMaterials   string
	DialogueType                     string
	Subplan                          string
	FreeBag, FreePets, DialogueEvent int
	CleanEvent                       bool
	RecordFrom                       []int
	Require                          Requirement
	Target                           Route
	Travel                           []Route
}

type Requirement struct {
	Active, Finished, NotActive, NotFinished, MissingItem int
	ActiveEvents                                          []int
	NotFinishedEvents                                     []int
	TimeSections                                          []int
	Items                                                 []int
	Floor, MinY, MaxY                                     int
	MinX, MaxX                                            int
	MinLevel                                              int
	SavePointsAny                                         []int
	NotReachable                                          *Point
	NPCPosition                                           *[3]int
	NPCFile                                               string
	Item, PetTemplate, PetLevel                           int
	ItemCountItem, ItemCountMin, ItemCountBelow           int
	PetEnemy, PetAtLeast, PetBelow                        int
	PetClinic                                             bool
	PetCharm                                              bool
}

type Route struct {
	Floor, To, StartRadius int
	FromSide, ToSide       int
	At                     Point
	Action, NPC, Keyword   string
	Encounter              int
	PracticePet            int
	Checkpoints            []Point
	ExactCheckpoints       bool
	Mobile                 bool
	ApproachGuard          string
	GuardPass              *Point
}

type State struct {
	Floor, Level, Hometown, FreeBag, FreePets, Items int
	TimeSection                                      int
	SavePoints                                       int64
	At                                               Point
	Started, Complete                                bool
	InParty                                          bool
	EventActive, EventFinished, HasItem              func(int) bool
	CountItem                                        func(int) int
	HasPet                                           func(template, level int) bool
	LevelOfPet                                       func(enemy int) int
	NeedsPetClinic                                   func(enemy int) bool
	NeedsPetCharm                                    func(enemy int) bool
	HasFeather                                       func(floor int) bool
	NPCAt                                            func(int, Point, string) bool
	Reaches                                          func(Point) bool
	ReachesExit                                      func(Route) bool
	Approach                                         func(target int, routes []Route) (Route, bool)
	RunSubplan                                       func(string) (Step, bool)
}

type Step struct {
	Plan, PlanID, Task, Phase, Blocked string
	DialogueType                       string
	DialogueEvent                      int
	CleanEvent                         bool
	RecordFrom                         []int
	Target                             Route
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
				return Step{Plan: p.Title, PlanID: p.ID, Task: "离开任务地点", Target: route}, true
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
	if phase == "accept" && !p.EntryReady(s.EventFinished) {
		return Step{}, false
	}
	for _, stage := range p.Stage {
		if !p.RequirementPhases && stage.Phase != "" && stage.Phase != phase {
			continue
		}
		if !stage.Require.matches(s) {
			if stage.MissingMaterials != "" && stage.Require.hasMissingItems(s) && stage.Require.matchesIgnoringMaterials(s) {
				return Step{Plan: p.Title, PlanID: p.ID, Task: stage.Title, Phase: stage.Phase,
					DialogueType: stage.DialogueType, DialogueEvent: stage.DialogueEvent, Target: stage.Target,
					Blocked: stage.MissingMaterials}, true
			}
			if stage.Require.matchesWithoutTime(s) && len(stage.Require.TimeSections) > 0 {
				route := stage.Target
				if route.Floor != s.Floor {
					var found bool
					route, found = nextRoute(s, route.Floor, stage.Travel, p.Travel)
					if !found && s.Approach != nil {
						route, found = s.Approach(stage.Target.Floor, slices.Concat(stage.Travel, p.Travel))
					}
					if !found {
						continue
					}
				}
				if !route.allowsStart(s.At) {
					continue
				}
				step := Step{Plan: p.Title, PlanID: p.ID, Task: stage.Title, Phase: stage.Phase,
					DialogueType: stage.DialogueType, DialogueEvent: stage.DialogueEvent, Target: route}
				petSlots := max(p.PetSlots, stage.FreePets)
				switch {
				case p.Solo && s.InParty:
					step.Blocked = "需要单独行动才能继续"
				case s.FreePets < petSlots:
					step.Blocked = fmt.Sprintf("需要 %d 格宠物栏空位，当前 %d 格", petSlots, s.FreePets)
				case s.FreeBag < stage.FreeBag:
					step.Blocked = fmt.Sprintf("需要 %d 格道具栏空位，当前 %d 格", stage.FreeBag, s.FreeBag)
				case route.Action == "feather" && (s.HasFeather == nil || !s.HasFeather(route.To)):
					step.Blocked = fmt.Sprintf("需要飞往地图 %d 的羽毛", route.To)
				default:
					step.Blocked = WaitForDaylightReason
				}
				return step, true
			}
			continue
		}
		if stage.Subplan != "" && s.RunSubplan != nil {
			if step, ok := s.RunSubplan(stage.Subplan); ok {
				return step, true
			}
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
		step := Step{Plan: p.Title, PlanID: p.ID, Task: stage.Title, Phase: stage.Phase, DialogueType: stage.DialogueType, DialogueEvent: stage.DialogueEvent,
			CleanEvent: stage.CleanEvent, RecordFrom: stage.RecordFrom, Target: route}
		petSlots := max(p.PetSlots, stage.FreePets)
		switch {
		case p.Solo && s.InParty:
			step.Blocked = "需要单独行动才能继续"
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

func (p Plan) EntryReady(finished func(int) bool) bool {
	if p.EntryEvent == 0 && len(p.EntryAnyEvents) == 0 {
		return true
	}
	return finished != nil && (p.EntryEvent == 0 || finished(p.EntryEvent)) &&
		(len(p.EntryAnyEvents) == 0 || slices.ContainsFunc(p.EntryAnyEvents, finished))
}

func (p Plan) NeedsEncounter(floor, area int, hasItem func(int) bool, petLevel func(int) int) bool {
	return slices.ContainsFunc(p.Stage, func(stage Stage) bool {
		if stage.Target.Action != "encounter" || stage.Target.Floor != floor || stage.Target.Encounter != area {
			return false
		}
		return stage.Require.MissingItem > 0 && !hasItem(stage.Require.MissingItem) ||
			stage.Require.needsPetPractice(petLevel)
	})
}

func (r Requirement) needsPetPractice(petLevel func(int) int) bool {
	if r.PetEnemy <= 0 || petLevel == nil {
		return false
	}
	level := petLevel(r.PetEnemy)
	return level >= max(1, r.PetAtLeast) && level < r.PetBelow
}

func (r Requirement) matches(s State) bool {
	return r.matchesWithoutTime(s) && (len(r.TimeSections) == 0 || slices.Contains(r.TimeSections, s.TimeSection))
}

func (r Requirement) matchesWithoutTime(s State) bool {
	return (r.Floor == 0 || s.Floor == r.Floor) &&
		!slices.ContainsFunc(r.ActiveEvents, func(event int) bool { return s.EventActive == nil || !s.EventActive(event) }) &&
		(r.MinLevel == 0 || s.Level >= r.MinLevel) &&
		(len(r.SavePointsAny) == 0 || r.hasAnySavePoint(s)) &&
		(r.MinX == 0 || s.At[0] >= r.MinX) &&
		(r.MaxX == 0 || s.At[0] <= r.MaxX) &&
		(r.NotReachable == nil || s.Reaches != nil && !s.Reaches(*r.NotReachable)) &&
		(r.NPCPosition == nil || s.NPCAt != nil && s.NPCAt(r.NPCPosition[0], Point{r.NPCPosition[1], r.NPCPosition[2]}, r.NPCFile)) &&
		(r.MinY == 0 || s.At[1] >= r.MinY) &&
		(r.MaxY == 0 || s.At[1] <= r.MaxY) &&
		(r.Active == 0 || s.EventActive != nil && s.EventActive(r.Active)) &&
		(r.Finished == 0 || s.EventFinished != nil && s.EventFinished(r.Finished)) &&
		(r.NotActive == 0 || s.EventActive != nil && !s.EventActive(r.NotActive)) &&
		(r.NotFinished == 0 || s.EventFinished != nil && !s.EventFinished(r.NotFinished)) &&
		!slices.ContainsFunc(r.NotFinishedEvents, func(event int) bool { return s.EventFinished == nil || s.EventFinished(event) }) &&
		(r.MissingItem == 0 || s.HasItem != nil && !s.HasItem(r.MissingItem)) &&
		!slices.ContainsFunc(r.Items, func(item int) bool { return s.HasItem == nil || !s.HasItem(item) }) &&
		(r.Item == 0 || s.HasItem != nil && s.HasItem(r.Item)) &&
		(r.ItemCountItem == 0 || (r.ItemCountMin <= 0 || s.CountItem != nil && s.CountItem(r.ItemCountItem) >= r.ItemCountMin) &&
			(r.ItemCountBelow <= 0 || s.CountItem != nil && s.CountItem(r.ItemCountItem) < r.ItemCountBelow)) &&
		(r.PetTemplate == 0 || s.HasPet != nil && s.HasPet(r.PetTemplate, r.PetLevel)) &&
		(r.PetEnemy == 0 || r.needsPetPractice(s.LevelOfPet)) &&
		(!r.PetClinic || s.NeedsPetClinic != nil && s.NeedsPetClinic(r.PetEnemy)) &&
		(!r.PetCharm || s.NeedsPetCharm != nil && s.NeedsPetCharm(r.PetEnemy))
}

func (r Requirement) matchesIgnoringMaterials(s State) bool {
	r.MissingItem, r.Item, r.ItemCountItem = 0, 0, 0
	r.Items, r.TimeSections = nil, nil
	return r.matchesWithoutTime(s)
}

func (r Requirement) hasMissingItems(s State) bool {
	return slices.ContainsFunc(r.Items, func(item int) bool { return s.HasItem == nil || !s.HasItem(item) })
}

// SP in original NPC conditions means a registered save point, including the
// character's birth village. A route may be enabled by any one of its SP flags.
func (r Requirement) hasAnySavePoint(s State) bool {
	return slices.ContainsFunc(r.SavePointsAny, func(id int) bool {
		return id == s.Hometown || id >= 0 && id < 64 && s.SavePoints&(1<<id) != 0
	})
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
		location
		first Route
	}
	origin := location{floor: start}
	seen := map[location]bool{origin: true}
	queue := []visit{{location: origin}}
	for i := 0; i < len(queue); i++ {
		at := queue[i]
		for _, candidates := range [][]Route{stage, shared} {
			for _, route := range candidates {
				next := location{floor: route.To, side: route.ToSide}
				if route.Floor != at.floor || seen[next] || i > 0 && route.FromSide != at.side {
					continue
				}
				if i == 0 && (!route.allowsStart(s.At) ||
					route.FromSide != 0 && (s.ReachesExit == nil || !s.ReachesExit(route))) {
					continue
				}
				first := at.first
				if i == 0 {
					first = route
				}
				if route.To == destination {
					return first, true
				}
				seen[next] = true
				queue = append(queue, visit{location: next, first: first})
			}
		}
	}
	return Route{}, false
}

type location struct {
	floor, side int
}

func distance(a, b Point) int {
	dx, dy := a[0]-b[0], a[1]-b[1]
	return max(max(dx, -dx), max(dy, -dy))
}
