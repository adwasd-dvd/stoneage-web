package world

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// contractTestResident places one resident on a walkable tile of floor next to
// (x, y) and keeps the autonomous loop out of the way.
func contractTestResident(t *testing.T, w *World, floor, x, y int) *entity {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.aiActors.nextTick = w.now().Add(time.Hour)
	w.aiActors.scripts = map[string]*activities.Script{}
	w.RecordAIHistory = true
	f := w.game.Floors[floor]
	for r := 0; r <= 2; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if f != nil && w.game.Tiles.Walkable(f, x+dx, y+dy) && !npcStandsAt(w, floor, x+dx, y+dy) {
					if e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x+dx, y+dy); e != nil {
						return e
					}
				}
			}
		}
	}
	t.Fatalf("no walkable tile near %d (%d,%d)", floor, x, y)
	return nil
}

func npcStandsAt(w *World, floor, x, y int) bool {
	for _, n := range w.floors[floor] {
		if n.npc != nil && n.x == x && n.y == y {
			return true
		}
	}
	return false
}

func contractProgram(e *entity, req activities.ContractRequires) *activities.Script {
	req.At = &activities.ContractPlace{Floor: e.floor, Anchor: activities.Point{e.x, e.y}}
	return &activities.Script{ID: "contract-test", Title: "契约测试", Category: "交通", Floor: e.floor,
		Anchor: activities.Point{e.x, e.y}, Code: [][]string{{"end"}}, SourceLines: []int{1},
		Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: req,
			Produces: activities.ContractProduces{At: &activities.ContractPlace{Floor: e.floor, Anchor: activities.Point{e.x, e.y}}}}}
}

func shortfallKinds(list []scriptShortfall) []scriptShortfallKind {
	var kinds []scriptShortfallKind
	for _, s := range list {
		kinds = append(kinds, s.Kind)
	}
	return kinds
}

func historyHas(e *entity, kind, text string) bool {
	return slices.ContainsFunc(e.aiActor.history, func(m aiActorMilestone) bool {
		return m.Kind == kind && strings.Contains(m.Text, text)
	})
}

func TestScriptContractCheckerListsStructuredShortfalls(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 1000, 92, 99)
		e.char.Level, e.char.Gold = 30, 100
		e.pets = &petBag{Battle: -1, Ride: -1}
		pass := game.Items[2422]
		req := activities.ContractRequires{CharLevel: 40, MaxLevel: 0, Gold: 500, Events: []int{4}, FreeBag: 99, FreePetSlots: 6,
			Items: []activities.ContractItem{{ID: pass.ID, Count: 2}},
			Pet:   &activities.ContractPet{Level: 20},
			// The gate repeats the level and quest conditions and adds one more.
			Gates: []string{"守门人：LV>64&ENDEV=4&GOLD>99999"}}
		p := contractProgram(e, req)
		got := w.scriptShortfalls(e, p)
		want := []scriptShortfallKind{shortfallLevelLow, shortfallPet, shortfallItem, shortfallGold, shortfallEvent,
			shortfallBag, shortfallPetSlot, shortfallGate}
		if !slices.Equal(shortfallKinds(got), want) {
			t.Errorf("kinds = %v, want %v: %s", shortfallKinds(got), want, describeShortfalls(got))
		}
		for _, s := range got {
			switch s.Kind {
			case shortfallItem:
				if s.Reason != assistReasonMissingItem || s.Have != 0 || s.Need != 2 || s.Item.ID != 2422 ||
					s.Item.Name != "" || !strings.Contains(s.Detail, pass.Name) || !strings.Contains(s.Detail, "2422") {
					t.Errorf("item shortfall = %+v", s)
				}
			case shortfallGold:
				if s.Reason != assistReasonBudget || s.Need != 500 {
					t.Errorf("gold shortfall = %+v", s)
				}
			case shortfallLevelLow:
				if s.Need != 40 {
					t.Errorf("the declared level comes first: %+v", s)
				}
			}
		}

		// Elsewhere the start map is missing too.
		moved := *p
		moved.Floor, moved.Entries, moved.Contract = 2000, nil, &activities.ScriptContract{Requires: activities.ContractRequires{
			At: &activities.ContractPlace{Floor: 2000}}}
		if got := w.scriptShortfalls(e, &moved); len(got) != 1 || got[0].Kind != shortfallStart || got[0].Reason != assistReasonPath {
			t.Errorf("start shortfall = %+v", got)
		}

		// Meeting everything leaves nothing; an alternative of a gate is enough.
		e.char.Level, e.char.Gold = 70, 100000
		e.setEventDone(4)
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(pass)
		e.inv[data.EquipSlots+1] = w.newItem(pass)
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.Level = 25
		e.pets = &petBag{Battle: 0, Ride: -1}
		e.pets.Pets[0] = pet
		req.FreeBag, req.FreePetSlots = 1, 1
		req.Gates = []string{"守门人：GOLD>999999,ITEM=2422"}
		if got := w.contractShortfalls(e, req); len(got) != 0 {
			t.Errorf("met requirements still report %s", describeShortfalls(got))
		}
		req.MaxLevel = 60
		if got := w.contractShortfalls(e, req); len(got) != 1 || got[0].Kind != shortfallLevelHigh {
			t.Errorf("level range above = %+v", got)
		}
	})
}

