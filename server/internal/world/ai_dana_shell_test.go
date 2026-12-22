package world

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"
)

// Both routes share a tile but only the requested shell counts.
func TestDanaShellPickup(t *testing.T) {
	path := os.Getenv("STONEAGE_DANA_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_DANA_TEST_LIBRARY")
	}
	// Area 463: the first native group with seed 272 has enemy 1176
	// carrying 11879, and seed 324 has enemy 1178 carrying 13081.
	// Reuse the first roll for a full 12 fights without the requested shell.
	for _, tc := range []struct {
		name, id       string
		item           int
		travel, gather uint64
		collected      int
	}{
		{"stone-turtle", "s2-71b59fd52761", 11879, 10, 272, 1},
		{"unknown-shell", "s2-d0b41a569350", 13081, 12, 324, 1},
		{"no-drop", "s2-d0b41a569350", 13081, 10, 272, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, item := tc.id, tc.item
			w, _, _ := setup(t)
			checked := false
			w.Do(func() {
				e := arrivalHunter(t, w, arrivalTarget{floor: 5106, x: 19, y: 36})
				if e == nil {
					return
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				p := w.aiActors.scripts[id]
				if p == nil {
					t.Error("missing shell route")
					return
				}
				e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate, w.Rules.DropRate = 1, 1
				w.rnd = rand.New(rand.NewPCG(763, tc.travel))
				before := w.countItem(e, item)
				other := w.countItem(e, 11879)
				reply := w.assignResidentScript(e, p.ID)
				if e.aiActor.resident.script == nil {
					t.Errorf("not dispatched: %s", reply)
					return
				}
				r := e.aiActor.resident
				run := r.script
				for range 3500 {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = StepBurst
					traveling := run.arrival == nil
					w.stepResidentScript(e)
					// The two hunts share travel. Bind the drop stream to the
					// start of gathering, independent of the number of steps.
					if traveling && run.arrival != nil {
						if r.script != run || !run.arrival.at(e) || e.fight != nil || run.casualtyCost != 0 ||
							run.huntBattles != 0 || w.countItem(e, item) != before || w.countItem(e, 11879) != other {
							t.Error("expected an intact trip to the gathering point before the first shell roll")
							return
						}
						w.rnd = rand.New(rand.NewPCG(763, tc.gather))
					}
					if r.script != run {
						break
					}
					if run.arrival != nil && !run.arrival.at(e) {
						t.Error("moved while gathering")
						return
					}
					for turn := 0; turn < 60 && e.fight != nil; turn++ {
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
					}
					if e.fight != nil {
						t.Error("unresolved battle")
						return
					}
				}
				if tc.collected == 0 && w.countItem(e, 11879) <= other {
					t.Error("expected the other shell to drop without completing this hunt")
				}
				s := w.aiActors.arrivals
				if r.script == run || run.arrival == nil || run.arrival.item != item || !run.arrival.at(e) || s.MaterialBattles == 0 || s.Collected != tc.collected || (w.countItem(e, item) > before) != (tc.collected == 1) || tc.collected == 0 && s.MaterialBattles != 12 {
					t.Errorf("at %d (%d,%d), pc=%d, battles=%d collected=%d delta=%d", e.floor, e.x, e.y, run.pc, s.MaterialBattles, s.Collected, w.countItem(e, item)-before)
				}
				checked = true
			})
			if !checked {
				t.Error("incomplete")
			}
		})
	}
}
