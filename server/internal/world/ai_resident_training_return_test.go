package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentTrainsAcrossSeaAndReturnsWithWisdomCrystal(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		home, exit := r.circuit.villageFloor, r.circuit.leaveVillage[r.doorOffset]
		e := w.placeAIActor(p, home, exit.x-2, exit.y)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 53, -1, 12000, 100
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 150, 120, 100
		e.setEventDone(4)
		e.setEventDone(28)
		e.setEventNow(31)
		clear(e.inv[:])
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		pet := e.pets.Pets[0]
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex = 45, 15000, 11000, 10000, 10500
		pet.HP = w.petMaxHP(pet)
		e.pets.Battle, e.pets.Ride = 0, -1
		e.noenemy = 1 // Only suppress incidental fights on the road, never the bridge NPC.
		r.training.gateLayover, r.resupplied = true, true
		now := w.now()
		w.now = func() time.Time { return now }

		landing, ok := game.WarpAt(home, exit.x, exit.y)
		if !ok || landing.ToFloor != fishingOutskirts {
			t.Error("the resident's real village gate is missing")
			return
		}
		probe := *e
		probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
		// The resident already measured weak local alternatives. Preserve the
		// actual route, data and combat while starting with these observations.
		r.training.known = map[int]residentTrainingSample{}
		for _, area := range game.Battle.Areas {
			if area.Floor >= 10001 && area.Floor <= 10006 || area.Floor == 31401 {
				r.training.known[area.Index] = residentTrainingSample{
					Level: e.char.Level, Avoid: true, Until: now.Add(2 * time.Hour),
				}
			}
		}
		for _, candidate := range residentTrainingDestinations {
			if candidate.script != nil && candidate.script.Approach != "giiru-sea" {
				r.training.known[candidate.script.Destination.Encounter] = residentTrainingSample{
					Level: e.char.Level, Avoid: true, Until: now.Add(2 * time.Hour),
				}
			}
		}
		if route, ok := w.residentNativeTrainingDestination(&probe); ok {
			t.Errorf("must quote a usable return feather before admitting the resident to the sea route: %s", route.script.ID)
			return
		}
		if walking := w.residentWalkingTrainingRoute(&probe, false, false); walking != nil {
			t.Errorf("an existing walking route would take priority over purchasing a feather: %s", walking.name)
			return
		}
		e.inv[data.EquipSlots+1] = &Item{ID: 2609}
		if w.stepResidentBuyTrainingReturn(e, &probe) || w.residentSeaReturnReady(e) {
			t.Error("must not buy a feather that would remove a protected item")
		}
		e.inv[data.EquipSlots+1] = nil

		beforeGold := e.char.Gold
		for range 300 {
			now = now.Add(2 * time.Second)
			// The purchase runs in the shared resupply script, stepped
			// before the resident's plan.
			if !w.stepResidentSharedAssist(e) && !w.stepResidentGateLayover(e) {
				break
			}
		}
		returnSlot := w.residentFixedReturnFeather(e)
		if r.training.gateLayover || returnSlot < 0 || e.char.Gold >= beforeGold || !w.residentSeaReturnReady(e) {
			t.Errorf("did not buy one usable native return feather: map=%d position=(%d,%d) goal=%q gold=%d slot=%d layover=%t",
				e.floor, e.x, e.y, p.goal, e.char.Gold, returnSlot, r.training.gateLayover)
			return
		}
		for range 240 {
			if e.floor != home {
				break
			}
			now = now.Add(2 * time.Second)
			w.walkAIResident(e, exit)
		}
		if e.floor != fishingOutskirts {
			t.Error("failed to leave through the public village gate")
			return
		}

		visited := map[int]bool{}
		for range 1800 {
			now = now.Add(2 * time.Second)
			visited[e.floor] = true
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
				continue
			}
			if e.floor == 300 && p.goal == "train" {
				break
			}
			if !w.travelAIResident(e) || r.returning {
				t.Errorf("resident stopped on its sea journey: map=%d (%d,%d), goal=%q, stages=%v", e.floor, e.x, e.y, p.goal, visited)
				return
			}
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if e.floor != 300 || area == nil || area.Index != 478 || p.goal != "train" ||
			!visited[31401] || !visited[40] || !visited[31301] || !visited[5000] {
			t.Errorf("resident did not reach the native Danna encounter: floor=%d goal=%q stages=%v", e.floor, p.goal, visited)
			return
		}
		beforeLevel, beforeXP := e.char.Level, e.char.Exp
		e.noenemy = 0
		rounds := 0
		for range 400 {
			now = now.Add(2 * time.Second)
			if e.fight != nil {
				rounds++
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
			} else if e.char.Level > beforeLevel || e.char.Exp > beforeXP {
				break
			} else {
				w.travelAIResident(e)
			}
		}
		if e.fight != nil || e.char.Level == beforeLevel && e.char.Exp <= beforeXP {
			t.Errorf("resident did not gain native encounter experience: Lv.%d, XP=%d→%d, rounds=%d map=%d (%d,%d) HP=%d goal=%q returning=%t history=%v",
				e.char.Level, beforeXP, e.char.Exp, rounds, e.floor, e.x, e.y, e.char.HP, p.goal, r.returning, p.history[max(0, len(p.history)-5):])
			return
		}

		if w.returnHome(e) {
			t.Error("return to record point must still reject the quest crystal")
			return
		}
		r.returning, r.nextTravel = true, time.Time{}
		if !w.travelAIResident(e) || e.floor != home || e.inv[returnSlot] != nil ||
			e.inv[data.EquipSlots] != crystal || !e.eventNow(31) || !e.eventDone(28) || e.eventDone(31) {
			t.Errorf("native feather return did not preserve the live quest: floor=%d goal=%q", e.floor, p.goal)
		}
	})
	if w.Panics() != 0 {
		t.Error("the original travel flow caused a world panic")
	}
}

