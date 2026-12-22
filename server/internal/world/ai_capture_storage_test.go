package world

import (
	"encoding/json"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestCaptureStorageTrip(t *testing.T) {
	for _, scenario := range []string{"resume", "refilled-after-deposit", "timeout-after-deposit", "replaced-after-deposit", "free-en-route", "free-in-shop", "short-in-shop", "exact-in-shop", "full-in-shop", "replaced-script", "swapped", "standby", "alternate", "short-by-one", "pool-full", "timeout"} {
		t.Run(scenario, func(t *testing.T) { testCaptureStorageTrip(t, scenario) })
	}
}

func testCaptureStorageTrip(t *testing.T, scenario string) {
	w, _, g := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		r.circuit = &samugirCircuit
		w.aiActors.adaptiveTraining = true
		delete(w.floors[e.floor], e.id)
		e.floor, e.x, e.y = 1000, 86, 98
		w.floors[e.floor][e.id] = e
		p.ID, p.Category, p.Floor = "s2-0a4f0100af8b", "抓宠", 1000
		w.aiActors.scripts[p.ID] = p
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{1000: {{program: p, anchor: activities.Point{86, 98}, trial: true}}}
		e.char.Gold, e.char.MP = 100000, 1000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 100, 100, 100
		for i := range e.pets.Pets {
			if e.pets.Pets[i] != nil {
				continue
			}
			pet := w.petFromEnemy(g.Battle.Enemies[95])
			pet.Owner, pet.Level, pet.HP = e.char.ID, 1, 20
			pet.TempNo, pet.Rare, pet.LimitLevel = 95, 0, 0
			e.pets.Pets[i] = pet
		}
		e.pets.Standby = 30
		if w.captureStorageSlot(e, p) >= 0 {
			t.Error("standby pet selected")
		}
		e.pets.Standby = 14
		e.char.Gold = w.residentCashReserve(e)
		if w.captureStorageSlot(e, p) >= 0 {
			t.Error("would spend reserve")
		}
		e.char.Gold = 100000
		slot := w.captureStorageSlot(e, p)
		if slot != 4 {
			t.Errorf("expected slot 4, got %d; clerk=%v", slot, w.residentPetStorageClerk(e) != nil)
			return
		}
		pet := e.pets.Pets[4]
		pet.EventPet = true
		if w.captureStorageSlot(e, p) >= 0 {
			t.Error("event pet selected")
		}
		pet.EventPet = false
		p.Code = [][]string{{"waitmap", "100", "60"}, {"end"}}
		if offer, _ := w.residentScriptOffer(e, residentDecisionState{Level: 50}); offer != p {
			t.Error("selected capture route was not offered")
		}
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) {
			probe, pets := *e, *e.pets
			pets.Pets[4] = nil
			probe.pets = &pets
			t.Errorf("no trip: %v %v", w.arrivalDeparture(&probe, p), w.scriptShortfalls(&probe, p))
			return
		}
		if r.captureStorage == nil || r.captureStorage.pet != pet {
			t.Error("expected pending trip for slot 4")
			return
		}
		switch scenario {
		case "refilled-after-deposit", "timeout-after-deposit", "replaced-after-deposit":
			cost := petPoolCost(e)
			for i := 0; i < 110 && r.captureStorage != nil && len(e.pets.Pool) == 0; i++ {
				*now = now.Add(time.Second)
				w.stepCaptureStorage(e)
			}
			if r.captureStorage == nil || r.script != nil || e.pets.free() != slot ||
				len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != 100000-cost {
				t.Error("expected one paid deposit before the return trip")
				return
			}
			if scenario != "refilled-after-deposit" {
				// The deposit committed before the trip was canceled. Its cooldown
				// must outlast the shorter retry delay for an aborted trip.
				roster, cooldown := e.pets.Pets, now.Add(2*time.Hour)
				if scenario == "timeout-after-deposit" {
					*now = r.captureStorage.until
				} else {
					// Reload the same ID while the original trip is still valid.
					replacement := *p
					w.aiActors.scripts[p.ID] = &replacement
				}
				for i := 0; i < 2; i++ {
					if w.stepCaptureStorage(e) || r.captureStorage != nil || r.script != nil ||
						e.pets.Pets != roster || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet ||
						e.char.Gold != 100000-cost || !r.nextBackupStorage.Equal(cooldown) {
						t.Errorf("step %d: canceled return must preserve the paid deposit and cooldown without departing", i+1)
						return
					}
				}
				return
			}
			replacement := *pet
			replacement.Owner = e.char.ID
			e.pets.Pets[slot] = &replacement
			roster := e.pets.Pets
			if w.stepCaptureStorage(e) || r.captureStorage != nil || r.script != nil ||
				e.pets.Pets != roster || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != 100000-cost {
				t.Error("refilled roster must cancel departure without another deposit or charge")
			}
			return
		}
		switch scenario {
		case "free-in-shop", "short-in-shop", "exact-in-shop", "full-in-shop":
			for i := 0; i < 110 && r.captureStorage != nil && e.floor != r.circuit.petShopFloor; i++ {
				*now = now.Add(time.Second)
				w.stepCaptureStorage(e)
			}
			if e.floor != r.circuit.petShopFloor || r.captureStorage == nil || r.script != nil ||
				e.pets.free() >= 0 || e.pets.Pets[slot] != pet || len(e.pets.Pool) != 0 || e.char.Gold != 100000 {
				t.Error("expected to enter the shop with a full roster before depositing")
				return
			}
		}
		vacancy := scenario == "free-en-route" || scenario == "free-in-shop"
		if vacancy {
			// A different slot opened before the clerk could take the selected pet.
			e.pets.Pets[3] = nil
		} else if scenario == "exact-in-shop" {
			e.char.Gold = w.residentProtectedGold(e) + petPoolCost(e)
		} else if scenario != "resume" {
			switch scenario {
			case "replaced-script":
				replacement := *p
				w.aiActors.scripts[p.ID] = &replacement
			case "swapped":
				replacement := *pet
				e.pets.Pets[4] = &replacement
			case "standby":
				e.pets.Standby |= 1 << slot
			case "alternate":
				// Protect the selected pet and make another eligible en route.
				e.pets.Standby |= 1 << slot
				e.pets.Standby &^= 1 << 3
				if got := w.captureStorageSlot(e, p); got != 3 {
					t.Errorf("expected alternate slot 3, got %d", got)
					return
				}
			case "short-by-one", "short-in-shop":
				e.char.Gold = w.residentProtectedGold(e) + petPoolCost(e) - 1
			case "pool-full", "full-in-shop":
				e.pets.Pool = make([]*Pet, poolLimit(e))
			case "timeout":
				*now = now.Add(3 * time.Minute)
			}
			before, gold, roster := len(e.pets.Pool), e.char.Gold, e.pets.Pets
			for i := 0; i < 2; i++ {
				if w.stepCaptureStorage(e) || r.captureStorage != nil || r.script != nil || e.pets.free() >= 0 ||
					len(e.pets.Pool) != before || e.char.Gold != gold || e.pets.Pets != roster {
					t.Errorf("step %d: stale trip must not pay, deposit or depart", i+1)
					return
				}
			}
			return
		}
		roster, gold := e.pets.Pets, e.char.Gold
		for i := 0; i < 110 && r.captureStorage != nil; i++ {
			*now = now.Add(time.Second)
			w.stepCaptureStorage(e)
		}
		if r.script == nil || r.script.entryID != p.ID || r.script.script != p {
			t.Errorf("goal lost at %d/%d: %s", e.x, e.y, e.aiActor.goal)
			return
		}
		active := r.script
		if w.stepCaptureStorage(e) || r.script != active {
			t.Error("finished trip must not restart the script")
		}
		if vacancy {
			if r.captureStorage != nil || e.floor != 1000 || e.pets.Pets != roster || len(e.pets.Pool) != 0 || e.char.Gold != gold {
				t.Error("existing vacancy must allow departure without storing or charging")
			}
			return
		}
		if r.captureStorage != nil || e.floor != 1000 || e.pets.free() != 4 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != pet || e.char.Gold != gold-petPoolCost(e) {
			t.Errorf("trip=%v at %d/%d/%d gold=%d pool=%d goal=%s", r.captureStorage != nil, e.floor, e.x, e.y, e.char.Gold, len(e.pets.Pool), e.aiActor.goal)
		}
	})
}

