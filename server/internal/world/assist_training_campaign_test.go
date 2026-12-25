package world

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"math/rand/v2"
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
	"sa/server/internal/store"
)

func trainingCampaignTestWorld(t *testing.T) (*World, store.Store, *data.Game) {
	t.Helper()
	return trainingCampaignTestWorldAt(t, filepath.Join(t.TempDir(), "training.db"))
}

func trainingCampaignTestWorldAt(t *testing.T, path string) (*World, store.Store, *data.Game) {
	t.Helper()
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set original and fishing area data directories")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	// Keep the world alive for later cleanups that wait for Leave to save.
	// t.Context is canceled before any cleanup, so let this cleanup stop it.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done; db.Close() })
	return w, db, game
}

func TestTrainingCampaignAdvancesFromFishingRecordPoint(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	record := data.Hometowns[1]
	c := newChar(t, db, "campaign-player", record.Floor, record.X, record.Y)
	c.Hometown, c.Elder, c.Level = 1, -1, 1
	// Isolate routing and XP thresholds from high-level encounter difficulty.
	c.Vital, c.Str, c.Tgh, c.Dex = 5000, 5000, 5000, 5000
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.players[id].noenemy = 1
	})
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	available := false
	if ok {
		for _, script := range catalog.Scripts {
			available = available || (script.ID == trainingCampaignID && script.Reason == "")
		}
	}
	if !available {
		t.Fatal("training campaign is unavailable from the fishing record point")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		step := func() {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		arrive := func(floor, area int) bool {
			for range 240 {
				if e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				if e.floor == floor && e.assistTask.training.area == area {
					return true
				}
				step()
			}
			if e.assistTask != nil {
				t.Errorf("expected map %d, reached %d (%d,%d): %s", floor, e.floor, e.x, e.y, e.assistTask.detail)
			} else {
				t.Errorf("campaign ended before reaching map %d", floor)
			}
			return false
		}
		stages := []struct{ level, floor, area int }{
			{1, 100, 28}, {4, 100, 26}, {8, 11001, 232}, {16, 10001, 72}, {25, 10006, 78},
			{34, 31401, 337}, {38, 300, 306}, {46, 300, 478}, {51, 817, 1025},
			{58, 703, 835}, {76, 60300, 847}, {90, 60059, 969}, {97, 7402, 855}, {114, 60049, 878},
			{126, 60050, 879}, {131, 60051, 880},
		}
		wins, visited, dryWins := 0, 0, 0
		for e.char.Level < 140 {
			level := e.char.Level
			index := 0
			for index < len(stages)-1 && level >= stages[index+1].level {
				index++
			}
			stage := stages[index]
			if !arrive(stage.floor, stage.area) {
				return
			}
			visited |= 1 << index
			// Use the native XP table and kill settlement for each observed level-up.
			e.char.Exp = game.Battle.NextLevelExp(level) - 1
			e.noenemy = 0
			for range 5 {
				if e.fight != nil {
					break
				}
				now = now.Add(11 * time.Second)
				w.tickPlayerAssistTasks()
			}
			if e.fight == nil || e.fight.room.practiceArea.Index != stage.area {
				t.Errorf("level %d did not initiate an encounter in %d", level, stage.area)
				return
			}
			for range 32 {
				ft := e.fight
				if ft == nil {
					break
				}
				for _, enemy := range ft.b.F {
					if enemy != nil && enemy.Enemy() && enemy.Alive() {
						ft.cmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
						w.tryResolve(ft.room)
						break
					}
				}
			}
			result, ok := find[*proto.BattleEnd](client.take())
			if !ok || result.Result != "win" {
				t.Errorf("level %d did not advance via native battle settlement: %+v", level, result)
				return
			}
			e.closeBattleScreen() // the client's BattleDone
			wins++
			if result.Exp == 0 || e.char.Level <= level {
				dryWins++
				if dryWins >= 4 {
					t.Errorf("level %d did not advance after four native wins in encounter %d", level, stage.area)
					return
				}
			} else {
				dryWins = 0
			}
			// Keep the travel and XP boundaries independent of accumulated damage.
			e.char.HP = -1
			e.noenemy = 1
			step()
		}
		if visited != (1<<len(stages))-1 {
			t.Errorf("campaign skipped a planned no-adult-rite training band: %b", visited)
		}
		if e.assistTask != nil {
			t.Error("campaign continued after reaching level 140")
		}
		t.Logf("settled %d native wins across %d training bands to level %d", wins, len(stages), e.char.Level)
	})
}