// The Samugir shop and the storage counter are in different buildings.
// Start each contract at its own counter so preparation has no travel gap.
func TestResidentPreparesMissingItemFromShopOrStorage(t *testing.T) {
	const id, gold = 1402, 100000
	for _, stored := range []bool{false, true} {
		fn, key, action, paid := "ItemShop", "ss_1002_18_15", remedyBuy, 500
		if stored {
			fn, key, action, paid = "PoolItemShop", "pis_1009_14_13", remedyWithdraw, 0
		}
		t.Run(fn, func(t *testing.T) {
			w, _, game := setup(t)
			floor, x, y := 1002, 18, 15
			if stored {
				floor, x, y = 1009, 14, 13
			}
			var n *entity
			w.Do(func() {
				for _, candidate := range w.floors[floor] {
					npc := candidate.npc
					if candidate.x == x && candidate.y == y && npc != nil && npc.Function == fn && !candidate.hidden() &&
						(strings.Contains(npc.Arg, key) || strings.Contains(strings.Join(npc.Args, "|"), key)) {
						n = candidate
						break
					}
				}
			})
			if n == nil {
				t.Fatalf("missing %s at %d (%d,%d)", key, floor, x, y)
			}
			def := game.Items[id]
			if def == nil {
				t.Fatal("missing Samugir red earring")
			}
			w.Do(func() {
				e := contractTestResident(t, w, n.floor, n.x, n.y+1)
				e.inv = &inventory{}
				e.char.Gold, e.char.Level, e.char.Pool = gold, 30, ""
				if stored {
					e.char.Pool = poolString([]*Item{w.newItem(def)})
				}
				item := activities.ContractItem{ID: id, Name: def.Name}
				p := contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}})
				remedies, blocked := w.residentScriptPreparation(e, p)
				if blocked != nil || len(remedies) != 1 || remedies[0].kind != action || remedies[0].npc != n {
					t.Errorf("expected %v at %s, got %+v blocked %+v", action, key, remedies, blocked)
					return
				}
				if stored {
					for range 40 {
						if w.countItem(e, id) > 0 || !w.prepareResidentScript(e, p, remedies[0]) {
							break
						}
						e.stepTokens, e.aiActor.nextStep = StepBurst, time.Time{}
					}
				} else {
					if !w.prepareResidentScript(e, p, remedies[0]) {
						t.Error("could not start shared supply script")
						return
					}
					runResidentSupply(t, w, e)
				}
				if w.countItem(e, id) != 1 || len(parsePool(e.char.Pool)) != 0 || e.char.Gold != gold-paid || !historyHas(e, "脚本准备", def.Name) {
					t.Errorf("count=%d pool=%q gold=%d", w.countItem(e, id), e.char.Pool, e.char.Gold)
				}
				if more, blocked := w.residentScriptPreparation(e, p); len(more) != 0 || blocked != nil {
					t.Errorf("prepared contract still reports %+v %+v", more, blocked)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic during preparation")
			}
		})
	}
}

