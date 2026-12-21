package world

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestSharedImportRoutesComplete(t *testing.T) {
	const library = "../activities/imports/shared-routes.json"
	destinations := map[string]int{"assa-9c276f024bf9": 60049, "s2-72d583b6849a": 2030}

	checkSharedRoutes(t, library, destinations, true, 200*time.Millisecond)
}

func TestSharedTransportRoutesComplete(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY to the combined native library")
	}
	checkSharedRoutes(t, library, map[string]int{
		"assa-045689aa0393": 1300, // 北海出口到霍特尔村
		"assa-77996c3b5f30": 6000, // 北岛关卡到奇努伊
		"assa-92454cde2912": 6000, // 南岛关卡到奇努伊
		"s2-219ba97dbc1e":   5100, // 福村到达那
		"s2-4eb6388c38ef":   5000, // 达那到福村
	}, false, 200*time.Millisecond)
	t.Run("residentDeadline", func(t *testing.T) {
		checkSharedRoutes(t, library, map[string]int{"s2-219ba97dbc1e": 5100}, false, 500*time.Millisecond)
	})
}

func checkSharedRoutes(t *testing.T, library string, destinations map[string]int, exact bool, residentTick time.Duration) {
	t.Helper()
	programs, err := activities.LoadScripts(library)
	if err != nil {
		t.Fatal(err)
	}
	if exact && len(programs) != len(destinations) {
		t.Fatalf("got %d batch programs, want %d", len(programs), len(destinations))
	}
	if destinations[mmQuarryFull] != 0 || destinations[mmDoorFull] != 0 {
		w, _, _ := setup(t)
		w.Do(func() { programs = w.withMMCaveRoads(w.withGemWalks(programs)) })
	}
	if _, ok := destinations[mmKelFromCamp]; ok {
		programs = (&World{game: testWorldGame(t)}).withKelFromCamp(programs)
	}
	if _, ok := destinations[mmSamugir]; ok {
		programs = (&World{game: testWorldGame(t)}).withSamugirScenery(programs)
	}
	if _, ok := destinations[mmKakUru]; ok {
		programs = withKakScenery(programs)
	}
	if _, dragon := destinations[dragonSpear]; dragon {
		programs = (&World{game: testWorldGame(t)}).withDragonCaveWalks(programs)
	}
	if _, mine := destinations[mineSceneryID]; mine {
		programs = (&World{game: testWorldGame(t)}).withMineScenery(programs)
	}
	if _, antelope := destinations[antelopeManager]; antelope {
		programs = (&World{game: testWorldGame(t)}).withAntelopeWalks(programs)
	}
	if _, ore := destinations[mineRockWalk]; ore {
		programs = (&World{game: testWorldGame(t)}).withMineWalks(programs)
	}
	if _, fish := destinations[airlineFishKuo]; fish {
		programs = (&World{game: testWorldGame(t)}).withAirlineFish(programs)
	}
	if _, ok := destinations[yamStart]; ok {
		programs = (&World{game: testWorldGame(t)}).withYamWalks(programs)
	}
	if _, ok := destinations[marlonVillage]; ok {
		programs = (&World{game: testWorldGame(t)}).withMarlonWalks(programs)
	}
	if _, meng := destinations[mengThief]; meng {
		programs = (&World{game: testWorldGame(t)}).withMengWalks(programs)
	}
	if _, gems := destinations[gemBridge]; gems {
		programs = (&World{game: testWorldGame(t)}).withGemWalks(programs)
	}
	if _, sadon := destinations[sadonGuard]; sadon {
		programs = (&World{game: testWorldGame(t)}).withSadonWalks(programs)
	}
	if _, rex := destinations[rexDig]; rex {
		programs = (&World{game: testWorldGame(t)}).withRexWalks(programs)
	}
	if _, seal := destinations[sealDescent]; seal {
		programs = (&World{game: testWorldGame(t)}).withSealRoutes(programs)
	}
	pending := maps.Clone(destinations)
	for _, p := range programs {
		if _, ok := pending[p.ID]; !ok {
			continue
		}
		delete(pending, p.ID)
		t.Run(p.ID, func(t *testing.T) {
			if p.ID == northChinuiID {
				changed := *p
				changed.Code = slices.Clone(p.Code)
				changed.Code[33] = []string{"w", "0", "0", "北"}
				before := experienceSourceVersion(&changed)
				normalizeChinuiArrival(&changed)
				if experienceSourceVersion(&changed) != before {
					t.Fatal("unreviewed dialogue removed")
				}
			}
			w, db, _ := setup(t)
			c := newChar(t, db, "shared-import", p.Floor, p.Anchor[0], p.Anchor[1])
			w.Enter(c, &fakeClient{})
			var playerGold int
			var playerItems map[int]int
			playerID := int(c.ID)
			w.Do(func() {
				player := w.players[playerID]
				playerGold, playerItems = player.char.Gold, residentScriptItemCounts(player)
				player.noenemy = 1 << 30
				if mmDoorRoute(p.ID) {
					player.char.Level = 80
					player.setEventDone(4)
				} else if p.ID == mmQuarryFull {
					player.char.Level = 65
					player.setEventDone(4)
				}
				if p.ID == mineSceneryID {
					for _, n := range w.floors[31204] {
						if n.name == "走失的格鲁西斯" {
							w.npcEnemyHide(n)
						}
					}
				}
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
				if strings.HasPrefix(p.Title, "MM · ") && strings.HasSuffix(p.Title, "到景点") && !strings.Contains(playerTask.result().Detail, "对话后收回") {
					t.Errorf("missing MM handoff: %s", playerTask.result().Detail)
				}
				if player.assistTask != nil || player.char.Gold != playerGold || !maps.Equal(playerItems, residentScriptItemCounts(player)) {
					t.Errorf("panel task retained or unexpected cost: gold delta %d", player.char.Gold-playerGold)
				}
				w.leave(player)
				resident := contractTestResident(t, w, p.Floor, p.Anchor[0], p.Anchor[1])
				prepareSharedAssistResident(w, resident)
				if mmDoorRoute(p.ID) {
					resident.char.Level = 80
					resident.setEventDone(4)
				} else if p.ID == mmQuarryFull {
					resident.char.Level = 65
					resident.setEventDone(4)
				}
				if _, err := w.LoadAIResidentScripts(library); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.adaptiveTraining = true
				if p.ID == northChinuiID {
					trip := w.aiActors.scripts[p.ID]
					if trip == nil || trip.Category != "交通" || !residentScriptIsTransport(trip) || !w.residentDeadlineRoute(trip) {
						t.Error("loaded Chinui route must retain transport and deadline recovery")
						return
					}
					if score, _, goal := w.residentTransportOpportunity(resident, trip, w.residentDecisionState(resident)); score != 0 || goal != "" {
						t.Error("transport offered without a follow-up objective")
					}
				}
				var trainee *Pet
				if campScenery(p.ID) || fordScenery(p.ID) {
					// The resident's receipt requires the breakthrough, even on
					// direct assignment. Keep the panel arm as a walk without a pet.
					trainee = w.petFromEnemy(w.game.Battle.Enemies[1479])
					trainee.Owner, trainee.Level, trainee.LimitLevel = resident.char.ID, sceneryLevel(p.ID), sceneryLevel(p.ID)
					if fordScenery(p.ID) {
						// The default Lv30 resident can reclaim a Lv50 pet, but not a Lv55 one.
						resident.char.Level = max(resident.char.Level, trainee.Level-20)
					}
					trainee.HP = w.petMaxHP(trainee)
					resident.pets.Pets[2] = trainee
				}
				gold, items := resident.char.Gold, residentScriptItemCounts(resident)
				if p.ID == mmDoorFull {
					items[19688] += 3
				}
				profile := resident.aiActor
				active := w.aiActors.activeScriptTrials
				if reply := w.assignResidentScript(resident, p.ID); profile.resident.script == nil {
					t.Errorf("resident assignment refused: %s", reply)
					return
				}
				resumes := 0
				for range 4000 {
					if profile.resident.script == nil {
						break
					}
					now = now.Add(residentTick)
					run := profile.resident.script
					pc := run.pc
					resident.stepTokens = StepBurst
					w.stepResidentScript(resident)
					if profile.resident.script == nil && residentTick == 500*time.Millisecond && !now.Before(run.expires) {
						last := profile.history[len(profile.history)-1]
						if pc == 0 || run.pc != pc || !now.Equal(run.expires) || last.Kind != "脚本暂停" ||
							!strings.Contains(last.Text, "本次脚本时段结束") || w.aiActors.activeScriptTrials != active {
							t.Errorf("unexpected deadline: pc %d -> %d, event %+v", pc, run.pc, last)
							return
						}
						t.Logf("deadline at %d (%d,%d), pc=%d line=%d", resident.floor, resident.x, resident.y, run.pc, run.script.Line(run.pc))
						if !w.resumeResidentScript(resident) || profile.resident.script.pc != pc ||
							profile.resident.scriptCheckpoint != nil || w.aiActors.activeScriptTrials != active+1 {
							t.Error("deadline must resume at the saved cursor and reacquire one slot")
							return
						}
						resumes++
					}
				}
				if trainee != nil && (resident.pets.Pets[2] != trainee || trainee.LimitLevel != min(sceneryLevel(p.ID)+5, 79)) {
					t.Error("resident arrived without the original MM breakthrough")
				}
				if p.ID == mmPool && !profile.resident.scriptExperience[p.ID].Useful {
					t.Error("pool breakthrough not recorded")
				}
				if resident.char.Gold != gold || !maps.Equal(items, residentScriptItemCounts(resident)) {
					t.Errorf("unexpected resident cost: gold delta %d", resident.char.Gold-gold)
				}
				if profile.resident.script != nil || w.aiActors.activeScriptTrials != active {
					t.Error("resident trial not released")
				}
				if residentTick == 500*time.Millisecond && resumes != 1 {
					t.Errorf("expected one deadline resume, got %d", resumes)
					return
				}
				finished := slices.ContainsFunc(profile.history, func(entry aiActorMilestone) bool {
					return entry.Kind == "脚本结束"
				})
				if !finished || resident.floor != want || resident.x != player.x || resident.y != player.y ||
					profile.resident.script != nil {
					t.Errorf("resident ended at %d (%d,%d), panel at %d (%d,%d), finished=%t: %+v",
						resident.floor, resident.x, resident.y, player.floor, player.x, player.y, finished, profile.history)
					return
				}
				if p.ID == northChinuiID && (player.x != 42 || player.y != 75 || player.window != nil || resident.window != nil) {
					t.Error("Chinui transport must stop at (42,75) without a conversation")
				}
				t.Logf("panel and resident destination %d (%d,%d)", player.floor, player.x, player.y)
			})
			if w.Panics() != 0 {
				t.Fatal("isolated route execution panicked")
			}
		})
	}
	if len(pending) > 0 {
		t.Errorf("missing routes: %v", pending)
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

func TestSealMazeRoutes(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("requires combined script library")
	}
	checkSharedRoutes(t, library, map[string]int{sealDescent: 30611, sealReturn: 30619}, false, 200*time.Millisecond)
}

func classicWalkReplay(t *testing.T, w *World, id, gold int) func(string, int, int, int) {
	return func(key string, f, x, y int) {
		t.Helper()
		if t.Failed() {
			t.FailNow()
		}
		w.Do(func() {
			e := w.players[id]
			now := w.now()
			clock := w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: key})
			if task == nil {
				t.Errorf("start %s %+v", key, res)
				return
			}
			for i := 0; i < 4000 && task.state == "running"; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
			}
			if task.state != "done" || e.floor != f || e.x != x || e.y != y || e.char.Gold != gold {
				t.Errorf("%s at %d (%d,%d) %+v", key, e.floor, e.x, e.y, task.result())
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
}