func TestResidentTrainingTransportSavesAbuTravel(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(61, 13))
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		replay := func(index int, takeTransport bool) (int, *entity) {
			profile := w.aiActors.profiles[aiCompanionProfiles+index]
			e := w.placeAIActor(profile, fishingVillage, 61, 56)
			if e == nil {
				t.Error("could not place the resident in the fishing village")
				return 0, nil
			}
			r := profile.resident
			r.circuit, r.doorOffset, r.resupplied = &fishingCircuit, 0, true
			e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 22, -1, 3000, 1
			for tick := 1; tick <= 1200; tick++ {
				now = now.Add(time.Second)
				e.stepTokens = 2
				profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
				if !takeTransport && e.floor == fishingVillage {
					w.walkAIResident(e, fishingCircuit.leaveVillage[0])
				} else {
					w.travelAIResident(e)
				}
				area := game.Battle.AreaAt(e.floor, e.x, e.y)
				if area != nil && e.floor == 10001 && area.Index == 72 {
					return tick, e
				}
			}
			t.Errorf("resident did not reach Abu with transport=%t: %d (%d,%d), %s", takeTransport, e.floor, e.x, e.y, profile.goal)
			return 0, e
		}
		walkTicks, _ := replay(0, false)
		travelTicks, resident := replay(1, true)
		if walkTicks == 0 || travelTicks == 0 || travelTicks >= walkTicks || resident.char.Gold != 3000 ||
			resident.aiActor.goal != "搭乘练级传送前往阿布洞窟一楼" {
			t.Errorf("expected the shared teleport to save travel without charging: ordinary %d ticks, teleport %d ticks", walkTicks, travelTicks)
			return
		}
		t.Logf("ordinary travel %d ticks, shared NPC %d ticks, saved %d ticks", walkTicks, travelTicks, walkTicks-travelTicks)
		// Travel was tested with the original loadout. Give the settlement
		// check a consistent solo fighter independent of starter pet rolls.
		resident.pets.Pets = [PetSlots]*Pet{}
		resident.pets.Battle, resident.pets.Ride = -1, -1
		resident.char.Vital, resident.char.Str, resident.char.Tgh, resident.char.Dex = 70, 70, 60, 55
		resident.char.HP, resident.noenemy = -1, 0
		client := &fakeClient{}
		resident.client = client
		exp := resident.char.Exp
		for range 100 {
			if resident.fight != nil {
				break
			}
			now = now.Add(time.Second)
			resident.stepTokens = 2
			w.travelAIResident(resident)
		}
		if resident.fight == nil || resident.fight.room.practiceArea.Index != 72 {
			t.Error("the resident did not start a native Abu encounter after landing")
			return
		}
		for range 48 {
			if resident.fight == nil {
				break
			}
			w.aiBattleCommands(resident)
			w.tryResolve(resident.fight.room)
		}
		result, settled := find[*proto.BattleEnd](client.take())
		if resident.fight != nil || !settled || result.Result != "win" || result.Exp <= 0 || resident.char.Exp <= exp {
			t.Errorf("the resident did not settle native training experience after taking the NPC: %+v", result)
			return
		}
		t.Logf("resident settled %d character XP from the destination's native encounter", resident.char.Exp-exp)

		profile := w.aiActors.profiles[aiCompanionProfiles+2]
		farmer := w.placeAIActor(profile, fishingVillage, 61, 56)
		if farmer == nil {
			t.Error("could not place the experienced resident in the fishing village")
			return
		}
		r := profile.resident
		r.circuit, r.doorOffset, r.resupplied = &fishingCircuit, 0, true
		r.intent.Goal = "train"
		farmer.char.Level, farmer.char.HP, farmer.char.Charm, farmer.char.Gold, farmer.noenemy = 52, -1, 0, 3000, 1
		for range 40 {
			if farmer.floor != fishingVillage {
				break
			}
			now = now.Add(time.Second)
			farmer.stepTokens = 2
			w.travelAIResident(farmer)
		}
		area := game.Battle.AreaAt(farmer.floor, farmer.x, farmer.y)
		if area == nil || area.Index != 478 || r.nativeRouteID != "giiru-danna-training" || farmer.char.Gold != 3000 {
			t.Errorf("experienced resident did not take the shared NPC to Danna and enter its native training route: %d (%d,%d), %s", farmer.floor, farmer.x, farmer.y, profile.goal)
			return
		}
		w.travelAIResident(farmer)
		if profile.goal != "train" || !r.training.assigned || r.training.area != 478 {
			t.Errorf("resident did not start its usual training on arrival at Danna: %s", profile.goal)
		} else {
			t.Log("level 52 resident used the shared NPC to reach Danna and started the existing native training route")
		}
	})
}

func TestWaitingResidentUsesSharedTrainingStop(t *testing.T) {
	checkWaitingResidentUsesSharedTrainingStop(t, false, false)
}
func TestResidentGateHoldUsesSharedTrainingStop(t *testing.T) {
	checkWaitingResidentUsesSharedTrainingStop(t, true, false)
}
func TestResidentGateRestoresAdultRiteBeforeTrainingTransport(t *testing.T) {
	checkWaitingResidentUsesSharedTrainingStop(t, true, true)
}