func TestResidentSkipsUnpreparableScriptWithReason(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 1000, 92, 99)
		e.char.Level, e.char.Gold = 30, 1000000
		e.inv = &inventory{}
		w.aiActors.adaptiveTraining = true
		p := contractProgram(e, activities.ContractRequires{CharLevel: 65, Events: []int{4}})
		w.aiActors.scripts[p.ID] = p

		_, blocked := w.residentScriptPreparation(e, p)
		if blocked == nil || blocked.Kind != shortfallLevelLow {
			t.Fatalf("a level gap must skip the program, not prepare it: %+v", blocked)
		}
		w.noteResidentScriptSkip(e, p, blocked)
		w.noteResidentScriptSkip(e, p, blocked)
		skips := 0
		for _, m := range e.aiActor.history {
			if m.Kind == "脚本跳过" {
				skips++
			}
		}
		if skips != 1 || !historyHas(e, "脚本跳过", "人物等级 30，需要 65") {
			t.Errorf("skip must be recorded once with its reason, got %d", skips)
		}
		if reply := w.assignResidentScript(e, p.ID); !strings.Contains(reply, "需要先准备") || !strings.Contains(reply, "任务进度 #4") {
			t.Errorf("an explicit assignment must refuse and name what is missing: %q", reply)
		}
		if e.aiActor.resident.script != nil {
			t.Error("a program with an unmet requirement must not start")
		}

		// An item nobody nearby sells or stores cannot be prepared either.
		quest := game.Items[2422]
		p = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{{ID: quest.ID, Name: quest.Name}}})
		if _, blocked := w.residentScriptPreparation(e, p); blocked == nil || blocked.Kind != shortfallItem ||
			!strings.Contains(blocked.Detail, "附近没有") {
			t.Errorf("an unavailable item must skip the program: %+v", blocked)
		}
	})
}

func TestResidentPreparesBattlePetForScript(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 1000, 92, 99)
		e.char.Level = 60
		weak, strong := w.petFromEnemy(game.Battle.Enemies[1481]), w.petFromEnemy(game.Battle.Enemies[1481])
		weak.Level, strong.Level = 5, 50
		strong.HP = w.petMaxHP(strong)
		e.pets = &petBag{Battle: 0, Ride: -1}
		e.pets.Pets[0], e.pets.Pets[1] = weak, strong
		p := contractProgram(e, activities.ContractRequires{Pet: &activities.ContractPet{Level: 40, HPPercent: 50}})

		remedies, blocked := w.residentScriptPreparation(e, p)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedySwapPet || remedies[0].petSlot != 1 {
			t.Fatalf("expected to swap in the carried pet that meets the requirement: %+v %+v", remedies, blocked)
		}
		w.prepareResidentScript(e, p, remedies[0])
		if e.pets.Battle != 1 || len(w.scriptShortfalls(e, p)) != 0 || !historyHas(e, "脚本准备", "换上符合条件") {
			t.Errorf("pet swap did not prepare the program: battle %d", e.pets.Battle)
		}

		// Only hurt, and no other pet fits: treat it at the clinic first.
		strong.HP = 1
		e.pets.Pets[0] = nil
		remedies, blocked = w.residentScriptPreparation(e, p)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedyClinic || remedies[0].shortfall.Kind != shortfallPetHP {
			t.Fatalf("expected a clinic remedy: %+v %+v", remedies, blocked)
		}
		w.prepareResidentScript(e, p, remedies[0])
		if !e.aiActor.resident.returning {
			t.Error("clinic remedy must send the resident back to town")
		}

		// A gap far beyond a practice stint skips the program.
		e.aiActor.resident.returning = false
		strong.HP = w.petMaxHP(strong)
		p = contractProgram(e, activities.ContractRequires{Pet: &activities.ContractPet{Level: 90}})
		if _, blocked := w.residentScriptPreparation(e, p); blocked == nil || blocked.Kind != shortfallPetLevel {
			t.Errorf("a large pet level gap must skip the program: %+v", blocked)
		}
	})
}

