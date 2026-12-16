package world

import (
	"math/rand/v2"
	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"testing"
	"time"
)

func TestResidentArrivalCombat(t *testing.T) {
	t.Run("adult companion", func(t *testing.T) { testArrivalCombat(t, 2, "", false) })
	t.Run("two babies", func(t *testing.T) { testArrivalCombat(t, 1, "", false) })
	for _, id := range []string{"s2-0a4f0100af8b", "s2-4e9a8b133002", "s2-33d64ef9e996"} {
		t.Run(id, func(t *testing.T) { testArrivalCombat(t, 1, id, false) })
		t.Run(id+"/sampled", func(t *testing.T) { testArrivalCombat(t, 0, id, true) })
	}
}

func TestResidentArrivalCombatLostTarget(t *testing.T) {
	t.Run("escaped", func(t *testing.T) {
		testArrivalLostTarget(t, func(f *battle.Fighter) { f.Escaped = true })
	})
	t.Run("defeated", func(t *testing.T) {
		testArrivalLostTarget(t, func(f *battle.Fighter) { f.HP = 0 })
	})
}

func testArrivalLostTarget(t *testing.T, loseTarget func(*battle.Fighter)) {
	t.Helper()
	w, _, game := setup(t)
	w.Do(func() {
		target := arrivalTarget{floor: 300, x: 511, y: 93}
		e := arrivalHunter(t, w, target)
		if e == nil {
			return
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		baby := enemyFighter(w, game.Battle.Enemies[983], 1, battle.EnemySlot(0))
		stray := enemyFighter(w, game.Battle.Enemies[309], 1, battle.EnemySlot(1))
		baby.HP, stray.HP = 1, 1
		if area == nil || baby.Name == stray.Name || !stray.Seed.Capture || !w.canCapture(e, stray) {
			t.Error("expected a catchable level-one alternative in a wild encounter")
			return
		}
		target.pet = baby.Name
		w.startResidentScript(e, &activities.Script{ID: "arrival", Code: [][]string{{"delay", "10000"}}})
		run := e.aiActor.resident.script
		run.arrival = &arrivalJob{arrivalTarget: target}
		run.patrolEncounter, run.catch = area, true
		before := e.pets.Pets
		w.startBattleEncounter(e, []*battle.Fighter{baby, stray}, nil, nil, area)
		ft := e.fight
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != baby.Slot || ft.cmd.CaptureOnly != baby ||
			ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("expected locked capture and guard, got %+v %+v", ft.cmd, ft.petCmd)
			return
		}
		// Lose the target after command selection, before turn resolution.
		loseTarget(baby)
		// Even a failed roll against the stray would leave the roster unchanged.
		canCapture := ft.b.CanCapture
		ft.b.CanCapture = func(actor, target *battle.Fighter) bool {
			t.Errorf("unexpected capture check on slot %d after target left", target.Slot)
			return canCapture(actor, target)
		}
		w.tryResolve(ft.room)
		ft.b.CanCapture = canCapture
		if e.fight != ft || !stray.Alive() || run.huntAttempts != 0 || run.huntCaught || e.pets.Pets != before {
			t.Errorf("unexpected settlement: attempts=%d caught=%t stray alive=%t", run.huntAttempts, run.huntCaught, stray.Alive())
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("expected escape and guard, got %+v %+v", ft.cmd, ft.petCmd)
			return
		}
		// Keep the escape check deterministic against the level-one stray.
		ft.b.F[ft.slot].Luck = 1
		w.tryResolve(ft.room)
		if e.fight != nil || !ft.b.F[ft.slot].Escaped || !stray.Alive() || stray.HP != 1 ||
			run.huntAttempts != 0 || run.huntCaught || e.pets.Pets != before {
			t.Errorf("expected escape without harming or catching the stray: escaped=%t hp=%d attempts=%d caught=%t",
				ft.b.F[ft.slot].Escaped, stray.HP, run.huntAttempts, run.huntCaught)
		}
	})
}