func checkWaitingResidentUsesSharedTrainingStop(t *testing.T, held, checkpoint bool) {
	t.Helper()
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(61, 13))
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		npc := w.fishingTrainingTransport()
		if npc == nil {
			t.Fatal("missing native training NPC")
		}
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingVillage, 61, 56)
		e.char.Hometown, e.char.Elder, e.char.Level, e.char.HP, e.char.Gold = 1, -1, 78, -1, 3000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 500, 500, 500, 500
		r := profile.resident
		r.circuit, r.doorOffset = &fishingCircuit, 0
		r.training.gateLayover = true
		r.training.gateRest = aiWaypoint{x: e.x, y: e.y}
		r.training.known = make(map[int]residentTrainingSample)
		const encounter = 847
		for _, area := range game.Battle.Areas {
			if area.Index != encounter {
				r.training.known[area.Index] = residentTrainingSample{UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}
			}
		}
		r.training.known[encounter] = residentTrainingSample{UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}
		if _, ok := w.residentTrainingTransportFallback(e); ok {
			t.Fatal("a documented dangerous stop was selected")
		}
		delete(r.training.known, encounter)
		e.char.Level = 75
		if stop, ok := w.residentTrainingTransportFallback(e); ok && stop.encounter == encounter {
			t.Fatal("an under-level resident was sent to the Monda stop")
		}
		e.char.Level = 78
		started := now
		step := func() { w.stepResidentGateLayover(e) }
		if held {
			for range residentGateBounceMaxShift + 1 {
				r.training.noteResidentGateReturn(e, now)
			}
			if !r.training.gateRecheck.Equal(now.Add(12 * time.Minute)) {
				t.Error("expected maximum gate hold")
				return
			}
			if checkpoint {
				quest := &activities.Script{ID: "test-native-rite", Title: "成人礼", Code: [][]string{{"activity", "adult-rite"}}}
				w.aiActors.scripts = map[string]*activities.Script{quest.ID: quest}
				w.startResidentScript(e, quest)
				e = pauseByRoster(w, e)
				if r.scriptCheckpoint == nil || r.scriptCheckpoint.Resident.ActivityID != "adult-rite" {
					t.Fatal("missing native rite checkpoint")
				}
				if reason, wait := w.residentCheckpointProblem(e, r.scriptCheckpoint); wait || reason != "" {
					t.Fatalf("rite not resumable at the village: %s", reason)
				}
				w.aiActors.activeScriptTrials = 6
			}
			step = func() { w.stepAIResident(e) }
		}
		step()
		if e.floor != fishingVillage || r.training.gateTransport.floor != 0 {
			t.Fatal("a new wait diverted directly to the fallback transport")
		}
		clear(e.inv[:])
		e.inv[data.EquipSlots] = w.newItem(game.Items[2517])
		for range 4 {
			now = now.Add(45 * time.Second)
			step()
			if e.floor != fishingVillage || r.training.gateTransport.floor != 0 {
				t.Fatal("a resident carrying return-restricted items used the training transport")
			}
		}
		clear(e.inv[:])
		now = now.Add(45 * time.Second)
		for range 70 {
			if e.floor != fishingVillage {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			step()
		}
		if checkpoint {
			w.aiActors.activeScriptTrials = 5
			step()
			if r.script == nil || r.script.resumed == nil || r.script.activityID != "adult-rite" {
				t.Errorf("failed to resume the actual rite when capacity returned on map %d", e.floor)
			}
			return
		}
		if e.floor != 60300 || r.training.gateLayover || e.char.Gold != 3000 {
			t.Fatalf("waiting resident did not take the native Monda stop, floor %d, goal %q", e.floor, profile.goal)
		}
		before := e.char.Exp
		for range 240 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
			} else if e.char.Exp > before || e.char.Level > 78 {
				t.Logf("settled at floor %d after %s", e.floor, now.Sub(started))
				return
			} else {
				w.travelAIResident(e)
			}
		}
		t.Fatalf("resident did not settle experience at the shared training stop: floor=%d goal=%q assigned=%t",
			e.floor, profile.goal, r.training.assigned)
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

func TestResidentSharedTrainingStopKeepsNativeDestinationRequirements(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 61, 56)
		e.char.Level, e.char.Charm, e.char.HP = 55, 100, -1
		clear(e.inv[:])
		index := slices.IndexFunc(trainingTransportStops, func(stop trainingTransportStop) bool { return stop.encounter == 1025 })
		if index < 0 {
			t.Fatal("missing the shared sea reef stop")
		}
		stop, available := w.trainingTransportLanding(trainingTransportStops[index])
		if !available || w.trainingTransportBlock(e, stop) != "" {
			t.Fatal("the native NPC must offer this stop before the resident route level")
		}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 50, 10000
		pet.HP = w.petMaxHP(pet)
		if _, ok := w.residentTrainingFallbackLanding(e, stop); ok {
			t.Fatal("NPC access bypassed the resident route level")
		}
		e.char.Level = 56
		// The reef's monsters are far above a Lv20 pet (#523: pets are judged
		// against the destination monsters, not the character's level).
		pet.Level = 20
		pet.HP = w.petMaxHP(pet)
		if _, ok := w.residentTrainingFallbackLanding(e, stop); ok {
			t.Fatal("NPC access bypassed the route's battle pet requirement")
		}
		pet.Level, pet.VariableAI = 51, -9500 // below the safe battle line of 20 (#633)
		if _, ok := w.residentTrainingFallbackLanding(e, stop); ok {
			t.Fatal("NPC access bypassed the route's battle pet loyalty requirement")
		}
		pet.VariableAI, pet.HP = 10000, w.petMaxHP(pet)
		if _, ok := w.residentTrainingFallbackLanding(e, stop); !ok {
			t.Fatal("a resident who meets the original requirements could not use the alternate access")
		}
	})
}

func TestResidentUsesTrainingTransportForKutaiLeveling(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		for _, dungeon := range residentKutaiTrainingDungeons {
			warp, ok := game.WarpAt(dungeon.floor, dungeon.exit.x, dungeon.exit.y)
			if !ok || warp.Free != "" || warp.ToFloor != dungeon.exit.exitFloor {
				t.Errorf("%s retreat does not use its native stair: %+v", dungeon.name, warp)
			}
		}
		w.rnd = rand.New(rand.NewPCG(731, 19))
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		resident := w.placeAIActor(profile, fishingVillage, 61, 56)
		if resident == nil {
			t.Fatal("could not place the resident in the fishing village")
		}
		profile.resident.circuit, profile.resident.doorOffset, profile.resident.resupplied = &fishingCircuit, 0, true
		resident.char.Level, resident.char.HP, resident.char.Gold, resident.noenemy = 126, -1, 3000, 1
		var now time.Time
		if w.now != nil {
			now = w.now()
		}
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for tick := 0; tick < 240; tick++ {
			now = now.Add(time.Second)
			resident.stepTokens = 2
			profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if resident.floor == 60050 {
				break
			}
			w.takeResidentNativeTrainingTransport(resident)
		}
		area := game.Battle.AreaAt(resident.floor, resident.x, resident.y)
		if resident.floor != 60050 || area == nil || area.Index != 879 || resident.char.Gold != 3000 ||
			resident.aiActor.goal != "搭乘练级传送前往库塔伊洞窟二楼雷龙区" || residentDungeonAt(resident.floor) != &residentKutaiTrainingDungeons[1] {
			t.Errorf("resident did not use the safe second-floor transfer: floor=%d area=%v gold=%d goal=%q",
				resident.floor, area, resident.char.Gold, resident.aiActor.goal)
		}
	})
}