func TestCaptureStorageSelection(t *testing.T) {
	testCaptureStorageHunt(t, checkCaptureStorageSelection)
}

func TestCaptureStorageThroughReload(t *testing.T) {
	testCaptureStorageHunt(t, nil)
}

func testCaptureStorageHunt(t *testing.T, checkSelection func(*testing.T, *World, *entity, *activities.Script)) {
	testCaptureStorageAt(t, arrivalTarget{floor: 1000, x: 86, y: 98}, checkSelection)
}
func testCaptureStorageAt(t *testing.T, start arrivalTarget, checkSelection func(*testing.T, *World, *entity, *activities.Script)) {
	const id = "s2-0a4f0100af8b"
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the generated script catalog")
	}
	g := testWorldGame(t)
	if start.floor == fishingVillage && os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") != "" {
		var err error
		g, err = data.Load(os.Getenv("STONEAGE_TEST_DATA"))
		if err != nil {
			t.Fatal(err)
		}
		if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "storage.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	open := func() *World {
		w := New(g, db, slog.Default(), 1)
		t.Cleanup(func() { w.Flush(8 * time.Second); close(w.saves) })
		return w
	}
	w := open()
	e := arrivalHunter(t, w, start)
	if e == nil {
		return
	}
	if _, err := w.LoadAIResidentScripts(catalog); err != nil {
		t.Fatal(err)
	}
	w.aiActors.workLedger = residentLedgerOn
	p := w.aiActors.scripts[id]
	if p == nil {
		t.Fatal("missing green turtle route")
	}
	r := e.aiActor.resident
	if start.floor != fishingVillage {
		r.circuit = &samugirCircuit
	}
	w.aiActors.adaptiveTraining = true
	now := w.now()
	w.now = func() time.Time { return now }
	e.char.Gold, e.char.MP = 100000, 1000
	e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
	for i, pet := range e.pets.Pets {
		if pet == nil {
			pet = w.petFromEnemy(g.Battle.Enemies[95])
			pet.Owner, pet.Level, pet.HP = e.char.ID, 1, 20
			pet.TempNo, pet.Rare, pet.LimitLevel = 95, 0, 0
			e.pets.Pets[i] = pet
		}
	}
	e.pets.Standby = 14
	stored := e.pets.Pets[4]
	stored.Level = 2 // Distinguish the deposit without protecting it with a nickname.
	residentID := e.char.ID
	cost := petPoolCost(e)
	w.observeResidentWorkLedger(e)
	if checkSelection != nil {
		checkSelection(t, w, e, p)
		return
	}
	if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: id}) || r.captureStorage == nil {
		t.Fatalf("no deposit trip, slot %d, %v %v", w.captureStorageSlot(e, p), w.arrivalDeparture(e, p), w.scriptShortfalls(e, p))
	}
	for range 110 {
		if r.captureStorage == nil {
			break
		}
		now = now.Add(time.Second)
		w.stepCaptureStorage(e)
	}
	if r.captureStorage != nil || r.script == nil || r.script.script != p || e.pets.free() != 4 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != stored || e.char.Gold != 100000-cost {
		t.Fatalf("deposit or resume failed at %d/%d/%d: %s", e.floor, e.x, e.y, e.aiActor.goal)
	}
	w.observeResidentWorkLedger(e)
	run := r.script
	w.Rules.EncounterRate = 1
	w.rnd = rand.New(rand.NewPCG(836, 1))
	for range 3000 {
		now = now.Add(200 * time.Millisecond)
		e.stepTokens = 2
		e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
		if e.fight != nil {
			w.aiBattleCommands(e)
			w.tryResolve(e.fight.room)
			continue
		}
		w.stepResidentScript(e)
		if r.script != run || run.arrival != nil {
			break
		}
	}
	if r.script != run || run.arrival == nil || !run.arrival.at(e) {
		t.Fatalf("travel ended at %d/%d/%d: %s", e.floor, e.x, e.y, r.review)
	}
	if x := r.workLedger.find(residentTierShort, "script:"+id); x == nil || x.Successes != 0 || x.Status == residentWorkDone || e.pets.free() != 4 {
		t.Fatalf("expected an open hunt without credit at arrival: %+v", x)
	}
	// Use the stationary encounter sequence from TestArrivalStationary.
	w.rnd = rand.New(rand.NewPCG(763, 10))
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
	}
	w.observeResidentWorkLedger(e)
	if r.script != nil || w.aiActors.arrivals.Caught != 1 {
		t.Fatalf("capture failed: %+v %s", w.aiActors.arrivals, r.review)
	}
	check := func(e *entity) {
		t.Helper()
		pet := e.pets.Pets[4]
		if e.char.ID != residentID || pet == nil || pet.Name != "绿龟" || pet.Level != 1 || len(e.pets.Pool) != 1 || e.pets.Pool[0] == nil || e.pets.Pool[0].Level != 2 || e.pets.Pool[0].TempNo != stored.TempNo {
			t.Fatal("expected the turtle and the deposited pet")
		}
		r := e.aiActor.resident
		if r.workLedger == nil {
			t.Fatal("missing work ledger")
		}
		points := r.milestones["pet-acquired:"+strconv.Itoa(pet.TempNo)]
		x := r.workLedger.find(residentTierShort, "script:"+id)
		if x == nil || x.Successes != 1 || x.Status != residentWorkDone || points != 3 {
			t.Fatalf("credit mismatch: %+v points %d", x, points)
		}
	}
	check(e)
	w.saveAIActor(e)
	if !w.Flush(8 * time.Second) {
		t.Fatal("save did not flush")
	}
	next := open()
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	next.aiActors.workLedger = residentLedgerOn
	a := next.aiActors.profiles[aiCompanionProfiles]
	reloaded := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	next.observeResidentWorkLedger(reloaded)
	check(reloaded)
}

