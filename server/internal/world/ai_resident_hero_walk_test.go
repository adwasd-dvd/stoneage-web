package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentHeroEntryAfterPublicWalk(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.RecordAIHistory = true
		w.Rules.EncounterRate = 0

		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.key = "ai-player:v1:1:reef"
		r := profile.resident
		r.circuit = w.fishingResidentCircuit()
		e := w.placeAIActor(profile, fishingVillage, 54, 92)
		e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 97, 3, -1, 2000
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 95, 10000
		pet.HP = w.petMaxHP(pet)
		e.setEventDone(4)
		e.setEventNow(28)
		shell, paper := w.newItem(game.Items[2414]), w.newItem(game.Items[2507])
		e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = shell, paper
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		if !w.startResidentActivityScript(e, &residentHeroIslandEntryScript, "hero-island-entry") {
			t.Error("the native Hero Island task did not start from the fishing village")
			return
		}

		run := r.script
		r.intent = residentIntent{Goal: "quest", Until: run.expires}
		intent := r.intent
		floor, x, y := e.floor, e.x, e.y
		pets := e.pets.Pets
		for _, check := range []struct {
			name    string
			block   func()
			recover func()
		}{
			{"low HP", func() { e.char.HP = 1 }, func() { e.char.HP = -1 }},
			{"no travel pet", func() { clear(e.pets.Pets[:]) }, func() { e.pets.Pets = pets }},
			{"returning", func() { r.returning = true }, func() { r.returning = false }},
		} {
			check.block()
			for range 3 {
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepResidentScript(e)
				if r.script != run || r.intent != intent || run.heroEntryBlock.count != 0 ||
					e.floor != floor || e.x != x || e.y != y ||
					e.inv[data.EquipSlots] != shell || e.inv[data.EquipSlots+1] != paper ||
					!e.eventNow(28) || e.char.Gold != 2000 {
					t.Errorf("%s changed the pending task, location, quest state or balance", check.name)
					return
				}
			}
			check.recover()
		}

		escort := *pet
		escort.Level = 1
		for escort.Level < 95 {
			w.petLevelUp(&escort)
			escort.Level++
		}
		escort.HP = w.petMaxHP(&escort)
		e.pets.Pets[2] = &escort
		pet.Level = 1
		floors := []int{e.floor}
		for range 1700 {
			if r.script != run || e.floor == 500 {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickAIActors()
			if e.floor != floors[len(floors)-1] {
				floors = append(floors, e.floor)
				if e.floor == fishingOutskirts && w.petAt(e, e.pets.Battle) != &escort {
					t.Error("public road left the eligible escort in reserve")
				}
			}
		}
		want := []int{fishingVillage, fishingOutskirts, samugirCircuit.villageFloor, 500}
		if !slices.Equal(floors, want) {
			t.Errorf("scheduled Hero Island route = %v, want %v (goal %q)", floors, want, profile.goal)
		}
		if e.inv[data.EquipSlots] != shell || e.inv[data.EquipSlots+1] != paper ||
			!e.eventNow(28) || e.char.Gold != 2000 {
			t.Error("public walk changed protected quest state or balance")
		}
	})
	if w.Panics() != 0 {
		t.Error("public-walk probe panicked")
	}
}

func TestResidentHeroEntryDoesNotOfferOutskirtsWalkDuringTraining(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()

		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.key = "ai-player:v1:1:reef"
		profile.resident.circuit = w.fishingResidentCircuit()
		e := w.placeAIActor(profile, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 97, 3, -1, 100000
		e.setEventDone(4)
		e.setEventNow(28)
		e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
		if !w.setResidentIntent(e, "train", "练级") {
			t.Error("could not set outskirts training intent")
			return
		}

		idx := slices.IndexFunc(residentActivities, func(plan activities.Plan) bool {
			return plan.ID == "hero-island-entry"
		})
		if idx < 0 {
			t.Error("missing native Hero Island plan")
			return
		}
		// This is the same step lookup used when the scheduler bids on quests.
		if step, ok := w.residentActivityStep(e, residentActivities[idx]); ok && step.Target.Action == "walk" {
			t.Errorf("training resident received an unsolicited Hero Island walk: %+v", step.Target)
		}
	})
	if w.Panics() != 0 {
		t.Error("outskirts training probe panicked")
	}
}