// The fixed campaign recalls a resident from training for rebirth work. When
// that work cannot go ahead in the village, the resident rides the training
// transport straight back; the campaign must not recall it again on every
// arrival (#681: about 600 Kutai rides an hour in a replay).
func TestCampaignRebirthRecallDoesNotLoopTrainingTransport(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(681, 1))
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.key = "ai-player:v1:1:reef"
		resident := w.placeAIActor(profile, fishingVillage, 61, 56)
		if resident == nil {
			t.Fatal("could not place the resident in the fishing village")
		}
		r := profile.resident
		r.circuit, r.doorOffset, r.resupplied = &fishingCircuit, 0, true
		resident.char.Level, resident.char.HP, resident.char.Gold, resident.noenemy = 124, -1, 0, 1
		resident.setEventDone(4)
		now := w.now()
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		ride := func() {
			t.Helper()
			w.warpTo(resident, fishingVillage, 61, 56)
			for tick := 0; tick < 240 && resident.floor == fishingVillage; tick++ {
				now = now.Add(time.Second)
				resident.stepTokens = 2
				profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
				w.takeResidentNativeTrainingTransport(resident)
			}
			if resident.floor != 60049 {
				t.Fatalf("resident did not ride to Kutai: floor=%d goal=%q", resident.floor, resident.aiActor.goal)
			}
			// Encounters are off here; count the landing as one that trained,
			// so the failed-ride backoff (tested separately) stays out of this.
			noteResidentTrainingRideBattle([]*entity{resident})
			r.returning, r.script = false, nil
		}
		check := func(name string, recall func() bool) {
			t.Helper()
			r.campaignRecallRetry = time.Time{}
			ride()
			if !recall() || resident.floor == 60049 {
				_, step, reason := w.playerRebirthApproach(resident)
				t.Fatalf("%s: the first recall from Kutai did not happen (floor %d, action %q, reason %q)",
					name, resident.floor, step.Target.Action, reason)
			}
			ride()
			if recall() || resident.floor != 60049 {
				t.Errorf("%s: recalled again on the next arrival (floor %d); the transport loops", name, resident.floor)
			}
			now = now.Add(residentCampaignRecallRetry)
			if !recall() || resident.floor == 60049 {
				t.Errorf("%s: no recall after the retry interval (floor %d)", name, resident.floor)
			}
		}

		// Guardian caves still pending after a rebirth (the replay's Lv.124 case).
		resident.char.Trans = 3
		resident.setEventDone(40)
		check("guardian caves", func() bool {
			before := resident.floor
			w.stepAIResident(resident)
			return resident.floor != before && !residentKutaiTrainingFloor(resident.floor)
		})

		// Qualified for the first rebirth but unable to buy the Forde feather
		// (the replay's Lv.123 case).
		resident.char.Trans, resident.char.Level = 0, 123
		for _, event := range transNeedEvents {
			resident.setEventDone(event)
		}
		w.addPet(resident, w.petFromEnemy(game.Battle.Enemies[1373]))
		// The rebirth trip travels with a battle pet near the character's level.
		pet := w.petAt(resident, resident.pets.Battle)
		pet.Level, pet.VariableAI = 123, 10000
		pet.HP = w.petMaxHP(pet)
		if w.residentQuestTravelPet(resident) < 0 {
			t.Fatal("resident has no pet for the rebirth trip")
		}
		if reason := w.characterRebirthQualification(resident); reason != "" {
			t.Fatalf("resident is not qualified for the first rebirth: %s", reason)
		}
		check("rebirth approach", func() bool { return w.approachResidentRebirth(resident) })
	})
}

func TestTrainingCampaignPausesForNativeRecallRestriction(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	c := newChar(t, db, "training-recall-test", 100, 459, 490)
	c.Hometown, c.Elder, c.Level = 1, -1, 8
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.inv[data.EquipSlots] = w.newItem(game.Items[2517])
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != 100 || !w.hasItem(e, 2517) {
			t.Error("the training campaign disregarded a native recall restriction")
		}
		e.inv[data.EquipSlots] = nil
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "running" || e.floor != fishingElderHouse {
			t.Error("the campaign did not resume through the native record point")
		}
	})
}

func TestTrainingCampaignClearsNativeProtectionAndEarnsEarlyLevels(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	c := newChar(t, db, "campaign-natural-xp", 100, 145, 632)
	c.Hometown, c.Elder, c.Level = 1, -1, 1
	c.Vital, c.Str, c.Tgh, c.Dex = 100, 100, 100, 80
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.noenemy, e.char.HP = 80, -1
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 3 {
			now = now.Add(11 * time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" ||
			!strings.Contains(e.assistTask.detail, "驱魔") || e.char.Exp != 0 {
			t.Error("native encounter protection should keep the script waiting with a visible reason")
			return
		}
		e.noenemy = 0
		visited := map[int]bool{}
		wins := 0
		var last *fight
		for range 16000 {
			now = now.Add(time.Second)
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			if f := e.fight; f != nil {
				if f != last {
					last, wins = f, wins+1
				}
				for _, foe := range f.b.F[battle.SideOffset:] {
					if foe.Alive() {
						f.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
						w.tryResolve(f.room)
						break
					}
				}
				continue
			}
			w.tickPlayerAssistTasks()
			if area := game.Battle.AreaAt(e.floor, e.x, e.y); area != nil {
				visited[area.Index] = true
			}
			if e.char.Level >= 8 && visited[232] {
				break
			}
		}
		if e.char.Level < 8 || !visited[28] || !visited[26] || !visited[232] || wins == 0 {
			t.Errorf("expected real XP from level 1 through three bands, got level %d, areas %v, %d battles",
				e.char.Level, visited, wins)
		} else {
			t.Logf("earned level %d starting from level 1 and zero XP in %d native battles", e.char.Level, wins)
		}
	})
}