// Select from the entire catalog before isolating the two offers for comparison.
func checkCaptureStorageSelection(t *testing.T, w *World, e *entity, turtle *activities.Script) {
	t.Helper()
	const rival = "s2-032faac2d882" // 加克拉, same village and start as 绿龟
	r := e.aiActor.resident
	if r.intent.Goal != "" || r.script != nil || r.captureStorage != nil || e.pets.free() >= 0 {
		t.Fatal("expected a full roster without an assigned goal")
	}
	w.chooseResidentIntent(e)
	selected := residentSelectedBid(r.intent)
	if selected.Goal != "quest" || selected.Script == "" || r.intent.Ranking[1].Goal != "script" || r.intent.Ranking[1].Script != rival {
		t.Fatalf("unexpected village ranking: %+v", r.intent.Ranking)
	}

	starts := w.aiActors.scriptStarts[e.floor]
	state := w.residentDecisionState(e)
	score := func(id string) float64 {
		t.Helper()
		defer func() { w.aiActors.scriptStarts[e.floor] = starts }()
		for _, entry := range starts {
			if entry.program.ID == id {
				w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{entry}
				offer, value := w.residentScriptOffer(e, state)
				if offer != entry.program || value <= 0 {
					t.Fatalf("route %s was ineligible", id)
				}
				return value
			}
		}
		t.Fatalf("missing village start for %s", id)
		return 0
	}
	a, b := score(turtle.ID), score(rival)
	if a != b || rival >= turtle.ID {
		t.Fatalf("expected the smaller script ID to break a tie, turtle %v rival %v", a, b)
	}
	if !w.stepResidentSelectedSkill(e) || r.script == nil || r.script.script.ID != selected.Script || r.captureStorage != nil {
		t.Fatal("expected the selected quest to start without a deposit trip")
	}
	t.Logf("turtle and rival scored %v, script offer %s, started quest %s", a, rival, selected.Script)
}

func TestCaptureStorageFullTick(t *testing.T) {
	// Ranking can record skipped scripts. Keep those side effects out of
	// the resident that takes the native step.
	var first, rival residentBid
	testCaptureStorageHunt(t, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		w.chooseResidentIntent(e)
		ranking := e.aiActor.resident.intent.Ranking
		if ranking == nil {
			t.Fatal("missing full catalog ranking")
		}
		first, rival = ranking[0], ranking[1]
		if first.Goal != "quest" || first.Quest != "adult-rite" || first.Script == "" ||
			rival.Goal != "script" || rival.Script != "s2-032faac2d882" {
			t.Fatalf("unexpected full catalog ranking: %+v", ranking)
		}
	})
	testCaptureStorageHunt(t, func(t *testing.T, w *World, e *entity, turtle *activities.Script) {
		r := e.aiActor.resident
		if r.intent.Goal != "" || r.script != nil || r.captureStorage != nil || e.pets.free() >= 0 {
			t.Fatal("expected a full roster without an assigned goal")
		}
		gold, roster, pool := e.char.Gold, e.pets.Pets, len(e.pets.Pool)
		x, y := e.x, e.y
		w.stepAIResident(e)
		w.observeResidentWorkLedger(e)
		if r.script != nil || r.intent.Ranking != nil || e.aiActor.goal != "成人礼 · 找仪式审判官接成人礼" || (e.x == x && e.y == y) {
			t.Fatalf("expected native rite movement before script selection, goal=%s at %d,%d", e.aiActor.goal, e.x, e.y)
		}
		if r.captureStorage != nil || e.char.Gold != gold || e.pets.Pets != roster || len(e.pets.Pool) != pool {
			t.Fatal("losing hunt triggered storage or changed gold or roster")
		}
		if r.workLedger == nil {
			t.Fatal("missing work ledger")
		}
		for _, id := range []string{turtle.ID, rival.Script} {
			if _, ok := r.scriptExperience[id]; ok {
				t.Errorf("losing hunt %s gained script experience", id)
			}
			if x := r.workLedger.find(residentTierShort, "script:"+id); x != nil && (x.Successes != 0 || x.Status == residentWorkDone) {
				t.Errorf("losing hunt %s received credit: %+v", id, x)
			}
		}
		t.Logf("first %s (%s), native step %s at %d,%d", first.Quest, first.Script, e.aiActor.goal, e.x, e.y)
	})
}