func testArrivalCombat(t *testing.T, companionLevel int, id string, sampled bool) {
	t.Helper()
	w, _, game := setup(t)
	target := arrivalTarget{floor: 300, x: 511, y: 93}
	enemyID := 983
	if id != "" {
		target = arrivalTargets[id]
	}
	if id != "" && !sampled {
		spot := sampleSpot(game, [3]int{target.floor, target.x, target.y}, 8192)
		enemyID = -1
		for n, foe := range spot.Enemies {
			if foe.Template == target.pet && foe.LevelOne > 0 && foe.Capturable && len(foe.CaptureItems) == 0 && (enemyID < 0 || n < enemyID) {
				enemyID = n
			}
		}
		if enemyID < 0 {
			t.Fatalf("no capturable level-one %s at endpoint", target.pet)
		}
	}
	w.Do(func() {
		e := arrivalHunter(t, w, target)
		if e == nil {
			return
		}
		profile := e.aiActor
		w.startResidentScript(e, &activities.Script{ID: "arrival", Code: [][]string{{"delay", "10000"}}})
		run := profile.resident.script
		run.arrival = &arrivalJob{arrivalTarget: target}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing wild area")
			return
		}
		run.patrolEncounter, run.catch = area, true
		resolveCapture := func(turnLimit int, allowRetry bool) bool {
			t.Helper()
			ft := e.fight
			slot, before, attempts := e.pets.free(), e.pets.freeCount(), run.huntAttempts
			for i := 0; i < turnLimit && e.fight != nil; i++ {
				w.tryResolve(ft.room)
				if e.fight != nil {
					w.aiBattleCommands(e)
				}
			}
			if allowRetry && !run.huntCaught {
				if e.fight != nil || run.huntAttempts-attempts != 4 || e.pets.freeCount() != before {
					t.Errorf("expected four misses and exit without credit, fighting=%t attempts=%d caught=%t free=%d", e.fight != nil, run.huntAttempts, run.huntCaught, e.pets.freeCount())
				}
				return e.fight == nil
			}
			if caught := w.petAt(e, slot); caught == nil || caught.Level != 1 || caught.Name != run.arrival.pet {
				t.Errorf("expected a newly captured level 1 %s in slot %d", run.arrival.pet, slot)
			}
			if !run.arrival.done(w, e, run) || run.huntAttempts <= attempts || e.pets.freeCount() != before-1 {
				t.Errorf("capture result %+v attempts %d, pet slots %d", run.huntCaught, run.huntAttempts, e.pets.freeCount())
			}
			return false
		}
		if sampled {
			// Keep the entire matching roll, including its original levels and HP.
			rng := rand.New(rand.NewPCG(763, uint64(area.Index)))
			encounters := 0
		rolls:
			for range 8192 {
				specs := battle.PickEnemies(game.Battle, area, rng, w.encounterCharacter(e))
				hasBaby, hasOther := false, false
				for _, spec := range specs {
					if spec.Level == 1 && spec.Temp.Name == target.pet {
						hasBaby = true
					} else {
						hasOther = true
					}
				}
				if !hasBaby || hasOther != (id == "s2-0a4f0100af8b") {
					continue
				}
				foes := make([]*battle.Fighter, len(specs))
				for i, spec := range specs {
					spec.DropRate = w.Rules.DropRate
					foes[i] = battle.NewEnemy(spec, battle.EnemySlot(i), game.Battle.Skills, rng)
				}
				// Continue the seeded roll through combat and settlement.
				w.rnd = rng
				w.startBattleEncounter(e, foes, nil, nil, area)
				ft := e.fight
				w.aiBattleCommands(e)
				encounters++
				if run.huntBattles != encounters || run.huntSightings != encounters || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
					t.Errorf("sightings %d pet command %+v", run.huntSightings, ft.petCmd)
				}
				want := battle.Capture

				for _, foe := range foes {
					if ft.cmd != nil && ft.cmd.Kind == want && ft.cmd.Target == foe.Slot && run.huntTarget(foe) && ft.cmd.CaptureOnly == foe {
						// Only count matching rolls. A failed fight must leave
						// the slot free and the same hunt ready to try again.
						if resolveCapture(12, encounters < 12) {
							continue rolls
						}
						return
					}
				}
				t.Errorf("expected %v on matching slot, got %+v", want, ft.cmd)
				return
			}
			t.Errorf("sampling exhausted after %d matching fights", encounters)
			return
		}
		baby := enemyFighter(w, game.Battle.Enemies[enemyID], 1, battle.EnemySlot(0))
		baby.HP = 1
		if id == "" {
			run.arrival.pet = baby.Name
		}
		other := enemyFighter(w, game.Battle.Enemies[enemyID], companionLevel, battle.EnemySlot(1))
		if companionLevel == 1 {
			other.HP = 1
		}
		w.startBattleEncounter(e, []*battle.Fighter{baby, other}, nil, nil, area)
		ft := e.fight
		if run.huntBattles != 1 || run.huntSightings != 1 {
			t.Errorf("battle/sighting %d/%d", run.huntBattles, run.huntSightings)
		}
		check := func(want battle.Kind) {
			ft.cmd, ft.petCmd = nil, nil
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.cmd.Kind != want {
				t.Errorf("expected %v got %+v", want, ft.cmd)
			}
			if run.arrival.pet != "" && (ft.petCmd == nil || ft.petCmd.Kind != battle.Guard) {
				t.Errorf("pet did not guard: %+v", ft.petCmd)
			}
		}
		// A mixed pack must not delay capture or redirect it to the adult.
		if companionLevel != 1 {
			check(battle.Capture)
			if ft.cmd == nil || ft.cmd.Target != baby.Slot || ft.cmd.CaptureOnly != baby {
				t.Error("expected a locked capture on the baby")
				return
			}
			baby.Escaped = true
			check(battle.Escape)
			baby.Escaped, other.Escaped = false, true
			run.arrival.pet = "different"
			check(battle.Escape)
			run.arrival.pet, run.arrival.item, run.escapeEncounters = "", 42, true
			check(battle.Attack)
			run.arrival.pet, run.arrival.item = baby.Name, 0
			ft.babyCaptureAttempts = 4
			check(battle.Escape)
			ft.babyCaptureAttempts = 0
			run.patrolEncounter = nil
			check(battle.Escape)
			run.patrolEncounter = area
		}
		check(battle.Capture)
		if ft.cmd == nil || (ft.cmd.Target != baby.Slot && (companionLevel != 1 || ft.cmd.Target != other.Slot)) {
			t.Errorf("expected a matching baby, got %+v", ft.cmd)
			return
		}
		resolveCapture(4, false)
	})
}