func TestTrainingCampaignChecksMountedPetHealth(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	c := newChar(t, db, "campaign-mount-health", 10001, 34, 17)
	c.Hometown, c.Elder, c.Level, c.Charm = 1, -1, 20, 100
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	slot := givePet(t, w, id, petByTemp(t, game, 193), 1)
	w.Do(func() {
		w.players[id].pets.Pets[slot].VariableAI = 10000
	})
	w.PetRide(id, slot)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Ride != slot {
			t.Error("fixture could not mount the tiger through the native command")
			return
		}
		e.char.HP, e.pets.Pets[slot].HP = -1, 1
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.fight != nil || e.assistTask == nil || e.assistTask.state != "paused" ||
			!strings.Contains(e.assistTask.detail, "乘骑") {
			t.Error("the script should pause instead of ignoring the injured mount")
		}
	})
	w.PetRide(id, -1)
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "running" || e.assistTask.training.area != 72 {
			t.Error("dismounting should allow the player to resume training in the native area")
		}
	})
}

func TestResidentChoosesTrainingAndContinuesAfterSettlement(t *testing.T) {
	for _, intent := range []string{"train", "forage"} {
		t.Run(intent, func(t *testing.T) { testResidentEarnsActivityXP(t, intent) })
	}
}

func testResidentEarnsActivityXP(t *testing.T, intent string) {
	t.Helper()
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		if intent == "train" {
			e.char.Gold = 4 * w.residentCashReserve(e)
			e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 100, 100, 100
		}
		e.char.HP = -1
		p.resident.circuit = &fishingCircuit
		p.resident.disposition = residentDisposition{}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		level, xp := e.char.Level, e.char.Exp
		settlements := 0
		for range 1200 {
			now = now.Add(time.Second)
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
				if e.fight == nil {
					if p.resident.intent.Goal == intent && (e.char.Level > level || e.char.Exp > xp) {
						settlements++
						if settlements == 2 {
							return
						}
					}
					level, xp = e.char.Level, e.char.Exp
				}
				continue
			}
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepAIResident(e)
		}
		t.Errorf("wanted=%q positive settlements=%d last intent=%q goal=%q floor=%d", intent, settlements, p.resident.intent.Goal, p.goal, e.floor)
	})
}

func TestTrainingCampaignPausesAfterNativeDefeat(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	c := newChar(t, db, "campaign-defeat", 60051, 1, 1)
	c.Level, c.Hometown, c.Elder = 133, 1, -1
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		stop := w.trainingCampaignStop(e, residentTrainingDestination{campaign: true})
		w.placeOnFloor(e, stop.floor, stop.x, stop.y, e.dir)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 880 || e.assistTask == nil {
			t.Error("missing final training area or campaign")
			return
		}
		w.startBattle(e, area)
		if e.fight == nil {
			t.Error("native training encounter did not start")
			return
		}
		e.fight.b.F[e.fight.slot].HP = 0
		w.endBattle(e.fight.room, 1)
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "paused" || e.assistTask.training.wins != 0 || e.fight != nil {
			t.Error("defeated campaign should remain paused with no wins")
		}
		result, ok := find[*proto.BattleEnd](client.take())
		if !ok || result.Result != "lose" || result.Exp != 0 {
			t.Errorf("unexpected defeat settlement: %+v", result)
		}
	})
}

func withTrainingRide(t *testing.T, check func(*World, *entity, func() int)) {
	t.Helper()
	w, _, _ := trainingCampaignTestWorld(t)
	withTrainingRideWorld(t, w, check)
}

func withTrainingRideWorld(t *testing.T, w *World, check func(*World, *entity, func() int)) {
	t.Helper()
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(681, 2))
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.key = "ai-player:v1:1:reef"
		resident := w.placeAIActor(profile, fishingVillage, 61, 56)
		if resident == nil {
			t.Fatal("could not place the resident in the fishing village")
		}
		r := profile.resident
		r.circuit, r.doorOffset, r.resupplied = &fishingCircuit, 0, true
		resident.char.Level, resident.char.HP, resident.char.Gold, resident.noenemy = 124, -1, 0, 1
		resident.setEventDone(4)
		now := w.now()
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		// ride tries to board from the village for up to four minutes and
		// reports the floor it landed on, or 0.
		ride := func() int {
			t.Helper()
			w.warpTo(resident, fishingVillage, 61, 56)
			r.returning, r.script = false, nil
			for tick := 0; tick < 240 && resident.floor == fishingVillage; tick++ {
				now = now.Add(time.Second)
				resident.stepTokens = 2
				profile.pacedStep, profile.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
				w.takeResidentNativeTrainingTransport(resident)
			}
			if resident.floor == fishingVillage {
				return 0
			}
			return resident.floor
		}

		check(w, resident, ride)
	})
	if n := w.Panics(); n != 0 {
		t.Errorf("training ride world recovered %d panics", n)
	}
}

