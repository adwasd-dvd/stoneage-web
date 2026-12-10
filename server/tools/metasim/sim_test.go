package main

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/world"
)

var testGame struct {
	once sync.Once
	g    *data.Game
	err  error
}

func loadTestGame(t *testing.T) *data.Game {
	t.Helper()
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("STONEAGE_TEST_DATA is not set")
	}
	testGame.once.Do(func() { testGame.g, testGame.err = loadGame(dir, os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")) })
	if testGame.err != nil {
		t.Fatal(testGame.err)
	}
	return testGame.g
}

// starterEnemy is the first capturable enemy of a template, like the starter pets.
func starterEnemy(t *testing.T, g *data.Game, temp int) int {
	t.Helper()
	best := 0
	for id, e := range g.Battle.Enemies {
		if e.TempNo == temp && e.PetFlag != 0 && (best == 0 || id < best) {
			best = id
		}
	}
	if best == 0 {
		t.Skipf("no capturable enemy for template %d", temp)
	}
	return best
}

func testPlan(t *testing.T, g *data.Game) *Plan {
	return &Plan{Seed: 577, Runs: 12, Pilot: 3, MaxRounds: 40,
		Bands: []Band{{Name: "Lv30", Level: 30}},
		Builds: []Build{{ID: "t-STR", Band: "Lv30", Stats: "STR", Element: [4]int{10, 0, 0, 0},
			Pet:  &PetSpec{Enemy: starterEnemy(t, g, 1), Name: "乌力"},
			Heal: Heal{Item: 1501, Self: 0.4, Pet: 0.3, MaxPerRun: 10}}},
		Opponents: []Opponent{
			{ID: "abu6", Bands: []string{"Lv30"}, Kind: "area", Area: 78},
			{ID: "nusu1", Bands: []string{"Lv30"}, Kind: "npc", File: "100/sb_nusu1.arg"},
		}}
}

// The same seed must give the same battle, and the batch output must not
// depend on the number of workers.
func TestSameSeedSameResult(t *testing.T) {
	g := loadTestGame(t)
	rules := world.DefaultRules()
	rules.ExpRate = 3
	plan := testPlan(t, g)
	sim := newSim(g, rules, plan.MaxRounds)
	band, _ := plan.band("Lv30")
	sb, err := plan.Builds[0].simBuild(band, rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range plan.Opponents {
		opp, err := sim.resolve(o)
		if err != nil {
			t.Fatal(err)
		}
		seed := seedFor(plan.Seed, "t-STR", o.ID, 0)
		first, err := sim.run(seed, sb, plan.Builds[0].Heal, opp, 0)
		if err != nil {
			t.Fatal(err)
		}
		if first.Rounds == 0 || first.EnemyCount == 0 {
			t.Fatalf("%s: empty battle %+v", o.ID, first)
		}
		other := newSim(g, rules, plan.MaxRounds)
		if _, err := other.run(seedFor(plan.Seed, "t-STR", o.ID, 1), sb, plan.Builds[0].Heal, opp, 0); err != nil {
			t.Fatal(err)
		}
		again, err := other.run(seed, sb, plan.Builds[0].Heal, opp, 0)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("%s: same seed differs:\n%+v\n%+v", o.ID, first, again)
		}
	}
	var one, two bytes.Buffer
	if err := runPlan(g, rules, plan, "", 1, &one); err != nil {
		t.Fatal(err)
	}
	if err := runPlan(g, rules, plan, "", 2, &two); err != nil {
		t.Fatal(err)
	}
	if one.String() != two.String() {
		t.Fatalf("worker count changed the results:\n%s\n%s", one.String(), two.String())
	}
}

func TestStatPointsSpendEveryPoint(t *testing.T) {
	for _, dir := range []string{"STR", "VIT", "AGI", "BAL"} {
		p, err := statPoints(dir, 60, 3)
		if err != nil {
			t.Fatal(err)
		}
		if sum := p[0] + p[1] + p[2] + p[3]; sum != 20+3*59 {
			t.Fatalf("%s spends %d of %d points: %v", dir, sum, 20+3*59, p)
		}
	}
	if _, err := statPoints("MAGIC", 30, 3); err == nil {
		t.Fatal("unknown direction accepted")
	}
}

// An area nobody can meet must not report experience (Codex review on #579).
func TestNoEncounterAreaIsRejected(t *testing.T) {
	g := loadTestGame(t)
	rules := world.DefaultRules()
	rules.EncounterRate = 0
	plan := testPlan(t, g)
	if _, err := newSim(g, rules, plan.MaxRounds).resolve(plan.Opponents[0]); err == nil {
		t.Fatal("an area at encounterRate 0 was accepted")
	}
	var out bytes.Buffer
	if err := runPlan(g, rules, plan, "", 1, &out); err == nil || out.Len() != 0 {
		t.Fatalf("runPlan wrote results for an unreachable area: %v", err)
	}
	if _, err := newSim(g, rules, plan.MaxRounds).resolve(plan.Opponents[1]); err != nil {
		t.Fatalf("battle NPCs do not depend on the encounter rate: %v", err)
	}
}

func TestDuplicateIDsAreRejected(t *testing.T) {
	g := loadTestGame(t)
	rules := world.DefaultRules()
	plan := testPlan(t, g)
	plan.Opponents = append(plan.Opponents, Opponent{ID: "abu6", Bands: []string{"Lv30"}, Kind: "npc", File: "100/sb_nusu2.arg"})
	if err := runPlan(g, rules, plan, "", 1, io.Discard); err == nil {
		t.Fatal("a duplicate opponent id was accepted")
	}
	plan = testPlan(t, g)
	plan.Builds = append(plan.Builds, plan.Builds[0])
	if err := runPlan(g, rules, plan, "", 1, io.Discard); err == nil {
		t.Fatal("a duplicate build id was accepted")
	}
}

// Duel-only mode (-skip-pve: no PvE writer) must reject duplicate ids before
// any duel runs, instead of letting the later build overwrite the earlier one.
func TestDuelOnlyRejectsDuplicateIDs(t *testing.T) {
	g := loadTestGame(t)
	rules := world.DefaultRules()
	plan := testPlan(t, g)
	other := plan.Builds[0]
	other.Stats = "AGI" // same id, different build
	plan.Builds = append(plan.Builds, other)
	plan.Duels = []Duel{{Band: "Lv30", Builds: []string{"t-STR"}, Runs: 2}}
	var duels bytes.Buffer
	if err := execute(g, rules, plan, "", 1, &duels, nil); err == nil || duels.Len() != 0 {
		t.Fatalf("duel-only run accepted a duplicate build id (err %v, %d bytes written)", err, duels.Len())
	}
	if err := runDuels(g, rules, plan, 1, io.Discard); err == nil {
		t.Fatal("runDuels accepted a duplicate build id")
	}
	plan = testPlan(t, g)
	plan.Opponents = append(plan.Opponents, plan.Opponents[0])
	if err := execute(g, rules, plan, "", 1, io.Discard, nil); err == nil {
		t.Fatal("duel-only run accepted a duplicate opponent id")
	}
	plan = testPlan(t, g)
	plan.Duels = []Duel{{Band: "Lv30", Builds: []string{"t-STR", "missing"}}}
	if err := execute(g, rules, plan, "", 1, io.Discard, nil); err == nil {
		t.Fatal("a duel naming an unknown build was accepted")
	}
}

// Duels replay exactly for a seed and do not depend on the worker count; a
// learned guard skill is written into the pet and used by name.
func TestDuelsAreDeterministic(t *testing.T) {
	g := loadTestGame(t)
	rules := world.DefaultRules()
	plan := testPlan(t, g)
	guard := plan.Builds[0]
	guard.ID, guard.Stats, guard.PetSkill = "t-guard", "STR_DEF", "忠犬"
	guard.Pet = &PetSpec{Enemy: starterEnemy(t, g, 1), Name: "乌力", Learn: []int{20}}
	agi := plan.Builds[0]
	agi.ID, agi.Stats = "t-AGI", "AGI_STR"
	plan.Builds = append(plan.Builds, guard, agi)
	plan.Duels = []Duel{{Band: "Lv30", Builds: []string{"t-STR", "t-guard", "t-AGI"}, Runs: 10}}

	sb, err := guard.simBuild(plan.Bands[0], rules)
	if err != nil {
		t.Fatal(err)
	}
	sim := newSim(g, rules, plan.MaxRounds)
	if k, ok := sim.skillSlot(sb, "忠犬"); !ok || k != 1 {
		t.Fatalf("learned 忠犬 is in slot %d (%v), want 1", k, ok)
	}
	var one, two bytes.Buffer
	if err := runDuels(g, rules, plan, 1, &one); err != nil {
		t.Fatal(err)
	}
	if err := runDuels(g, rules, plan, 2, &two); err != nil {
		t.Fatal(err)
	}
	if one.String() != two.String() {
		t.Fatalf("duels differ by worker count:\n%s\n%s", one.String(), two.String())
	}
	if n := strings.Count(one.String(), "\n"); n != 4 {
		t.Fatalf("want a header and 3 pairings, got %d lines:\n%s", n, one.String())
	}
}