func TestResidentRunsCompositeThroughItsSegments(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		e := contractTestResident(t, w, 1000, 92, 99)
		e.noenemy = 1 << 30
		f := game.Floors[e.floor]
		var points []activities.Point
		for d := 1; d <= 6 && len(points) < 2; d++ {
			for _, p := range []activities.Point{{e.x + d, e.y}, {e.x - d, e.y}, {e.x, e.y + d}, {e.x, e.y - d}} {
				if game.Tiles.Walkable(f, p[0], p[1]) && len(w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: p[0], y: p[1]}, 20)) > 0 {
					points = append(points, p)
					break
				}
			}
		}
		if len(points) < 2 {
			t.Skip("no walkable points near the resident")
		}
		walk := func(p activities.Point) []string { return []string{"walkpos", itoa(p[0]), itoa(p[1])} }
		first := &activities.Script{ID: "seg-1", Title: "片段一", Category: activities.SegmentCategory, Floor: e.floor,
			Code: [][]string{{"waitmap", itoa(e.floor), "3"}, walk(points[0]), {"end"}}}
		second := &activities.Script{ID: "seg-2", Title: "片段二", Category: activities.SegmentCategory, Floor: e.floor,
			Code: [][]string{{"waitmap", itoa(e.floor), "3"}, walk(points[1]), {"end"}}}
		composite := &activities.Script{ID: "composite", Title: "组合", Category: "交通", Floor: e.floor,
			Anchor: activities.Point{e.x, e.y}, Segments: []string{"seg-1", "seg-2"},
			Code: [][]string{{"run", "seg-1"}, {"run", "seg-2"}}}
		if err := activities.ValidateSegments([]*activities.Script{first, second, composite}); err != nil {
			t.Fatal(err)
		}
		if residentScriptTrialReady(first) || !residentScriptTrialReady(composite) {
			t.Error("segments run inside their composite, not as automatic trials")
		}
		for _, p := range []*activities.Script{first, second, composite} {
			w.aiActors.scripts[p.ID] = p
		}
		w.startResidentScript(e, composite)
		for range 200 {
			if e.aiActor.resident.script == nil {
				break
			}
			now = now.Add(500 * time.Millisecond)
			e.stepTokens, e.aiActor.nextStep = StepBurst, time.Time{}
			w.stepResidentScript(e)
		}
		if e.aiActor.resident.script != nil || (activities.Point{e.x, e.y}) != points[1] || !historyHas(e, "脚本结束", "组合") {
			t.Errorf("composite did not run both segments: at (%d,%d), want %v", e.x, e.y, points[1])
		}
	})
}

func TestValidateSegmentsRejectsUnknownAndLoopingSegments(t *testing.T) {
	a := &activities.Script{ID: "a", Segments: []string{"b"}}
	b := &activities.Script{ID: "b", Segments: []string{"a"}}
	if err := activities.ValidateSegments([]*activities.Script{a, b}); err == nil {
		t.Error("a composite looping back into itself must be rejected")
	}
	if err := activities.ValidateSegments([]*activities.Script{{ID: "c", Segments: []string{"missing"}}}); err == nil {
		t.Error("a composite with an unknown segment must be rejected")
	}
}

