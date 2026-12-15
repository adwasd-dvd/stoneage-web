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
	// Deterministic native rolls include a full 12-battle trip without the requested shell.
	for _, tc := range []struct {
		name, id  string
		item      int
		seed      uint64
		collected int
	}{
		{"stone-turtle", "s2-71b59fd52761", 11879, 10, 1},
		{"unknown-shell", "s2-d0b41a569350", 13081, 12, 1},
		{"no-drop", "s2-d0b41a569350", 13081, 10, 0},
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
				w.rnd = rand.New(rand.NewPCG(763, tc.seed))
				before := w.countItem(e, item)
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
					w.stepResidentScript(e)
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
