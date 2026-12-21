package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentRescueStorage(t *testing.T) {
	for _, mode := range []string{"wait", "no-fee", "island", "changed", "budget", "expired", "protected", "done", "pool", "refill", "changed-goal"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				w.aiActors.adaptiveTraining = true
				p := &residentHeroIslandEntryScript
				const id = "hero-island-entry"
				w.aiActors.activityScripts = map[string]*activities.Script{id: p}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 85, 180, 180, 180, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				escort := w.petAt(e, e.pets.Battle)
				for escort.Level < 85 {
					escort.Level++
					w.petLevelUp(escort)
				}
				escort.VariableAI = 10000
				escort.HP = w.petMaxHP(escort)
				e.inv = &inventory{}
				e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
				e.setEventNow(2)
				e.setEventDone(4)
				for i := range e.pets.Pets {
					if e.pets.Pets[i] != nil {
						continue
					}
					pet := w.petFromEnemy(game.Battle.Enemies[95])
					pet.Owner, pet.Level, pet.HP = e.char.ID, 1, 20
					pet.TempNo, pet.Rare, pet.LimitLevel = 95, 0, 0
					e.pets.Pets[i] = pet
				}
				e.pets.Standby = 14
				spare := e.pets.Pets[4]
				bid := residentBid{Goal: "quest", Quest: id, Script: p.ID}
				r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(3 * time.Minute)}
				fee := petPoolCost(e)
				e.char.Gold = 100000
				switch mode {
				case "protected":
					spare.AutoSwap = true
				case "done":
					e.setEventDone(63)
				case "pool":
					e.pets.Pool = make([]*Pet, poolLimit(e))
				}
				if mode == "protected" || mode == "done" || mode == "pool" {
					if w.beginRescueStorage(e, bid) || r.rescueStorage != nil {
						t.Error("unsafe preparation")
					}
					plan := activityPlanByID(t, id)
					cost := heroStorageReserve(e, plan)
					if mode == "done" {
						if cost != 0 {
							t.Error("completed rescue still reserves a slot")
						}
						return
					}
					offer := w.residentFeatherOffer(e, e.floor, "feather:1000", maxGold(e.char.Trans))
					counter := residentCounter(offer.shop)
					w.placeOnFloor(e, fishingVillage, counter.x, counter.y, 0)
					before := e.char.Gold
					if w.stepResidentQuestTravel(e, plan) || e.aiActor.goal != heroStorageBlocked || !r.nextPetQuest.After(*now) || e.char.Gold != before || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
						t.Errorf("expected blocked checkout, goal=%s", e.aiActor.goal)
					}
					line := supplyLine{category: supplyItem, shop: offer.shop, good: offer.good, count: 1, need: 1, heroEntryFare: true, item: activities.ContractItem{Name: "feather:1000"}}
					task := &playerAssistTask{state: "running", goldRemaining: 7500, care: &playerAssistCare{supply: &playerAssistSupply{lines: []supplyLine{line}}}}
					e.assistTask = task
					w.stepCareSupply(e, task)
					if task.detail != heroStorageBlocked || task.state != "stopped" || before != e.char.Gold || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
						t.Errorf("expected blocked supply, state=%s detail=%s", task.state, task.detail)
					}
					return
				}
				var started bool
				if mode == "wait" || mode == "no-fee" {
					r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
					if mode == "no-fee" {
						plan, _ := playerAssistPlan("quest:hero-island-entry")
						e.char.Gold = w.residentProtectedGold(e) + 8000
						quote, ready := w.residentQuestTravelQuote(e, plan)
						if ready || quote.goldGap == nil || quote.goldGap.Need != e.char.Gold+fee {
							t.Error("fare excludes required storage")
						}
						return
					}
					w.aiActors.activityScripts[heroIslandRescuePlan] = &residentHeroIslandRescueScript
					w.aiActors.scripts[residentHeroIslandRescueScript.ID] = &residentHeroIslandRescueScript
					started = w.dispatchResidentWaitActivity(e, bid, *now)
				} else {
					started = w.runResidentScoredAction(e, bid)
				}
				if !started || r.rescueStorage == nil || r.rescueStorage.pet != spare {
					t.Errorf("not preparing reward slot, candidate=%d, goal=%s", w.residentRewardStorageSlot(e), e.aiActor.goal)
					return
				}
				switch mode {
				case "changed":
					other := *spare
					e.pets.Pets[4] = &other
				case "budget":
					e.char.Gold = w.residentProtectedGold(e) + 8000 + fee - 1
				case "expired":
					*now = now.Add(3 * time.Minute)
				case "changed-goal":
					r.intent.Goal = "train"
				}
				if mode != "island" && mode != "wait" && mode != "refill" {
					gold := e.char.Gold
					if w.stepRescueStorage(e) || len(e.pets.Pool) != 0 || e.char.Gold != gold || r.rescueStorage != nil {
						t.Error("stale preparation still active")
					}
					return
				}
				for tick := 0; tick < 250 && e.floor != 500; tick++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					w.observeResidentWorkLedger(e)
					if mode == "refill" && len(e.pets.Pool) == 1 {
						other := *spare
						e.pets.Pets[4] = &other
						if w.stepRescueStorage(e) || len(e.pets.Pool) != 1 || r.rescueStorage != nil || e.char.Gold != 100000-fee {
							t.Error("duplicate deposit")
						}
						return
					}
				}
				if (mode != "island" && mode != "wait") || e.floor != 500 || e.pets.freeCount() != 1 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != spare || w.petAt(e, e.pets.Battle) != escort || e.char.Gold != 100000-fee-7500 {
					t.Errorf("floor=%d goal=%s gold=%d fee=%d pool=%d free=%d", e.floor, e.aiActor.goal, e.char.Gold, fee, len(e.pets.Pool), e.pets.freeCount())
					return
				}
				// Drive the native quest past the actual point where residents stalled.
				w.Rules.EncounterRate = 0
				w.aiActors.activityScripts[heroIslandRescuePlan] = &residentHeroIslandRescueScript
				w.aiActors.scripts[residentHeroIslandRescueScript.ID] = &residentHeroIslandRescueScript
				for tick := 0; tick < 600 && !(e.eventNow(63) && e.floor == 500); tick++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if mode == "wait" {
						w.stepAIResident(e)
						w.observeResidentWorkLedger(e)
						if tick == 1 && (r.script == nil || r.script.activityID != heroIslandRescuePlan) {
							t.Errorf("paid handoff lost on second tick, floor=%d goal=%s", e.floor, e.aiActor.goal)
							return
						}
						if e.eventNow(63) {
							if (e.floor != 5500 && e.floor != 500) || e.pets.freeCount() != 1 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != spare || w.petAt(e, e.pets.Battle) != escort || e.char.Gold != 100000-fee-7500 {
								t.Error("unexpected rescue acceptance state")
							}
							t.Logf("accepted after %d ticks, floor=%d", tick, e.floor)
							return
						}
						continue
					}
					if r.script == nil {
						if !w.startResidentActivityScript(e, &residentHeroIslandRescueScript, heroIslandRescuePlan) {
							t.Errorf("could not start rescue at %d %s", e.floor, e.aiActor.goal)
							return
						}
					}
					w.stepResidentScript(e)
				}
				if mode == "wait" || !e.eventNow(63) || e.floor != 500 || e.pets.freeCount() != 1 {
					t.Errorf("did not reach rescue milestone: floor=%d x=%d y=%d goal=%s accepted=%v", e.floor, e.x, e.y, e.aiActor.goal, e.eventNow(63))

				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
