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
	}{
		{"Fishing outskirts", fishingOutskirts, 114, 662},
		{"Fishing village", fishingVillage, 101, 81},
		{"Fishing elder house", fishingElderHouse, 20, 16},
		{"Samugir village", samugirCircuit.villageFloor, 63, 116},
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
				for range 4800 {
					if r.script == nil {
						break
					}
					now = now.Add(200 * time.Millisecond)
					p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					e.stepTokens = 2
					w.stepResidentScript(e)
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
		r.activityFloor, r.activityTask = fishingOutskirts, "找仪式审判官接成人礼"
		r.activityRouteAt, r.activityWaypoint = [2]int{470, 631}, 5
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

func TestResidentUsesAdultRiteExitWhenCannotRecall(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, adultRiteHall, 4, 6)
		e.char.Level, e.char.HP = 43, -1
		e.setEventDone(4)
		blockedItem := -1
		for id, def := range game.Items {
			if def.DropAtLogout && (blockedItem < 0 || id < blockedItem) {
				blockedItem = id
			}
		}
		if blockedItem < 0 || w.addItem(e.inv, w.newItem(game.Items[blockedItem])) < 0 || w.returnHome(e) {
			t.Fatal("fixture must hold an item that blocks recalling")
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for range 20 {
			now = now.Add(2 * time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepAIResident(e)
			if e.floor != adultRiteHall {
				break
			}
		}
		if e.floor != 10202 || !e.eventDone(4) || !w.hasItem(e, blockedItem) {
			t.Fatal("resident should use the native exit and retain the completed task and its carried item")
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
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "five-brothers")
		}
		if !e.eventDone(31) || e.floor != 300 || w.exBagEntries(e, 2525) != 1 || e.pets.freeCount() != freeBefore-1 {
			t.Errorf("five brothers flow stalled: floor=%d (%d,%d) done=%v crystal=%d reward=%d free pets=%d (before %d) target=%+v goal=%s",
				e.floor, e.x, e.y, e.eventDone(31), w.exBagEntries(e, 2517), w.exBagEntries(e, 2525), e.pets.freeCount(), freeBefore, p.resident.destination, p.goal)
			return
		}
		slot := w.residentBabyForPractice(e)
		if slot < 0 || e.pets.Pets[slot].EnemyID != 481 || e.pets.Pets[slot].GetLevel != 0 {
			t.Error("the native quest reward was not eligible for safe pet practice")
		}
	})
}

func TestResidentResumesFiveBrothersFromVillageWithCrystal(t *testing.T) {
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
		e := w.placeAIActor(p, fishingVillage, 91, 90)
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
		if fare, ok := w.residentQuestTravelQuote(e, plan); !ok || fare.cost != 7500 {
			t.Fatalf("expected the ordinary route to quote 7500 stones: %+v", fare)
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
		if fare, ok := w.residentQuestTravelQuote(e, plan); !ok || fare.cost != 7500 {
			t.Fatalf("the active trial with its crystal should quote the same native fare: %+v", fare)
		}
		now := w.now()
		w.now = func() time.Time { return now }
		freeBefore := e.pets.freeCount()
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
		}
		if !e.eventDone(31) || e.char.Gold != 7500 || w.hasItem(e, 2517) || e.pets.freeCount() != freeBefore-1 {
			t.Fatalf("expected native travel, guardian and exchange: floor=%d gold=%d goal=%s",
				e.floor, e.char.Gold, p.goal)
		}
	})
}