func TestScriptContractConfirmsAfterMatchingRuns(t *testing.T) {
	w, db, game := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 1000, 92, 99)
		e.inv = &inventory{}
		p := contractProgram(e, activities.ContractRequires{})
		p.Contract.Consumes = activities.ContractConsumes{Minutes: 2, Gold: 100}
		w.aiActors.scripts[p.ID] = p
		e.char.Gold = 10000

		// Each run goes through the resident runner: start, reach the end.
		run := func(spend int) {
			w.startResidentScript(e, p)
			e.char.Gold -= spend
			w.stepResidentScript(e)
			if e.aiActor.resident.script != nil {
				t.Fatal("the one-line program did not finish")
			}
			e.aiActor.resident.nextScriptTrial = time.Time{}
		}
		run(100)
		run(50)
		if p.Contract.Status != activities.ContractPending || w.scriptContracts[p.ID].Matches != 2 {
			t.Errorf("two matching runs must not confirm yet: %+v", w.scriptContracts[p.ID])
		}
		run(0)
		if p.Contract.Status != activities.ContractConfirmed || !historyHas(e, "脚本结束", "契约已确认") {
			t.Errorf("three matching runs must confirm the contract: %s %+v", p.Contract.Status, w.scriptContracts[p.ID])
		}
		// Medicine used by field recovery is the helper's, not the program's.
		medicine := e.inv[data.EquipSlots]
		for _, def := range game.Items {
			if def != nil && def.UseFunc == "ITEM_useRecovery" {
				medicine = w.newItem(def)
				break
			}
		}
		if mismatch := w.scriptContractMismatch(p.Contract, scriptRunMeasure{Floor: e.floor,
			ItemsUsed: map[int]int{medicine.ID: 3}}); len(mismatch) != 0 {
			t.Errorf("field recovery must not count as consumption: %v", mismatch)
		}
	})
	key := ""
	w.Do(func() { key = w.scriptContractStoreKey() })
	deadline := time.Now().Add(3 * time.Second)
	for {
		raw, _ := db.GetKV(context.Background(), key)
		if strings.Contains(raw, `"confirmed":true`) || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.Do(func() {
		p := w.aiActors.scripts["contract-test"]
		p.Contract.Status = activities.ContractPending
		w.loadScriptContractTallies([]*activities.Script{p})
		if p.Contract.Status != activities.ContractConfirmed {
			t.Error("a confirmed contract must stay confirmed after a reload")
		}
		e := p.Contract
		// A run that spends far more is recorded and returns the contract to pending.
		note := w.noteScriptContractRun(p, scriptRunMeasure{GoldSpent: 5000, Floor: e.Produces.At.Floor, ItemsUsed: map[int]int{}})
		tally := w.scriptContracts[p.ID]
		if !strings.Contains(note, "契约不符") || tally.Matches != 0 || len(tally.Mismatches) != 1 ||
			p.Contract.Status != activities.ContractPending {
			t.Errorf("mismatch = %q %+v", note, tally)
		}
		if w.noteScriptContractRun(p, scriptRunMeasure{Floor: e.Produces.At.Floor + 1}) == "" ||
			!strings.Contains(w.scriptContracts[p.ID].Mismatches[0], "结束在地图") {
			t.Errorf("ending elsewhere is a mismatch: %+v", w.scriptContracts[p.ID])
		}
	})
}

