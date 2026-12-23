package world

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentScriptEntranceUsesNativeWarp(t *testing.T) {
	w, _, _ := setup(t)
	file := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(file, []byte(`{"files":[{"native_warp_hints":[
		{"floor":100,"at":[472,631],"to_floor":1100,"landing":[65,35]},
		{"floor":100,"at":[472,631],"to_floor":1100,"landing":[1,1]},
		{"floor":100,"at":[473,631],"to_floor":1100,"landing":[65,35]}
	]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		if count, err := w.LoadResidentScriptTravel(file); err != nil || count != 1 {
			t.Errorf("expected exactly one matching native warp, got %d (%v)", count, err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 472, 632)
		route, ok := w.residentScriptApproach(e, 1100, nil)
		if !ok || route.To != 1100 {
			t.Errorf("nearby script entry unavailable: %+v", route)
			return
		}
		w.walkAIResident(e, aiWaypoint{x: route.At[0], y: route.At[1], exitFloor: route.To})
		if e.floor != 1100 || e.x != 65 || e.y != 35 {
			t.Errorf("expected native arrival at 1100 (65,35), got %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
}

func TestResidentAdultActivityUsesNativeGateAndQuest(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 30
		e := w.placeAIActor(p, 100, 509, 592)
		now := w.now()
		w.now = func() time.Time { return now }
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots-1; i++ {
			id := 1568
			if i-data.EquipSlots < residentMeatReserve {
				id = 1236
			}
			e.inv[i] = w.newItem(w.game.Items[id])
		}
		e.inv[data.ItemSlots-1] = &Item{ID: 21670, QuestReward: true}

		for range 1600 {
			if e.eventDone(4) && e.floor == 10202 {
				break
			}
			now = now.Add(3 * time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "adult-rite")
		}
		if !e.eventDone(4) || e.floor != 10202 || w.exBagEntries(e, 2417) != 0 || w.exBagEntries(e, 2418) != 1 ||
			w.exBagEntries(e, 21670) != 1 || w.exBagEntries(e, 1236) != residentMeatReserve || w.exBagEntries(e, 1568) < 4 {
			t.Errorf("adult rite did not complete through normal play: floor=%d (%d,%d) done=%v started=%v beads=%d reward=%d goal=%s waypoint=%d path=%+v",
				e.floor, e.x, e.y, e.eventDone(4), e.eventNow(4), w.exBagEntries(e, 2417), w.exBagEntries(e, 2418),
				p.goal, p.resident.activityWaypoint, p.resident.destination)
		}
	})
}

func TestResidentChoosesAndCompletesAdultRiteScriptFromVillage(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the generated script catalog")
	}
	for _, start := range []struct {
		name        string
		floor, x, y int
		held        bool
	}{
		{"Fishing outskirts", fishingOutskirts, 114, 662, false},
		{"Fishing village", fishingVillage, 101, 81, false},
		{"Fishing village after repeated returns", fishingVillage, 101, 81, true},
		{"Fishing elder house", fishingElderHouse, 20, 16, false},
		{"Samugir village", samugirCircuit.villageFloor, 63, 116, false},
	} {
		t.Run(start.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.Rules.EncounterRate = 0
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.char.Level, p.char.Gold = 45, 5000
				if start.floor == samugirCircuit.villageFloor {
					p.resident.circuit = &samugirCircuit
					p.char.Hometown = 0
				}
				e := w.placeAIActor(p, start.floor, start.x, start.y)
				if pet := w.petAt(e, e.pets.Battle); pet != nil {
					pet.Level, pet.VariableAI = 38, 10000
					pet.HP = w.petMaxHP(pet)
				}
				r := p.resident
				now := w.now()
				w.now = func() time.Time { return now }
				r.training.noPracticeFloor = e.floor
				r.training.noPracticeAt = aiWaypoint{x: e.x, y: e.y}
				r.training.noPracticeUntil = now.Add(time.Minute)
				w.chooseResidentIntent(e)
				bid := residentSelectedBid(r.intent)
				if bid.Quest != "adult-rite" || bid.Script == "" || !w.stepResidentSelectedSkill(e) || r.script == nil {
					t.Errorf("a resident with no local training should choose the native adult rite script, got %+v", bid)
					return
				}
				// An already selected quest must still leave during a gate hold.
				var deadline time.Time
				if start.held {
					r.training.gateLayover = true
					r.training.noteResidentGateReturn(e, now.Add(-5*time.Second))
					r.training.noteResidentGateReturn(e, now)
					if r.training.gateBounces == 0 {
						t.Error("second unchanged return did not trigger a gate hold")
						return
					}
					deadline = r.training.gateRecheck
				}
				for range 4800 {
					if r.script == nil {
						break
					}
					now = now.Add(200 * time.Millisecond)
					p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					e.stepTokens = 2
					if start.held && w.stepResidentGateHold(e) {
						t.Error("gate hold took precedence over the active rite")
						return
					}
					w.stepResidentScript(e)
					if e.floor == fishingOutskirts && now.Before(deadline) {
						deadline = time.Time{}
					}
				}
				if !deadline.IsZero() {
					t.Error("rite did not leave the village before the first recheck")
				}
				if !e.eventDone(4) || w.exBagEntries(e, 2418) != 1 || !r.scriptExperience[bid.Script].QuestChanged {
					t.Errorf("native script failed to finish the rite from the village: floor %d at (%d,%d), goal %q, review %q",
						e.floor, e.x, e.y, p.goal, r.review)
				}
			})
		})
	}
}

func TestResidentAdultRiteRestartsWalkingFromReachableCheckpoint(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 47
		e := w.placeAIActor(p, fishingOutskirts, 114, 663)
		r := p.resident
		plan, found := playerAssistPlan("quest:adult-rite")
		step, ok := w.residentActivityStep(e, plan)
		if !found || !ok || step.Target.At != (activities.Point{470, 631}) || len(step.Target.Checkpoints) < 5 {
			t.Error("missing adult rite approach")
			return
		}
		w.residentActivityWaypoint(e, step)
		r.activityWaypoint = 5
		if !w.pursueResidentActivity(e, "adult-rite") || r.activityWaypoint != 0 ||
			r.destination.x != 146 || r.destination.y != 632 || e.x == 114 && e.y == 663 {
			t.Errorf("resident should walk toward the village-side checkpoint, got %+v at (%d,%d)", r.destination, e.x, e.y)
		}
	})
}

func TestResidentActivityGetsOneGracePeriodForLocalHandIn(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 34
		e := w.placeAIActor(p, adultRiteHall, 14, 7)
		now := w.now()
		w.now = func() time.Time { return now }
		program := &activities.Script{ID: "test-native-rite", Title: "成人礼", Code: [][]string{{"activity", "adult-rite"}}}
		e.setEventNow(4)
		for i := range adultRiteBagSlots {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[2417])
		}
		w.startResidentScript(e, program)
		run := p.resident.script
		now = run.expires
		if !w.stepResidentScript(e) || !run.activityGrace || !run.expires.After(now) {
			t.Error("the resident should receive a brief extension for an actionable local hand-in")
			return
		}
		for range 200 {
			if e.eventDone(4) {
				break
			}
			now = now.Add(time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.stepResidentScript(e)
		}
		if !e.eventDone(4) || w.exBagEntries(e, 2418) != 1 {
			t.Error("the native NPC should complete the rite and award its helmet")
		}
	})
}

func TestResidentWaitsForAdultRiteDialogueAfterEntrance(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.HP, p.char.MP = 43, -1, 100
		e := w.placeAIActor(p, adultRiteHall, 2, 6)
		now := w.now()
		w.now = func() time.Time { return now }
		p.resident.nextPetQuest = now.Add(400 * time.Millisecond)
		w.stepAIResident(e)
		if e.floor != adultRiteHall || !p.nextStep.Equal(p.resident.nextPetQuest) {
			t.Errorf("resident left or replaced the pending dialogue: floor %d, goal %q", e.floor, p.goal)
			return
		}
		now = p.resident.nextPetQuest
		p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
		e.stepTokens = 2
		w.stepAIResident(e)
		if e.floor != adultRiteHall || p.resident.destination.x != 14 || p.resident.destination.y != 6 {
			t.Errorf("resident did not resume walking to the ritual judge: floor %d, goal %q", e.floor, p.goal)
		}
	})
}

func TestResidentActivityRemembersBattleExperienceAndFatalAttempt(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10202, 31, 15)
		e.char.Level, e.char.Exp = 38, game.Battle.NextLevelExp(38)-10
		now := w.now()
		w.now = func() time.Time { return now }
		program := &activities.Script{ID: "test-adult-rite", Title: "成人礼", Code: [][]string{{"activity", "adult-rite"}}}
		w.aiActors.activityScripts = map[string]*activities.Script{"adult-rite": program}
		w.startResidentScript(e, program)
		w.gainExp(e, 12)
		w.chargeResidentBattleLoss(e, residentTrainingScore{Deaths: 1, PetDowns: 1})
		if w.stepResidentScript(e) || !p.resident.returning {
			t.Error("a fatal script attempt should stop for resupply")
			return
		}
		got := p.resident.scriptExperience[program.ID]
		if got.Deaths != 1 || got.XP != 12 || got.Levels != 1 || got.CasualtyCost == 0 ||
			got.Useful || got.Until.Sub(now) != 25*time.Minute {
			t.Errorf("expected actual experience across the level-up and a fatal attempt in memory, got %+v", got)
		}
		p.resident.returning = false
		if w.pursueResidentActivity(e, "adult-rite") {
			t.Error("direct native quest fallback should respect the same cooldown")
		}
		now = got.Until
		if !w.pursueResidentActivity(e, "adult-rite") {
			t.Error("the resident should be able to try again after the cooldown")
		}
	})
}

func TestResidentGoayaActivityWalksWholeRoute(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 12
		e := w.placeAIActor(p, 4000, 101, 95)
		now := w.now()
		w.now = func() time.Time { return now }
		for range 2400 {
			if e.eventDone(6) && e.floor == 200 {
				break
			}
			now = now.Add(3 * time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "goaya")
		}
		if !e.eventDone(6) || e.floor != 200 || w.exBagEntries(e, 2414) != 1 {
			t.Errorf("Goaya flow stalled: floor=%d (%d,%d) done=%v started=%v shells=%d target=%+v",
				e.floor, e.x, e.y, e.eventDone(6), e.eventNow(6), w.exBagEntries(e, 2414), p.resident.destination)
		}
	})
}

func TestResidentFiveBrothersActivityWalksWholeRoute(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 31
		p.char.Charm = 100
		e := w.placeAIActor(p, 300, 344, 191)
		for _, plan := range residentActivities {
			if plan.ID != "five-brothers" {
				continue
			}
			if step, ok := w.residentActivityStep(e, plan); !ok || !strings.Contains(step.Blocked, "布鲁德") {
				t.Errorf("an unprepared resident should postpone the walk into Five Brothers: %+v", step)
				return
			}
		}
		e.char.Str, e.char.Tgh, e.char.Vital = 200, 200, 200
		freeBefore := e.pets.freeCount()
		now := w.now()
		w.now = func() time.Time { return now }
		// Try recalling once with the first answer sheet and once with the
		// wisdom crystal, then continue the same journey after each refusal.
		pending := []int{2507, 2517}
		for range 1400 {
			if e.eventDone(31) && e.floor == 300 {
				break
			}
			now = now.Add(3 * time.Second)
			if e.fight != nil {
				room := e.fight.room
				w.aiBattleCommands(e)
				w.tryResolve(room)
				continue
			}
			if len(pending) > 0 && w.hasItem(e, pending[0]) {
				id := pending[0]
				count, active, done := w.countItem(e, id), e.eventNow(31), e.eventDone(31)
				floor, x, y := e.floor, e.x, e.y
				if block := w.tryReturnHome(e); block != returnHomeProtectedItem ||
					e.floor != floor || e.x != x || e.y != y || count == 0 || w.countItem(e, id) != count ||
					e.eventNow(31) != active || e.eventDone(31) != done {
					t.Errorf("recall with quest item %d must be blocked in place without losing it, got %v", id, block)
					return
				}
				pending = pending[1:]
			}
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "five-brothers")
		}
		if len(pending) != 0 {
			t.Errorf("did not exercise recall with quest items %v", pending)
		}
		reward, claimed := claimedFiveBrothersReward(w, e)
		if !e.eventDone(31) || e.floor != 300 || !claimed || e.pets.freeCount() != freeBefore-1 {
			t.Errorf("five brothers flow stalled: floor=%d (%d,%d) done=%v crystal=%d reward=%d free pets=%d (before %d) target=%+v goal=%s",
				e.floor, e.x, e.y, e.eventDone(31), w.exBagEntries(e, 2517), w.exBagEntries(e, reward.item), e.pets.freeCount(), freeBefore, p.resident.destination, p.goal)
			return
		}
		slot := w.residentBabyForPractice(e)
		if slot < 0 || e.pets.Pets[slot].TempNo != reward.petTemplate || e.pets.Pets[slot].GetLevel != 0 {
			t.Error("the native quest reward was not eligible for safe pet practice")
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("five brothers journey intercepted %d world panics", n)
	}
}

func TestResidentResumesFiveBrothersFromVillageWithCrystal(t *testing.T) {
	t.Run("fishing", func(t *testing.T) { testResidentResumesFiveBrothersWithCrystal(t, fishingVillage, 91, 90) })
	t.Run("jiajia", func(t *testing.T) { testResidentResumesFiveBrothersWithCrystal(t, 3000, 94, 97) })
}

func testResidentResumesFiveBrothersWithCrystal(t *testing.T, floor, x, y int) {
	t.Helper()
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Fatal(err)
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, floor, x, y)
		e.char.Level, e.char.HP, e.char.Str, e.char.Tgh, e.char.Vital = 48, -1, 200, 200, 200
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 39, 10000
		pet.HP = w.petMaxHP(pet)
		e.char.Gold = 15000
		index := slices.IndexFunc(residentActivities, func(plan activities.Plan) bool { return plan.ID == "five-brothers" })
		if index < 0 {
			t.Fatal("missing Five Brothers plan")
		}
		plan := residentActivities[index]
		if _, ok := w.residentQuestTravelQuote(e, plan); ok != (floor == p.resident.circuit.villageFloor) {
			t.Fatal("starting the quest must still use its normal departure village")
		}
		e.setEventDone(28)
		e.setEventNow(31)
		if _, ok := w.residentQuestTravelQuote(e, plan); ok {
			t.Fatal("an in-progress trial without its crystal should not buy a new flight")
		}
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		e.inv[data.EquipSlots+1] = &Item{ID: 2609}
		if _, ok := w.residentQuestTravelQuote(e, plan); ok {
			t.Fatal("quest travel must not remove another quest item")
		}
		e.inv[data.EquipSlots+1] = nil
		e.char.Gold = 0
		if _, ok := w.residentQuestTravelQuote(e, plan); ok || p.resident.earnGoal != nil || historyHas(e, "攒钱目标", plan.Title) {
			t.Error("quoting an unaffordable trip must not commit a goal")
		}
		e.char.Gold = 15000
		fare, ok := w.residentQuestTravelQuote(e, plan)
		if !ok || fare.cost != 7500 || fare.offer.shop == nil || fare.offer.shop.floor != floor {
			t.Fatalf("the active trial should quote a native feather bought locally: amount=%d admitted=%t", fare.cost, ok)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		freeBefore := e.pets.freeCount()
		var active *residentScriptRun
		var deadline time.Time
		for range 2800 {
			if e.eventDone(31) {
				break
			}
			now = now.Add(800 * time.Millisecond)
			if e.fight != nil {
				room := e.fight.room
				w.aiBattleCommands(e)
				w.tryResolve(room)
				continue
			}
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: plan.ID})
			if run := p.resident.script; run != nil {
				if active == nil {
					active, deadline = run, run.expires
				}
				if run != active || run.expires != deadline || w.aiActors.activeScriptTrials != 1 {
					t.Fatal("continuation replaced the interpreter, renewed its time or took a second slot")
				}
			}
		}
		if !e.eventDone(31) || e.char.Gold != 7500 || w.hasItem(e, 2517) || e.pets.freeCount() != freeBefore-1 {
			t.Fatalf("expected native travel, guardian and exchange: floor=%d gold=%d goal=%s",
				e.floor, e.char.Gold, p.goal)
		}
		if active == nil {
			t.Fatal("the activity never ran under the interpreter")
		}
		// The reward is followed by a native walk out of the cave unless
		// the resident can go straight to the next task. Keep the original
		// script budget and the normal movement allowance for that walk.
		for p.resident.script != nil && now.Add(800*time.Millisecond).Before(deadline) {
			if p.resident.script != active || active.expires != deadline || w.aiActors.activeScriptTrials != 1 {
				t.Fatal("leaving the cave changed the active script or its budget")
			}
			now = now.Add(800 * time.Millisecond)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.stepResidentScript(e)
		}
		if p.resident.script != nil || w.aiActors.activeScriptTrials != 0 || e.char.Gold != 7500 ||
			e.pets.freeCount() != freeBefore-1 || e.floor != 300 && !(e.floor == 31706 && w.canDepartBrothers(e)) {
			t.Fatalf("did not complete the reward exit exactly once: floor=%d slots=%d cash=%d goal=%s", e.floor, w.aiActors.activeScriptTrials, e.char.Gold, p.goal)
		}
	})
}

func TestResidentFiveBrothersPaysForNativeDeparture(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.HP, e.char.Str, e.char.Tgh, e.char.Vital = 48, -1, 200, 200, 200
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 39, 10000
		pet.HP = w.petMaxHP(pet)
		e.char.Gold = 7500
		bid := residentBid{Goal: "quest", Quest: "five-brothers"}
		if w.runResidentScoredAction(e, bid) {
			t.Error("a resident must leave a cash reserve before buying a feather")
			return
		}
		e.char.Gold = 15000
		var trial activities.Plan
		for _, plan := range residentActivities {
			if plan.ID == bid.Quest {
				trial = plan
				break
			}
		}
		ready := e.char
		e.char.Vital, e.char.Str, e.char.Tgh = 15, 24, 18
		if block := w.residentQuestTrialBlock(e, trial); block == "" {
			t.Error("the actual guardian should be too strong for the resident's weaker build")
		}
		if got := w.residentStallFacts(e, residentStall{}).TrialForecast; got != "" {
			t.Fatal("an unrelated stall received a guardian forecast")
		}
		e.setEventNow(31)
		if got := w.residentStallFacts(e, residentStall{}).TrialForecast; got == "" || got != w.residentQuestTrialBlock(e, trial) {
			t.Fatal("stall review should receive the active trial's native forecast")
		}
		facts := w.residentStallFacts(e, residentStall{})
		questID := playerQuestPrefix + trial.ID
		expected := proto.AssistScript{ID: questID, Title: trial.Title}
		w.describeAssistQuestStep(e, trial, &expected)
		pos := slices.IndexFunc(facts.AssistChecks, func(entry proto.AssistScript) bool {
			return entry.ID == questID
		})
		if pos < 0 || facts.AssistChecks[pos].Reason != expected.Reason ||
			facts.AssistChecks[pos].Purpose != expected.Purpose || facts.AssistChecks[pos].Ticket != expected.Ticket {
			t.Fatal("stall review should receive the same active quest check as the assistant")
		}

		e.clearEventNow(31)

		if w.runResidentScoredAction(e, bid) || e.char.Gold != 15000 {
			t.Error("an affordable feather should not be purchased for an unready trial")
		}
		for _, stage := range trial.Stage {
			if stage.Target.Action != "battle" {
				continue
			}
			npc := w.residentActivityNPC(stage.Target)
			if npc == nil {
				t.Error("missing native guardian configuration")
				return
			}
			w.placeOnFloor(e, npc.floor, npc.x, npc.y+1, 0)
			w.executeResidentActivity(e, trial, activities.Step{Plan: trial.Title, Task: stage.Title, Target: stage.Target})
			if e.fight != nil || e.window != nil {
				t.Error("a weak resident should hold off before opening the required fight")
			}
			break
		}
		e.char = ready
		p.resident.nextPetQuest = time.Time{}
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		before := e.char.Gold
		for _, protected := range []int{2609, 2704} {
			slot := w.addItem(e.inv, w.newItem(w.game.Items[protected]))
			if slot < 0 {
				t.Fatal("could not add an unrelated quest item to the resident's bag")
			}
			if w.stepResidentQuestTravel(e, trial) || !w.hasItem(e, protected) ||
				e.floor != fishingVillage || e.char.Gold != before {
				t.Fatalf("resident purchased or used a quest feather while carrying protected item %d", protected)
			}
			e.inv[slot] = nil
		}
		now := w.now()
		w.now = func() time.Time { return now }
		visited := map[int]bool{}
		freeBefore := e.pets.freeCount()
		wild, guardian := false, false
		for range 2800 {
			visited[e.floor] = true
			now = now.Add(800 * time.Millisecond)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			if e.fight != nil {
				room := e.fight.room
				w.aiBattleCommands(e)
				if cmd := e.fight.cmd; cmd != nil {
					if room.practiceArea != nil && cmd.Kind != battle.Escape {
						t.Error("resident should escape incidental wild encounters during the paid quest")
					}
					if room.npc != nil || room.onEnd != nil {
						guardian = true
						if cmd.Kind == battle.Escape {
							t.Error("resident should attempt the native quest guardian")
						}
					}
				}
				w.tryResolve(room)
				continue
			}
			if !wild && p.resident.script != nil && e.floor == 300 {
				if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.ProbMax > 0 {
					w.startBattle(e, area)
					if e.fight != nil {
						wild = true
						continue
					}
				}
			}
			if p.resident.script != nil {
				w.stepResidentScript(e)
			} else if !e.eventDone(31) {
				w.runResidentScoredAction(e, bid)
			}
			if e.eventDone(31) && e.floor == 300 {
				break
			}
		}
		_, claimed := claimedFiveBrothersReward(w, e)
		if !wild || !guardian || !e.eventDone(31) || e.floor != 300 || e.char.Gold != 7500 || !visited[5000] || !visited[30108] ||
			!claimed || e.pets.freeCount() != freeBefore-1 {
			t.Errorf("paid route stalled: map %d at (%d,%d), goal %s, gold %d, visited %v, wild %v, guardian %v, done %v",
				e.floor, e.x, e.y, p.goal, e.char.Gold, visited, wild, guardian, e.eventDone(31))
			for _, line := range p.history {
				t.Log(line.Kind, line.Text)
			}
		}
	})
}

func TestResidentBrudeTrialUsesItsCapableReserveAtBattleEntry(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 31706, 15, 64)
		e.char.Level, e.char.Charm, e.char.Vital, e.char.Str, e.char.Tgh = 48, 100, 80, 20, 60
		e.char.HP = -1
		npc := w.residentActivityNPC(activities.Route{Floor: 31706, At: activities.Point{15, 63},
			NPC: "300/sb_5b5.arg", Action: "battle"})
		if npc == nil {
			t.Error("missing native trial guardian")
			return
		}
		old := e.pets.Battle
		main := w.petAt(e, old)
		main.Level, main.Str, main.Tgh, main.Vital = 39, 2000, 2000, 2000
		main.HP = w.petMaxHP(main)
		backup := *main
		slot := e.pets.free()
		e.pets.Pets[slot] = &backup
		backup.Level, backup.Str, backup.Tgh, backup.Vital = 68, 45000, 20000, 18000
		backup.HP = w.petMaxHP(&backup)
		backup.VariableAI = -10000
		if _, block := w.residentBrudeTrial(e, npc); block == "" {
			t.Error("disloyal reserve should not make the trial viable")
		}
		backup.VariableAI = 10000
		e.pets.Standby |= 1 << slot
		if _, block := w.residentBrudeTrial(e, npc); block == "" {
			t.Error("a pet on standby should not make the trial viable")
		}
		e.pets.Standby &^= 1 << slot
		if chosen, block := w.residentBrudeTrial(e, npc); chosen != slot || block != "" || e.pets.Battle != old {
			t.Errorf("the forecast should select the reserve without changing loadout: slot=%d, reason=%q", chosen, block)
			return
		}
		if !w.npcEnemyBattleIn(e, npc) || e.fight == nil || e.fight.pet != slot || e.pets.Battle != slot {
			t.Error("the native guarded battle should start with the selected reserve")
			return
		}
		if !noPartyFloor(e.floor) || w.noHelpFloor(e.floor) || !e.fight.room.help {
			t.Error("the native Brude battle should accept rescue without a party")
			return
		}
		first := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], e.floor, e.x-1, e.y)
		second := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+2], e.floor, e.x+1, e.y)
		first.char.HP, second.char.HP = -1, -1
		w.setBattleHelp(e, false)
		if w.answerResidentHelpCall(first) {
			t.Error("a closed rescue flag must prevent new arrivals")
		}
		w.setBattleHelp(e, true)
		if !w.answerResidentHelpCall(first) || !w.answerResidentHelpCall(second) ||
			first.fight == nil || second.fight == nil || first.fight.room != e.fight.room ||
			second.fight.room != e.fight.room || first.party != nil || second.party != nil {
			t.Error("both helpers should enter the original fight through the native rescue action without forming a party")
		}
	})
}

func TestResidentBrudeTrialWaitsForNearbyHelpThenUsesNativeRescue(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		var plan activities.Plan
		var step activities.Step
		for _, candidate := range residentActivities {
			if candidate.ID == "five-brothers" {
				plan = candidate
				for _, stage := range plan.Stage {
					if stage.Target.Action == "battle" {
						step = activities.Step{Plan: plan.Title, Task: stage.Title, Target: stage.Target}
						break
					}
				}
				break
			}
		}
		npc := w.residentActivityNPC(step.Target)
		if npc == nil {
			t.Error("missing native guardian")
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], npc.floor, npc.x, npc.y+1)
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.HP = 48, 400, 20, 100, -1
		e.pets.Battle = -1
		e.setEventDone(28)
		e.setEventNow(31)
		helper := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], npc.floor, npc.x+3, npc.y+1)
		helper.char.Level, helper.char.Vital, helper.char.Str, helper.char.Tgh, helper.char.Dex, helper.char.HP =
			65, 300, 350, 250, 140, -1
		helper.noenemy = 1
		if w.residentQuestTrialBlock(e, plan) == "" {
			t.Error("challenger must be too weak alone")
			return
		}
		w.face(e, npc)
		w.executeResidentActivity(e, plan, step)
		if e.fight != nil || helper.fight != nil {
			t.Error("an out-of-reach helper must not authorize the trial")
			return
		}
		if helper.aiActor.resident.brudeHelpTarget != e.id ||
			e.aiActor.resident.brudeWaitUntil.IsZero() {
			t.Error("the challenger should ask the reachable resident and wait")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for range 12 {
			if chebyshev(e, helper) <= 1 {
				break
			}
			now = now.Add(time.Second)
			helper.stepTokens = 2
			helper.aiActor.nextStep, helper.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepAIResident(helper)
		}
		if chebyshev(e, helper) > 1 {
			t.Error("the invited resident did not use the native movement path to approach")
			return
		}
		w.face(e, npc)
		w.executeResidentActivity(e, plan, step)
		if e.fight == nil || helper.fight == nil || e.fight.room != helper.fight.room ||
			e.fight.room.turn != 0 || helper.party != nil || e.party != nil {
			t.Errorf("helper should join before the first turn: caller fight=%t goal=%q, helper fight=%t goal=%q, positions (%d,%d) and (%d,%d)",
				e.fight != nil, e.aiActor.goal, helper.fight != nil, helper.aiActor.goal, e.x, e.y, helper.x, helper.y)
			return
		}
		for range 25 {
			if e.fight == nil {
				break
			}
			room := e.fight.room
			w.aiBattleCommands(e)
			w.aiBattleCommands(helper)
			w.tryResolve(room)
		}
		if helper.fight != nil || helper.floor != 31706 || helper.x != 15 || helper.y != 16 || helper.party != nil || helper.eventNow(31) {
			t.Error("rescuer must reach the exit without inheriting the caller's quest")
		}
		if e.fight != nil || e.x != 15 || e.y != 16 || e.char.HP == 0 {
			t.Errorf("native assisted victory did not open the guardian's exit: map %d (%d,%d) hp=%d", e.floor, e.x, e.y, e.char.HP)
		}
	})
}

func TestResidentHeroWaterStoneUsesNativeGateAndHandIn(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 109
		e := w.placeAIActor(p, 500, 409, 622)
		e.setEventNow(64)
		e.setEventDone(55)
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(game.Items[18554])
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[2478])
		slot := e.pets.free()
		now := w.now()
		w.now = func() time.Time { return now }
		step := func() bool {
			now = now.Add(3 * time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			return w.pursueResidentActivity(e, "hero-water-stone")
		}
		for range 160 {
			if e.pets.Pets[slot] != nil {
				break
			}
			step()
		}
		pet := e.pets.Pets[slot]
		if pet == nil || pet.TempNo != 719 || !e.eventNow(56) || e.eventNow(67) || !e.eventDone(67) {
			t.Errorf("native recruitment stalled: floor=%d (%d,%d) end=%q now=%q goal=%s",
				e.floor, e.x, e.y, e.char.EndEvents, e.char.NowEvents, p.goal)
			return
		}
		pet.Level = 29
		step()
		if e.eventDone(56) || !e.eventNow(56) || e.pets.Pets[slot] != pet ||
			w.exBagEntries(e, 2478) != 1 || w.exBagEntries(e, 18557) != 0 {
			t.Error("underleveled Dio or permit consumed, or stone granted before level 30")
			return
		}
		pet.Level = 30
		for range 160 {
			if e.eventDone(56) && e.floor == 500 {
				break
			}
			step()
		}
		if e.floor != 500 || !e.eventDone(56) || w.exBagEntries(e, 18557) != 1 ||
			w.exBagEntries(e, 18554) != 1 || w.exBagEntries(e, 2478) != 0 || e.pets.Pets[slot] != nil {
			t.Errorf("native hand-in stalled: floor=%d (%d,%d) done=%v stone=%d goal=%s",
				e.floor, e.x, e.y, e.eventDone(56), w.exBagEntries(e, 18557), p.goal)
		}
	})
}

func TestResidentRuriCaveStartsWithOnlyAdultRite(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 200, 228, 988)
		w.RecordAIHistory = true
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 70, 250, 250, 250, 80
		e.char.HP, e.char.MP, e.char.Gold = -1, 100, 5000
		if pet := w.petAt(e, e.pets.Battle); pet != nil {
			pet.Level, pet.VariableAI = 65, 10000
			pet.Str, pet.Tgh, pet.Vital = 15000, 12000, 10000
			pet.HP = w.petMaxHP(pet)
		}
		e.setEventDone(4)
		now := w.now()
		w.now = func() time.Time { return now }
		w.chooseResidentIntent(e)
		if bid := residentSelectedBid(p.resident.intent); bid.Quest != "ruri-cave" || bid.Script == "" || !w.stepResidentSelectedSkill(e) {
			t.Errorf("expected the resident to choose the installed Ruri quest from its native entry: %+v", bid)
			return
		}
		visited := map[int]bool{}
		guardBattles := map[int]bool{}
		for range 3200 {
			visited[e.floor] = true
			if e.eventDone(39) {
				break
			}
			now = now.Add(800 * time.Millisecond)
			if e.fight != nil {
				room := e.fight.room
				if room.npc != nil {
					guardBattles[room.npc.floor] = true
				}
				w.aiBattleCommands(e)
				w.tryResolve(room)
				continue
			}
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			if p.resident.script == nil {
				break
			}
			w.stepResidentScript(e)
		}
		if !e.eventDone(39) || !visited[3413] || !visited[21009] || !guardBattles[21014] || e.floor != 21015 ||
			w.exBagEntries(e, 2701) != 1 || w.exBagEntries(e, 2699) != 0 || w.exBagEntries(e, 2698) != 0 {
			t.Errorf("Ruri stalled: map=%d (%d,%d) done=%v active=%v goal=%q route=%+v floors=%v",
				e.floor, e.x, e.y, e.eventDone(39), e.eventNow(39), p.goal, p.resident.destination, visited)
			for _, line := range p.history {
				t.Log(line.Kind, line.Text)
			}
		}
	})
}

func TestResidentShinkuCaveUsesPreparedFeathersAndNativeQuest(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	for _, spawn := range []activities.Point{{46, 45}, {18, 13}, {32, 28}, {55, 49}} {
		t.Run(fmt.Sprintf("%d-%d", spawn[0], spawn[1]), func(t *testing.T) {
			checkResidentShinkuCave(t, catalog, spawn, false, false)
		})
	}
	t.Run("phoenix moves after entrance", func(t *testing.T) {
		checkResidentShinkuCave(t, catalog, activities.Point{46, 45}, true, false)
	})
	t.Run("buys three feathers before departure", func(t *testing.T) {
		checkResidentShinkuCave(t, catalog, activities.Point{46, 45}, false, true)
	})
}

func checkResidentShinkuCave(t *testing.T, catalog string, spawn activities.Point, relocate, buy bool) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		npc := w.residentActivityNPC(activities.Route{Floor: 20309, Action: "exchange", Mobile: true, NPC: "giiru/event/sink/sink01"})
		if npc == nil {
			t.Error("missing native Phoenix NPC")
			return
		}
		w.exMoveNpc(npc, 20309, spawn[0], spawn[1])
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 5106, 26, 16)
		w.RecordAIHistory = true
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 70, 250, 250, 250, 80
		if relocate {
			// Reaching the relocated Phoenix can require two native
			// corridor battles. Give this route fixture room for both.
			e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 800, 500, 1500, 400
		}
		e.char.HP, e.char.MP, e.char.Gold = -1, 100, 5000
		if pet := w.petAt(e, e.pets.Battle); pet != nil {
			pet.Level, pet.VariableAI = 65, 10000
			pet.Str, pet.Tgh, pet.Vital = 15000, 12000, 10000
			pet.HP = w.petMaxHP(pet)
		}
		e.setEventDone(4)
		now := w.now()
		w.now = func() time.Time { return now }
		plan := slices.IndexFunc(residentActivities, func(plan activities.Plan) bool { return plan.ID == "shinku-cave" })
		if plan < 0 {
			t.Error("missing native Shinku quest")
			return
		}
		if step, ok := w.residentActivityStep(e, residentActivities[plan]); !ok || step.Blocked == "" {
			t.Errorf("the resident should account for both trips before accepting the quest: %+v", step)
			return
		}
		healing := game.Items[24138]
		e.inv[data.EquipSlot(healing.Type)] = w.newItem(healing)
		if buy {
			w.placeOnFloor(e, fishingVillage, 91, 90, 0)
			e.char.Gold = 0
			trip := residentActivities[plan]
			target := w.residentProtectedGold(e) + 500 + 23000
			fare, ready := w.residentQuestTravelQuote(e, trip)
			if ready || fare.goldGap == nil || fare.goldGap.Need != target || fare.cost != 23000 || fare.offer.shop != nil {
				t.Errorf("low cash should quote all three feathers without offering a partial purchase: cost=%d gap=%+v want=%d", fare.cost, fare.goldGap, target)
			}
			if e.char.Gold != 0 || p.resident.earnGoal != nil {
				t.Error("quoting must not spend or start an earning goal")
				return
			}
			// A carried ticket removes its fare, even when the first missing
			// ticket is still unaffordable.
			held := w.residentFeatherOffer(e, e.floor, "feather:30502", maxGold(e.char.Trans))
			slot := data.EquipSlots
			for slot < data.ItemSlots && e.inv[slot] != nil {
				slot++
			}
			if held.shop == nil || slot == data.ItemSlots {
				t.Error("missing Shinku ticket fixture")
				return
			}
			e.inv[slot] = w.newItem(held.good.def)
			if f, ok := w.residentQuestTravelQuote(e, trip); ok || f.goldGap == nil || f.goldGap.Need != target-held.good.price || f.offer.shop != nil {
				t.Errorf("carried ticket not credited: %+v", f)
			}
			e.inv[slot] = nil
			if w.stepResidentQuestTravel(e, trip) || p.resident.earnGoal == nil || p.resident.earnGoal.Target != target || e.char.Gold != 0 {
				t.Error("unfunded departure must save the complete earning goal without spending")
				return
			}
			e.char.Gold = target - 1
			if f, ok := w.residentQuestTravelQuote(e, trip); ok || f.goldGap == nil || f.goldGap.Need != target || f.offer.shop != nil {
				t.Errorf("a partial budget must not allow a purchase: %+v", f)
				return
			}
			e.char.Gold = target
			if f, ok := w.residentQuestTravelQuote(e, trip); !ok || f.goldGap != nil || f.cost != 23000 || f.offer.shop == nil {
				t.Errorf("exact fare should allow departure: %+v", f)
				return
			}

			fare, ok := w.residentQuestTravelQuote(e, residentActivities[plan])
			if !ok || fare.cost != 23000 {
				t.Errorf("expected three native feather prices to total 23000, got %+v", fare)
				return
			}
			for range 350 {
				now = now.Add(800 * time.Millisecond)
				p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				e.stepTokens = 2
				if p.resident.script != nil {
					break
				}
				// Exercise the resident's native procurement after selecting
				// Shinku. Other eligible caves can legitimately rank higher.
				if !w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: residentActivities[plan].ID}) {
					t.Errorf("the resident did not purchase the Shinku trip: goal=%s", p.goal)
					return
				}
			}
			if e.floor != 5106 || e.char.Gold != target-23000 || p.resident.script == nil ||
				p.resident.script.activityID != residentActivities[plan].ID {
				t.Errorf("resident failed to buy and depart for Shinku: floor=%d gold=%d goal=%s", e.floor, e.char.Gold, p.goal)
				return
			}
		} else {
			e.inv[data.EquipSlots] = w.newItem(game.Items[13071])
			e.inv[data.EquipSlots+1] = w.newItem(game.Items[13092])
			// The competing mine quest starts in the same village.
			e.setEventDone(27)
			w.chooseResidentIntent(e)
			if bid := residentSelectedBid(p.resident.intent); bid.Quest != "shinku-cave" || bid.Script == "" || !w.stepResidentSelectedSkill(e) {
				t.Errorf("expected the prepared resident to choose the native Shinku quest: %+v", bid)
				return
			}
		}
		visited, guards := map[int]bool{}, map[int]bool{}
		var cameViaFork, correctPeak bool
		previous := e.floor
		for range 4300 {
			if previous == 20303 && e.floor == 20305 && e.x == 33 && e.y == 4 {
				cameViaFork = true
			}
			if previous == 20305 && e.floor == 20309 && e.x == 24 && e.y == 38 {
				correctPeak = true
			}
			previous = e.floor
			if relocate && e.floor == 20309 {
				w.exMoveNpc(npc, 20309, 55, 49)
				relocate = false
			}
			visited[e.floor] = true
			if e.eventDone(40) || p.resident.script == nil {
				break
			}
			now = now.Add(800 * time.Millisecond)
			if e.fight != nil {
				room := e.fight.room
				if room.npc != nil {
					guards[room.npc.floor] = true
				}
				w.aiBattleCommands(e)
				w.tryResolve(room)
				continue
			}
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			if !w.prepareAIResident(e) {
				w.stepResidentScript(e)
			}
		}
		if spawn == (activities.Point{32, 28}) && (!cameViaFork || !correctPeak || visited[20304]) {
			t.Errorf("wrong Phoenix entrance: fork=%t peak=%t floors=%v", cameViaFork, correctPeak, visited)
		}
		if !e.eventDone(40) || !visited[20309] || !guards[30007] || !guards[30016] || w.exBagEntries(e, 2707) != 1 ||
			w.exBagEntries(e, 2706) != 0 || w.hasItem(e, 13071) || w.hasItem(e, 13092) {
			t.Errorf("Shinku stalled: map=%d (%d,%d) done=%v active=%v goal=%q route=%+v floors=%v guards=%v",
				e.floor, e.x, e.y, e.eventDone(40), e.eventNow(40), p.goal, p.resident.destination, visited, guards)
			for _, line := range p.history {
				t.Log(line.Kind, line.Text)
			}
		}
	})
}

func TestResidentGenouCaveRescuesMuhasaAndReturnsTheHarp(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	t.Run("resume after Will", func(t *testing.T) { checkResidentGenouCave(t, catalog, true) })
	t.Run("start in fishing village", func(t *testing.T) { checkResidentGenouCave(t, catalog, false) })
}

func checkResidentGenouCave(t *testing.T, catalog string, resume bool) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 343, 356)
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 75, 320, 280, 260, 110
		e.char.HP, e.char.MP = -1, 100
		healing := game.Items[24138]
		e.inv[data.EquipSlot(healing.Type)] = w.newItem(healing)
		if pet := w.petAt(e, e.pets.Battle); pet != nil {
			pet.Level, pet.VariableAI = 70, 10000
			pet.Str, pet.Tgh, pet.Vital = 13000, 12500, 12000
			pet.HP = w.petMaxHP(pet)
		}
		e.setEventDone(4)
		now := w.now()
		w.now = func() time.Time { return now }
		if resume {
			e.setEventNow(41)
			w.chooseResidentIntent(e)
			if bid := residentSelectedBid(p.resident.intent); bid.Quest != "genou-cave" || !w.stepResidentSelectedSkill(e) {
				t.Errorf("expected the resident to resume the native Genou quest: %+v", bid)
				return
			}
		} else {
			p.resident.disposition.Style = "做任务"
			w.placeOnFloor(e, fishingVillage, 91, 90, 0)
			e.char.Gold = 30000
			for range 450 {
				now = now.Add(800 * time.Millisecond)
				p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				e.stepTokens = 2
				if p.resident.script != nil {
					break
				}
				if !w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: "genou-cave"}) {
					t.Errorf("the resident did not purchase the Genou trip: goal=%s", p.goal)
					return
				}
			}
			if p.resident.script == nil || w.residentQuestFeatherCount(e, "feather:1400") != 1 || e.char.Gold != 15000 {
				t.Errorf("expected to leave on the first of two paid trips, floor %d, gold %d, goal %q", e.floor, e.char.Gold, p.goal)
				return
			}
		}

		visited, guards := map[int]bool{}, map[int]bool{}
		for range 6500 {
			visited[e.floor] = true
			if e.eventDone(42) || p.resident.script == nil {
				break
			}
			now = now.Add(800 * time.Millisecond)
			if e.fight != nil {
				room := e.fight.room
				if room.npc != nil {
					guards[room.npc.floor] = true
				}
				w.aiBattleCommands(e)
				w.tryResolve(room)
				continue
			}
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if !w.prepareAIResident(e) {
				w.stepResidentScript(e)
			}
		}
		if !e.eventDone(41) || !e.eventDone(42) || !visited[11101] || !visited[11201] || !guards[100] ||
			!guards[11107] || !guards[11214] || w.exBagEntries(e, 2736) != 0 || w.exBagEntries(e, 2735) != 1 ||
			!resume && (!visited[fishingVillage] || w.residentQuestFeatherCount(e, "feather:1400") != 0) {
			t.Errorf("Genou stalled: map=%d (%d,%d) events=%q active=%q goal=%q route=%+v floors=%v guards=%v",
				e.floor, e.x, e.y, e.char.EndEvents, e.char.NowEvents, p.goal, p.resident.destination, visited, guards)
			pet := w.petAt(e, e.pets.Battle)
			t.Logf("data HP=%d MP=%d Gold=%d returning=%v battleSlot=%d pet=%+v current village=%d", e.char.HP, e.char.MP, e.char.Gold, p.resident.returning, e.pets.Battle, pet, p.resident.circuit.villageFloor)
			for _, line := range p.history {
				t.Log(line.Kind, line.Text)
			}
		}
	})
}

func TestResidentHeroWindStoneAcceptsAndRecruitsKamei(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 5535, 5, 7)
		e.char.Level = 80
		w.addItem(e.inv, w.newItem(game.Items[2414]))
		e.setEventNow(64)
		e.setEventDone(55)
		w.addItem(e.inv, w.newItem(game.Items[18555]))
		slot := e.pets.free()
		if slot < 0 {
			t.Error("missing free slot for the quest pet")
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 1
		for range 1600 {
			now = now.Add(3 * time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			if w.atActivityPractice(e, 65) {
				w.Rules.EncounterRate = 1
			} else {
				w.Rules.EncounterRate = 0.000001
			}
			w.pursueResidentActivity(e, "hero-wind-stone")
			if e.fight != nil {
				break
			}
		}
		pet := e.pets.Pets[slot]
		if pet == nil || pet.EnemyID != 1482 || !e.eventDone(68) || !e.eventNow(57) || !w.atActivityPractice(e, 65) || e.fight == nil {
			t.Errorf("resident stalled at %d (%d,%d), events %q/%q, goal %q", e.floor, e.x, e.y, e.char.NowEvents, e.char.EndEvents, p.goal)
		}
	})
}

func TestResidentHeroWaterStoneStartsAtTheNativeFourStoneRequest(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 500, 207, 309)
		e.char.Level = 80
		e.setEventDone(63)
		now := w.now()
		w.now = func() time.Time { return now }
		step := func() {
			now = now.Add(3 * time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "hero-water-stone")
		}
		for range 500 {
			if e.eventNow(64) {
				break
			}
			step()
		}
		if !e.eventDone(63) || !e.eventNow(64) {
			t.Errorf("resident did not use the shared native Mary Marina request: floor=%d (%d,%d) done=%v now=%v goal=%s",
				e.floor, e.x, e.y, e.eventDone(63), e.eventNow(64), p.goal)
			return
		}
		step()
		if !strings.HasPrefix(p.goal, "涛之圣石 · 向泰坦队员接回收遗失公文委托") {
			t.Errorf("after accepting Event 64, resident should continue the same Titan activity, goal=%s", p.goal)
		}
	})
}

func TestResidentHeroWaterStoneRecruitsRuuAtTheNativeCaptain(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 5532, 29, 8)
		e.char.Level = 80
		e.setEventNow(64)
		e.setEventNow(66)
		e.setEventDone(65)
		plan, ok := playerAssistPlan("quest:hero-water-stone")
		if !ok {
			t.Error("missing the shared water stone activity")
			return
		}
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Blocked != "" || step.Target.NPC != "poru/mary04" {
			t.Errorf("expected to resume at the native Ruu recruitment dialogue, got %+v", step)
			return
		}
		w.executeResidentActivity(e, plan, step)
		if !e.eventDone(66) || !e.eventNow(55) || activityPracticePetLevel(e, 1483) == 0 {
			t.Errorf("resident did not receive the native Ruu or resume training: active=%q complete=%q", e.char.NowEvents, e.char.EndEvents)
		}
	})
}

func TestFixedShinkuMakesRoomForPhoenixFeather(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableFixedResidentLevelingCampaign()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, 20307, 37, 87)
		e.setEventNow(40)
		e.setEventDone(4)
		e.char.Level = 103
		for _, meat := range []int{1235, 1238} {
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				e.inv[i] = w.newItem(game.Items[meat])
				e.inv[i].QuestReward = true
			}
			e.inv[data.ItemSlots-1].QuestReward = false
			w.pursueResidentActivity(e, "shinku-cave")
			if w.freeBagSlots(e) != 1 || e.inv[data.ItemSlots-1] != nil {
				t.Errorf("meat %d: expected one free slot from the unprotected item", meat)
			}
		}
	})
}

func TestFixedResidentRuriAfterPaidArrival(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, 3400, 63, 48)
		e.char.Level, e.char.Trans, e.char.Gold = 103, 2, 99600
		e.setEventDone(4)
		e.setEventDone(40)
		now := w.now()
		w.now = func() time.Time { return now }
		for range 600 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			if e.eventNow(39) {
				break
			}
			if p.resident.script != nil {
				w.stepResidentScript(e)
			} else {
				w.stepAIResident(e)
			}
		}
		if !e.eventNow(39) || e.char.Gold != 99600 {
			t.Errorf("Ruri acceptance after landing: floor=%d pos=(%d,%d) gold=%d goal=%s", e.floor, e.x, e.y, e.char.Gold, p.goal)
		}
	})
}

func TestFixedResidentAzureAfterAccept(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	for _, start := range []struct{ floor, x, y int }{{3400, 63, 71}, {31301, 6, 64}} {
		t.Run(fmt.Sprint(start.floor), func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.EnableFixedResidentLevelingCampaign()
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				w.Rules.EncounterRate = 0
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.key = "ai-player:v1:1:reef"
				e := w.placeAIActor(p, start.floor, start.x, start.y)
				e.char.Level, e.char.Trans, e.char.Gold = 103, 2, 99600
				e.setEventDone(4)
				e.setEventDone(40)
				e.setEventDone(39)
				e.setEventNow(46)
				if start.floor == 3400 {
					e.inv[data.EquipSlots] = w.newItem(game.Items[13045])
				}
				now := w.now()
				w.now = func() time.Time { return now }
				for range 600 {
					now = now.Add(time.Second)
					e.stepTokens = 2
					if w.hasItem(e, 2768) {
						break
					}
					if p.resident.script != nil {
						w.stepResidentScript(e)
					} else {
						w.stepAIResident(e)
					}
				}
				if !w.hasItem(e, 2768) || e.char.Gold != 99600 {
					t.Errorf("Azure water after acceptance: floor=%d pos=(%d,%d) gold=%d goal=%s", e.floor, e.x, e.y, e.char.Gold, p.goal)
				}
			})
		})
	}
}

func TestResidentRiteClearsFourAlgaeSlots(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableFixedResidentLevelingCampaign()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, adultRiteHall, 13, 7)
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = nil
			if i < data.ItemSlots-11 {
				e.inv[i] = w.newItem(game.Items[2418])
				e.inv[i].QuestReward = true
			}
		}
		for i, id := range []int{1575, 1575, 1575, 1579} {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[id])
		}
		for range 4 {
			if !w.makeAdultRiteBagSpace(e, activities.Step{}) {
				t.Error("failed to prepare rite inventory")
				return
			}
		}
		if free := w.freeBagSlots(e); free != adultRiteBagSlots {
			t.Errorf("got %d free slots after clearing four algae", free)
		}
	})
}

func TestResidentActivityChangesApproachToSameExit(t *testing.T) {
	w := &World{}
	e := &entity{floor: 300, x: 410, y: 190, aiActor: &aiActorProfile{resident: &aiResident{}}}
	step := activities.Step{Task: "五兄弟", Target: activities.Route{
		Floor: 300, At: activities.Point{343, 191}, To: 31701,
		Checkpoints: []activities.Point{{516, 149}, {473, 125}, {438, 179}, {419, 193}},
	}}
	if got := w.residentActivityWaypoint(e, step); got.x != 419 {
		t.Fatalf("east gate approach: %+v", got)
	}
	// An equal-length replacement must also reset an in-range index.
	step.Target.Checkpoints = []activities.Point{{411, 203}, {381, 187}, {356, 178}, {347, 187}}
	if got := w.residentActivityWaypoint(e, step); got.x != 411 {
		t.Fatalf("reused another approach: %+v", got)
	}
	e.x, e.y = 348, 187
	e.aiActor.resident.activityWaypoint = 3
	step.Target.Checkpoints = []activities.Point{{347, 187}}
	if got := w.residentActivityWaypoint(e, step); got.exitFloor != 31701 {
		t.Fatalf("shortened approach: %+v", got)
	}
}
