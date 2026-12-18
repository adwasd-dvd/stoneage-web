package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentHeroMountTrip(t *testing.T) {
	for _, l := range heroMountLegs {
		t.Run(l.id, func(t *testing.T) {
			caught := 0
			for seed := range 4 {
				testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
					w.RecordAIHistory = true
					r := e.aiActor.resident
					p := w.aiActors.scripts[l.id]
					if p == nil {
						t.Fatal("missing trip")
					}
					for _, plan := range residentActivities {
						e.setEventDone(plan.Event)
					}
					target := arrivalTargets[l.source]
					for sprite := 100000; sprite < 100100; sprite++ {
						e.char.Sprite = sprite
						// Pick a sprite whose first available route is this leg.
						if w.residentFirstMountRoute(e, target) &&
							!w.residentFirstMountRoute(e, arrivalTargets[jiajiaMountHunt]) &&
							!w.residentFirstMountRoute(e, arrivalTargets[fordMountLegs[0].source]) &&
							!w.residentFirstMountRoute(e, arrivalTargets[fordMountLegs[1].source]) &&
							(l == heroMountLegs[0] || !w.residentFirstMountRoute(e, arrivalTargets[heroMountLegs[0].source])) {
							break
						}
					}
					if !w.residentFirstMountRoute(e, target) {
						t.Fatal("no compatible sprite")
					}
					if w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("missing shell")
					}
					active := w.petAt(e, e.pets.Battle)
					active.Level = e.char.Level
					active.HP = w.petMaxHP(active)
					w.addItem(e.inv, w.newItem(w.game.Items[2414]))
					active.Level = 1
					active.HP = w.petMaxHP(active)
					if w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("deposited before checking weak escort")
					}
					active.Level = e.char.Level
					active.HP = w.petMaxHP(active)
					_, price := w.residentScriptFeatherQuote(e, 1000)
					before, cost := e.char.Gold, petPoolCost(e)+price
					spare := e.pets.Pets[4]
					spare.Owner = 0
					e.char.Gold = w.residentProtectedGold(e) + cost - 1
					if w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("underfunded storage")
					}
					if fare := w.residentMountFare(e); fare.Delta <= 0 {
						t.Errorf("no fare for feasible trip: %+v", fare)
					}
					e.char.Gold = before
					if fare := w.residentMountFare(e); fare.Delta != 0 {
						t.Errorf("funded trip got fare: %+v", fare)
					}
					e.char.Level = 79
					if w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("below level")
					}
					e.char.Level = 100
					w.Rules.EncounterRate = 1
					if offer, rate := w.residentScriptOffer(e, w.residentDecisionState(e)); offer != p {
						if offer != nil {
							t.Log(offer.ID)
						}
						t.Errorf("expected %s, no offer=%t, score=%v", p.ID, offer == nil, rate)
					}
					if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) || r.captureStorage == nil {
						plan, _ := playerAssistPlan("quest:hero-island-entry")
						step, ok := w.residentActivityStep(e, plan)
						q, f := w.residentQuestTravelQuote(e, plan)
						t.Fatalf("no trip ready=%v depart=%v slot=%d step=%t %s %s fare=%d %t", w.residentScriptReady(e, p), w.heroMountDeparture(e, p), w.captureStorageSlot(e, p), ok, step.Target.Action, step.Blocked, q.cost, f)
					}
					now := w.now()
					w.now = func() time.Time { return now }
					w.rnd = rand.New(rand.NewPCG(836, 1))
					var last *residentScriptRun
					for range 6200 {
						now = now.Add(200 * time.Millisecond)
						e.stepTokens = 2
						e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
						if e.fight != nil {
							w.aiBattleCommands(e)
							w.tryResolve(e.fight.room)
							continue
						}
						if r.captureStorage != nil {
							w.stepCaptureStorage(e)
							continue
						}
						if r.script == nil || r.script.arrival != nil {
							break
						}
						if r.script.pc >= 2 && e.pets.Battle >= 0 {
							t.Fatal("battle pet left exposed on island walk")
						}
						last = r.script
						w.stepResidentScript(e)
					}
					if r.script == nil || r.script.arrival == nil || !target.at(e) || len(e.pets.Pool) != 1 || e.pets.Pool[0] != spare || before-e.char.Gold != cost || !w.hasItem(e, 2414) {
						if last != nil {
							t.Logf("pc=%d timeleft=%v checkpoint=%t hp=%d", last.pc, last.expires.Sub(now), r.scriptCheckpoint != nil, e.char.HP)
						}
						for _, h := range e.aiActor.history {
							if h.Kind == "脚本暂停" || h.Kind == "脚本结束" || h.Kind == "脚本断点" {
								t.Log(h.Text)
							}
						}
						t.Fatalf("at %d/%d/%d stored=%d cost=%d want=%d goal=%s review=%s", e.floor, e.x, e.y, len(e.pets.Pool), before-e.char.Gold, cost, e.aiActor.goal, r.review)
					}
					run := r.script

					w.rnd = rand.New(rand.NewPCG(763+uint64(seed), 10))
					for range 985 {
						now = now.Add(time.Second)
						w.stepResidentScript(e)
						if r.script != run {
							break
						}
						for turn := 0; turn < 20 && e.fight != nil; turn++ {
							w.aiBattleCommands(e)
							w.tryResolve(e.fight.room)
						}
					}
					pet := e.pets.Pets[4]
					t.Logf("%s seed=%d battles=%d sightings=%d attempts=%d caught=%t", target.pet, seed, run.huntBattles, run.huntSightings, run.huntAttempts, run.huntCaught)
					if r.script == run || run.huntBattles > 96 {
						t.Fatal("hunt did not stop")
					}

					if pet == nil && !run.huntCaught && run.huntBattles > 0 && w.aiActors.arrivals.Caught == 0 {
						return
					}
					caught++
					if pet == nil || pet.Level != 1 || pet.Name != target.pet || w.aiActors.arrivals.Caught != 1 {
						t.Errorf("failed hunt %+v", w.aiActors.arrivals)
					}
				})
			}
			if caught == 0 {
				t.Fatal("no capture across four trips")
			}
		})
	}
}