func TestAssistPanelChecksImportedProgramBeforeStart(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "script2-panel", 1000, 92, 99)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	pass := game.Items[2422]
	var program *activities.Script
	w.Do(func() {
		player := w.players[id]
		f := game.Floors[player.floor]
		var to activities.Point
		for d := 2; d <= 8 && to == (activities.Point{}); d++ {
			for _, p := range []activities.Point{{player.x + d, player.y}, {player.x - d, player.y}, {player.x, player.y + d}, {player.x, player.y - d}} {
				if _, warp := game.WarpAt(player.floor, p[0], p[1]); !warp && game.Tiles.Walkable(f, p[0], p[1]) &&
					len(w.searchAIResidentPath(player, player.x, player.y, aiWaypoint{x: p[0], y: p[1]}, 20)) > 0 {
					to = p
					break
				}
			}
		}
		program = &activities.Script{ID: "s2-panel-test", Title: "面板测试", Category: "交通", Floor: player.floor,
			Anchor: activities.Point{player.x, player.y}, Entries: []activities.ScriptEntry{{Floor: player.floor, Anchor: activities.Point{player.x, player.y}}},
			Code: [][]string{{"waitmap", itoa(player.floor), "3"}, {"walkpos", itoa(player.x), itoa(player.y)},
				{"set", "自动逃跑", "1"}, {"walkpos", itoa(to[0]), itoa(to[1])}, {"end"}},
			Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{
				At:    &activities.ContractPlace{Floor: player.floor, Anchor: activities.Point{player.x, player.y}},
				Items: []activities.ContractItem{{ID: pass.ID, Name: pass.Name}}},
				Produces: activities.ContractProduces{At: &activities.ContractPlace{Floor: player.floor, Anchor: to}}}}
		w.importedAssistRoutes = map[string]residentTrainingDestination{}
		w.assistPrograms = []*activities.Script{program}
		w.loadScript2AssistRoutes(w.assistPrograms)
		if _, ok := w.importedAssistRoutes[program.ID]; !ok {
			t.Error("a walk-only imported program must open to the panel")
		}
		player.noenemy = 1 << 30
	})
	client.take()
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	i := slices.IndexFunc(catalog.Scripts, func(s proto.AssistScript) bool { return s.ID == "s2-panel-test" })
	if !ok || i < 0 {
		t.Fatal("imported program missing from the panel catalog")
	}
	entry := catalog.Scripts[i]
	if !entry.Native || entry.Contract != "契约待确认" || len(entry.Missing) != 1 || !strings.Contains(entry.Missing[0], pass.Name) ||
		!strings.HasPrefix(entry.Reason, "缺少条件") || entry.Category != "交通" {
		t.Errorf("panel entry must list what is missing before the start: %+v", entry)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok || status.State != "stopped" || !strings.Contains(status.Detail, pass.Name) {
		t.Errorf("start must be refused while something is missing: %+v", status)
	}
	w.Do(func() {
		player := w.players[id]
		if player.assistTask != nil {
			t.Error("refused start left a task")
		}
		player.inv[data.EquipSlots] = w.newItem(pass)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		player := w.players[id]
		if player.assistTask == nil {
			t.Error("prepared player could not start the imported program")
			return
		}
		for range 60 {
			if player.assistTask == nil {
				break
			}
			now = now.Add(500 * time.Millisecond)
			player.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if player.assistTask != nil || w.scriptContracts[program.ID] == nil || w.scriptContracts[program.ID].Runs != 1 {
			var state string
			if task := player.assistTask; task != nil {
				state = fmt.Sprintf("%+v at %d(%d,%d)", task.result(), player.floor, player.x, player.y)
			}
			t.Errorf("the panel run must finish and be measured against the contract: task %s tally %+v",
				state, w.scriptContracts[program.ID])
		}
	})
}

func TestPlayerScriptMapNamesIncludeMapWaitsWithTimeout(t *testing.T) {
	w := &World{game: &data.Game{Floors: map[int]*data.Floor{
		1000: {Name: "萨姆吉尔村"},
		2000: {Name: "玛丽娜丝渔村"},
		3000: {Name: "加加村"},
	}}}
	script := &activities.Script{
		Floor:   1000,
		Entries: []activities.ScriptEntry{{Floor: 1000}, {Floor: 2000}},
		Code:    [][]string{{"waitmap", "1000"}, {"waitmap", "3000", "3", "入口"}, {"waitmap", "?"}},
	}
	want := []string{"萨姆吉尔村", "玛丽娜丝渔村", "加加村"}
	if got := w.playerScriptMapNames(script); !slices.Equal(got, want) {
		t.Fatalf("map names = %v, want %v", got, want)
	}
}

func TestScript2PilotOpensWalkOnlyProgramsToThePanel(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		programs, err := activities.LoadScripts("../activities/imports/script2-pilot.json")
		if err != nil {
			t.Fatal(err)
		}
		w.importedAssistRoutes = map[string]residentTrainingDestination{}
		w.loadScript2AssistRoutes(programs)
		byID := map[string]*activities.Script{}
		for _, p := range programs {
			byID[p.ID] = p
		}
		// Automated NPC replies must be verified free gates. Four reviewed
		// composites instead wait for the player to cross the gate.
		hasFreeGate := func(p *activities.Script) bool {
			d, ok := w.importedAssistRoutes[p.ID]
			if !ok {
				return false
			}
			return slices.ContainsFunc(d.script.Steps, func(step activities.NativeRouteStep) bool {
				if step.Action != activities.RouteGate {
					return false
				}
				_, _, ok := w.script2GateNPC(step, p.Requirements().Gates)
				return ok
			})
		}
		opened, composites := 0, 0
		for _, p := range programs {
			_, ok := w.importedAssistRoutes[p.ID]
			if ok {
				opened++
			}
			if !p.Composite() {
				continue
			}
			composites++
			code, err := script2Code(p, byID, 0)
			if err != nil {
				t.Fatal(err)
			}
			hasNPC := slices.ContainsFunc(code, func(line []string) bool { return stepIsNPC(line) })
			handoff, manual := script2Handoffs[p.ID]
			if manual && ok {
				pauses := 0
				for _, step := range w.importedAssistRoutes[p.ID].script.Steps {
					if step.Action == activities.RouteGate {
						t.Errorf("%s: automated gate instead of manual handoff", p.ID)
					}
					if step.Action == activities.RoutePause && step.To > 0 {
						pauses++
						if step.Floor != handoff.floor || step.To != handoff.to || step.At != handoff.landing || step.SkipPauseIfEquipped != nil {
							t.Errorf("%s: unexpected handoff: %+v", p.ID, step)
						}
					}
				}
				if pauses != 1 {
					t.Errorf("%s: expected one verified manual gate, got %d", p.ID, pauses)
				}
			}
			if ok != (!hasNPC || hasFreeGate(p) || manual) {
				t.Errorf("%s: unexpected panel access for a composite", p.ID)
			}
			if code[len(code)-1][0] != "end" || slices.ContainsFunc(code[:len(code)-1], func(line []string) bool { return line[0] == "end" }) {
				t.Errorf("%s: segments' own ends must fold into one final end", p.ID)
			}
			for _, id := range p.Segments {
				if seg := byID[id]; seg == nil || seg.Contract == nil || seg.Category != activities.SegmentCategory {
					t.Errorf("%s: segment %s without a contract", p.ID, id)
				} else if _, open := w.importedAssistRoutes[id]; open != (!slices.ContainsFunc(seg.Code, stepIsNPC) || hasFreeGate(seg)) {
					t.Errorf("%s: unexpected panel access for segment", id)
				}
			}
		}
		if composites == 0 || opened < 20 {
			t.Errorf("opened %d programs, %d composites", opened, composites)
		}
	})
}

