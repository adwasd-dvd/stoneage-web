package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentRescueStorage(t *testing.T) {
	for _, mode := range []string{"island", "changed", "budget", "expired", "protected", "done", "pool", "refill", "changed-goal"} {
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
					return
				}
				if !w.runResidentScoredAction(e, bid) || r.rescueStorage == nil || r.rescueStorage.pet != spare {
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
				if mode != "island" && mode != "refill" {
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
				if mode != "island" || e.floor != 500 || e.pets.freeCount() != 1 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != spare || w.petAt(e, e.pets.Battle) != escort || e.char.Gold != 100000-fee-7500 {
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
					if r.script == nil {
						if !w.startResidentActivityScript(e, &residentHeroIslandRescueScript, heroIslandRescuePlan) {
							t.Errorf("could not start rescue at %d %s", e.floor, e.aiActor.goal)
							return
						}
					}
					w.stepResidentScript(e)
				}
				if !e.eventNow(63) || e.floor != 500 || e.pets.freeCount() != 1 {
					t.Errorf("did not leave the elder with a reward slot: floor=%d goal=%s", e.floor, e.aiActor.goal)

				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