// Inject the battle result to isolate settlement from capture probability.
func TestArrivalCaptureCredit(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		level                   int
		wrongTarget             bool
		freeSlots               int
		success                 bool
		wantAttempts, wantAdded int
		wantDone                bool
	}{
		{"other species", 1, true, 1, true, 0, 1, false},
		{"older pet", 2, false, 1, true, 0, 1, false},
		{"failed attempt", 1, false, 1, false, 1, 0, false},
		{"full bag", 1, false, 0, true, 1, 0, false},
		{"last slot", 1, false, 1, true, 1, 1, true},
		{"target acquired", 1, false, 2, true, 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, _, program := ledgerResident(t, w, "on")
				w.startResidentScript(e, program)
				run := e.aiActor.resident.script
				foe := enemyFighter(w, game.Battle.Enemies[983], tc.level, battle.EnemySlot(0))
				run.arrival = &arrivalJob{arrivalTarget: arrivalTarget{pet: foe.Name}}
				if tc.wrongTarget {
					run.arrival.pet = "different"
				}
				run.patrolEncounter = game.Battle.AreaAt(e.floor, e.x, e.y)
				w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, run.patrolEncounter)
				if e.fight == nil {
					t.Error("encounter did not start")
					return
				}
				for e.pets.freeCount() > tc.freeSlots {
					w.addPet(e, &Pet{})
				}
				before := e.pets.freeCount()
				if before != tc.freeSlots {
					t.Errorf("free slots=%d, want %d", before, tc.freeSlots)
					return
				}
				w.afterTurn(e, []battle.Event{{Kind: battle.Capture, Actor: e.fight.slot, Target: foe.Slot, OK: tc.success}})
				added := before - e.pets.freeCount()
				done := run.arrival.done(w, e, run)
				if run.huntAttempts != tc.wantAttempts || added != tc.wantAdded || done != tc.wantDone {
					t.Errorf("attempts=%d added=%d done=%t, want %d %d %t", run.huntAttempts, added, done, tc.wantAttempts, tc.wantAdded, tc.wantDone)
				}
			})
		})
	}
}

