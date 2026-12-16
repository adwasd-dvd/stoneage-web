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
		for stage, previous := range []string{"4", "4,32", "4,32,33"} {
			t.Run(tc.name+"/"+itoa(1+stage), func(t *testing.T) {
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
					if !d.verifiedWalk || d.floor != tc.to || d.anchor.x != 33 || d.anchor.y != 42 {
						t.Error("unexpected destination")
						return
					}
					changed := *p
					changed.Code = append(append([][]string(nil), p.Code...), []string{"end"})
					if verifiedVillageWalk(&changed, d.script) {
						t.Error("changed route still verified")
					}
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
					e.char.EndEvents, e.char.NowEvents = previous, itoa(32+stage)
					objective := "dream-deliver-" + itoa(stage+1)
					if got := offer(); got != objective {
						t.Errorf("stage %d got %q", stage+1, got)
					}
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
					before := e.floor
					e.floor = 1000
					if offer() != "" {
						t.Error("offered from wrong map")
					}
					e.floor = before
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
					if stage == 1 {
						// Close after dispatch and force a fresh guard check on reopening.
						run := r.sharedAssist
						closed, open := 2100, 4000
						if tc.to == 42 {
							closed, open = saDay+1200, saDay+2100
						}
						*now = time.Unix(saEra+int64(closed), 0)
						for i := 0; i < 300 && r.sharedAssist != nil; i++ {
							tick()
						}
						if r.sharedAssistHandback.gate != run || e.floor != 400 {
							t.Error("did not park selected walk")
							return
						}
						*now = time.Unix(saEra+int64(open), 0)
						if !w.takeItems(e, []itemNeed{{ID: 2603, N: 1}}, false) || w.hasItem(e, 2603) {
							t.Error("could not remove the light while parked")
							return
						}
						if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || r.sharedAssistHandback.gate != run {
							t.Error("lost the parked walk or resumed without the light")
							return
						}
						w.giveDrops(e, []int{2603}, nil)
						_, maxMP := w.maxHPMP(e)
						e.char.MP = (maxMP+1)/2 - 1
						if !w.hasItem(e, 2603) || w.stepResidentSharedAssist(e) || r.sharedAssist != nil || r.sharedAssistHandback.gate != run {
							t.Error("expected the restored light and a parked walk below half MP")
							return
						}
						e.char.MP = (maxMP + 1) / 2
						hp := e.char.HP
						e.char.HP = 1
						if w.stepResidentSharedAssist(e) {
							t.Error("resumed injured")
							return
						}
						e.char.HP = hp
						r.dreamGuard = dreamGuardLoss{build: w.residentTrainingLoadout(e), losses: 2}
						if w.stepResidentSharedAssist(e) {
							t.Error("resumed with failed build")
							return
						}
						r.dreamGuard = dreamGuardLoss{}
						e.char.NowEvents = "34"
						if w.stepResidentSharedAssist(e) {
							t.Error("stale delivery resumed")
							return
						}
						e.char.NowEvents = "33"
						tick()
						if r.sharedAssist != run || e.char.MP != (maxMP+1)/2 {
							t.Error("resident did not resume at minimum MP")
							return
						}
					}
					for i := 0; i < 400 && r.sharedAssist != nil; i++ {
						tick()
					}
					next := residentSelectedBid(r.intent)
					if e.floor != tc.to || e.x != 33 || e.y != 42 || next.Quest != objective || !w.hasItem(e, 2603) {
						t.Errorf("handoff at %d %d,%d goal=%s quest=%s", e.floor, e.x, e.y, next.Goal, next.Quest)
						return
					}
					for i := 0; i < 30 && e.fight == nil; i++ {
						tick()
					}
					if e.fight == nil || !dreamGuard(e.fight.room.npc) {
						t.Errorf("no guard battle at %d %d,%d goal=%s returning=%v", e.floor, e.x, e.y, r.intent.Goal, r.returning)
						return
					}
					for i := 0; i < 160 && !e.eventDone(32+stage); i++ {
						tick()
					}
					if !e.eventDone(32+stage) || w.hasItem(e, 2603) || !w.hasItem(e, 2606-stage) {
						t.Errorf("no delivery at %d %d,%d goal=%s quest=%s fighting=%t returning=%t", e.floor, e.x, e.y, r.intent.Goal, residentSelectedBid(r.intent).Quest, e.fight != nil, r.returning)
					}
				})
				if w.Panics() != 0 {
					t.Fatal("world panic")
				}
			})
		}
	}
}
