package world

import (
	"testing"
	"time"
)

func testResidentGiiruSharedArrival(t *testing.T, level, areaIndex, lastCave int, pause bool) {
	t.Helper()
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentGoalSegments()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 116, 662)
		e.char.Level, e.char.Gold = level, 2000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 72, 110, 72, 75
		pet := e.pets.Pets[0]
		pet.Level, pet.Str, pet.Tgh = 45, 9000, 6500
		pet.HP = w.petMaxHP(pet)
		e.pets.Battle = 0
		if areaIndex == 607 {
			// genout/wpm_300_118_171 requires LV>79 and ENDEV=4.
			if level < 80 {
				t.Fatal("invalid Forde owner level")
			}
			if _, ok := w.residentNativeTrainingDestination(e); ok {
				t.Error("Forde itinerary should wait for the native adult rite")
			}
			e.setEventDone(4)
		}
		e.noenemy = 1 // Test navigation and the visible bridge guard independently of random encounters.
		now := w.now()
		w.now = func() time.Time { return now }
		visited := make(map[int]bool)
		resumed := false
		var task *playerAssistTask
		// Keep the one-hour deadline and drive one native step per resident tick.
		for deadline := now.Add(time.Hour); !now.Add(residentStepGap).After(deadline); {
			now = now.Add(residentStepGap)
			visited[e.floor] = true
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
				continue
			}
			if resumed && e.floor == 300 && visited[lastCave] && e.char.Gold == 1700 {
				if a := w.game.Battle.AreaAt(e.floor, e.x, e.y); a != nil && a.Index == areaIndex {
					return
				}
			}
			if run := p.resident.sharedAssist; run != nil {
				if pause && e.floor == 30101 && !resumed {
					w.pausePlayerAssistTaskFor(e, assistReasonPath, "blocked")
					w.stepResidentSharedAssist(e)
					if e.assistTask != nil || p.resident.nativeRouteID != run.id || p.resident.nativeRouteStep == 0 {
						t.Errorf("lost paid leg: %+v %s", e.assistTask, p.resident.nativeRouteID)
						return
					}
					task = nil
					resumed = true
					continue
				}
				if task == nil {
					task = run.task
				}
				if task != run.task || task.state != "running" {
					t.Errorf("task changed/stopped: %d %d %d %s %s", e.floor, e.x, e.y, task.state, task.detail)
					return
				}
				if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); e.floor == 300 && area != nil && area.Index == areaIndex && visited[40] && visited[31301] && visited[5000] && (lastCave == 0 || visited[lastCave]) && e.char.Gold == 1700 {
					if pause {
						t.Error("missed native resume")
					}
					t.Log("arrived", areaIndex, e.char.Gold)
					if areaIndex == 478 {
						task.training.area = areaIndex
						w.markResidentTrainingRisk(e, area, 1, nil, "人物倒下")
						if e.assistTask != nil || p.resident.sharedAssist != nil {
							t.Error("continued training after owner fell at destination")
						}
					}
					return
				}
				w.tickPlayerAssistTasks()
				w.stepResidentSharedAssist(e)
				continue
			}
			if task != nil || !w.travelAIResident(e) {
				break
			}
		}
		t.Errorf("not arrived floor=%d x=%d y=%d visited=%v goal=%s gold=%d", e.floor, e.x, e.y, visited, p.goal, e.char.Gold)
	})
}

func TestResidentGiiruSharedArrival(t *testing.T) {
	testResidentGiiruSharedArrival(t, 45, 306, 0, false)
	testResidentGiiruSharedArrival(t, 53, 478, 30108, false)
	testResidentGiiruSharedArrival(t, 53, 478, 30108, true)
	testResidentGiiruSharedArrival(t, 80, 607, 30703, false)
}
