package world

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestNativeBukeScriptDepositsOnlyAnIdlePet(t *testing.T) {
	base, pack, catalog := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if base == "" || pack == "" || catalog == "" {
		t.Skip("set original data, fishing area data and native catalog")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "resident.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.Default(), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		script := w.aiActors.scripts["assa-442d4c71223a"]
		if script == nil || !residentScriptTrialReady(script) {
			t.Error("expected a translated native storage program")
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 2000, 75, 56)
		e.char.Level, e.char.Gold = 30, 2000
		if w.residentScriptTripReady(e, script) {
			t.Error("a resident without a Buke should not walk to the store")
		}
		battlePet := e.pets.Pets[e.pets.Battle]
		enemy := game.Battle.Enemies[95]
		if enemy == nil || game.Battle.Temps[enemy.TempNo].Name != "布克布克" {
			t.Error("missing native Buke enemy definition")
			return
		}
		buke := w.petFromEnemy(enemy)
		buke.Owner = e.char.ID
		slot := e.pets.free()
		e.pets.Pets[slot] = buke
		e.pets.Standby |= 1 << slot
		if w.residentScriptTripReady(e, script) {
			t.Error("a Buke marked standby should be kept on hand")
		}
		e.pets.Standby &^= 1 << slot
		startGold := e.char.Gold
		e.char.Gold = w.residentCashReserve(e)
		if w.residentScriptTripReady(e, script) {
			t.Error("storage would spend the treatment reserve")
		}
		e.char.Gold = startGold
		if !w.residentScriptTripReady(e, script) {
			t.Error("eligible pet and affordable native fee should permit storage")
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.RecordAIHistory = true
		w.startResidentScript(e, script)
		for i := 0; i < 100 && p.resident.script != nil; i++ {
			now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		o := p.resident.scriptExperience[script.ID]
		if e.floor != 2003 || e.pets.Pets[slot] != nil || len(e.pets.Pool) != 1 || e.pets.Pool[0] != buke ||
			w.petAt(e, e.pets.Battle) != battlePet || e.char.Gold != startGold-petPoolCost(e) ||
			!o.Useful || o.StoredPets != 1 || o.SpentPets != 0 || len(o.Pets) != 0 {
			t.Errorf("floor=%d position=(%d,%d) carried=%v stored=%d gold=%d outcome=%+v goal=%q",
				e.floor, e.x, e.y, e.pets.Pets[slot] != nil, len(e.pets.Pool), e.char.Gold, o, p.goal)
			t.Log(p.history)
		}
	})
}

func TestNativeWhiteStoneScriptUsesOnePreparedPetMerge(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("set STONEAGE_SCRIPT_TEST_DATA to the native catalog")
	}
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		script := w.aiActors.scripts["assa-9d2a4c311d06"]
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 1009, 25, 24)
		pet := e.pets.Pets[0]
		pet.TempNo, pet.Skills[0] = 112, residentCraftSkill
		now := w.now()
		w.now = func() time.Time { return now }
		materials := []*data.ItemDef{g.Items[11826], g.Items[11836], g.Items[11846]}
		for _, material := range materials {
			w.addItem(e.inv, w.newItem(material))
		}
		w.startResidentScript(e, script)
		run := p.resident.script
		for i := range script.Code {
			if script.Line(i) == 101 {
				run.pc = i
				break
			}
		}
		chosen, returned := uint64(0), uint64(0)
		for seed := uint64(1); seed <= 200; seed++ {
			w.rnd = rand.New(rand.NewPCG(seed, seed+9901))
			id := w.mergeItem(&entity{}, materials, pet)
			if chosen == 0 && id == 2111 {
				chosen = seed
			}
			if returned == 0 && (id == 11826 || id == 11836 || id == 11846) {
				returned = seed
			}
			if chosen != 0 && returned != 0 {
				break
			}
		}
		if chosen == 0 {
			t.Error("native recipe probe did not produce a white stone shoe")
			return
		}
		w.rnd = rand.New(rand.NewPCG(chosen, chosen+9901))
		w.stepResidentScript(e)
		w.stepResidentScript(e)
		if e.magic.Material[2] < 2 || e.magic.Material[3] < 2 || e.magic.Material[4] < 2 {
			t.Error("the resident's completed recipe did not credit bone, fang and leather")
		}
		if w.countItem(e, 2111) != 1 || p.resident.script != nil {
			t.Error("white stone script should produce a native shoe and finish after one attempt")
		}
		for _, material := range materials {
			if w.countItem(e, material.ID) != 0 {
				t.Errorf("material %d was not consumed by the native merge", material.ID)
			}
		}
		if returned == 0 {
			t.Error("could not reproduce a native merge returning a material")
			return
		}
		for _, material := range materials {
			w.addItem(e.inv, w.newItem(material))
		}
		now = now.Add(2 * time.Second)
		w.rnd = rand.New(rand.NewPCG(returned, returned+9901))
		if reason := w.residentScriptCraft(e, true, []string{"2111", "112|34", "11826", "11836", "11846"}); reason != "" {
			t.Errorf("native merge failure should still settle the materials: %s", reason)
			return
		}
		sample := p.resident.craftExperience[residentCraftKey(2111, pet.TempNo)]
		if sample.Attempts != 2 || sample.Successes != 1 || sample.PricedAttempts != 2 ||
			sample.SaleValue != w.residentBuybackQuote(e, g.Items[2111]) || sample.RecoveredValue <= 0 ||
			w.countItem(e, 2111) != 1 {
			t.Errorf("returned material should offset loss without counting as a second shoe: %+v", sample)
		}
	})
}

func TestResidentScriptChecksOriginalCoordinateBranch(t *testing.T) {
	w := &World{}
	e := &entity{x: 25, y: 17}
	run := &residentScriptRun{}
	for _, test := range []struct {
		args         []string
		match, valid bool
	}{
		{[]string{"座标", "!=", "25", "17", "-4"}, false, true},
		{[]string{"坐标", "!=", "25", "18", "-4"}, true, true},
		{[]string{"座标", "=", "25", "17", "-4"}, true, true},
		{[]string{"坐标", "<", "25", "17", "-4"}, false, false},
	} {
		match, target, valid := w.residentScriptCondition(e, run, "check", test.args)
		if match != test.match || valid != test.valid || (valid && target != "-4") {
			t.Errorf("coordinate branch %v: got %v, %q, %v", test.args, match, target, valid)
		}
	}
}

func TestUploadedWhiteStoneScriptBuysFromNativeCounter(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("set STONEAGE_SCRIPT_TEST_DATA to the compiled script catalog")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		script := w.aiActors.scripts["assa-9d2a4c311d06"]
		if script == nil {
			t.Error("white stone shoe script missing")
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 1009, 25, 17)
		e.char.Gold = 100000
		w.startResidentScript(e, script)
		for i := range script.Code {
			if script.Line(i) == 52 {
				p.resident.script.pc = i
				break
			}
		}
		for range 15 {
			if p.resident.script == nil || w.countItem(e, 11826) != 0 {
				break
			}
			w.stepResidentScript(e)
			now = now.Add(time.Second)
		}
		if w.countItem(e, 11826) != 1 || e.char.Gold >= 100000 {
			t.Error("script should buy one beast bone at the real two-tile counter and pay its native quote")
		}
	})
}