// A new permit purchase must not displace the main quest. A resident
// carrying a permit or ore already has a mine trip to finish.
func TestCaptureStorageMineCommitment(t *testing.T) {
	for _, item := range []int{2477, 2471} {
		testCaptureStorageHunt(t, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
			if e.eventDone(4) || w.hasItem(e, 2477) || w.hasItem(e, 2471) {
				t.Fatal("expected an uncommitted resident before the rite")
			}
			w.addItem(e.inv, w.newItem(w.game.Items[item]))
			w.chooseResidentIntent(e)
			if bid := residentSelectedBid(e.aiActor.resident.intent); bid.Quest != mineID || bid.Goal != "quest" {
				t.Fatalf("item %d should retain mine priority, got %s %s", item, bid.Goal, bid.Quest)
			}
		})
	}
}

func TestCaptureStorageMountAndTrainee(t *testing.T) {
	testCaptureStorageHunt(t, func(t *testing.T, w *World, e *entity, p *activities.Script) {
		e.char.Sprite = 100005
		spare := e.pets.Pets[4]
		if w.captureStorageSlot(e, p) != 4 {
			t.Fatal("expected one spare")
		}
		r := e.aiActor.resident
		r.previousBattlePet = spare
		if w.captureStorageSlot(e, p) != -1 {
			t.Fatal("stored veteran during practice")
		}
		r.previousBattlePet = nil
		spare.Sprite = 100327
		if w.captureStorageSlot(e, p) != -1 {
			t.Fatal("stored first compatible mount")
		}
		e.pets.Standby &^= 1 << 3
		if w.captureStorageSlot(e, p) != 3 {
			t.Fatal("did not choose other spare")
		}
	})
}

func TestCaptureStorageFirstMountRoute(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: 3000, x: 87, y: 96}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		const id = "s2-62552fec1720"
		p := w.aiActors.scripts[id]
		if p == nil {
			t.Fatal("missing program")
		}
		target, ok := arrivalFor(p)
		if !ok {
			t.Fatal("missing 贝鲁卡")
		}
		e.char.Sprite = 100005
		if !w.residentFirstMountRoute(e, target) {
			t.Fatal("no matching mount")
		}
		other := target
		other.pet = "绿龟"
		if w.residentFirstMountRoute(e, other) {
			t.Fatal("counted unrelated species")
		}
		e.pets.Pool = append(e.pets.Pool, &Pet{Sprite: 100327, Level: 1})
		if w.residentFirstMountRoute(e, target) {
			t.Fatal("ignored stored mount")
		}
		e.pets.Pool = nil
		for _, entry := range w.aiActors.scriptStarts[e.floor] {
			if entry.program != p {
				continue
			}
			w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{entry}
			state := w.residentDecisionState(e)
			state.PetLevel = state.Level
			e.aiActor.resident.disposition.Style = "旅行"
			if offer, score := w.residentScriptOffer(e, state); offer != p || score <= 0 {
				t.Fatalf("strong veteran suppressed mount hunt: trial=%v ready=%v score=%v", entry.trial, w.residentScriptReady(e, p), score)
			}
			r := e.aiActor.resident
			before, cost, spare := e.char.Gold, petPoolCost(e), e.pets.Pets[4]
			if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: id}) || r.captureStorage == nil {
				t.Fatalf("no trip: %s", e.aiActor.goal)
			}
			now := w.now()
			w.now = func() time.Time { return now }
			for range 110 {
				if r.captureStorage == nil {
					break
				}
				now = now.Add(time.Second)
				w.stepCaptureStorage(e)
			}
			if r.captureStorage != nil || r.script == nil || r.script.script != p || r.circuit != &samugirCircuit || len(e.pets.Pool) != 1 || e.pets.Pool[0] != spare || e.char.Gold != before-cost {
				t.Fatalf("deposit/resume at %d/%d/%d: %s cost=%d", e.floor, e.x, e.y, e.aiActor.goal, before-e.char.Gold)
			}
			return
		}
		t.Fatal("no 加加 start")
	})
}

