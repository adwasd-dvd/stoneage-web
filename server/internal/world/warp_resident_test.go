package world

import (
	"os"
	"testing"
	"time"
)

// Start once through the resident assignment entry. Only the world clock
// changes after the handback. No second assignment or player resume.
func TestWarpResidentReturn(t *testing.T) {
	for _, tc := range []struct {
		name, id                      string
		start, x, y, closed, open, to int
	}{
		{"night", "s2-a92af8604141-maze874", 400, 87, 103, 1200, 1588, 42},
		{"day", "s2-dde9cbd97260-day874", 6000, 73, 55, 2100, 3697, 41},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := os.Getenv("STONEAGE_DREAM_TEST_LIBRARY")
			if path == "" {
				path = "../activities/imports/dream-" + tc.name + ".json"
			}
			w, _, _, _, now := gapPlayer(t, "wait-"+tc.name)
			var e *entity
			w.Do(func() {
				*now = time.Unix(saEra+int64(tc.closed), 0)
				w.Rules.EncounterRate = 0
				e = contractTestResident(t, w, tc.start, tc.x, tc.y)
				w.EnableAIResidentExpeditions()
				w.aiActors.adaptiveTraining = true
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Fatal(err)
				}
				w.EnableResidentLedgerModel()
				w.placeOnFloor(e, tc.start, tc.x, tc.y, 0)
				e.char.Level = 100
				w.giveDrops(e, []int{2603}, nil)
			})
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			w.Do(func() {
				r := e.aiActor.resident
				l := w.ensureResidentWorkLedger(e)
				stats := &w.aiActors.workLedgerStats.Model
				reply := w.assignResidentScript(e, tc.id)
				run := r.sharedAssist
				if run == nil || run.id != tc.id {
					t.Fatal(reply)
				}
				// Mirror planner attribution without calling a model.
				l.planner.assist = run
				bag, gold := e.inv.String(), e.char.Gold
				tick := func() {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					w.stepAIResident(e)
				}
				for range 350 {
					tick()
					if r.sharedAssist == nil {
						break
					}
				}
				if r.sharedAssist != nil || e.assistTask != nil || r.sharedAssistHandback.id != tc.id || e.floor != 400 {
					t.Fatalf("no handback at %d %d,%d (%s)", e.floor, e.x, e.y, run.task.detail)
				}
				if stats.AssistFailed != 0 || l.planner.recentFailure != "" {
					t.Errorf("door counted as failure %d %s", stats.AssistFailed, l.planner.recentFailure)
				}
				for now.Unix() < saEra+int64(tc.open)-1 {
					tick()
					if r.sharedAssist != nil {
						t.Errorf("retried %s at %d on %d", r.sharedAssist.id, now.Unix()-saEra, e.floor)
						return
					}
				}

				for range 100 {
					tick()
					if e.floor == tc.to {
						break
					}
				}
				if e.floor != tc.to || e.x != 11 || e.y != 8 || r.sharedAssist == nil || r.sharedAssist.task != run.task {
					t.Fatalf("no continuation at %d %d,%d", e.floor, e.x, e.y)
				}
				for range 400 {
					tick()
					if r.sharedAssist == nil {
						break
					}
				}
				if run.task.state != "done" || e.floor != tc.to || e.x != 33 || e.y != 42 || stats.AssistCompleted != 1 || stats.AssistFailed != 0 || e.inv.String() != bag || e.char.Gold != gold {
					t.Errorf("finish %s at %d %d,%d completed=%d failed=%d", run.task.state, e.floor, e.x, e.y, stats.AssistCompleted, stats.AssistFailed)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
