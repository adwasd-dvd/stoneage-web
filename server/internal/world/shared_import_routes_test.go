package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestSharedImportRoutesComplete(t *testing.T) {
	const library = "../activities/imports/shared-routes.json"
	programs, err := activities.LoadScripts(library)
	if err != nil {
		t.Fatal(err)
	}
	destinations := map[string]int{"assa-9c276f024bf9": 60049, "s2-72d583b6849a": 2030}
	if len(programs) != len(destinations) {
		t.Fatalf("got %d batch programs, want %d", len(programs), len(destinations))
	}
	for _, p := range programs {
		t.Run(p.ID, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "shared-import", p.Floor, p.Anchor[0], p.Anchor[1])
			w.Enter(c, &fakeClient{})
			playerID := int(c.ID)
			w.Do(func() {
				player := w.players[playerID]
				player.noenemy = 1 << 30
				if _, err := w.LoadAIResidentScripts(library); err != nil {
					t.Error(err)
				}
			})
			w.AssistTaskControl(playerID, proto.AssistTaskControl{ID: p.ID, Action: "start"})
			w.Do(func() {
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				player := w.players[playerID]
				playerTask := player.assistTask
				if playerTask == nil {
					_, err := w.compileScript2Route(p, nil)
					t.Errorf("panel did not start %s; route compiler: %v", p.ID, err)
					return
				}

				// Execute the player route before the resident starts so neither
				// character obstructs the other's walk or exit.
				for range 4000 {
					if player.assistTask == nil {
						break
					}
					now = now.Add(500 * time.Millisecond)
					player.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
				}
				want := destinations[p.ID]
				if got := playerTask.result(); got.State != assistTaskCompleted || player.floor != want {
					t.Errorf("panel ended at %d (%d,%d), want floor %d: %+v", player.floor, player.x, player.y, want, got)
					return
				}
				w.leave(player)
				resident := contractTestResident(t, w, p.Floor, p.Anchor[0], p.Anchor[1])
				prepareSharedAssistResident(w, resident)
				if _, err := w.LoadAIResidentScripts(library); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.adaptiveTraining = true
				profile := resident.aiActor
				if reply := w.assignResidentScript(resident, p.ID); profile.resident.script == nil {
					t.Errorf("resident assignment refused: %s", reply)
					return
				}
				for range 4000 {
					if profile.resident.script == nil {
						break
					}
					now = now.Add(500 * time.Millisecond)
					resident.stepTokens = StepBurst
					w.stepResidentScript(resident)
				}
				finished := slices.ContainsFunc(profile.history, func(entry aiActorMilestone) bool {
					return entry.Kind == "脚本结束"
				})
				if !finished || resident.floor != want || resident.x != player.x || resident.y != player.y ||
					profile.resident.script != nil {
					t.Errorf("resident ended at %d (%d,%d), panel at %d (%d,%d), finished=%t: %+v",
						resident.floor, resident.x, resident.y, player.floor, player.x, player.y, finished, profile.history)
				}
				t.Logf("panel and resident destination %d (%d,%d)", player.floor, player.x, player.y)
			})
			if w.Panics() != 0 {
				t.Fatal("isolated route execution panicked")
			}
		})
	}
}

// This inventory uses the actual startup registrations and runtime predicates.
// Input is generated native data. Only the counts appear in the log.
func TestImportedScriptEntryCoverage(t *testing.T) {
	old := os.Getenv("STONEAGE_ASSA_TEST_LIBRARY")
	if old == "" {
		t.Skip("set STONEAGE_ASSA_TEST_LIBRARY to the locally generated ASSA library")
	}
	for i, path := range []string{old, "../activities/imports/script2-pilot.json"} {
		label := []string{"ASSA", "script2"}[i]
		w, _, _ := setup(t)
		programs, err := activities.LoadScripts(path)
		if err != nil {
			t.Fatal(err)
		}
		w.Do(func() {
			contractTestResident(t, w, 2000, 61, 57)
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Error(err)
				return
			}
			auto := map[string]bool{}
			for _, entries := range w.aiActors.scriptStarts {
				for _, e := range entries {
					auto[e.program.ID] = e.trial
				}
			}
			var main, parts, panel, panelParts, resident, residentParts, shared int
			for _, p := range programs {
				_, visible := w.importedAssistRoutes[p.ID]
				if p.Category == activities.SegmentCategory {
					parts++
					if visible {
						panelParts++
					}
					if w.aiActors.scripts[p.ID] != nil && p.Unavailable == "" {
						residentParts++
					}
					continue
				}
				main++
				if visible {
					panel++
				}
				if auto[p.ID] {
					resident++
				}
				if visible && auto[p.ID] {
					shared++
				}
			}
			t.Logf("library %s: programs=%d segments=%d panel=%d panelSegments=%d residentAutoCandidate=%d residentSegments=%d both=%d",
				label, main, parts, panel, panelParts, resident, residentParts, shared)
		})
	}
}