func TestCaptureStorageMountFlight(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: 2000, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		e.char.Sprite = 100005
		r := e.aiActor.resident
		if r.circuit.villageFloor != fishingVillage {
			t.Fatal("expected fishing resident")
		}
		p := w.aiActors.scripts[jiajiaMountFlight]
		if p == nil {
			t.Fatal("missing flight")
		}
		for _, plan := range residentActivities {
			e.setEventDone(plan.Event)
		}
		def, price := w.residentScriptFeatherQuote(e, 3000)
		if def == nil || price <= 0 {
			t.Fatalf("no quote: %v", price)
		}
		before := e.char.Gold
		state := w.residentDecisionState(e)
		spare, rate := e.pets.Pets[4], w.Rules.EncounterRate
		e.pets.Pets[4], w.Rules.EncounterRate = nil, 0
		if _, _, goal := w.residentTransportOpportunity(e, p, state); goal == jiajiaMountHunt {
			t.Fatal("no encounters with a free slot")
		}
		e.pets.Pets[4], w.Rules.EncounterRate = spare, rate
		old := e.inv[data.EquipSlots]
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[2609])
		if _, _, goal := w.residentTransportOpportunity(e, p, state); goal != "" {
			t.Fatal("paid trip carrying a warp blocker")
		}
		e.inv[data.EquipSlots] = old
		e.char.Gold = w.residentProtectedGold(e) + price + petPoolCost(e) - 1
		if _, _, goal := w.residentTransportOpportunity(e, p, state); goal == jiajiaMountHunt {
			t.Fatal("flight without enough deposit funds")
		}
		e.char.Gold = before
		value, reason, obj := w.residentTransportOpportunity(e, p, state)
		if obj != jiajiaMountHunt || value <= 0 {
			t.Fatalf("no flight %q %s %v %v ready=%v", obj, reason, value, def.Argument, w.residentScriptReady(e, p))
		}
		if offer, score := w.residentScriptOffer(e, state); offer != p {
			t.Fatalf("flight did not win: %p score %v", offer, score)
		}
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) {
			t.Fatalf("cannot start: %s", e.aiActor.goal)
		}
		if r.script == nil || r.script.ledgerQuest() != "" || !w.suspendResidentScript(e, "途中暂停") || !w.resumeResidentScript(e) || r.script == nil || r.script.travelQuest != jiajiaMountHunt || r.script.ledgerQuest() != "" {
			t.Fatal("lost mount booking or created quest credit across checkpoint")
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for range 400 {
			now = now.Add(time.Second)
			if r.script != nil && r.script.script.ID == jiajiaMountHunt {
				break
			}
			if r.script != nil {
				w.stepResidentScript(e)
			} else if r.captureStorage != nil {
				w.stepCaptureStorage(e)
			} else if !w.stepResidentSelectedSkill(e) {
				break
			}
		}
		if r.script == nil || r.script.script.ID != jiajiaMountHunt || len(e.pets.Pool) != 1 || before-e.char.Gold != price+petPoolCost(e) {
			t.Fatalf("at %d/%d/%d goal=%s review=%s selected=%s debit=%d want=%d", e.floor, e.x, e.y, e.aiActor.goal, r.review, residentSelectedBid(r.intent).Script, before-e.char.Gold, price+petPoolCost(e))
		}
		w.observeResidentWorkLedger(e)
		run := r.script
		w.Rules.EncounterRate = 1
		w.rnd = rand.New(rand.NewPCG(836, 1))
		guard := kinzoBattle.guard(w, &entity{floor: kinzoBattle.floor}, kinzoBattle.point)
		if guard == nil {
			t.Fatal("missing bridge guard")
		}
		challenged := false
		for range 3000 {
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = 2
			e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if e.fight != nil {
				if e.fight.room.npc == guard {
					challenged = true
				}
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
				continue
			}
			w.stepResidentScript(e)
			if r.script != run || run.arrival != nil {
				break
			}
		}
		if !challenged || !guard.hidden() {
			t.Errorf("expected native Kinzo victory, pc=%d attempted=%v review=%s", run.pc, run.bridgeAttempted, r.review)
		}
		if r.script != run || run.arrival == nil || !run.arrival.at(e) {
			t.Fatalf("travel ended %d/%d/%d pc=%d reason=%v %s", e.floor, e.x, e.y, run.pc, run.retryReason, e.aiActor.goal)
		}
		w.rnd = rand.New(rand.NewPCG(763, 10))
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
		}
		w.observeResidentWorkLedger(e)
		pet := e.pets.Pets[4]
		if pet == nil || pet.Name != "贝鲁卡" || pet.Level != 1 || w.aiActors.arrivals.Caught != 1 {
			t.Fatalf("not caught: %+v", w.aiActors.arrivals)
		}
		if x := r.workLedger.find(residentTierShort, "script:"+jiajiaMountHunt); x == nil || x.Successes != 1 || x.Status != residentWorkDone {
			t.Fatalf("capture credit: %+v", x)
		}
		// A newly caught pet gains loyalty through native experience. Do not
		// inject food or spend points before it would actually help in combat.
		loyalty := w.petLoyalty(e, pet)
		if loyalty >= 100 {
			t.Fatal("expected a newborn below the riding threshold")
		}
		w.maintainAIActorMount(e)
		if e.pets.Ride >= 0 || w.residentMountValue(e, pet) >= w.residentMountValue(e, nil) {
			t.Fatal("weak newborn should not displace the stronger unmounted build")
		}
		// Separate growth simulation: no claim that this replay earned the XP.
		for pet.Level < e.char.Level && e.pets.Ride < 0 {
			xp := w.game.Battle.NextLevelExp(pet.Level) - pet.Exp
			if xp <= 0 || w.petGainExp(e, pet, xp) != 1 {
				t.Fatalf("unexpected XP step at %d", pet.Level)
			}
			pet.HP = w.petMaxHP(pet)
			if pet.Level == 16 || pet.Level == 25 || pet.Level == 55 {
				target := w.residentPetPracticeTarget(e, pet)
				w.Rules.ShareExp = true
				if pet.Level == 25 {
					w.placeOnFloor(e, fishingVillage, 91, 90, 0)
					old := e.pets.Battle
					veteran := w.petAt(e, old)
					course := e.pets.LearnRide
					e.pets.LearnRide = 26
					if w.residentPetPracticeTarget(e, pet) > pet.Level {
						t.Fatal("promising only beyond the course limit")
					}
					e.pets.LearnRide = course
					r.retryTrainingRoute = w.now().Add(time.Minute)
					if w.residentPetPracticeOffer(e) == 4 {
						t.Fatal("bypassed Abu route cooldown")
					}
					r.retryTrainingRoute = time.Time{}
					if w.residentPetPracticeOffer(e) != 4 || e.pets.Battle != old {
						t.Fatal("missing supervised village handoff or changed veteran in preview")
					}
					health := veteran.HP
					veteran.HP = w.petMaxHP(veteran)/2 - 1
					if w.residentPetPracticeOffer(e) == 4 {
						t.Fatal("cannot restore injured veteran")
					}
					veteran.HP = health
					r.intent = residentIntent{Goal: "script", Until: w.now().Add(30 * time.Second), Ranking: &[13]residentBid{{Goal: "script", Script: "missing"}, {Goal: "pet"}}}
					if w.stepResidentSelectedSkill(e) || e.pets.Battle != old || r.practicePet != nil {
						t.Fatal("fallback bid must not replace veteran")
					}
					r.intent.Goal = "pet"
					if !w.stepResidentSelectedSkill(e) || e.pets.Battle != 4 || r.previousBattlePet != veteran || w.residentAbuPetPractice(e).target != 29 {
						t.Fatal("did not hand off to Abu")
					}
					sprite := veteran.Sprite
					veteran.Sprite = pet.Sprite
					if w.rideInfo(e, veteran) != "ok" || w.residentMountValue(e, veteran) <= w.residentMountValue(e, nil) {
						t.Fatal("fixture needs a tempting veteran mount")
					}
					w.maintainAIActorMount(e)
					if e.pets.Ride >= 0 {
						t.Fatal("mounted the reserved veteran")
					}
					veteran.Sprite = sprite
					w.improveResidentBattlePet(e)
					if e.pets.Battle != 4 || !w.stepResidentSelectedSkill(e) || r.destination != r.circuit.leaveVillage[r.doorOffset] {
						t.Fatalf("not heading to Abu: %s, destination %+v", e.aiActor.goal, r.destination)
					}
					e.pets.LearnRide = 26
					w.improveResidentBattlePet(e)
					if r.practicePet != nil || e.pets.Battle != old {
						t.Fatal("veteran not restored after course change")
					}
					e.pets.LearnRide = course
				}
				if pet.Level == 55 {
					if _, area := w.residentPetPracticeAnchor(e, 55); area != nil || w.residentMountAbuReady(e, 4) {
						t.Fatal("low XP area should be rejected")
					}
					if os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") != "" {
						checkMountCamp(t, w, e, pet, &now)
					}
				}
				if target <= pet.Level || w.residentTrainee(e, false) == 4 {
					t.Fatalf("late mount target %d at Lv%d", target, pet.Level)
				}
			}

			w.maintainAIActorMount(e)
		}
		t.Logf("贝鲁卡 loyalty %d -> %d, first ride at simulated level %d, mounted %d on foot %d without loyalty food", loyalty, w.petLoyalty(e, pet), pet.Level, w.residentMountValue(e, pet), w.residentMountValue(e, nil))
		if e.pets.Ride != 4 || w.residentMountValue(e, pet) <= w.residentMountValue(e, nil) {
			t.Fatal("expected a beneficial mount after growth")
		}
	})
}