func TestResidentHeroEntryHomeReturn(t *testing.T) {
	for _, name := range []string{"resume", "expire", "clinic"} {
		t.Run(name, func(t *testing.T) {
			w, _, game := trainingCampaignTestWorld(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.EnableFixedResidentLevelingCampaign()
				w.RecordAIHistory = true
				w.Rules.EncounterRate = 0

				profile := w.aiActors.profiles[aiCompanionProfiles]
				profile.key = "ai-player:v1:1:reef"
				r := profile.resident
				r.circuit = w.fishingResidentCircuit()
				e := w.placeAIActor(profile, fishingVillage, 54, 92)
				e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 97, 3, -1, 2000
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 95, 10000
				pet.HP = w.petMaxHP(pet)
				e.setEventDone(4)
				e.setEventNow(28)
				shell, paper := w.newItem(game.Items[2414]), w.newItem(game.Items[2507])
				e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = shell, paper

				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				if !w.startResidentActivityScript(e, &residentHeroIslandEntryScript, "hero-island-entry") {
					t.Error("the native Hero Island task did not start")
					return
				}
				run := r.script
				r.intent = residentIntent{Goal: "quest", Until: run.expires}
				initialGold := e.char.Gold
				maxHP, maxMP := w.maxHPMP(e)
				injuredHP, treatedHP := maxHP*3/5, 0
				clinicCost := 0
				if name == "clinic" {
					e.char.HP, e.char.MP = injuredHP, maxMP
				} else {
					r.returning = true // Request a normal resident return for the full-health cases.
				}

				floors := []int{e.floor}
				tick := func() {
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.tickAIActors()
					if name == "clinic" && e.floor == r.circuit.clinicFloor && r.clinicVisited {
						clinicCost = initialGold - e.char.Gold
						treatedHP = e.char.HP
						if treatedHP < 0 { // The native healer can store full HP as a sentinel.
							treatedHP = maxHP
						}
					}
					if e.floor != floors[len(floors)-1] {
						floors = append(floors, e.floor)
					}
				}
				for range 300 {
					if r.script != run || e.floor == r.circuit.homeFloor {
						break
					}
					tick()
				}
				if e.floor != r.circuit.homeFloor || r.script != run || !run.heroEntryResupplying {
					t.Errorf("scheduled return failed: floors %v, goal %q", floors, profile.goal)
					return
				}
				if name == "expire" {
					now = run.expires
					tick()
					if r.script != nil || e.floor != r.circuit.homeFloor || !r.returning ||
						!slices.ContainsFunc(profile.history, func(event aiActorMilestone) bool {
							return event.Kind == "脚本暂停" && strings.Contains(event.Text, "本次脚本时段结束")
						}) {
						t.Errorf("deadline at home did not release the script to the return scheduler: floors %v, goal %q", floors, profile.goal)
						return
					}
					for range 120 {
						if !r.returning || r.script != nil {
							break
						}
						tick()
					}
					if r.returning || r.script != nil || profile.goal != "rest" {
						t.Errorf("return scheduler did not finish resting at home after expiry: floors %v, goal %q", floors, profile.goal)
					}
				} else {
					for now.Before(run.expires) && r.script == run && e.floor != 500 {
						tick()
					}
					want := []int{fishingVillage, r.circuit.homeFloor, fishingVillage, fishingOutskirts, samugirCircuit.villageFloor, 500}
					if name == "clinic" {
						want = []int{fishingVillage, r.circuit.clinicFloor, fishingVillage, r.circuit.homeFloor,
							fishingVillage, fishingOutskirts, samugirCircuit.villageFloor, 500}
						t.Logf("clinic HP: %d → %d (max %d); gold spent: %d", injuredHP, treatedHP, maxHP, clinicCost)
						if treatedHP <= injuredHP || decisionHP(treatedHP, maxHP) < 80 || clinicCost <= 0 {
							t.Error("native clinic did not charge for healing above the departure threshold")
						}
					}
					if !slices.Equal(floors, want) || r.script != run || r.returning || run.heroEntryResupplying {
						t.Errorf("scheduled resume = %v, want %v with the original script (goal %q)", floors, want, profile.goal)
					}
				}
				t.Logf("scheduled floors: %v", floors)
				if e.inv[data.EquipSlots] != shell || e.inv[data.EquipSlots+1] != paper ||
					!e.eventNow(28) || e.char.Gold != initialGold-clinicCost {
					t.Error("return changed protected quest state or balance")
				}
			})
			if w.Panics() != 0 {
				t.Error("scheduled return panicked")
			}
		})
	}
}