func TestArrivalFinalBattle(t *testing.T) {
	for _, tc := range []struct {
		name                string
		caught              bool
		successes, failures int
	}{
		{"caught at limit", true, 1, 0},
		{"attempts exhausted", false, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, _, p := ledgerResident(t, w, "on")
				w.observeResidentWorkLedger(e)
				w.startResidentScript(e, p)
				w.observeResidentWorkLedger(e)
				r := e.aiActor.resident
				run := r.script
				// Arrival continues after the last instruction. The last
				// battle's capture must count before the trip limit applies.
				run.pc = len(run.script.Code)
				run.arrival = &arrivalJob{arrivalTarget: arrivalTarget{pet: "绿龟"}}
				run.huntBattles, run.huntAttempts, run.huntCaught = 12, 4, tc.caught
				w.stepResidentScript(e)
				s := w.aiActors.arrivals
				if r.script != nil || s.CaptureTrips != 1 || s.CaptureBattles != 12 || s.Attempts != 4 || s.Caught != tc.successes {
					t.Errorf("active=%t stats=%+v", r.script != nil, s)
				}
				x := r.workLedger.find(residentTierShort, "script:"+p.ID)
				want := residentWorkPaused
				if tc.caught {
					want = residentWorkDone
				}
				if x == nil || x.Status != want || x.Successes != tc.successes || x.Failures != tc.failures {
					t.Errorf("unexpected final battle ledger entry %+v", x)
				}
			})
		})
	}
}

func TestArrivalCheckpointBoundary(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, p := ledgerResident(t, w, "on")
		w.startResidentScript(e, p)
		run := e.aiActor.resident.script
		run.pc = len(p.Code) - 1
		cp := w.aiActorSnapshot(e, e.char).ScriptCheckpoint
		if cp == nil || cp.Resident == nil || len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].PC != run.pc {
			t.Errorf("missing last instruction in snapshot: %+v", cp)
		}

		// The route has ended. Neither saving nor pausing the hunt
		// should offer the final instruction as a way to resume it.
		run.pc++
		run.arrival = &arrivalJob{arrivalTarget: arrivalTarget{pet: "绿龟"}}
		run.huntAttempts = 1
		if cp := w.aiActorSnapshot(e, e.char).ScriptCheckpoint; cp != nil {
			t.Errorf("saved ordinary script checkpoint during hunt: %+v", cp)
		}
		if cp := w.residentScriptCheckpoint(e, run, true); cp != nil {
			t.Errorf("offered ordinary script checkpoint during hunt: %+v", cp)
		}
	})
}

func arrivalHunter(t *testing.T, w *World, target arrivalTarget) *entity {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return nil
	}
	w.EnableAIResidentExpeditions()
	profile := w.aiActors.profiles[aiCompanionProfiles]
	profile.char.Level, profile.char.Charm, profile.char.Dex = 100, 100, 100
	e := w.placeAIActor(profile, target.floor, target.x, target.y)
	e.char.HP = -1
	pet := w.petAt(e, e.pets.Battle)
	pet.Level, pet.Vital, pet.Str, pet.Dex, pet.VariableAI = 80, 18000, 26000, 20000, 10000
	pet.HP = w.petMaxHP(pet)
	return e
}

func TestCaptureRouteEligibility(t *testing.T) {
	p := &activities.Script{ID: "s2-2cbe4a03c967", Category: "抓宠", Folder: "捕捉脚本 › 捉宠"}
	if !residentScriptTrialReady(p) {
		t.Fatal("verified capture route unavailable")
	}
	p.ID = "unverified"
	if residentScriptTrialReady(p) || residentTrialInstructions(p, true) {
		t.Fatal("unverified directions offered as an autonomous hunt")
	}
	p.Category = "交通"
	if !residentScriptTrialReady(p) {
		t.Fatal("transport route hidden")
	}
}

