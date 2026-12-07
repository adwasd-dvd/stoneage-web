package world

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"testing"
	"time"
)

func TestResidentAngelMissionUsesNativeEdenFlightsBothWays(t *testing.T) {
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
	w := New(&game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	go w.Run(ctx)
	t.Cleanup(cancel)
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