// After the synthetic setup, use native encounters and field rations only.
func checkMountCamp(t *testing.T, w *World, e *entity, pet *Pet, now *time.Time) {
	original := *pet
	if err := w.EnableResidentBBS(); err != nil {
		t.Fatal(err)
	}
	t.Helper()
	r := e.aiActor.resident
	stop, ok := w.residentMountCamp(e, 4)
	if !ok || w.residentPetPracticeOffer(e) != 4 {
		t.Fatalf("no camp: %+v npc %t veteran %d battle %d floor %d retry %v ready %v", stop, w.fishingTrainingTransport() != nil, w.residentBabyForPractice(e), e.pets.Battle, e.floor, now.Before(r.retryTrainingRoute), w.residentTrainingTransportReady(e))
	}
	if stop.encounter != 478 {
		t.Fatalf("unexpected stop: %s", stop.name)
	}
	r.downGuard.blocked = map[int]time.Time{stop.encounter: now.Add(time.Minute)}
	if alt, ok := w.residentMountCamp(e, 4); ok && alt.encounter == stop.encounter {
		t.Fatal("ignored recent loss")
	}
	r.downGuard.blocked = nil
	gold := e.char.Gold
	o := w.campSupplyOffer(e, pet)
	if o.shop == nil || o.good.def.ID != 1501 || o.count != campDoses || w.countItem(e, 1501) != 0 {
		t.Fatalf("bad quote %+v free=%d", o, w.freeBagSlots(e))
	}
	checkCampSupplyLimits(t, w, e, pet, o)
	old := e.pets.Battle
	r.intent, r.nextIntent = residentIntent{}, time.Time{}
	decisions, purchased, spent, orders := 0, 0, 0, 0
	for range 2500 {
		*now = now.Add(200 * time.Millisecond)
		e.stepTokens = 2
		e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
		if e.fight != nil {
			w.aiBattleCommands(e)
			w.tryResolve(e.fight.room)
			continue
		}
		if pet.Level > 55 {
			break
		}
		previous := r.intent.Until
		before, cash := w.countItem(e, 1501), e.char.Gold
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		if e.floor == fishingVillage && e.pets.Battle != old {
			t.Fatal("early swap")
		}
		w.stepAIResident(e)
		w.observeResidentWorkLedger(e)
		if r.intent.Goal == "pet" && r.intent.Until.After(previous) {
			decisions++
		}
		if delta := w.countItem(e, 1501) - before; delta > 0 && e.floor == r.circuit.clinicFloor {
			orders++
			purchased += delta
			spent += cash - e.char.Gold
		}
	}
	t.Logf("camp %s at %d/%d/%d level %d xp %d HP %d battle %d pet decisions %d orders %d bought %d spent %d total %d stock %d", stop.name, e.floor, e.x, e.y, pet.Level, pet.Exp, pet.HP, e.pets.Battle, decisions, orders, purchased, spent, gold-e.char.Gold, w.countItem(e, 1501))
	if decisions < 2 || e.floor != stop.floor || e.pets.Battle != 4 || pet.Level != 56 || orders != 1 || purchased != o.count || spent != purchased*o.good.price || w.countItem(e, 1501) >= purchased {
		t.Fatal("missing native level-up or field recovery")
	}
	checkCampReader(t, w, e, original, old, stop)
	r.petChoiceRoom = &battleRoom{pvp: true}
	if _, ok := w.residentMountCamp(e, 4); ok {
		t.Fatal("camp practice in PvP")
	}
	r.petChoiceRoom = nil
	hp, bag := pet.HP, e.inv
	pet.HP, e.inv = w.petMaxHP(pet)/2, &inventory{}
	if _, ok := w.residentMountCamp(e, 4); ok {
		t.Fatal("continued without field care")
	}
	pet.HP, e.inv = hp, bag
	// Simulate a retreat encounter while the old training intent is live.
	r.returning = true
	r.petChoiceRoom = &battleRoom{practiceArea: w.trainingTransportArea(stop)}
	w.improveResidentBattlePet(e)
	if e.pets.Battle != old || r.practicePet != nil || r.mountCampArea != 0 || r.previousBattlePet != nil {
		t.Fatal("veteran not restored during retreat")
	}
	r.returning, r.petChoiceRoom = false, nil
	r.intent = residentIntent{}
}