// Start at each destination with a strong resident. These seeds exercise
// non-target encounters with and without a later catch, without filtering rolls.
func TestArrivalStationary(t *testing.T) {
	for _, tc := range []struct {
		id          string
		seed        uint64
		noSightings bool
	}{
		{id: "s2-0a4f0100af8b", seed: 10},
		{id: "s2-4e9a8b133002", seed: 4},
		{id: "s2-33d64ef9e996", seed: 44},
		{id: "s2-2cbe4a03c967", seed: 10},
		{id: "s2-a9745c49ca22-walk", seed: 10},
		{id: "s2-5669ce64c8c1", seed: 10},
		{id: "s2-4125771eecf0-walk", seed: 7},
		{id: "s2-4125771eecf0-walk", seed: 10, noSightings: true},
	} {
		name := tc.id
		if tc.noSightings {
			name += "/no-sightings"
		}
		t.Run(name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				target := arrivalTargets[tc.id]
				e := arrivalHunter(t, w, target)
				if e == nil {
					return
				}
				e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 1
				w.rnd = rand.New(rand.NewPCG(763, tc.seed))
				w.startResidentScript(e, &activities.Script{ID: tc.id, Category: "抓宠", Code: [][]string{{"end"}}})
				r := e.aiActor.resident
				run := r.script
				slot, before := e.pets.free(), e.pets.freeCount()
				roster := e.pets.Pets
				// The interpreter, not the test, must switch from travel to hunting.
				if !run.escapeEncounters || run.arrival != nil {
					t.Error("expected travel escape policy")
					return
				}
				w.stepResidentScript(e)
				if r.script != run || run.arrival == nil || run.escapeEncounters || !run.catch || run.catchLevel != 1 || run.catchNames != target.pet {
					t.Error("arrival rejected")
					return
				}
				// Advance the stationary timer, resolving each battle before the next tick.
				for range 25 {
					now = now.Add(10 * time.Second)
					w.stepResidentScript(e)
					if r.script != run {
						break
					}
					for turn := 0; turn < 20 && e.fight != nil; turn++ {
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
					}
					if e.fight != nil {
						t.Error("battle did not finish")
						return
					}
					if !target.at(e) {
						t.Error("stationary hunt moved away from its destination")
						return
					}
					if run.huntSightings == 0 && (run.huntAttempts != 0 || run.huntCaught || e.pets.freeCount() != before) {
						t.Error("non-target encounter attempted or credited a capture")
						return
					}
				}
				s := w.aiActors.arrivals
				if tc.noSightings {
					if r.script != nil || s.CaptureTrips != 1 || s.CaptureBattles != 12 || s.Sightings != 0 ||
						s.Attempts != 0 || s.Caught != 0 || e.pets.Pets != roster {
						t.Errorf("expected 12 battles without capture or roster changes: %+v", s)
					}
					return
				}
				if r.script != nil || s.CaptureTrips != 1 || s.CaptureBattles <= s.Sightings || s.Sightings < 1 || s.Attempts < 1 || s.Caught != 1 {
					t.Errorf("expected non-target encounters then one successful hunt: %+v", s)
				}
				if caught := w.petAt(e, slot); caught == nil || caught.Level != 1 || caught.Name != target.pet || e.pets.freeCount() != before-1 {
					t.Errorf("expected one new level 1 %s in slot %d", target.pet, slot)
				}
			})
		})
	}
}

func TestArrivalTravelDuration(t *testing.T) {
	p := &activities.Script{ID: "s2-392e810fe6d3", Category: "素材"}
	check := func(want time.Duration) {
		t.Helper()
		if got := residentScriptDuration(p); got != want {
			t.Errorf("duration %v, want %v", got, want)
		}
	}
	for range 334 {
		p.Code = append(p.Code, []string{"walkpos", "1", "2"})
	}
	for range 17 {
		p.Code = append(p.Code, []string{"waitmap", "1"})
	}
	check(394 * time.Second)
	p.RunMinutes = 3
	check(3 * time.Minute)
	p.RunMinutes = 0
	p.Category = "交通"
	check(5 * time.Minute)
	p.Category = "素材"
	p.Code = p.Code[:120]
	check(5 * time.Minute)
	for range 1300 {
		p.Code = append(p.Code, []string{"walkpos", "1", "2"})
	}
	check(20 * time.Minute)
}

func TestArrivalTravelThreshold(t *testing.T) {
	// With a minute reserved for arrival, only the 241st walk exceeds
	// the default budget. Waiting for a map does not count as walking.
	code := [][]string{{"waitmap", "100"}}
	for range 241 {
		code = append(code, []string{"walkpos", "1", "2"})
	}
	check := func(id, category string, walks, minutes int, want time.Duration) {
		t.Helper()
		p := &activities.Script{ID: id, Category: category, Code: code[:walks+1], RunMinutes: minutes}
		if got := residentScriptDuration(p); got != want {
			t.Errorf("%s %s with %d walks and RunMinutes=%d: got %v, want %v", id, category, walks, minutes, got, want)
		}
	}
	for id, target := range arrivalTargets {
		category, other := "素材", "抓宠"
		if target.pet != "" {
			category, other = other, category
		}
		check(id, category, 240, 0, 5*time.Minute)
		check(id, category, 241, 0, 301*time.Second)
		check(id, category, 241, 2, 2*time.Minute)
		check(id, other, 241, 0, 5*time.Minute)
	}
	for _, category := range []string{"抓宠", "素材"} {
		check("unknown", category, 241, 0, 5*time.Minute)
	}
}