func stepIsNPC(line []string) bool {
	switch line[0] {
	case "w", "talk", "button", "waitdlg", "npc_keyword":
		return true
	}
	return false
}

func TestCompositePreCheckCountsItemsAcrossSegments(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 1000, 92, 99)
		e.inv = &inventory{}
		pass := game.Items[2422]
		item := func(n int) activities.ContractItem {
			return activities.ContractItem{ID: pass.ID, Name: pass.Name, Count: n}
		}
		give := func(n int) {
			e.inv = &inventory{}
			for i := range n {
				e.inv[data.EquipSlots+i] = w.newItem(pass)
			}
		}
		check := func(name string, c *activities.ScriptContract, have, need int) {
			t.Helper()
			p := contractProgram(e, c.Requires)
			p.Contract = c
			got := w.scriptShortfalls(e, p)
			if need == 0 {
				if len(got) != 0 {
					t.Errorf("%s with %d: %s", name, have, describeShortfalls(got))
				}
				return
			}
			if len(got) != 1 || got[0].Kind != shortfallItem || got[0].Have != have || got[0].Need != need {
				t.Errorf("%s with %d: want %d needed, got %+v", name, have, need, got)
			}
		}
		at := &activities.ContractPlace{Floor: e.floor, Anchor: activities.Point{e.x, e.y}}

		// The first segment produces one pass, the second needs two.
		produce := &activities.ScriptContract{Requires: activities.ContractRequires{At: at},
			Produces: activities.ContractProduces{Items: []activities.ContractItem{item(1)}}}
		needTwo := &activities.ScriptContract{Requires: activities.ContractRequires{Items: []activities.ContractItem{item(2)}}}
		c := activities.CombineContracts([]*activities.ScriptContract{produce, needTwo})
		give(0)
		check("produces 1, needs 2", c, 0, 1)
		give(1)
		check("produces 1, needs 2", c, 1, 0)

		// Three segments each use up one pass.
		use := &activities.ScriptContract{Requires: activities.ContractRequires{Items: []activities.ContractItem{item(1)}},
			Consumes: activities.ContractConsumes{Items: []activities.ContractItem{item(1)}}}
		first := *use
		first.Requires.At = at
		c = activities.CombineContracts([]*activities.ScriptContract{&first, use, use})
		give(2)
		check("three consecutive uses", c, 2, 3)
		give(3)
		check("three consecutive uses", c, 3, 0)
	})
}