func TestResidentFiveBrothersPaysForNativeDeparture(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, db, _ := setup(t)
	var learned learnedAssistRoute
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
		if !wild || !guardian || !e.eventDone(31) || e.floor != 300 || e.char.Gold != 7500 || !visited[5000] || !visited[30108] ||
			w.exBagEntries(e, 2525) != 1 || e.pets.freeCount() != freeBefore-1 {
			t.Errorf("paid route stalled: map %d at (%d,%d), goal %s, gold %d, visited %v, wild %v, guardian %v, done %v",
				e.floor, e.x, e.y, p.goal, e.char.Gold, visited, wild, guardian, e.eventDone(31))
			for _, line := range p.history {
				t.Log(line.Kind, line.Text)
			}
		}
		for _, route := range w.learnedJourneys {
			if len(route.Workflow) != 0 && route.Workflow[0].Action.Plan == "five-brothers" &&
				len(route.Approach) != 0 && route.Approach[0].start().Floor == fishingVillage {
				learned = route
				break
			}
		}
		if learned.ID == "" {
			t.Error("the resident did not publish the whole route from the fishing village")
			for _, route := range w.learnedJourneys {
				t.Logf("%s (%d actions, %d moves)", route.Title, len(route.Workflow), route.walkSteps())
			}
		}
	})
	if !t.Failed() {
		checkPlayerLearnedFiveBrothers(t, w, db, learned)
	}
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
		if !noPartyFloor(e.floor) || noHelpFloor(e.floor) || !e.fight.room.help {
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
		if e.eventDone(56) || e.pets.Pets[slot] != pet || !w.hasItem(e, 2478) {
			t.Error("resident consumed a pet or permit during the underleveled stage")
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

func TestResidentRuriCaveStartsWithOnlyAdultRite(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, db, _ := setup(t)
	start := assistRoutePoint{200, 228, 988}
	var learned learnedAssistRoute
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
		e := w.placeAIActor(p, start.Floor, start.X, start.Y)
		w.RecordAIHistory = true
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
		e.char.HP, e.char.MP, e.char.Gold = -1, 100, 5000
		// Use a ready solo fighter for the route verification.
		e.pets.Pets = [PetSlots]*Pet{}
		e.pets.Battle, e.pets.Ride = -1, -1
		e.setEventDone(4)
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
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
		for _, route := range w.learnedJourneys {
			if len(route.Workflow) == 6 && route.Workflow[0].Action.Phase == "accept" && route.Workflow[0].Action.Plan == "ruri-cave" {
				learned = route
			}
		}
		if learned.ID == "" || learned.Workflow[1].MobileContact == nil ||
			learned.Workflow[2].GateArrival == nil || *learned.Workflow[2].GateArrival != (assistRoutePoint{21003, 34, 7}) ||
			learned.Workflow[3].GuardArrival == nil || learned.Workflow[4].GuardArrival == nil {
			t.Error("the resident did not publish a full native Ruri workflow with the mobile NPC, gate and two guards")
			for _, route := range w.learnedJourneys {
				t.Logf("%s: %v (%d moves, %d legs)", route.Title, route.Activity, route.walkSteps(), len(route.Workflow))
			}
		}
		w.removeAIActor(p)
	})
	if t.Failed() {
		return
	}
	t.Logf("resident published the Ruri workflow with %d native actions and %d observed moves", len(learned.Workflow), learned.walkSteps())
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("the complete route was not saved")
	}
	w.Do(func() {
		w.learnedJourneys = nil
		w.LoadAssistJourneys(1)
		if w.learnedJourneys[learned.ID].ID == "" {
			t.Error("the complete route did not survive reloading")
		}
	})
	c := newChar(t, db, "learned-ruri-full", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
		e.char.HP, e.char.MP = -1, 100
		e.setEventDone(4)
		gate := learned.Workflow[2]
		plan, _ := playerAssistPlan(playerQuestPrefix + gate.Action.Plan)
		stage, ok := gate.Action.reviewedGateStage(plan)
		if !ok {
			t.Error("the learned gate is absent from the native task")
		} else if _, reason := w.learnedGateForPlayer(e, stage.Target, *gate.GateArrival); reason != "当前不满足原生免费通行条件" {
			t.Errorf("the gate allowed a character without native Ruri eligibility: %q", reason)
		}
	})
	w.AssistCatalog(id)
	menu, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(menu.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == learned.ID && entry.Native && entry.Reason == ""
	}) {
		t.Fatal("the player with only adult rite completed could not select the learned route")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		guards := map[int]bool{}
		gate := false
		for range learned.walkSteps() + 450 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			if fight := e.fight; fight != nil {
				if fight.room.npc != nil {
					guards[fight.room.npc.floor] = true
				}
				for _, foe := range fight.b.F[battle.SideOffset:] {
					if foe.Alive() {
						fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
						break
					}
				}
				w.tryResolve(fight.room)
				continue
			}
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
			gate = gate || (assistRoutePoint{e.floor, e.x, e.y}) == (assistRoutePoint{21003, 34, 7})
		}
		if e.assistTask != nil || !gate || !guards[21009] || !guards[21014] || !e.eventDone(39) ||
			w.exBagEntries(e, 2701) != 1 || w.exBagEntries(e, 2698) != 0 || w.exBagEntries(e, 2699) != 0 {
			detail := ""
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("learned Ruri replay stopped at %d (%d,%d), gate=%v guards=%v, task=%q", e.floor, e.x, e.y, gate, guards, detail)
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
			// The alternate approach can meet the native corridor guard twice.
			// Keep both battles real while exercising the route to the moved NPC.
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
			e.char.Gold = 20000
			if fare, ok := w.residentQuestTravelQuote(e, residentActivities[plan]); ok {
				t.Errorf("a partial budget must not allow a purchase: %+v", fare)
				return
			}
			e.char.Gold = 40000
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
				w.chooseResidentIntent(e)
				if !w.stepResidentSelectedSkill(e) {
					break
				}
			}
			if e.floor != 5106 || e.char.Gold != 17000 || p.resident.script == nil {
				t.Errorf("resident failed to buy and depart for Shinku: floor=%d gold=%d goal=%s next=%s", e.floor, e.char.Gold, p.goal, p.resident.intent.Goal)
				if ranking := p.resident.intent.Ranking; ranking != nil {
					for _, bid := range ranking {
						if bid.Goal != "" {
							t.Logf("%+v", bid)
						}
					}
				}
				return
			}
		} else {
			e.inv[data.EquipSlots] = w.newItem(game.Items[13071])
			e.inv[data.EquipSlots+1] = w.newItem(game.Items[13092])
			w.chooseResidentIntent(e)
			if bid := residentSelectedBid(p.resident.intent); bid.Quest != "shinku-cave" || bid.Script == "" || !w.stepResidentSelectedSkill(e) {
				t.Errorf("expected the prepared resident to choose the native Shinku quest: %+v", bid)
				return
			}
		}
		visited, guards := map[int]bool{}, map[int]bool{}
		for range 4300 {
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
	w, db, game := setup(t)
	var learned learnedAssistRoute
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
		defer w.removeAIActor(p)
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
		if !resume {
			for _, route := range w.learnedJourneys {
				if len(route.Approach) > 0 && route.Approach[0].start().Floor == fishingVillage && len(route.Workflow) > 0 &&
					route.Workflow[0].Action.Plan == "genou-cave" {
					learned = route
					t.Logf("resident published %d native actions and %d steps from the fishing village", len(route.Workflow), route.walkSteps())
					return
				}
			}
			t.Error("the resident did not publish the entire Genou quest departure")
			for _, route := range w.learnedJourneys {
				t.Logf("%s (%d actions, %d moves)", route.Title, len(route.Workflow), route.walkSteps())
			}
		}
	})
	if t.Failed() || resume {
		return
	}
	var feathers []int
	record, keyword := false, false
	for _, travel := range learned.Approach {
		if travel.Feather != 0 {
			feathers = append(feathers, travel.Feather)
		}
	}
	for _, leg := range learned.Workflow {
		for _, travel := range leg.Travel {
			if travel.Feather != 0 {
				feathers = append(feathers, travel.Feather)
			}
			record = record || travel.Entrance.Action == "record"
			keyword = keyword || travel.Entrance.Keyword != ""
		}
	}
	if len(feathers) != 2 || !record || !keyword {
		t.Fatalf("expected two witnessed feathers, a native recall and a keyword gate: feathers=%v record=%v keyword=%v", feathers, record, keyword)
	}
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("the full Genou route was not saved")
	}
	// Replay in a fresh world so the resident's guard victories do not
	// suppress the original encounters while the player follows the route.
	book, err := db.GetKV(t.Context(), learnedJourneyKey(1))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ = setup(t)
	if err := db.PutKV(t.Context(), learnedJourneyKey(1), book); err != nil {
		t.Fatal(err)
	}
	c := newChar(t, db, "learned-genou", fishingVillage, 91, 90)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		w.LoadAssistJourneys(1)
		if w.learnedJourneys[learned.ID].ID == "" {
			t.Errorf("the Genou route did not survive reloading (saved=%t, valid=%t)", strings.Contains(book, learned.ID), w.validLearnedWorkflow(learned.Workflow))
		}
		e := w.players[id]
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
		e.char.HP, e.char.MP, e.char.Hometown, e.char.Elder = -1, 100, 1, -1
		e.setEventDone(4)
		for _, feather := range feathers {
			w.addItem(e.inv, w.newItem(game.Items[feather]))
		}
	})
	if t.Failed() {
		return
	}
	w.AssistCatalog(id)
	menu, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(menu.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == learned.ID && entry.Native && entry.Reason == "" && strings.HasPrefix(entry.Ticket, "2 枚")
	}) {
		t.Fatal("the catalogue did not disclose both required feathers")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.floor != fishingVillage || e.assistTask == nil || e.assistTask.state != "paused" ||
			w.residentQuestFeatherCount(e, "feather:1400") != 2 {
			t.Error("unconfirmed departure did not preserve both feathers")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		guards := map[int]int{}
		var previous *battleRoom
		recalled := false
		for range learned.walkSteps() + 1000 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			if fight := e.fight; fight != nil {
				if fight.room != previous && fight.room.npc != nil {
					guards[fight.room.npc.floor]++
					previous = fight.room
				}
				for _, foe := range fight.b.F[battle.SideOffset:] {
					if foe.Alive() {
						fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
						break
					}
				}
				w.tryResolve(fight.room)
				continue
			}
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
			recalled = recalled || (assistRoutePoint{e.floor, e.x, e.y}) == (assistRoutePoint{2006, 20, 16})
		}
		if e.assistTask != nil || !recalled || guards[100] != 1 || guards[11107] != 1 || guards[11214] != 2 ||
			!e.eventDone(41) || !e.eventDone(42) || w.exBagEntries(e, 2735) != 1 || w.hasItem(e, 2736) ||
			w.hasItem(e, feathers[0]) || w.hasItem(e, feathers[1]) {
			detail := ""
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("Genou playback stopped at %d (%d,%d), returned=%v guards=%v active=%q done=%q: %s",
				e.floor, e.x, e.y, recalled, guards, e.char.NowEvents, e.char.EndEvents, detail)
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
			if !w.atActivityPractice(e, 65) {
				e.noenemy = 1
			} else {
				e.noenemy = 0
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
