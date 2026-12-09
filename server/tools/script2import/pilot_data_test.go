package main

import (
	"os"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// TestPilotLibraryMatchesServerData re-checks the committed pilot programs
// against the server data without the community pack: every map exists,
// every coordinate is walkable, every exit is a native warp to the next
// confirmed map and every talk faces an NPC.
func TestPilotLibraryMatchesServerData(t *testing.T) {
	programs, err := activities.LoadScripts("../../internal/activities/imports/script2-pilot.json")
	if err != nil {
		t.Fatal(err)
	}
	if pilots := countPilots(programs); pilots == 0 || pilots > 30 {
		t.Fatalf("pilot has %d programs", pilots)
	}
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set STONEAGE_TEST_DATA and STONEAGE_FISHING_AREA_TEST_DATA")
	}
	g, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	w := newWorld(g)
	for _, script := range programs {
		if script.Composite() {
			continue // its segments are checked one by one
		}
		p := &program{lines: script.SourceLines}
		for _, step := range script.Code {
			p.steps = append(p.steps, append([]string{}, step...))
		}
		r := w.validate(p)
		if r.status() != "ok" || len(r.Repairs) != 0 {
			t.Errorf("%s %s: %s errors %+v warnings %+v repairs %+v", script.ID, script.Title, r.status(), r.Errors, r.Warnings, r.Repairs)
		}
		if g.Floors[script.Floor] == nil || r.Talks+r.Keywords+r.Warps+r.Coords == 0 {
			t.Errorf("%s: entry floor %d or empty route", script.ID, script.Floor)
		}
	}
}

// countPilots counts the imported programs, not the segments cut out of them.
func countPilots(programs []*activities.Script) int {
	n := 0
	for _, p := range programs {
		if p.Category != activities.SegmentCategory {
			n++
		}
	}
	return n
}