func TestWoundedResidentUsesFordeClinicExitWithAnswerPaper(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 31301, 22, 21)
		e.char.Level, e.char.Gold, e.noenemy = 57, 10000, 1
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp * 78 / 100
		paper := w.newItem(game.Items[2507])
		e.inv[data.EquipSlots] = paper
		e.setEventNow(28)
		profile.resident.intent.Goal = "train"

		door := [2]int{10, 10}
		original := game.Warps[31301][door]
		delete(game.Warps[31301], door)
		if w.stepResidentChinuiTrainingTransfer(e) {
			t.Error("wounded resident may only take the original exit")
		}
		game.Warps[31301][door] = original
		e.stepTokens = 2
		if !w.stepResidentChinuiTrainingTransfer(e) || !profile.resident.returning || e.floor != 31301 {
			t.Error("wounded resident should start walking toward the public exit")
			return
		}
		for range residentTrainingGateReturnSteps {
			if e.floor == 5000 {
				break
			}
			e.stepTokens = 2
			w.stepResidentSeaQuestClinic(e)
		}
		if e.floor != 5000 || e.inv[data.EquipSlots] != paper || !e.eventNow(28) {
			t.Errorf("expected native arrival in Forde with the active task and its paper, floor %d", e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Error("corridor retreat panicked")
	}
}