func TestResidentTrainingRideFirstBattleUnload(t *testing.T) {
	for _, tc := range []struct {
		name    string
		free    int
		journey bool
	}{{"full", 0, false}, {"spare", 1, true}, {"return", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			withTrainingRide(t, func(w *World, e *entity, ride func() int) {
				if floor := ride(); floor != 60049 {
					t.Fatalf("first floor %d", floor)
				}
				landed := w.now()
				p := e.aiActor
				stop := p.resident.trainingRide.last
				e.inv = &inventory{}
				for i := data.EquipSlots; i < data.ItemSlots-tc.free-1; i++ {
					e.inv[i] = w.newItem(w.game.Items[1612])
					e.inv[i].QuestReward = i >= data.EquipSlots+residentMeatReserve
				}
				noteResidentTrainingRideBattle([]*entity{e})
				// Keep exactly the ration reserve before the first drop.
				e.inv[data.ItemSlots-tc.free-1] = w.newItem(w.game.Items[1612])
				e.char.HP, e.char.MP = w.maxHPMP(e)
				if w.residentMeatOffer(e, p.resident.circuit.marketFloor, false).shop == nil {
					t.Fatal("drop must be sellable")
				}
				before := len(p.history)
				w.prepareAIResident(e)
				unload := slices.ContainsFunc(p.history[before:], func(m aiActorMilestone) bool { return m.Text == "背包已满，有货可出售，回村卸货" })
				if free := w.freeBagSlots(e); free != tc.free || unload != (tc.free == 0) || p.resident.returning != unload {
					t.Fatalf("free=%d returning=%v history=%v", free, p.resident.returning, p.history[before:])
				}
				if !unload {
					t.Logf("free=%d no unload", tc.free)
					return
				}
				if tc.journey {
					observeTrainingRideReturn(t, w, e, stop)
					return
				}
				market := p.resident.circuit.marketFloor
				offer := w.residentMeatOffer(e, market, false)
				if offer.shop == nil {
					t.Fatal("missing buyback offer")
				}
				w.placeOnFloor(e, market, offer.shop.x, offer.shop.y+1, 0)
				if !w.sellResidentMeat(e) || w.freeBagSlots(e) != 1 {
					t.Fatal("expected one slot after sale")
				}
				// The recorded battle prevents failed-ride backoff.
				// Skip return travel and town actions. Measure boarding ticks only.
				floor := ride()
				t.Logf("floor=%d same stop=%v boarding=%v", floor, p.resident.trainingRide.last == stop, w.now().Sub(landed))
				if floor != 60049 || p.resident.trainingRide.last != stop {
					t.Errorf("expected the same stop after sale, got %d at %q", floor, p.resident.trainingRide.last)
				}
			})
		})
	}
}

// Follow the real town choices after the first battle. Only unloading is
// required; another ride competes with quests and other resident goals.
func observeTrainingRideReturn(t *testing.T, w *World, e *entity, stop string) {
	t.Helper()
	p := e.aiActor
	clock := w.now
	start := clock()
	now := start
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	var village, sale time.Duration
	var trio *playerAssistTraining
	var original trainingPair
	var matchedTurns int
	for elapsed := time.Second; elapsed <= 8*time.Minute; elapsed += time.Second {
		now = start.Add(elapsed)
		e.stepTokens = 2
		gold := e.char.Gold
		// The ride fixture suppresses wild encounters. Restore them only once
		// the resident has independently selected a post-sale trio session.
		run := e.soloTraining()
		if sale > 0 && trio == nil && run != nil && run.destination.trio {
			trio, original = run, run.pair
			if original.ride == nil || original.battle == nil || original.ride == original.battle || w.selectedTrainingPair(e) != original {
				t.Fatal("invalid original trio after sale")
			}
			e.noenemy = 0
		}
		ft := e.fight
		matched := trio != nil && run == trio && trio.pair == original && w.selectedTrainingPair(e) == original &&
			ft != nil && ft.room.practiceArea != nil && trio.area != 0 && ft.room.practiceArea.Index == trio.area &&
			ft.b.F[ft.slot].Ride != nil && w.petAt(e, ft.pet) == original.battle && ft.b.F[ft.slot+5] != nil
		var wins int
		if matched {
			matchedTurns++
			wins = trio.wins
		}
		w.tickAIActors()
		w.tickConfiguredFieldRecovery()
		w.tickPlayerAssistTasks()
		if village == 0 && e.floor == fishingVillage {
			village = elapsed
		}
		if sale == 0 && e.char.Gold > gold && slices.ContainsFunc(p.history, func(m aiActorMilestone) bool { return m.Kind == "出售" && m.At == now.Unix() }) {
			sale = elapsed
			free := w.freeBagSlots(e)
			if village == 0 || free != 1 {
				t.Errorf("village=%v sale=%v free=%d", village, sale, free)
			}
			t.Logf("return=%v village to sale=%v sale at=%v free=%d", village, sale-village, sale, free)
		}
		// A qualifying win must settle during this tick with the original
		// mount and battle pet. A goal label or arrival alone is insufficient.
		if matched && e.fight == nil && trio.wins == wins+1 {
			t.Logf("trio win after sale in %v area=%d xp=%v", elapsed-sale, trio.area, trio.session.xp)
			return
		}
		// An autonomous resident can choose local pet practice after selling.
		// Verify the assigned battle pet in the field, not just the goal label.
		if pet := p.resident.practicePet; sale > 0 && e.floor == fishingOutskirts && pet != nil && w.petAt(e, e.pets.Battle) == pet {
			t.Logf("local practice after sale in %v", elapsed-sale)
			return
		}
		r := p.resident.trainingRide
		if last := r.stops[r.last]; last != nil && last.at.After(start) {
			if sale == 0 {
				t.Errorf("boarded before sale at %v", elapsed)
				return
			}
			if r.last != stop || last.floor != 60049 {
				t.Errorf("wrong second stop %q floor=%d", r.last, last.floor)
			}
			t.Logf("sale to landing=%v total=%v floor=%d same stop=%v", elapsed-sale, elapsed, last.floor, r.last == stop)
			return
		}
	}
	if sale == 0 {
		t.Errorf("no sale in 8m, village=%v floor=%d goal=%s", village, e.floor, p.goal)
		return
	}
	if trio != nil {
		t.Logf("trio area=%d matched ticks=%d wins=%d xp=%v escapes=%d losses=%d fighting=%v original pair=%v", trio.area, matchedTurns, trio.wins, trio.session.xp, trio.session.escapes, trio.session.losses, e.fight != nil, w.selectedTrainingPair(e) == original)
	}
	t.Errorf("neither reboarding nor local training within %v after sale, floor=%d goal=%s", 8*time.Minute-sale, e.floor, p.goal)
}

