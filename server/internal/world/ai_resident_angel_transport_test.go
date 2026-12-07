package world

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/store"
)

func residentAngelRegionalWorld(t *testing.T, missions bool) (*World, store.Store) {
	t.Helper()
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the original fishing-area data pack")
	}
	_, db, base := setup(t)
	game := *base
	game.NPCs = maps.Clone(base.NPCs)
	game.Floors = maps.Clone(base.Floors)
	game.Elders = maps.Clone(base.Elders)
	game.Warps = maps.Clone(base.Warps)
	for floor, positions := range game.Warps {
		game.Warps[floor] = maps.Clone(positions)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	if missions {
		game.NPCs[angelRewardFloor] = slices.Clone(game.NPCs[angelRewardFloor])
		if err := game.ApplyAngelMissionData(pack); err != nil {
			t.Fatal(err)
		}
	}
	w := New(&game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	go w.Run(ctx)
	t.Cleanup(cancel)
	return w, db
}

func TestResidentAngelMissionUsesNativeEdenFlightsBothWays(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, false)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 0
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold, p.char.EndEvents = 100, 100000, "4,81,102"
		e := w.placeAIActor(p, fishingVillage, 105, 86)
		// The fixture only grants prerequisite quest flags and funds. Every
		// movement, airport confirmation and ticket payment uses the server.
		e.inv = &inventory{}
		e.char.Gold = 5000
		if w.travelResidentEarthMission(e, earthWarriors, "往返伊甸") || e.party != nil || e.char.Gold != 5000 {
			t.Error("an unaffordable itinerary must not spend its first fare or join a flight")
			return
		}
		e.char.Gold = 100000
		var stops []int
		var fares, floors []int
		checkedPermit := false
		drive := func(target, end int) bool {
			idle := 0
			for range 15000 {
				if len(floors) == 0 || floors[len(floors)-1] != e.floor {
					floors = append(floors, e.floor)
				}
				now = now.Add(time.Second)
				w.tickBuses()
				if e.floor == end && e.party == nil {
					return true
				}
				if e.party != nil {
					continue
				}
				if !checkedPermit && e.floor == angelPolaris && target == earthWarriors {
					for _, n := range w.floors[e.floor] {
						if n.npc == nil || !slices.Contains(n.npc.Args, "file:add80/eden1/init/eden81_5w") ||
							chebyshev(e, n) > 1 {
							continue
						}
						flags := e.char.EndEvents
						e.char.EndEvents = "4,102"
						w.travelResidentAngelAir(e, true, false, "往返伊甸")
						e.char.EndEvents = flags
						if e.floor != angelPolaris || e.party != nil {
							t.Error("the native assistant admitted a resident without their original permit")
							return false
						}
						checkedPermit = true
						break
					}
				}
				gold := e.char.Gold
				if w.travelResidentEarthMission(e, target, "往返伊甸") {
					idle = 0
				} else {
					idle++
					if idle == 30 {
						return false
					}
				}
				if e.party != nil && e.party.leader().bus != nil {
					stops = append(stops, e.floor)
					fares = append(fares, gold-e.char.Gold)
				}
			}
			return false
		}
		if !drive(earthWarriors, earthWarriors) {
			t.Errorf("resident did not reach the warriors' hall: floor=%d pos=%d,%d goal=%s stops=%v floors=%v", e.floor, e.x, e.y, p.goal, stops, floors)
			return
		}
		if !drive(5542, 5542) {
			t.Errorf("resident did not return to the Poru market: floor=%d pos=%d,%d goal=%s stops=%v floors=%v", e.floor, e.x, e.y, p.goal, stops, floors)
			return
		}
		if !drive(2009, 2009) {
			t.Errorf("resident did not return to the fishing market: floor=%d pos=%d,%d goal=%s stops=%v floors=%v", e.floor, e.x, e.y, p.goal, stops, floors)
			return
		}
		if !checkedPermit {
			t.Error("the route never reached a native airport assistant")
		}
		wantStops := []int{fishingVillage, angelChinuiAirport, angelEdenAirport, angelEdenTown, angelMirandaAirport, angelChinuiAirport}
		if !slices.Equal(stops, wantStops) {
			t.Errorf("flight sequence %v, want %v", stops, wantStops)
		}
		if want := []int{1500, 1000, 10000, 10000, 1000, 1500}; !slices.Equal(fares, want) {
			t.Errorf("native fares %v, want %v", fares, want)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated airport replay caught a world panic")
	}
}

func TestResidentAngelMissionRecoversAtRegionalClinic(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.HP, p.char.Gold, p.char.Elder = 1, 10000, 36
		e := w.placeAIActor(p, earthInn, 20, 10)
		p.angelJourney, p.resident.returning = true, true
		for range 600 {
			now = now.Add(time.Second)
			w.stepResidentAngelClinic(e)
			if !p.resident.returning {
				break
			}
		}
		if p.resident.returning || e.floor != earthClinic || e.char.HP == 1 {
			var doors []string
			for _, warp := range w.game.Warps[e.floor] {
				if warp.ToFloor == earthClinic {
					goal := aiWaypoint{x: warp.X, y: warp.Y, exitFloor: earthClinic}
					doors = append(doors, fmt.Sprintf("%d,%d walkable=%t path=%d", warp.X, warp.Y,
						w.game.Tiles.Walkable(w.game.Floors[e.floor], warp.X, warp.Y), len(w.aiResidentPath(e, goal))))
				}
			}
			var npcs, tiles []string
			for _, n := range w.floors[e.floor] {
				if n.npc != nil {
					goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
					npcs = append(npcs, fmt.Sprintf("%s/%s@%d,%d path%d", n.name, n.npc.Function, n.x, n.y, len(w.aiResidentPath(e, goal))))
				}
			}
			for _, step := range MOVE {
				x, y := e.x+step[0], e.y+step[1]
				_, hasWarp := w.game.WarpAt(e.floor, x, y)
				tiles = append(tiles, fmt.Sprintf("%d,%d walking=%t exit=%t", x, y,
					w.game.Tiles.Walkable(w.game.Floors[e.floor], x, y), hasWarp))
			}
			t.Errorf("resident did not heal and resume: floor=%d pos=%d,%d HP=%d goal=%s clinic exits=%v npcs=%v tiles=%v",
				e.floor, e.x, e.y, e.char.HP, p.goal, doors, npcs, tiles)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated regional treatment caught a world panic")
	}
}

func TestResidentAngelMissionLearnsCookingInFishingVillage(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Gold = 100000
		e := w.placeAIActor(p, fishingVillage, 65, 58)
		for range 350 {
			now = now.Add(time.Second)
			w.teachResidentEarthCooking(e)
			for _, pet := range e.pets.Pets {
				if pet != nil && slices.Contains(pet.Skills[:], earthCookingSkill) {
					if e.floor != 2003 || e.char.Gold >= 100000 {
						t.Errorf("expected the local pet shop to teach cooking and charge its fare")
					}
					return
				}
			}
		}
		t.Errorf("resident did not reach the local teacher: floor=%d pos=%d,%d goal=%q", e.floor, e.x, e.y, p.goal)
	})
	if w.Panics() != 0 {
		t.Fatal("isolated local teaching caught a world panic")
	}
}
