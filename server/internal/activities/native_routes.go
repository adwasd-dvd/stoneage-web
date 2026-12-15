package activities

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed native_routes.json
var nativeRouteData []byte

const (
	RouteWalk       = "walk"
	RoutePause      = "pause"
	RouteWarp       = "warp"
	RouteGate       = "gate"
	RouteBuy        = "buy"
	RouteCollect    = "collect"
	RouteUseTicket  = "use-ticket"
	RouteUseFeather = "use-feather"
	RouteEscapeWild = "escape"
)

// NativeRoute is an ordered, public route that can be shown as a guide or
// executed one step at a time through the game's own movement and NPC actions.
type NativeRoute struct {
	ProtectDestination                 bool `json:",omitempty"`
	ID, Title, Purpose, Approach       string
	Level, TravelBudget, RequiredEvent int
	MinFreeBag, MinPetLoyalty          int
	MinPetLevelPercent                 int
	WildBattles                        string
	Destination                        RouteDestination
	Steps                              []NativeRouteStep
}

type RouteDestination struct {
	Floor, Encounter int
	At               Point
}

type EquippedItemCheck struct {
	Slots, Operator, Name string
}

type NativeRouteStep struct {
	// A local walking correction is not part of the saved route identity.
	ToothGuard              bool               `json:"-"`
	WalkOverride            Point              `json:"-"`
	SkipPauseIfEquipped     *EquippedItemCheck `json:",omitempty"`
	ProtectPoint            bool               `json:",omitempty"`
	Floor, To, Radius, Item int
	At                      Point
	Action, Note            string
}

func (r NativeRoute) IncludesFloor(floor int) bool {
	return r.Destination.Floor == floor || slices.ContainsFunc(r.Steps, func(step NativeRouteStep) bool {
		return step.Floor == floor
	})
}

// NativeRoutes returns independent copies, with any named approach expanded
// so each route can be followed on its own.
func NativeRoutes() ([]NativeRoute, error) {
	var file struct {
		Version    int
		Approaches map[string][]NativeRouteStep
		Routes     []NativeRoute
	}
	decoder := json.NewDecoder(bytes.NewReader(nativeRouteData))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return nil, fmt.Errorf("read native routes: %w", err)
	}
	if file.Version != 1 || len(file.Routes) == 0 {
		return nil, fmt.Errorf("invalid native route library version or empty library: %d", file.Version)
	}
	seen := make(map[string]bool, len(file.Routes))
	for i := range file.Routes {
		route := &file.Routes[i]
		if route.ID == "" || seen[route.ID] || route.Title == "" || route.Purpose == "" || route.Level < 1 ||
			route.TravelBudget < 0 || route.RequiredEvent < 0 || route.MinFreeBag < 0 ||
			route.MinPetLoyalty < 0 || route.MinPetLoyalty > 100 ||
			route.MinPetLevelPercent < 0 || route.MinPetLevelPercent > 100 ||
			(route.WildBattles != "" && route.WildBattles != RouteEscapeWild) || len(route.Steps) == 0 ||
			route.Destination.Floor <= 0 || route.Destination.Encounter <= 0 ||
			route.Destination.At[0] < 0 || route.Destination.At[1] < 0 {
			return nil, fmt.Errorf("invalid native route %q", route.ID)
		}
		seen[route.ID] = true
		if route.Approach != "" {
			approach, ok := file.Approaches[route.Approach]
			if !ok || len(approach) == 0 {
				return nil, fmt.Errorf("native route %q has unknown approach %q", route.ID, route.Approach)
			}
			route.Steps = slices.Concat(approach, route.Steps)
		}
		for j, step := range route.Steps {
			nextFloor := route.Destination.Floor
			if j+1 < len(route.Steps) {
				nextFloor = route.Steps[j+1].Floor
			}
			if err := step.validate(nextFloor); err != nil {
				return nil, fmt.Errorf("native route %q step %d: %w", route.ID, j+1, err)
			}
		}
	}
	return file.Routes, nil
}

func (s NativeRouteStep) validate(nextFloor int) error {
	if s.Floor <= 0 || s.At[0] < 0 || s.At[1] < 0 || s.Radius < 0 {
		return fmt.Errorf("invalid floor, coordinate or radius")
	}
	switch s.Action {
	case RouteWalk:
		if s.To == 0 && s.Item == 0 && s.Floor == nextFloor {
			return nil
		}
	case RouteBuy, RouteCollect:
		if s.To == 0 && s.Item > 0 && s.Floor == nextFloor && s.Radius == 0 {
			return nil
		}
	case RouteWarp, RouteGate:
		if s.To > 0 && s.Item == 0 && s.To == nextFloor && s.Radius == 0 {
			return nil
		}
	}
	return fmt.Errorf("action %q cannot continue to floor %d", s.Action, nextFloor)
}