// A resident that boards the training transport to one stop and leaves again
// before any battle there (recalled on landing, bag full on arrival) rode it
// every few seconds in the #681 replays. Failed rides to the same stop back off,
// so a resident that never fights there rides it a single-digit number of times
// an hour; a ride that reaches a battle resets the count.
func TestResidentTrainingRideBacksOffRepeatedFailedRides(t *testing.T) {
	withTrainingRide(t, func(w *World, resident *entity, ride func() int) {
		profile := resident.aiActor
		r := profile.resident
		start := w.now()
		// Never fights on landing: sent straight back each time.
		rides, floors := 0, map[int]int{}
		for w.now().Sub(start) < time.Hour {
			if floor := ride(); floor != 0 {
				rides++
				floors[floor]++
				if floor == 60049 {
					stop := trainingTransportStop{name: r.trainingRide.last, floor: floor}
					if !w.residentTrainingRideBlocked(resident, stop) {
						t.Fatal("resident may board the transport to the floor it is on")
					}
				}
			}
		}
		if floors[60049] < residentTrainingRideMissLimit {
			t.Fatalf("rides to Kutai 1F in an hour = %d (floors %v), want at least %d", floors[60049], floors, residentTrainingRideMissLimit)
		}
		for floor, n := range floors {
			if n > 5 {
				t.Errorf("rode to floor %d %d times in an hour without a battle", floor, n)
			}
		}
		noted := 0
		for _, entry := range profile.history {
			if entry.Kind == "练级传送" {
				noted++
			}
		}
		if noted == 0 {
			t.Error("the backoff was not recorded in the resident's history")
		}

		// Rides that reach a battle are not failures.
		r.trainingRide = residentTrainingRide{}
		for i := range 6 {
			floor := ride()
			if floor == 0 {
				t.Fatalf("ride %d after battles was refused: %+v", i+1, r.trainingRide.stops[r.trainingRide.last])
			}
			noteResidentTrainingRideBattle([]*entity{resident})
		}
	})
}

// The failed-ride backoff is kept per stop (#681 review): riding to stop B,
// and fighting there, must neither clear nor shorten stop A's backoff, and
// switching between A and B must not get around it.
func TestResidentTrainingRideBackoffIsPerStop(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 60, 50)
		if e == nil {
			t.Fatal("could not place the resident")
		}
		now := w.now()
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		a := trainingTransportStop{name: "A", floor: 60049}
		b := trainingTransportStop{name: "B", floor: 60050}
		// ride lands on stop, optionally fights there, and returns to the village.
		ride := func(stop trainingTransportStop, fight bool) {
			t.Helper()
			if w.residentTrainingRideBlocked(e, stop) {
				t.Fatalf("ride to %s refused at %v", stop.name, now)
			}
			w.noteResidentTrainingRide(e, stop)
			e.floor = stop.floor
			if fight {
				noteResidentTrainingRideBattle([]*entity{e})
			}
			e.floor = fishingVillage
			now = now.Add(time.Minute)
		}
		for range residentTrainingRideMissLimit {
			ride(a, false)
		}
		if !w.residentTrainingRideBlocked(e, a) {
			t.Fatal("three failed rides to A did not block it")
		}
		ride(b, true) // a ride elsewhere, with a battle there
		if !w.residentTrainingRideBlocked(e, a) {
			t.Fatal("a ride and a battle at B cleared A's backoff")
		}
		ride(b, false)
		if !w.residentTrainingRideBlocked(e, a) {
			t.Fatal("a failed ride to B cleared A's backoff")
		}
		// A's third ride was at minute 2; the backoff runs out at minute 12.
		now = now.Add(residentTrainingRideBackoff - 3*time.Minute - time.Second)
		if !w.residentTrainingRideBlocked(e, a) {
			t.Fatal("A unblocked before its backoff ran out")
		}
		now = now.Add(time.Second)
		ride(a, false) // allowed again once expired; this fourth miss doubles the wait
		if !w.residentTrainingRideBlocked(e, a) {
			t.Fatal("a fourth failed ride to A did not block it again")
		}
		now = now.Add(2*residentTrainingRideBackoff - time.Minute)
		ride(a, true) // a battle at A resets its count
		if w.residentTrainingRideBlocked(e, a) {
			t.Fatal("a battle at A did not reset its backoff")
		}
	})
}