func checkCampSupplyLimits(t *testing.T, w *World, e *entity, pet *Pet, o residentSupplyPurchase) {
	t.Helper()
	r := e.aiActor.resident
	gold, bag := e.char.Gold, e.inv
	line := supplyLine{category: supplyCamp, campPet: pet, shop: o.shop, good: o.good, count: o.count}
	count := func() int {
		n, why := w.supplyLineCount(e, r.circuit, line)
		if why != "" {
			t.Fatal(why)
		}
		return n
	}
	e.char.Gold = w.residentProtectedGold(e) + o.good.price*8
	if count() != 1 {
		t.Fatal("quote did not shrink with budget")
	}
	e.char.Gold = w.residentProtectedGold(e)
	if count() != 0 {
		t.Fatal("spent emergency reserve")
	}
	e.char.Gold = gold
	r.returning = true
	if count() != 0 {
		t.Fatal("stale trip")
	}
	r.returning = false
	e.inv = &inventory{}
	for i := range campDoses {
		e.inv[data.EquipSlots+i] = w.newItem(o.good.def)
	}
	if count() != 0 {
		t.Fatal("restocked despite existing medicine")
	}
	for i := data.EquipSlots; i < data.ItemSlots-8; i++ {
		e.inv[i] = w.newItem(w.game.Items[2344])
	}
	if w.campSupplyOffer(e, pet).shop != nil {
		t.Fatal("spent reserved loot slots")
	}
	e.inv = &inventory{}
	for i := range campDoses {
		e.inv[data.EquipSlots+i] = w.newItem(w.game.Items[2347])
	}
	if q := w.campSupplyOffer(e, pet); q.count <= 0 || q.count >= campDoses {
		t.Fatalf("ignored meat strength: %d", q.count)
	}
	if sale := w.residentMeatOffer(e, r.circuit.marketFloor, false); sale.shop != nil {
		t.Fatal("sold practice rations")
	}
	market := *e
	market.floor = r.circuit.marketFloor
	r.returning = true
	if sale := w.residentMeatOffer(&market, r.circuit.marketFloor, false); sale.shop != nil || !r.returning || count() != 0 {
		t.Fatal("return trip sold rations, changed return state or authorized a purchase")
	}
	e.inv[data.EquipSlots+campDoses] = w.newItem(w.game.Items[2344])
	if sale := w.residentMeatOffer(&market, r.circuit.marketFloor, false); sale.shop == nil || sale.slot != data.EquipSlots+campDoses {
		t.Fatalf("did not sell the weakest surplus: %+v", sale)
	}
	market.char.Gold = 0
	if sale := w.residentMeatOffer(&market, r.circuit.marketFloor, false); sale.shop == nil || sale.batchTotal <= sale.total {
		t.Fatal("blocked emergency sale")
	}
	r.returning = false
	e.char.Gold, e.inv = gold, bag
}

func checkCampReader(t *testing.T, w *World, e *entity, original Pet, old int, stop trainingTransportStop) {
	t.Helper()
	if !w.Flush(5 * time.Second) {
		t.Fatal("save timeout")
	}
	if err := w.EnableResidentBBS(); err != nil {
		t.Fatal(err)
	}
	peer, actor, r, bag := *e, *e.aiActor, *e.aiActor.resident, *e.pets
	peer.aiActor, actor.resident, peer.pets = &actor, &r, &bag
	peer.floor, peer.x, peer.y = fishingVillage, 107, 81
	bag.Pets[4], bag.Battle = &original, old
	r.mountCampArea, r.previousBattlePet, r.practicePet, r.petChoiceRoom = 0, nil, nil, nil
	if w.campReference(&peer, 4, stop) != 0 {
		t.Fatal("reused own post")
	}
	actor.key = "camp-reader"
	id := w.campReference(&peer, 4, stop)
	if id == 0 {
		t.Fatalf("no camp post reused: posts=%d trial=%+v build=%+v", len(w.aiActors.bbs.posts), r.campTrial, w.residentTrainingLoadout(residentWithBattlePet(&peer, 4)))
	}
	r.trainingRide, r.retryTrainingRoute, r.intent = residentTrainingRide{}, time.Time{}, residentIntent{}
	rank := func() residentBid {
		for _, b := range w.rankResidentActions(&peer, w.residentDecisionState(&peer)) {
			if b.Goal == "pet" {
				return b
			}
		}
		return residentBid{}
	}
	learned := rank()
	if !strings.Contains(learned.Reason, "同类宠升级实战帖 #"+strconv.Itoa(id)) {
		t.Fatalf("peer ignored post %+v, offer=%d", learned, w.residentPetPracticeOffer(&peer))
	}
	board := w.aiActors.bbs
	w.aiActors.bbs = nil
	baseline := rank()
	w.aiActors.bbs = board
	if learned.Rate-baseline.Rate < 0.249 || learned.Rate-baseline.Rate > 0.251 {
		t.Fatalf("scores %v vs %v", learned, baseline)
	}
	t.Logf("peer used #%d after reload, %.2f -> %.2f", id, baseline.Rate, learned.Rate)
	r.downGuard.blocked = map[int]time.Time{stop.encounter: w.now().Add(time.Minute)}
	if strings.Contains(rank().Reason, "同类宠升级实战帖") {
		t.Fatal("ignored reader loss")
	}
	r.downGuard.blocked = nil
	for _, p := range board.posts {
		if p.ID == id {
			created := p.Created
			p.Created -= int64(residentBBSFresh / time.Second)
			if w.campReference(&peer, 4, stop) != 0 {
				t.Fatal("expired advice")
			}
			p.Created = created
			p.Event.Camp.Build.PetHealth += 10000
			if w.campReference(&peer, 4, stop) != 0 {
				t.Fatal("reader too weak")
			}
			p.Event.Camp.Build.PetHealth -= 10000
		}
	}
	original.Level++
	if w.campReference(&peer, 4, stop) != 0 {
		t.Fatal("wrong level")
	}
	original.Level--
	stop.encounter++
	if w.campReference(&peer, 4, stop) != 0 {
		t.Fatal("wrong area")
	}
}