func TestResidentContinuesWalkingToDannaAfterTrainingWait(t *testing.T) {
	w, db, game := setup(t)
	var approach learnedAssistRoute
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 300, 491, 161)
		e.char.Level, e.char.HP = 62, -1
		e.setEventNow(31)
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		if pet := w.petAt(e, e.pets.Battle); pet != nil {
			pet.HP = w.petMaxHP(pet)
		}
		e.noenemy = 1
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		e.stepTokens = 2
		w.returnResidentForTraining(e)
		if !profile.resident.returning || e.floor != 300 {
			t.Error("an authorized first step should commit to the rest of the public approach")
			return
		}
		visited := false
		for range 110 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIActors(now, true, true, false)
			visited = visited || e.floor == dannaVillageFloor
			if visited && e.floor == 300 && !profile.resident.returning {
				break
			}
		}
		if !visited || e.floor != 300 || profile.resident.returning || !e.eventNow(31) || !w.hasItem(e, crystal.ID) {
			t.Errorf("expected native arrival and departure with protected quest: visited=%t floor=%d returning=%t", visited, e.floor, profile.resident.returning)
			return
		}
		for _, route := range w.learnedJourneys {
			if route.Source == dannaApproachAssistSource {
				approach = route
				break
			}
		}
		if profile.resident.training.dannaPass == nil {
			t.Error("native re-entry should be recorded only after the public departure")
			return
		}
		now = now.Add(5 * time.Minute)
		e.stepTokens = 2
		w.returnResidentForTraining(e)
		if profile.resident.returning {
			t.Error("no progress or build improvement should not send the resident around the same village again")
		}
		e.char.Exp++
		now = now.Add(5 * time.Minute)
		e.stepTokens = 2
		w.returnResidentForTraining(e)
		if !profile.resident.returning {
			t.Error("new actual experience allows the route decision to be revisited")
		}
	})

	if approach.ID == "" {
		t.Fatal("the witnessed public crossing was not added to the shared assistant")
	}
	start := approach.Trace[0].From
	last := approach.Trace[len(approach.Trace)-1]
	if start.Floor != 300 || last.To.Floor != dannaVillageFloor {
		t.Fatalf("the shared trace must stop at the village landing: %v to %v", start, last.To)
	}
	c := newChar(t, db, "danna-shared-route", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	door := [2]int{last.Through.X, last.Through.Y}
	warp := game.Warps[last.Through.Floor][door]
	w.Do(func() {
		player := w.players[id]
		player.inv[data.EquipSlots] = w.newItem(game.Items[2517])
		player.setEventNow(31)
		player.noenemy = 1
		delete(game.Warps[last.Through.Floor], door)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: approach.ID, Action: "start"})
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok || status.State != "stopped" ||
		status.Detail != "暂时无法通过达那村门" {
		t.Fatal("the assistant accepted the approach after the public door was removed")
	}
	w.Do(func() { game.Warps[last.Through.Floor][door] = warp })

	w.AssistCatalog(id)
	if catalog, ok := find[*proto.AssistCatalog](client.take()); !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == approach.ID && entry.Native && entry.Reason == "" && entry.Purpose == "沿已验证的公共村门步行到达那村"
	}) {
		t.Fatal("the player cannot discover the same arrival route in the assistant")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: approach.ID, Action: "start"})
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		player := w.players[id]
		for range len(approach.Trace) + 5 {
			if player.assistTask == nil {
				break
			}
			now = now.Add(time.Second)
			player.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if player.assistTask != nil || (assistRoutePoint{player.floor, player.x, player.y}) != last.To ||
			!w.hasItem(player, 2517) || !player.eventNow(31) || w.aiActors.modelDecisions != 0 {
			t.Error("shared travel should reach only the original village landing and preserve the crystal and quest")
		}
	})
}

func TestResidentSchedulesFordeClinicForWoundedOriginalPet(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 5000, 57, 23)
		r := profile.resident
		e.char.Level, e.char.Gold = 49, 10000
		e.setEventNow(28)
		paper := w.newItem(game.Items[2507])
		e.inv[data.EquipSlots] = paper
		e.char.HP, _ = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("missing original battle pet")
			return
		}
		pet.HP = max(1, w.petMaxHP(pet)/6)
		last := w.residentTrainingLoadout(e)
		r.training.known = map[int]residentTrainingSample{
			306: {UnsafeLoadout: &last, UnsafeUntil: w.now().Add(time.Hour)},
		}

		key := [2]int{fordeClinicEntrance.x, fordeClinicEntrance.y}
		warp := game.Warps[5000][key]
		delete(game.Warps[5000], key)
		if w.residentNeedsTrainingPetClinic(e) {
			t.Error("preparation scheduled a clinic trip without a usable native door")
		}
		game.Warps[5000][key] = warp
		w.prepareAIResident(e)
		if !r.returning {
			t.Error("the injured combat pet did not schedule local recovery")
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		visited, activeRecovery := false, false
		for range 150 {
			e.stepTokens = 2
			now = now.Add(time.Second)
			w.travelAIResident(e)
			activeRecovery = activeRecovery || residentTrainingRecoveryActive(e, now)
			visited = visited || e.floor == fordeClinicEntrance.exitFloor
			if visited && e.floor == 5000 {
				break
			}
		}
		if !visited || !activeRecovery || e.floor != 5000 || r.returning ||
			e.inv[data.EquipSlots] != paper || !e.eventNow(28) ||
			w.petAt(e, e.pets.Battle) != pet || pet.HP != w.petMaxHP(pet) {
			t.Error("local native treatment did not restore the original pet and return with the quest paper")
		}
	})
	if w.Panics() != 0 {
		t.Error("local clinic replay panicked")
	}
}