// The same clinic visit can follow a missed ride or a battle (#681).
// Only a battle on the landing floor should break the streak.
func TestResidentTrainingRideClinicReturn(t *testing.T) {
	for _, fought := range []bool{false, true} {
		name := "no battle"
		if fought {
			name = "battle on third landing"
		}
		t.Run(name, func(t *testing.T) {
			checked := false
			withTrainingRide(t, func(w *World, e *entity, ride func() int) {
				p := e.aiActor
				stop := trainingTransportStop{name: "库塔伊洞窟一楼雷龙区", floor: 60049}
				for i := 1; i <= 3; i++ {
					if floor := ride(); floor != stop.floor || p.resident.trainingRide.last != stop.name {
						t.Errorf("ride %d landed on %d at %q", i, floor, p.resident.trainingRide.last)
						return
					}
					// Retrying on the same tick must not record a second landing.
					if w.stepResidentTrainingTransport(e, w.fishingTrainingTransport(), stop) {
						t.Error("boarded again on the destination floor")
					}
					records := 0
					for _, m := range p.history {
						if m.At == w.now().Unix() && m.Kind == "赶路" && m.Text == "搭乘练级传送前往"+stop.name {
							records++
						}
					}
					if records != 1 {
						t.Errorf("ride %d recorded %d landings", i, records)
					}
				}
				if fought {
					area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
					if area == nil {
						t.Error("no encounter area at the landing")
						return
					}
					w.startBattle(e, area)
					if e.fight == nil {
						t.Error("landing encounter did not start")
						return
					}
					if !p.resident.trainingRide.stops[stop.name].fought {
						t.Error("starting the encounter did not credit the last ride")
					}
					// Force escape without a kill or a loot roll.
					e.fight.b.F[e.fight.slot].Escaped = true
					w.endBattle(e.fight.room, 1)
				}
				// Skip travel to the nurse and use the normal treatment callback.
				c := p.resident.circuit
				nurse := w.careNurse(c)
				if nurse == nil {
					t.Error("missing nurse")
					return
				}
				w.placeOnFloor(e, c.clinicFloor, c.nurse.x, c.nurse.y, 0)
				hp, mp := w.maxHPMP(e)
				e.char.HP, e.char.MP, e.char.Gold = hp/2, mp, 5000
				if spent := w.playerClinicTreatment(e, nurse, e.char.Gold); spent <= 0 || e.char.HP >= 0 && e.char.HP < hp {
					t.Errorf("clinic spent=%d HP=%d/%d", spent, e.char.HP, hp)
					return
				}
				w.warpTo(e, fishingVillage, 61, 56)
				if blocked := w.residentTrainingRideBlocked(e, stop); blocked != !fought {
					t.Errorf("after treatment fought=%v blocked=%v", fought, blocked)
				}
				if fought {
					floor := ride()
					r := p.resident.trainingRide
					if floor != stop.floor || r.last != stop.name {
						t.Errorf("after encounter landed on %d at %q", floor, r.last)
					} else if last := r.stops[stop.name]; last.misses != 0 || last.fought {
						t.Errorf("next ride inherited previous streak: %+v", last)
					}
				}
				checked = true
			})
			if !checked {
				t.Fatal("clinic return check did not finish")
			}
		})
	}
}

// A retry of the same save and a second event in the same second have
// different meanings. Inject the latter without simulating a second trip.
func TestResidentTrainingRideHistoryRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "training.db")
	w, _, _ := trainingCampaignTestWorldAt(t, path)
	archive, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	withTrainingRideWorld(t, w, func(w *World, e *entity, ride func() int) {
		if floor := ride(); floor != 60049 {
			t.Errorf("unexpected landing floor %d", floor)
			return
		}
		const text = "搭乘练级传送前往库塔伊洞窟一楼雷龙区"
		at := w.now().Unix()
		sequences := func(history []aiActorMilestone) []int {
			var seq []int
			for _, m := range history {
				if m.At == at && m.Kind == "赶路" && m.Text == text {
					seq = append(seq, m.Seq)
				}
			}
			return seq
		}
		p := e.aiActor
		first := sequences(p.history)
		if len(first) != 1 || first[0] <= 0 {
			t.Errorf("landing sequences %v", first)
			return
		}
		checkSaved := func(want []int) {
			t.Helper()
			if !w.Flush(5 * time.Second) {
				t.Error("resident save timed out")
				return
			}
			raw, err := w.db.GetKV(t.Context(), p.key)
			if err != nil {
				t.Error(err)
				return
			}
			var saved aiActorSave
			if err := json.Unmarshal([]byte(raw), &saved); err != nil {
				t.Error(err)
				return
			}
			if got := sequences(saved.History); !slices.Equal(got, want) {
				t.Errorf("saved landing sequences %v, want %v", got, want)
			}
			var events string
			err = archive.QueryRowContext(t.Context(), `SELECT json_group_array(json(event) ORDER BY seq)
				FROM ai_resident_history WHERE profile = ?`, p.key).Scan(&events)
			if err != nil {
				t.Error(err)
				return
			}
			var history []aiActorMilestone
			if err := json.Unmarshal([]byte(events), &history); err != nil {
				t.Error(err)
				return
			}
			if got := sequences(history); !slices.Equal(got, want) {
				t.Errorf("archived landing sequences %v, want %v", got, want)
			}
		}
		w.saveAIActor(e)
		checkSaved(first)
		w.saveAIActor(e)
		checkSaved(first)

		// Hold the single writer so no queued job can drain between saves.
		func() {
			ready, release := make(chan struct{}), make(chan struct{})
			w.saves <- func() { close(ready); <-release }
			defer close(release)
			select {
			case <-ready:
			case <-time.After(5 * time.Second):
				t.Error("timed out waiting for resident writer")
				return
			}
			w.saveAIActor(e)
			w.saveAIActor(e)
			if got := len(w.saves); got != 1 {
				t.Errorf("pending jobs for repeated landing = %d, want 1", got)
			}
			w.recordAIProfile(p, "赶路", text)
			w.saveAIActor(e)
			if got := len(w.saves); got != 2 {
				t.Errorf("pending jobs after distinct event = %d, want 2", got)
			}
		}()
		both := sequences(p.history)
		if len(both) != 2 || both[0] != first[0] || both[1] <= first[0] {
			t.Errorf("same-second event sequences %v", both)
			return
		}
		checkSaved(both)
	})
}