func TestCaptureStorageFordMount(t *testing.T) {
	for _, leg := range fordMountLegs {
		t.Run(leg.id, func(t *testing.T) {
			caught := 0
			for seed := 0; seed < 4; seed++ {
				testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
					r := e.aiActor.resident
					p := w.aiActors.scripts[leg.id]
					if p == nil {
						t.Fatalf("missing mount program, flight %v walk %v", w.aiActors.scripts[fordMountFlight] != nil, w.aiActors.scripts[leg.source] != nil)
					}
					for _, plan := range residentActivities {
						e.setEventDone(plan.Event)
					}
					target, _ := arrivalFor(p)
					for sprite := 100000; sprite < 100100; sprite++ {
						e.char.Sprite = sprite
						if w.residentFirstMountRoute(e, target) {
							break
						}
					}
					if !w.residentFirstMountRoute(e, target) {
						t.Fatal("no compatible sprite")
					}
					def, price := w.residentScriptFeatherQuote(e, 5000)
					if def == nil || price <= 0 {
						t.Fatal("no quote")
					}
					before := e.char.Gold
					cost := petPoolCost(e) + price
					old := e.inv[data.EquipSlots]
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[2609])
					if w.residentScriptReady(e, p) || w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("storage with blocked flight")
					}
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[2517])
					if w.residentSeaReturnReady(e) || w.residentScriptTripReady(e, p) || w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("departed without safe return for quest crystal")
					}
					other := e.inv[data.EquipSlots+1]
					for _, def := range w.game.Items {
						if def != nil && w.residentReturnFeatherValid(e, def) {
							e.inv[data.EquipSlots+1] = w.newItem(def)
							break
						}
					}
					if !w.residentSeaReturnReady(e) || w.residentScriptTripReady(e, p) || w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("return feather cannot bypass protected log 1")
					}
					e.inv[data.EquipSlots+1] = other
					e.inv[data.EquipSlots] = old
					e.char.Gold = w.residentProtectedGold(e) + cost - 1
					if w.residentScriptReady(e, p) || w.captureStorageSlot(e, p) >= 0 {
						t.Fatal("unfunded trip")
					}
					e.char.Gold = before
					if seed >= 2 {
						for i := data.EquipSlots; i < data.ItemSlots; i++ {
							e.inv[i] = w.newItem(w.game.Items[1568])
						}
						if w.captureStorageSlot(e, p) >= 0 || w.residentScriptReady(e, p) || w.residentScriptTripReady(e, p) || w.beginCaptureStorage(e, p) || e.char.Gold != before {
							t.Fatal("full bag without ticket")
						}
						if seed == 2 {
							e.inv[data.ItemSlots-1] = nil
						} else {
							e.inv[data.ItemSlots-1] = w.newItem(def)
							cost -= price
						}
					}
					deposit := e.pets.Pets[4]
					if seed == 1 {
						deposit.Owner = e.char.ID + 1
						if w.captureStorageSlot(e, p) >= 0 {
							t.Fatal("foreign owner")
						}
						deposit.Owner = 0
						deposit.CommissionID = 42
						if w.captureStorageSlot(e, p) >= 0 {
							t.Fatal("commission")
						}
						deposit.CommissionID = 0
						r.practicePet = deposit
						if w.captureStorageSlot(e, p) >= 0 {
							t.Fatal("trainee")
						}
						r.practicePet = nil
						if !w.residentPetSaleProtected(e, 4) || w.captureStorageSlot(e, p) != 4 {
							t.Fatal("personal storage only")
						}
					}
					if offer, rate := w.residentScriptOffer(e, w.residentDecisionState(e)); offer != p {
						t.Fatalf("expected %s, no offer=%t, score=%v", p.ID, offer == nil, rate)
					}
					if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) || r.captureStorage == nil {
						t.Fatalf("no trip: %s ready=%v depart=%v slot=%d trial=%v", e.aiActor.goal, w.residentScriptReady(e, p), w.fordMountDeparture(e, p), w.captureStorageSlot(e, p), residentScriptTrialReady(p))
					}
					now := w.now()
					w.now = func() time.Time { return now }
					w.Rules.EncounterRate = 1
					w.rnd = rand.New(rand.NewPCG(836, 1))
					resumed := false
					for range 3200 {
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
						if !resumed && e.floor == 5000 && seed == 0 {
							// Read the actual synchronous item-use snapshot, not one
							// taken later by a voluntary suspension.
							if !w.Flush(5 * time.Second) {
								t.Fatal("landing flush")
							}
							raw, err := w.db.GetKV(t.Context(), e.aiActor.key)
							var saved aiActorSave
							if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.ScriptCheckpoint == nil || saved.Floor != 5000 || saved.Gold != before-cost {
								t.Fatal("missing paid landing snapshot")
							}
							cp := saved.ScriptCheckpoint
							if cp.Resident == nil || len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].PC != r.script.pc {
								t.Fatalf("paid cursor mismatch at %d", r.script.pc)
							}
							if !w.suspendResidentScript(e, "飞行后暂停") {
								t.Fatal("pause")
							}
							r.scriptCheckpoint = cp
							if !w.resumeResidentScript(e) || r.script == nil || r.script.entryID != p.ID {
								t.Fatal("lost paid flight")
							}
							resumed = true
						}
						w.stepResidentScript(e)
					}
					if seed == 0 && !resumed {
						t.Fatal("missing landing")
					}
					t.Logf("%s sprite=%d floor=%d/%d/%d stored=%d cost=%d want=%d goal=%s", target.pet, e.char.Sprite, e.floor, e.x, e.y, len(e.pets.Pool), before-e.char.Gold, cost, e.aiActor.goal)
					if r.script == nil || r.script.arrival == nil || !target.at(e) || len(e.pets.Pool) != 1 || before-e.char.Gold != cost {
						t.Fatalf("arrival failed: %s", r.review)
					}
					run := r.script
					if seed >= 2 && w.freeBagSlots(e) != 1 {
						t.Fatal("flight did not restore inventory slot")
					}
					if seed == 1 && (e.pets.Pool[0] != deposit || deposit.Owner != 0) {
						t.Fatal("deposit changed identity")
					}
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
					if pet == nil && !run.huntCaught && run.huntBattles >= 90 {
						return
					}
					if pet == nil || pet.Level != 1 || pet.Name != target.pet || w.aiActors.arrivals.Caught != 1 {
						t.Fatalf("not caught %+v", w.aiActors.arrivals)
					}
					caught++
				})
			}
			if caught == 0 {
				t.Fatal("no capture across four trips")
			}

		})
	}
}

func TestResidentMountFlightDefersIntermediateSave(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		w.saveAIActor(e)
		p := e.aiActor
		start := p.char.Floor
		if start == 5000 {
			t.Fatal("unexpected landing")
		}
		ok := w.settleMountFlight(e, func() bool {
			e.floor = 5000
			w.save(e)
			if p.char.Floor != start {
				t.Error("persisted landing before debit")
			}
			w.itemsChanged(e)
			if p.char.Floor != start {
				t.Error("persisted inventory before cursor")
			}
			return true
		})
		if !ok || p.settlingMountFlight || p.char.Floor != 5000 {
			t.Error("missing settlement")
		}
		if w.settleMountFlight(e, func() bool { return false }) || p.settlingMountFlight {
			t.Error("failed use left save guard active")
		}
		e.floor = start
		w.save(e)
		if p.char.Floor != start {
			t.Error("later save lost")
		}
	})
}
