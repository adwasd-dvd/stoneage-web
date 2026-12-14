package world

import (
	"os"
	"testing"
	"time"
)

func TestDreamResidentOffer(t *testing.T) {
	for _, tc := range []struct {
		name, id                      string
		floor, x, y, to, open, closed int
	}{
		{"night", "s2-a92af8604141-maze874", 400, 87, 103, 42, 2100, 1200},
		{"day", "s2-dde9cbd97260-day874", 6000, 73, 55, 41, 10, 2100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := os.Getenv("STONEAGE_DREAM_TEST_LIBRARY")
			if path == "" {
				path = "../activities/imports/dream-" + tc.name + ".json"
			}
			w, _, _, _, now := gapPlayer(t, "offer-"+tc.name)
			var e *entity
			w.Do(func() {
				*now = time.Unix(saEra+int64(tc.open), 0)
				e = contractTestResident(t, w, tc.floor, tc.x, tc.y)
				w.placeOnFloor(e, tc.floor, tc.x, tc.y, 0)
				w.Rules.EncounterRate = 0
				w.EnableAIResidentExpeditions()
				w.aiActors.adaptiveTraining = true
				e.char.Level, e.char.Vital, e.char.Str, e.char.Dex, e.char.HP = 100, 300, 600, 300, -1
				e.char.EndEvents, e.char.NowEvents = "4", "32"
			})
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			w.Do(func() {
				p := w.aiActors.scripts[tc.id]
				if p == nil {
					t.Error("guide missing")
					return
				}
				d := w.importedAssistRoutes[p.ID]
				t.Logf("digest=%x destination=%d (%d,%d)", experienceSourceVersion(p), d.floor, d.anchor.x, d.anchor.y)
				offer := func() string {
					_, _, goal := w.residentTransportOpportunity(e, p, w.residentDecisionState(e))
					return goal
				}
				if offer() != "" {
					t.Error("offered without light")
				}
				w.giveDrops(e, []int{2603}, nil)
				e.char.NowEvents = ""
				if offer() != "" {
					t.Error("offered without mission")
				}
				e.char.NowEvents = "32"
				*now = time.Unix(saEra+int64(tc.closed), 0)
				if offer() != "" {
					t.Error("offered at closed gate")
				}
				*now = time.Unix(saEra+int64(tc.open), 0)
				for i, done := range []string{"4", "4,32", "4,32,33"} {
					e.char.EndEvents, e.char.NowEvents = done, itoa(32+i)
					if got := offer(); got != "dream-deliver-"+itoa(i+1) {
						t.Errorf("stage %d got %q", i+1, got)
					}
				}
				e.char.EndEvents, e.char.NowEvents = "4", "32"
				e.aiActor.resident.dreamGuard = dreamGuardLoss{build: w.residentTrainingLoadout(e), losses: 2}
				if offer() != "" {
					t.Error("offered despite unchanged losses")
				}
				e.aiActor.resident.dreamGuard = dreamGuardLoss{}
				e.aiActor.resident.nextPetQuest = now.Add(time.Minute)
				if offer() != "" {
					t.Error("ignored cooldown")
				}
				e.aiActor.resident.nextPetQuest = time.Time{}
				state := w.residentDecisionState(e)
				best, score := w.residentScriptOffer(e, state)
				if best != p {
					t.Errorf("not selected score=%f", score)
					return
				}
				r := e.aiActor.resident
				w.aiActors.nextTick = *now
				tick := func() {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickAIActors()
					w.tickConfiguredFieldRecovery()
					w.tickPlayerAssistTasks()
					w.tickHumanStayEncounters()
				}
				for i := 0; i < 30 && r.sharedAssist == nil; i++ {
					tick()
				}
				if r.sharedAssist == nil || r.sharedAssist.id != p.ID {
					t.Errorf("no autonomous dispatch: %s at %d script score %.2f", r.intent.Goal, e.floor, score)
					return
				}
				for i := 0; i < 400 && r.sharedAssist != nil; i++ {
					tick()
				}
				next := residentSelectedBid(r.intent)
				if e.floor != tc.to || e.x != 33 || e.y != 42 || next.Quest != "dream-deliver-1" || !w.hasItem(e, 2603) {
					t.Errorf("handoff at %d %d,%d goal=%s quest=%s", e.floor, e.x, e.y, next.Goal, next.Quest)
					return
				}
				for i := 0; i < 30 && e.fight == nil; i++ {
					tick()
				}
				if e.fight == nil || !dreamGuard(e.fight.room.npc) {
					t.Errorf("no guard battle at %d %d,%d goal=%s returning=%v", e.floor, e.x, e.y, r.intent.Goal, r.returning)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