func TestNativeScriptCatalogCompilesAndReportsUnmappedStep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scripts.json")
	if err := os.WriteFile(path, []byte(`{
		"version":2,"programs":[{
			"id":"review-test","title":"原生脚本测试","aliases":["old-reference"],
			"source_lines":[10,11,12,13,14,15],
			"steps":[["combat.escape_wild","1"],["flow.jump","+2"],["flow.exit"],[],
				["review.required","moveitem","待核对背包格"],["flow.finish"]]
		}]
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	w, _, _ := setup(t)
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if count, err := w.LoadAIResidentScripts(path); err != nil || count != 1 {
			t.Errorf("load native library: got %d, %v", count, err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 67, 61)
		w.startResidentScript(e, w.aiActors.scripts["old-reference"])
		w.stepResidentScript(e)
		if p.resident.script != nil || p.resident.review != "" {
			t.Error("known unmapped instructions must pause without model retries")
		}
		for _, entry := range p.history {
			if entry.Kind == "脚本待修" && strings.Contains(entry.Text, "第 14 行") &&
				strings.Contains(entry.Text, "moveitem") {
				return
			}
		}
		t.Error("missing native review record with original line and operation")
	})
}

func TestResidentScriptRetriesFiveTimesWithoutReplayingNativeActions(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 67, 61)
		program := &activities.Script{ID: "test-retry", Title: "失败重试", Code: [][]string{
			{"walkpos", "67", "61"},
			{"walkpos", "999", "999"},
		}}
		w.startResidentScript(e, program)
		for attempt := 1; attempt <= 5; attempt++ {
			active := w.stepResidentScript(e)
			if attempt < 5 && (!active || p.resident.script.pc != 1 || p.resident.script.retries != attempt || p.resident.review != "") {
				t.Errorf("attempt %d changed the failed line or escalated early", attempt)
				return
			}
			if attempt < 5 {
				status := p.resident.script.status(now)
				if status.RetryCount != attempt || status.WaitSeconds == 0 || !strings.Contains(status.Step, "目标坐标") {
					t.Errorf("missing live retry details: %+v", status)
				}
			}
			now = now.Add(5 * time.Second)
		}
		if p.resident.script != nil || w.aiActors.activeScriptTrials != 0 || !strings.Contains(p.resident.review, "第 2 行") {
			t.Errorf("fifth failure did not release the run and report the actual line: %q", p.resident.review)
		}
		if strings.Contains(p.goal, "脚本第") {
			t.Error("paused script remained the current activity")
		}
	})
}

func TestResidentScriptDoesNotAdvanceAfterNativeQuestRefusal(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 30
		e := w.placeAIActor(p, adultRiteHall, 188, 12)
		e.setEventNow(4)
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[1236])
		}
		now := w.now()
		w.now = func() time.Time { return now }
		program := &activities.Script{ID: "test-native-refusal", Title: "领取仪玉", Code: [][]string{
			{"talk", "188", "13"},
			{"button", "是"},
			{"button", "OK"},
			{"log", "1"},
		}}
		w.startResidentScript(e, program)
		for i := 0; i < 3 && p.resident.script != nil && p.resident.script.retryReason == ""; i++ {
			w.stepResidentScript(e)
		}
		run := p.resident.script
		if run == nil || run.pc != 2 || !strings.Contains(run.retryReason, "道具栏空位") ||
			!strings.Contains(run.retryReason, "：「") || w.exBagEntries(e, 2417) != 0 || !e.eventNow(4) {
			t.Errorf("native refusal was not respected: run=%+v items=%d", run, w.exBagEntries(e, 2417))
			return
		}
		now = now.Add(4 * time.Second)
		w.stepResidentScript(e)
		if run.pc != 2 || run.retries != 2 || !strings.Contains(run.retryReason, "道具栏空位") || e.floor != adultRiteHall {
			t.Errorf("script advanced past the refused exchange: line=%d retries=%d reason=%q floor=%d", run.pc, run.retries, run.retryReason, e.floor)
		}
	})
}

func TestResidentUploadedScriptsReachNativeDestinations(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("set STONEAGE_SCRIPT_TEST_DATA to the generated uploaded script program catalog")
	}
	for title, destination := range map[string]int{
		"地城旅馆-135地雷洞": 60049, "地城旅馆-地城传送师": 7112, "达那-五兄弟": 31701,
		"渔村-卡坦": 1400, "渔村-加加（交通 1）": 3000, "渔村-卡鲁它那": 4000, "渔村-乌鲁力（交通 1）": 3300,
		"渔村-奇喀喀村": 3400, "渔村-柯奥村": 1100, "渔村-福村": 5000, "渔村-霍村": 1300,
		"渔村-萨村（交通 1）": 1000, "渔村-萨村（交通 2）": 1000, "渔村-乌鲁力（交通 2）": 3300, "渔村-加加（交通 2）": 3000,
		"渔村-塔姆塔姆": 3100, "加加村到进南海": 31501,
		"南岛关卡到奇努伊": 6000, "北海出口到霍特尔村": 1300,
		"渔村-金暴洞练级": 60054,
	} {
		t.Run(title, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				now := w.now()
				w.now = func() time.Time { return now }
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				if title == "加加村到进南海" || title == "渔村-金暴洞练级" {
					w.EnableAIResidentExpeditions()
				}
				var program *activities.Script
				for _, p := range w.aiActors.scripts {
					if p.Title == title {
						program = p
						break
					}
				}
				if program == nil {
					t.Error("uploaded trail not available")
					return
				}
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, program.Floor, program.Anchor[0], program.Anchor[1])
				featherTrip := program.StartFeather != 0
				if title == "渔村-金暴洞练级" {
					w.aiActors.adaptiveTraining = true
					if msg := w.assignResidentScript(e, program.ID); !strings.Contains(msg, "金飞航空机票") || p.resident.script != nil {
						t.Errorf("expected departure blocked by missing ticket, got %q", msg)
						return
					}
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[20148])
				}
				if featherTrip {
					e.char.Gold = 5000
					if w.residentScriptTripReady(e, program) {
						t.Error("resident cannot buy a 7500 feather with 5000")
					}
					e.char.Gold = 30_000
					if !w.residentScriptTripReady(e, program) {
						t.Error("resident should find native feather after setting a sufficient budget")
					}
				}
				w.Rules.EncounterRate = 0
				if _, nearby := w.residentScriptContext(e); len(nearby) == 0 || nearby[0].Purpose == "" {
					t.Error("nearby script choices should include their purpose")
				}
				if title == "渔村-金暴洞练级" {
					if msg := w.assignResidentScript(e, program.ID); !strings.HasPrefix(msg, "已安排居民试跑") {
						t.Errorf("expected departure with native ticket, got %q", msg)
						return
					}
				} else {
					w.startResidentScript(e, program)
				}
				wantLine := 1
				if title == "地城旅馆-135地雷洞" {
					wantLine = 0 // The imported initial map wait precedes the first source command.
				}
				if brief, _ := w.residentScriptContext(e); brief == nil || brief.Purpose == "" || brief.Title != title || brief.Line != wantLine || p.resident.script == nil || p.resident.script.pc != 0 {
					t.Errorf("resident context is missing the active script description: %+v", brief)
				}
				programCounter := 0
				for i := 0; i < 1600 && p.resident.script != nil; i++ {
					now = now.Add(200 * time.Millisecond)
					p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					e.stepTokens = 2
					programCounter = p.resident.script.pc + 1
					w.stepResidentScript(e)
				}
				if p.resident.script != nil || e.floor != destination || p.resident.review != "" {
					t.Errorf("uploaded trail failed at line %d, map %d (%d,%d): %s", programCounter, e.floor, e.x, e.y, p.resident.review)
				}
				if featherTrip && e.char.Gold != 22_500 {
					t.Errorf("feather trip paid %d, want exactly one native feather at 7500", 30_000-e.char.Gold)
				}
				if title == "渔村-金暴洞练级" && (e.x != 56 || e.y != 49 || e.inv[data.EquipSlots] != nil ||
					residentDungeonAt(e.floor) == nil || w.game.Battle.AreaAt(e.floor, e.x, e.y) == nil) {
					t.Errorf("the original practice point or native ticket use was not preserved: %d (%d,%d)", e.floor, e.x, e.y)
				}
				if title == "渔村-金暴洞练级" {
					w.placeOnFloor(e, 7000, 106, 49, 0)
					if !w.residentScriptTripReady(e, program) {
						t.Error("the route should continue from Eden without another ticket")
					}
					w.startResidentScript(e, program)
					e.stepTokens = 2
					p.nextStep, p.pacedStep = now, now
					w.stepResidentScript(e)
					if run := p.resident.script; run == nil || run.pc < 4 || run.retries != 0 {
						t.Error("the Eden entry did not skip the ticket step")
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic during resident route")
			}
		})
	}
}

func TestResidentGoldCaptureUsesNativeRouteAndProtectsScriptTarget(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{})
}

func TestResidentChoosesGoldCapture(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true})
}

func TestResidentGoldCaptureFullOnArrival(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{fillOnArrival: true})
}

func TestResidentChoosesGoldCaptureFullOnArrival(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, fillOnArrival: true})
}

func TestResidentChoosesGoldCaptureResumesAfterFullRoster(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, fillOnArrival: true, restoreRoom: true})
}

func TestResidentChoosesGoldCaptureWithMercyAfterFullRoster(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{
		autonomous: true, fillOnArrival: true, restoreRoom: true,
		rolled: true, trainedPet: true, mercy: true,
	})
}

func TestResidentGoldCaptureRestsOutmatchedPetWithFullRoster(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{
		autonomous: true, fillOnArrival: true, restoreRoom: true,
		rolled: true, trainedPet: true, mercy: true, restOnFull: true,
	})
}

func TestResidentChoosesGoldCaptureRetriesAfterFullRosterAndCounter(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{
		autonomous: true, fillOnArrival: true, restoreRoom: true,
		rolled: true, continueRolls: true, naturalReload: true, savePatrol: true, retryReload: true,
	})
}

func TestResidentChoosesGoldCaptureFromAreaGroup(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true})
}

func TestResidentGoldCaptureAboveScriptHP(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, expectEscape: true})
}

func TestResidentGoldCaptureAtScriptHP(t *testing.T) {
	t.Run("at limit", func(t *testing.T) {
		testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, targetHP: 69})
	})
	t.Run("one above", func(t *testing.T) {
		testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, targetHP: 70, expectEscape: true})
	})
}

func TestResidentGoldCapturePetRetarget(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) {
		testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, trainedPet: true})
	})
	for _, mode := range []string{"pet heal", "ration"} {
		for _, atLine := range []bool{false, true} {
			name := mode
			if atLine {
				name += " at capture line"
			}
			t.Run(name, func(t *testing.T) {
				testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, trainedPet: true, mercy: true, recovery: mode, atCaptureLine: atLine})
			})
		}
	}
	t.Run("mercy", func(t *testing.T) {
		testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, trainedPet: true, mercy: true})
	})
}

func TestResidentGoldCaptureCounterKillsBaby(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, continueRolls: true})
}

func TestResidentGoldCaptureNaturalReload(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, continueRolls: true, naturalReload: true})
}

func TestResidentGoldCaptureRetryAfterPatrol(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{
		autonomous: true, rolled: true, continueRolls: true, naturalReload: true, retryReload: true,
	})
}

func TestResidentGoldCaptureReloadAfterPatrol(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{
		autonomous: true, rolled: true, continueRolls: true, naturalReload: true, retryReload: true, savePatrol: true,
	})
}

func TestResidentGoldCaptureRetriesAfterReload(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, continueRolls: true, retryReload: true})
}

func TestResidentGoldCaptureRetriesAfterCounter(t *testing.T) {
	testResidentGoldCapture(t, goldCaptureCase{autonomous: true, rolled: true, continueRolls: true, retry: true})
}

func rollGoldCaptureGroup(t *testing.T, w *World, e *entity, area *data.EncountArea, target string) (*battle.Fighter, *battle.Fighter) {
	t.Helper()
	// Only group 1097 can supply 1645 here. Replay the same draw
	// without the ring first, without changing the actor's inventory.
	const seed = 11230
	group := w.game.Battle.Groups[1097]
	if group == nil || group.AppearItem != 20259 || !slices.Contains(area.Groups, 1097) || !slices.Contains(group.Enemies, 1645) {
		t.Error("expected the ring-gated group in area 877")
		return nil, nil
	}
	for _, id := range area.Groups {
		if g := w.game.Battle.Groups[id]; g != nil && id != 1097 && slices.Contains(g.Enemies, 1645) {
			t.Errorf("enemy 1645 also appears in group %d", id)
			return nil, nil
		}
	}
	withoutRing := w.encounterCharacter(e)
	withoutRing.HasItem = func(id int) bool { return id != 20259 && w.hasItem(e, id) }
	for _, spec := range battle.PickEnemies(w.game.Battle, area, rand.New(rand.NewPCG(seed, 1)), withoutRing) {
		if spec.Enemy.ID == 1645 {
			t.Error("rolled the rare baby without the ring")
			return nil, nil
		}
	}
	w.rnd = rand.New(rand.NewPCG(seed, 1))
	w.startBattle(e, area)
	if e.fight == nil {
		t.Error("area draw did not start a battle")
		return nil, nil
	}
	baby, other := e.fight.b.F[battle.EnemySlot(0)], e.fight.b.F[battle.EnemySlot(1)]
	if baby == nil || baby.Seed == nil || baby.Seed.EnemyID != 1645 || baby.Level != 1 || baby.Name != target ||
		other == nil || other.Seed == nil || other.Seed.EnemyID != 1953 || e.fight.b.F[battle.EnemySlot(2)] != nil {
		t.Error("expected group 1097 to spawn only the level-one target and its adult companion")
		return nil, nil
	}
	return baby, other
}

type goldCaptureCase struct {
	rolled        bool
	continueRolls bool
	retry         bool
	retryReload   bool
	naturalReload bool
	savePatrol    bool
	expectEscape  bool
	targetHP      int
	trainedPet    bool
	mercy         bool
	restOnFull    bool
	recovery      string
	atCaptureLine bool
	restoreRoom   bool
	autonomous    bool
	fillOnArrival bool
}

func testResidentGoldCapture(t *testing.T, scenario goldCaptureCase) {
	t.Helper()
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the generated script catalog")
	}
	// Drive all worlds manually. A running first world can tick after
	// Flush and overwrite the next world's save of the same resident.
	game := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "capture.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	newWorld := func() *World {
		next := New(game, db, slog.Default(), 1)
		t.Cleanup(func() {
			if !next.Flush(8 * time.Second) {
				t.Error("gold capture save did not flush")
			}
			close(next.saves)
		})
		return next
	}
	type petSlot struct {
		template, enemy int
		nickname        string
		owner           int64
		occupied        bool
	}
	roster := func(e *entity) (slots [PetSlots]petSlot) {
		for i, pet := range e.pets.Pets {
			if pet != nil {
				slots[i] = petSlot{pet.TempNo, pet.EnemyID, pet.FreeName, pet.Owner, true}
			}
		}
		return slots
	}
	var savedSlots [PetSlots]petSlot
	save := func(world *World, e *entity) {
		savedSlots = roster(e)
		world.saveAIActor(e)
	}
	w := newWorld()
	counterDir := -1
	var counterTime time.Time
	var patrolFloor int
	var patrolPoint activities.Point
	w.safe(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		program := w.aiActors.scripts[goldCaptureScriptID]
		if program == nil {
			t.Error("missing the adapted capture script")
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Charm, p.char.Dex = 120, 100, 100
		if scenario.rolled {
			// Give the isolated hunter enough stats to fight the adult unaided.
			p.char.Str, p.char.Tgh, p.char.Vital, p.char.Dex = 1800, 500, 500, 800
		}
		e := w.placeAIActor(p, program.Floor, program.Anchor[0], program.Anchor[1])
		e.inv[data.EquipSlots] = w.newItem(game.Items[20148])
		w.aiActors.workLedger = residentLedgerOn
		if scenario.autonomous {
			e.char.Gold, e.char.HP, e.char.MP = 30000, -1, 999
			p.resident.disposition.Style = "养宠"
			// An experienced hunter is choosing among the full catalog.
			p.resident.scriptExperience = map[string]residentScriptExperience{
				program.ID: {Useful: true, Pets: []string{"斑尼迪克"}, Seconds: 120, Until: w.now().Add(time.Hour)},
			}
			if offer, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); offer == program {
				t.Error("offered gold capture without the ring")
				return
			}
		} else if msg := w.assignResidentScript(e, program.ID); !strings.Contains(msg, game.Items[20259].Name) || p.resident.script != nil || !w.hasItem(e, 20148) {
			t.Errorf("missing ring should prevent departure and preserve the ticket: %q", msg)
			return
		}
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[20259])
		var empty []int
		for i, pet := range e.pets.Pets {
			if pet == nil {
				empty = append(empty, i)
				e.pets.Pets[i] = w.petFromEnemy(game.Battle.Enemies[95])
				e.pets.Pets[i].Owner = e.char.ID
				// Distinguish otherwise identical filler pets across reloads.
				e.pets.Pets[i].FreeName = "slot" + strconv.Itoa(i)
			}
		}
		// An autonomous offer reserves one more slot than explicit assignment.
		reserve := 0
		if scenario.autonomous {
			reserve = 1
		}
		if len(empty) <= reserve {
			t.Error("expected room for the capture fixture")
			return
		}
		for free, slot := range empty[:reserve+1] {
			before := e.pets.Pets
			if scenario.autonomous {
				if offer, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); offer == program {
					t.Errorf("offered gold capture with %d slots free", free)
					return
				}
			} else if msg := w.assignResidentScript(e, program.ID); !strings.Contains(msg, "空位") {
				t.Errorf("expected a full roster warning: %q", msg)
				return
			}
			if p.resident.script != nil || !w.hasItem(e, 20148) || !w.hasItem(e, 20259) || e.pets.Pets != before {
				t.Error("blocked hunt must preserve supplies and pets")
				return
			}
			e.pets.Pets[slot] = nil
		}
		before := e.pets.Pets
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		w.observeResidentWorkLedger(e)
		if scenario.autonomous {
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Script != program.ID || !w.runResidentScoredAction(e, bid) {
				t.Errorf("expected autonomous gold capture, got goal %q script %q", bid.Goal, bid.Script)
				return
			}
		} else {
			w.assignResidentScript(e, program.ID)
		}
		if p.resident.script == nil || p.resident.script.script != program {
			t.Error("gold capture did not start")
			return
		}
		w.observeResidentWorkLedger(e)
		checkGoldCaptureCredit(t, e, 0)
		for range 1800 {
			now = now.Add(200 * time.Millisecond)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.stepResidentScript(e)
			if p.resident.script == nil || p.resident.script.catch && p.resident.script.walk {
				break
			}
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if run := p.resident.script; run == nil || !run.catch || area == nil || area.Index != 877 ||
			e.inv[data.EquipSlots] != nil {
			t.Errorf("the capture script must reach the original rare spawn zone using the real ticket: floor %d, position (%d,%d), review %q", e.floor, e.x, e.y, p.resident.review)
			return
		}
		// A wild encounter without the requested species must leave room
		// available for the next encounter on the same script.
		run, strayRoster := p.resident.script, e.pets.Pets
		stray := enemyFighter(w, game.Battle.Enemies[309], 1, battle.EnemySlot(0))
		if stray.Name == run.catchNames || !stray.Seed.Capture || !w.canCapture(e, stray) {
			t.Error("expected a catchable non-target baby")
			return
		}
		stray.HP = 1
		// Keep random food drops from triggering recovery in the next fight.
		stray.Drops = nil
		w.startBattleEncounter(e, []*battle.Fighter{stray}, nil, nil, area)
		miss := e.fight
		if miss == nil {
			t.Error("could not start the non-target encounter")
			return
		}
		if scenario.naturalReload {
			if !w.soloGoldHunt(e, miss.room) {
				t.Error("expected a solo wild hunt")
				return
			}
			for _, excluded := range []*battleRoom{
				{practiceArea: area, npc: e},
				{practiceArea: area, pvp: true},
				{practiceArea: area, onEnd: func(string, []*entity) {}},
				{practiceArea: area, members: []*entity{e, {}}},
			} {
				if w.soloGoldHunt(e, excluded) {
					t.Error("hunt override reached a protected encounter")
				}
			}
			run.battleChosen = true
			if w.soloGoldHunt(e, miss.room) {
				t.Error("hunt override ignored locked battle pet")
			}
			run.battleChosen = false
			old := w.Rules.NoEscapeFloors
			w.Rules.NoEscapeFloors = append(slices.Clone(old), e.floor)
			if w.soloGoldHunt(e, miss.room) {
				t.Error("hunt override ignored no-escape floor")
			}
			w.Rules.NoEscapeFloors = old
		}
		// The resident leaves non-target encounters without changing script settings.
		for range 4 {
			w.aiBattleCommands(e)
			if run.escapeEncounters || miss.cmd == nil || miss.cmd.Kind != battle.Escape {
				t.Errorf("expected an escape from the non-target baby, got %+v", miss.cmd)
				return
			}
			now = now.Add(30 * time.Second)
			w.tryResolve(miss.room)
			if e.fight != miss {
				break
			}
		}
		if e.fight != nil || !stray.Alive() || p.resident.script != run || !run.catch || run.huntCaught ||
			!w.hasItem(e, 20259) || e.pets.Pets != strayRoster {
			t.Error("non-target battle must preserve the active hunt, ring and pet slots without capture credit")
			return
		}
		w.observeResidentWorkLedger(e)
		checkGoldCaptureCredit(t, e, 0)

		if scenario.rolled && scenario.trainedPet {
			pet := w.petAt(e, e.pets.Battle)
			if pet == nil {
				t.Error("missing battle pet")
				return
			}
			pet.VariableAI = 10000
			if scenario.mercy {
				pet.Skills[0] = 626
			}
			pet.Level, pet.Vital, pet.Str, pet.Dex = 80, 18000, 26000, 20000
			if scenario.fillOnArrival && scenario.mercy {
				// Full slots turn this into an escape. The starter's random
				// defenses and elements can make the escort rest for that
				// battle. Capture both sides of the area quality gate.
				pet.Tgh = 18000
				if scenario.restOnFull {
					pet.Tgh, pet.Attr = 460, game.Battle.Temps[192].Attr
				}
				q := w.residentPetQualityAgainst(e, pet, area)
				if !q.known || q.fits() == scenario.restOnFull {
					t.Errorf("unexpected escort fit in area %d: %d%%, want rest=%t", area.Index, q.winPercent, scenario.restOnFull)
					return
				}
			}
			pet.HP = w.petMaxHP(pet)
		}
		var baby *battle.Fighter
		if !scenario.rolled || scenario.fillOnArrival {
			baby = enemyFighter(w, game.Battle.Enemies[1645], 1, battle.EnemySlot(0))
		}
		if scenario.fillOnArrival {
			// Fill every remaining slot, including the autonomous reserve.
			if e.pets.freeCount() != reserve+1 || !w.canCapture(e, baby) || !baby.Seed.Capture || baby.Name != run.catchNames || baby.Level != 1 {
				t.Errorf("expected %d free slots and a catchable hunt target", reserve+1)
				return
			}
			for _, slot := range empty[:reserve+1] {
				if e.pets.Pets[slot] != nil {
					t.Error("original free slot occupied before arrival")
					return
				}
				e.pets.Pets[slot] = w.petFromEnemy(game.Battle.Enemies[95])
				e.pets.Pets[slot].Owner = e.char.ID
				e.pets.Pets[slot].FreeName = "slot" + strconv.Itoa(slot)
			}
			full := e.pets.Pets
			fullSlots := roster(e)
			baby.Drops = nil
			if !scenario.mercy {
				baby.HP = 1
			}
			w.startBattleEncounter(e, []*battle.Fighter{baby}, nil, nil, area)
			ft := e.fight
			if ft == nil {
				t.Error("could not start the full roster encounter")
				return
			}
			if scenario.mercy && baby.HP <= run.catchHP {
				t.Errorf("full-roster target HP %d must exceed %d", baby.HP, run.catchHP)
				return
			}
			if scenario.restOnFull {
				if ft.pet != -1 || e.pets.Battle < 0 || w.residentCaptureMercy(e, baby.Slot) != nil {
					t.Error("outmatched escort should rest only for the full-roster escape")
					return
				}
			} else if scenario.mercy && w.residentCaptureMercy(e, baby.Slot) == nil {
				t.Error("expected mercy available with a full roster")
				return
			}
			for range 4 {
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind == battle.Capture {
					t.Errorf("unexpected full roster command: %+v", ft.cmd)
					return
				}
				now = now.Add(30 * time.Second)
				w.tryResolve(ft.room)
				if e.fight != ft {
					break
				}
			}
			if e.fight != nil || run.huntCaught || !w.hasItem(e, 20259) || e.pets.Pets != full || roster(e) != fullSlots ||
				residentScriptPetCounts(e)["斑尼迪克"] != 0 || p.resident.script != run ||
				slices.Contains(w.observeResidentScriptOutcome(e).Pets, baby.Name) {
				t.Error("full roster encounter must finish without capture credit, ring use or pet replacement")
			}
			checkGoldCaptureCredit(t, e, 0)
			if !scenario.restoreRoom || t.Failed() {
				save(w, e)
				return
			}
			// Undo only the temporary blockers. Keep the same hunt and
			// supply a fresh target instead of reusing the defeated baby.
			for _, slot := range empty[:reserve+1] {
				e.pets.Pets[slot] = nil
			}
			baby = enemyFighter(w, game.Battle.Enemies[1645], 1, battle.EnemySlot(0))
			if e.pets.Pets != before || !run.catch || !w.canCapture(e, baby) {
				t.Error("expected the same hunt to be ready after restoring room")
				return
			}
		}
		var other *battle.Fighter
		if scenario.rolled {
			if !scenario.trainedPet {
				e.pets.Battle = -1
			}
			baby, other = rollGoldCaptureGroup(t, w, e, area, run.catchNames)
			if baby == nil {
				return
			}
		} else {
			other = enemyFighter(w, game.Battle.Enemies[1953], 140, battle.EnemySlot(1))
			w.startBattleEncounter(e, []*battle.Fighter{baby, other}, nil, nil, area)
		}
		ft := e.fight
		if ft == nil {
			t.Error("could not start a native battle with the two original enemy definitions")
			return
		}
		if scenario.trainedPet && (w.residentCaptureMercy(e, baby.Slot) != nil) != scenario.mercy {
			t.Errorf("expected mercy availability %v before issuing commands", scenario.mercy)
			return
		}
		w.aiBattleCommands(e)
		if scenario.trainedPet && (ft.petCmd == nil || ft.petCmd.Kind != battle.Guard) {
			t.Errorf("expected pet guard while hunter attacks adult, got %+v", ft.petCmd)
			return
		}
		if ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != other.Slot {
			t.Errorf("the script must protect the baby while the adult is present, got %+v (baby %d HP, native rate %.1f)",
				ft.cmd, baby.HP, battle.CaptureRate(ft.b.F[ft.slot], baby))
			return
		}
		if scenario.rolled {
			// Keep the area RNG for the counter case. Reset it only for
			// the survivor case that continues through capture and reload.
			if !scenario.continueRolls {
				ft.b.Rnd = rand.New(rand.NewPCG(1, 1))
			}
			if ft.room.turn != 0 {
				t.Error("unexpected turn before the resident attack")
				return
			}
			observer := &fakeClient{}
			watchers := ft.room.watchers
			ft.room.watchers = append(watchers, &entity{client: observer})
			adultHP, babyHP := other.HP, baby.HP
			now = now.Add(30 * time.Second)
			w.tryResolve(ft.room)
			ft.room.watchers = watchers
			var events []proto.BattleEvent
			for _, msg := range observer.take() {
				if turn, ok := msg.(*proto.BattleTurn); ok {
					if events != nil || turn.Turn != 1 {
						t.Errorf("expected only the first turn, got turn %d", turn.Turn)
						return
					}
					events = turn.Events
				}
			}
			attack, guard := 1, 2
			if scenario.trainedPet {
				// The faster trained pet guards before the baby moves.
				attack, guard = 2, 1
			}
			if len(events) < 3 || events[0].Actor != ft.slot || events[0].Kind != string(battle.Attack) || events[0].Target != other.Slot ||
				!events[0].Dead || other.HP != 0 || events[attack].Actor != baby.Slot || events[attack].Kind != string(battle.Attack) || !w.hasItem(e, 20259) {
				t.Errorf("expected adult defeat then baby attack with ring intact: %+v", events)
				return
			}
			t.Logf("adult HP %d -> %d, baby HP %d -> %d, ring retained", adultHP, other.HP, babyHP, baby.HP)
			for _, ev := range events {
				t.Logf("%d %s %d %s damage %d HP %d", ev.Actor, ev.Kind, ev.Target, ev.Result, ev.Damage, ev.HP)
			}
			if scenario.continueRolls {
				counter := events[2]
				if events[1].Target != ft.slot || events[1].Result != "dodge" || counter.Actor != ft.slot || counter.Kind != string(battle.Counter) ||
					counter.Target != baby.Slot || !counter.Dead || counter.Damage < babyHP || baby.HP != 0 || run.huntCaught || e.pets.Pets != before {
					t.Error("expected a lethal counter after dodging the baby, without capture")
				}
				checkGoldCaptureCredit(t, e, 0)
				if !scenario.retry {
					counterTime = now
					patrolFloor, patrolPoint = run.patrolFloor, run.patrolPoint
					counterDir = (e.dir + 1) % 8
					e.dir = counterDir
					save(w, e)
					return
				}
				// Keep the same hunt running. Only control the area draw and
				// combat RNG once the script has resumed walking.
				x, y := e.x, e.y
				for range 30 {
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.stepResidentScript(e)
					if p.resident.script != run || e.x != x || e.y != y {
						break
					}
				}
				if e.fight != nil || p.resident.script != run || !run.catch || run.huntCaught || (e.x == x && e.y == y) || game.Battle.AreaAt(e.floor, e.x, e.y) != area || !w.hasItem(e, 20259) {
					t.Error("expected the same hunt to resume walking in the capture area with its ring")
					return
				}
				baby, other = rollGoldCaptureGroup(t, w, e, area, run.catchNames)
				if baby == nil {
					return
				}
				ft = e.fight
				ft.b.Rnd = rand.New(rand.NewPCG(1, 1))
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != other.Slot {
					t.Errorf("retry did not protect the baby: %+v", ft.cmd)
					return
				}
				now = now.Add(30 * time.Second)
				w.tryResolve(ft.room)
				checkGoldCaptureCredit(t, e, 0)
			} else if events[attack].Target != ft.slot+5 || events[guard].Actor != ft.slot+5 || events[guard].Kind != "guard" || baby.HP != babyHP {
				t.Error("expected the baby to attack the defending pet and remain unharmed")
			}
			if e.fight != ft || other.HP > 0 || !baby.Alive() || !w.hasItem(e, 20259) {
				t.Errorf("expected only the baby to survive: adult HP %d, baby HP %d", other.HP, baby.HP)
				return
			}
		} else {
			other.HP, ft.cmd, ft.petCmd = 0, nil, nil
		}
		if scenario.targetHP != 0 || scenario.expectEscape || scenario.trainedPet && !scenario.mercy {
			if baby.HP != 80 || baby.HP != baby.MaxHP || run.catchHP != 69 {
				t.Errorf("unexpected target HP %d/%d or script limit %d", baby.HP, baby.MaxHP, run.catchHP)
				return
			}
		}
		if scenario.targetHP != 0 {
			baby.HP = scenario.targetHP
		}
		if scenario.recovery != "" {
			player, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
			w.aiActors.adaptiveTraining = true
			if baby.HP <= run.catchHP || w.residentCaptureMercy(e, baby.Slot) == nil {
				t.Error("expected a protected baby above threshold and mercy available")
				return
			}
			if scenario.atCaptureLine {
				baby.HP = run.catchHP
			}
			if scenario.recovery == "pet heal" {
				player.HP = player.MaxHP * 55 / 100
				pet.Skills[1] = game.Battle.Skills[602]
			} else {
				player.HP = player.MaxHP / 3
				e.inv[data.EquipSlots] = w.newItem(game.Items[1500])
			}
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.petCmd == nil {
				t.Error("missing recovery commands")
				return
			}
			if scenario.recovery == "pet heal" {
				if ft.cmd.Kind != battle.Guard || ft.petCmd.Skill == nil || ft.petCmd.Skill != game.Battle.Skills[602] || ft.petCmd.Target != pet.Slot {
					t.Errorf("expected guard and group heal, got %s and %s (%v)", ft.cmd.Kind, ft.petCmd.Kind, ft.petCmd.Skill)
					return
				}
			} else if ft.cmd.Kind != battle.UseItem || ft.cmd.ItemSlot != data.EquipSlots || ft.cmd.Target != player.Slot || ft.petCmd.Kind != battle.Guard {
				t.Errorf("expected ration and guard, got %s and %s", ft.cmd.Kind, ft.petCmd.Kind)
				return
			}
			hp := baby.HP
			now = now.Add(30 * time.Second)
			w.tryResolve(ft.room)
			if baby.HP != hp || run.huntCaught || !w.hasItem(e, 20259) {
				t.Errorf("recovery damaged or captured the baby, HP %d -> %d", hp, baby.HP)
			}
			checkGoldCaptureCredit(t, e, 0)
			return
		}
		if scenario.mercy {
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.cmd.Kind != battle.Guard || ft.petCmd == nil || ft.petCmd.Skill == nil ||
				ft.petCmd.Skill.Func != "PETSKILL_ShowMercy" || ft.petCmd.Target != baby.Slot {
				t.Errorf("expected guard and mercy, got %+v %+v", ft.cmd, ft.petCmd)
				return
			}
			now = now.Add(30 * time.Second)
			w.tryResolve(ft.room)
			if e.fight != ft || !baby.Alive() || baby.HP > run.catchHP {
				t.Errorf("expected mercy to reach capture threshold, HP %d", baby.HP)
				return
			}
		} else if scenario.expectEscape || scenario.trainedPet {
			hp := baby.HP
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
				t.Errorf("HP %d/%d, script limit %d, commands %+v %+v", baby.HP, baby.MaxHP, run.catchHP, ft.cmd, ft.petCmd)
				return
			}
			t.Logf("second turn escape and guard at %d HP above script limit %d", baby.HP, run.catchHP)
			now = now.Add(30 * time.Second)
			w.tryResolve(ft.room)
			if !ft.b.F[ft.slot].Escaped || baby.HP != hp || e.fight != nil || run.huntCaught || e.pets.Pets != before || !w.hasItem(e, 20259) {
				t.Errorf("expected escape without injury, capture or ring consumption, baby HP %d", baby.HP)
			}
			checkGoldCaptureCredit(t, e, 0)
			return
		}
		// Supply the capture-HP condition for the successful path.
		if !scenario.mercy && scenario.targetHP == 0 {
			baby.HP = min(baby.HP, 40)
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != baby.Slot {
			t.Errorf("expected the native capture command, got %+v", ft.cmd)
			return
		}
		for range 4 {
			now = now.Add(30 * time.Second)
			w.tryResolve(ft.room)
			if e.fight != ft {
				break
			}
			w.aiBattleCommands(e)
		}
		checkGoldCaptureRoster(t, w, e, before, reserve)
		for step := 0; step < 30 && p.resident.script != nil; step++ {
			now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		checkGoldCaptureCredit(t, e, 1)
		save(w, e)
	})
	w.drain()
	if n := w.Panics(); n != 0 {
		t.Fatalf("world panics: %d", n)
	}
	if t.Failed() || scenario.recovery != "" || scenario.trainedPet && !scenario.mercy || scenario.expectEscape {
		return
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("gold capture save did not flush")
	}
	want := 1
	if (scenario.continueRolls && !scenario.retry) || (scenario.fillOnArrival && !scenario.restoreRoom) {
		want = 0
	}
	reload := func() (*World, *entity) {
		t.Helper()
		next := newWorld()
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		if counterDir >= 0 {
			if _, err := next.LoadAIResidentScripts(catalog); err != nil {
				t.Fatal(err)
			}
			next.now = func() time.Time { return counterTime }
			if !scenario.naturalReload {
				next.Rules.EncounterRate = 0
			}
		}
		next.EnableAIResidentExpeditions()
		next.aiActors.workLedger = residentLedgerOn
		p := next.aiActors.profiles[aiCompanionProfiles]
		e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		for i, got := range roster(e) {
			if got != savedSlots[i] {
				t.Fatalf("gold capture reload changed slot %d: got %+v, want %+v", i, got, savedSlots[i])
			}
		}
		return next, e
	}
	reloaded, e := reload()
	if scenario.continueRolls && !scenario.retry && (e.dir != counterDir || !reloaded.hasItem(e, 20259)) {
		t.Fatal("missing post-counter save or capture ring on reload")
	}
	checkGoldCaptureCredit(t, e, want)
	resumeHunt := func() {
		t.Helper()
		r := e.aiActor.resident
		cp := r.scriptCheckpoint
		if cp == nil || cp.Program != goldCaptureScriptID || !reloaded.resumeResidentScript(e) {
			t.Fatal("could not resume the saved gold hunt")
		}
		run := r.script
		x, y := e.x, e.y
		if run.patrolFloor != patrolFloor || run.patrolPoint != patrolPoint {
			t.Fatal("lost the original patrol anchor")
		}
		for range 30 {
			counterTime = counterTime.Add(time.Second)
			e.stepTokens = 2
			reloaded.stepResidentScript(e)
			if r.script != run || e.x != x || e.y != y {
				break
			}
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if r.script != run || run.resumed != cp || !run.catch || run.huntCaught || !run.walk ||
			(e.x == x && e.y == y) || area == nil || area.Index != 877 || !reloaded.hasItem(e, 20259) {
			t.Fatal("expected the resumed hunt to walk with its ring in area 877")
		}
		checkGoldCaptureCredit(t, e, 0)
	}
	if counterDir >= 0 {
		resumeHunt()
	}
	if scenario.naturalReload {
		// The fixture's starter pet would fall twice and end this hunt early.
		// Keep all four patrol encounters natural before any controlled retry.
		r := e.aiActor.resident
		run := r.script
		selected := e.pets.Battle
		if selected < 0 || reloaded.petAt(e, selected) == nil {
			t.Fatal("missing selected pet before patrol")
		}
		selectedTemplate := reloaded.petAt(e, selected).TempNo
		escaped := 0
		for tick := 0; tick < 900 && escaped < 4; tick++ {
			counterTime = counterTime.Add(time.Second)
			if e.fight == nil {
				e.stepTokens = 2
				reloaded.stepResidentScript(e)
			}
			if ft := e.fight; ft != nil {
				if ft.room.practiceArea == nil || ft.room.practiceArea.Index != 877 || ft.pet >= 0 {
					t.Fatal("expected solo escape with weak pet resting in area 877")
				}
				reloaded.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Escape {
					t.Fatal("expected escape on non-target encounter")
				}
				reloaded.tryResolve(ft.room)
				if e.fight == nil && ft.b.F[ft.slot].Escaped {
					escaped++
					if e.pets.Battle != selected {
						t.Fatalf("escape %d changed battle pet from %d to %d", escaped, selected, e.pets.Battle)
					}
				}
			}
			if r.script != run || r.returning || !reloaded.hasItem(e, 20259) {
				t.Fatal("hunt interrupted before meeting target")
			}
		}
		if escaped != 4 {
			t.Fatalf("escaped %d non-target encounters", escaped)
		}
		checkGoldCaptureCredit(t, e, 0)
		if scenario.savePatrol {
			// Distinguish this save from the earlier post-counter checkpoint.
			patrolDir := (counterDir + 1) % 8
			e.dir = patrolDir
			save(reloaded, e)
			if !reloaded.Flush(8 * time.Second) {
				t.Fatal("patrol save did not flush")
			}
			reloaded, e = reload()
			if e.dir != patrolDir || !reloaded.hasItem(e, 20259) {
				t.Fatal("missing patrol save or ring on reload")
			}
			if pet := reloaded.petAt(e, selected); e.pets.Battle != selected || pet == nil || pet.TempNo != selectedTemplate {
				t.Fatal("patrol reload changed the selected pet")

			}
			checkGoldCaptureCredit(t, e, 0)
			resumeHunt()
			if e.aiActor.resident.script.catchNames != run.catchNames {
				t.Fatal("patrol reload changed capture target")
			}
		}
	}
	if scenario.retryReload {
		before, free := e.pets.Pets, e.pets.freeCount()
		run := e.aiActor.resident.script
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		baby, other := rollGoldCaptureGroup(t, reloaded, e, area, run.catchNames)
		if baby == nil {
			return
		}
		ft := e.fight
		ft.b.Rnd = rand.New(rand.NewPCG(1, 1))
		reloaded.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != other.Slot {
			t.Fatalf("resumed hunt did not protect the baby: %+v", ft.cmd)
		}
		counterTime = counterTime.Add(30 * time.Second)
		reloaded.tryResolve(ft.room)
		checkGoldCaptureCredit(t, e, 0)
		if e.fight != ft || other.HP > 0 || !baby.Alive() || !reloaded.hasItem(e, 20259) {
			t.Fatal("expected the baby and ring to survive the first turn")
		}
		// Match the uninterrupted retry's controlled capture condition.
		baby.HP = min(baby.HP, 40)
		reloaded.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != baby.Slot {
			t.Fatalf("expected capture after reload, got %+v", ft.cmd)
		}
		for range 4 {
			counterTime = counterTime.Add(30 * time.Second)
			reloaded.tryResolve(ft.room)
			if e.fight != ft {
				break
			}
			reloaded.aiBattleCommands(e)
		}
		checkGoldCaptureRoster(t, reloaded, e, before, free-1)
		for step := 0; step < 30 && e.aiActor.resident.script != nil; step++ {
			counterTime = counterTime.Add(time.Second)
			reloaded.stepResidentScript(e)
		}
		want = 1
		checkGoldCaptureCredit(t, e, want)
	}
	reloaded.observeResidentWorkLedger(e)
	reloaded.observeResidentWorkLedger(e)
	checkGoldCaptureCredit(t, e, want)
	// The first load queues its own placement save. Only the explicit save
	// below can persist this new direction alongside the observed ledger.
	wantDir := (e.dir + 1) % 8
	e.dir = wantDir
	save(reloaded, e)
	if !reloaded.Flush(8 * time.Second) {
		t.Fatal("reloaded resident save did not flush")
	}
	checkGoldCaptureCredit(t, e, want)

	// Re-read the observed ledger before another observation can repair it.
	finalWorld, saved := reload()
	if want == 1 && finalWorld.hasItem(saved, 20259) {
		t.Error("consumed capture ring returned after reload")
	}
	if saved.dir != wantDir {
		t.Fatalf("final reload direction = %d, want %d from explicit save", saved.dir, wantDir)
	}
	checkGoldCaptureCredit(t, saved, want)
}

func checkGoldCaptureRoster(t *testing.T, w *World, e *entity, before [PetSlots]*Pet, wantFree int) {
	t.Helper()
	for i, pet := range before {
		if pet != nil && e.pets.Pets[i] != pet {
			t.Errorf("capture replaced the existing pet in slot %d", i)
		}
	}
	if w.hasItem(e, 20259) || residentScriptPetCounts(e)["斑尼迪克"] != 1 || e.pets.freeCount() != wantFree {
		t.Error("the real capture should add the pet and consume the required ring")
	}
}

func checkGoldCaptureCredit(t *testing.T, e *entity, want int) {
	t.Helper()
	r := e.aiActor.resident
	if r.workLedger == nil {
		t.Error("missing gold capture work ledger")
		return
	}
	x := r.workLedger.find(residentTierShort, "script:"+goldCaptureScriptID)
	if x == nil || x.Successes != want || (x.Status == residentWorkDone) != (want == 1) {
		t.Errorf("gold capture ledger = %+v, want %d successes", x, want)
	}
	n := 0
	for _, pet := range e.pets.Pets {
		if pet != nil && pet.TempNo == 812 {
			n++
		}
	}
	if points := r.milestones["pet-acquired:812"]; n != want || points != 3*want {
		t.Errorf("gold capture roster=%d first acquisition=%d, want %d and %d", n, points, want, 3*want)
	}
}

func TestResidentLegacyRecordPointCanExitIntoVillage(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.scriptReviews = make(map[residentScriptFrame]time.Time)
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 63, 58)
		program := &activities.Script{ID: "legacy-record-point-route", Title: "旧版回村路线", Code: [][]string{
			{"set", "自动KNPC", "1"},
			{"check", "人物", "地图", "=", "2000", "+2"},
			{"unknown"},
			{"label", "village"},
			{"walkpos", "63", "58"},
		}}
		w.startResidentScript(e, program)
		p.nextStep, p.pacedStep = now, now
		if !w.stepResidentScript(e) && p.resident.review != "" {
			t.Error("legacy map check or NPC battle setting failed")
			return
		}
		if p.resident.script != nil {
			t.Error("legacy map check did not branch to the end")
			return
		}
		w.startResidentScript(e, &activities.Script{ID: "return-from-house", Code: [][]string{{"walkpos", "63", "58"}}})
		r := p.resident
		r.script.returnedHome = true
		w.placeOnFloor(e, r.circuit.homeFloor, r.circuit.home.x, r.circuit.home.y, 0)
		r.script.observedFloor = e.floor
		for range 200 {
			if r.script == nil {
				break
			}
			now = now.Add(time.Second)
			p.nextStep, p.pacedStep = now, now
			e.stepTokens = 2
			w.stepResidentScript(e)
		}
		if r.script != nil || e.floor != fishingVillage || e.x != 63 || e.y != 58 || r.review != "" {
			t.Errorf("expected the village approach through its native door, got %d (%d,%d), review %q", e.floor, e.x, e.y, r.review)
		}
	})
}

func TestResidentScriptStopsWhenDisplacedOffItsRoute(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 31401, 12, 2)
		program := &activities.Script{ID: "sea-route", Title: "海洞行走", Code: [][]string{{"walkpos", "9", "4"}}}
		w.startResidentScript(e, program)
		w.placeOnFloor(e, fishingElderHouse, 20, 16, 0)
		if w.stepResidentScript(e) || p.resident.script != nil || p.resident.review != "" || w.aiActors.activeScriptTrials != 0 {
			t.Error("script continued interpreting sea-cave coordinates after the resident landed at the record point")
		}
	})
}

func TestResidentScriptProtectedPatrolReturnsToAnchor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.Rules.EncounterRate = 0
		e := w.placeAIActor(p, fishingOutskirts, 119, 660)
		run := &residentScriptRun{}
		w.residentScriptSetting(e, run, []string{"原地保护", "1"})
		w.residentScriptSetting(e, run, []string{"快速遇敌", "1"})
		w.residentScriptPatrol(e, run)
		moved := e.x != 119 || e.y != 660
		if !moved || e.stay || max(abs(e.x-119), abs(e.y-660)) > 1 {
			t.Errorf("protected patrol without a native item should take one local step, got (%d,%d), stay=%v", e.x, e.y, e.stay)
			return
		}
		w.residentScriptPatrol(e, run)
		if e.x != 119 || e.y != 660 {
			t.Errorf("protected patrol did not return to its anchor: (%d,%d)", e.x, e.y)
		}
	})
}

func TestResidentTrainingScriptLeavesWeakEncounters(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 25, 50)
		e.char.Level = 65
		program := &activities.Script{ID: "training", Title: "练级", Category: "练级"}
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
		w.startResidentScript(e, program)
		run := p.resident.script
		run.patrolFloor, run.patrolPoint, run.fast = e.floor, activities.Point{e.x, e.y}, true
		e.stay = true
		w.residentScriptPatrol(e, run)
		if p.resident.script != nil || e.stay {
			t.Error("training script kept a resident grinding unsuitable enemies")
		}
	})
}
