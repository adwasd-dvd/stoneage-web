package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestShinzoJourney(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "shinzowalk", 2000, 64, 58)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	gold := 0
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.char.Level = 100
		e.setEventDone(4)
		gold = e.char.Gold
		w.Rules.EncounterRate = 0
	})
	stage := func(want string) {
		w.Do(func() {
			e := w.players[id]
			task := &playerAssistTask{start: proto.AssistTaskControl{ID: shinzoJade}}
			k := w.assistHelpPlan(e, task).QuestKnowledge
			if k == nil || k.Phase != want {
				t.Errorf("want %s got %+v", want, k)
			}
		})
	}
	walk := func(key string, f, x, y int) {
		runAntelopeWalk(t, w, id, gold, key, f, x, y, 0)
		if t.Failed() {
			t.FailNow()
		}
	}
	lookup := func(file string, f, x, y int) *entity {
		var found *entity
		w.Do(func() {
			for _, n := range w.floors[f] {
				if n.npc != nil && n.x == x && n.y == y && slices.Contains(n.npc.Args, "file:"+file) {
					found = n
				}
			}
		})
		if found == nil {
			t.Fatal(file)
		}
		return found
	}
	talk := func(file string, f, x, y int) {
		n := lookup("king/"+file, f, x, y)
		win, _ := exTalk(w, cl, id, n)
		if win == nil {
			t.Fatal(file)
		}
		exFinish(w, cl, id, n, win)
	}
	panel := func(key, hint string) {
		cl.take()
		w.AssistCatalog(id)
		cat, ok := find[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("no catalog")
		}
		for _, s := range cat.Scripts {
			if s.ID == key {
				if !s.Native || !strings.Contains(s.Folder, "2.5") || !strings.Contains(s.Purpose, hint) {
					t.Fatalf("%s %s %s native=%v", key, s.Folder, s.Purpose, s.Native)
				}
				return
			}
		}
		t.Fatal("missing", key)
	}
	panel(shinzoGate, "缺护身符")
	panel(shinzoJade, "交黑玉后")
	panel(shinzoHelp, "帮打")
	walk(shinzoStart, 2000, 50, 49)
	talk("event69_3", 2000, 50, 48)
	w.Do(func() {
		if !w.players[id].eventNow(69) {
			t.Error("missing quest")
		}
	})
	// Player confirms the existing flight with a group feather.
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				e.inv[i] = w.newItem(w.game.Items[13045])
				w.addItem(e.inv, w.newItem(w.playerFeatherOffer(e, 2000).good.def))
				return
			}
		}
		t.Error("no space for group feather")
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "assa-58506317abd9", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 2600 && e.assistTask != nil && e.assistTask.state == "running"; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.floor != 5000 || e.assistTask != nil || w.countItem(e, 13045) != 0 || e.char.Gold != gold {
			t.Errorf("flight ended at %d (%d,%d) active=%v", e.floor, e.x, e.y, e.assistTask != nil)
		}
	})
	if t.Failed() {
		return
	}
	walk(shinzoFord, 30600, 15, 11)
	talk("event69_1", 30600, 15, 10)
	if exCount(w, id, 19621) != 1 {
		t.Fatal("amulet missing")
	}
	panel(shinzoFord, "已有护身符")
	walk(shinzoGate, 30606, 28, 9)
	if exCount(w, id, 19621) != 1 {
		t.Fatal("spent before confirmation")
	}
	gate := lookup("king/event69_2", 30606, 29, 9)
	win, _ := exTalk(w, cl, id, gate)
	if win == nil || win.Buttons != BtnYesNo {
		t.Fatal("missing confirmation")
	}
	w.NpcWindowReply(id, gate.id, win.Seq, BtnYes, "")
	w.Do(func() {
		e := w.players[id]
		if e.floor != 30601 || e.x != 86 || e.y != 34 {
			t.Error("unexpected landing")
		}
	})
	if exCount(w, id, 19621) != 0 {
		t.Fatal("amulet not spent")
	}
	walk(shinzoFirst, 30602, 47, 24)
	talk("event69_4", 30602, 47, 23)
	if exCount(w, id, 19622) != 1 {
		t.Fatal("gold bead missing")
	}
	stage("battle")
	panel(shinzoFirst, "已有金珠")
	walk(shinzoBoss, 30605, 7, 10)
	if exCount(w, id, 19622) != 1 {
		t.Fatal("lost bead")
	}

	// Deliberately strong solo fixture. Exercise actual commands and the
	// post-battle map, not average win rate.
	boss := lookup("add80/king/event69_5.arg", 30605, 7, 9)
	w.Do(func() {
		e := w.players[id]
		w.rnd = rand.New(rand.NewPCG(1471, 1))
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
	})
	cl.take()
	talkYes(t, w, id, cl, boss)
	for range 100 {
		target := -1
		w.Do(func() {
			if ft := w.players[id].fight; ft != nil {
				for _, foe := range ft.b.F {
					if foe != nil && foe.Enemy() && foe.Alive() {
						target = foe.Slot
						break
					}
				}
			}
		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight != nil || e.floor != 30607 || e.x != 7 || e.y != 11 {
			t.Errorf("after battle %d %d,%d fight=%v", e.floor, e.x, e.y, e.fight != nil)
		}
		gold = e.char.Gold
	})
	if t.Failed() {
		return
	}
	stage("exchange")
	king := lookup("add80/king/event69_6", 30607, 7, 9)
	win, _ = exTalk(w, cl, id, king)
	if win == nil {
		t.Fatal("no jade exchange")
	}
	exFinish(w, cl, id, king, win)
	if exCount(w, id, 19622) != 0 || exCount(w, id, 19623) != 1 {
		t.Fatal("missing jade")
	}
	walk(shinzoJade, 30602, 47, 24)
	if exCount(w, id, 19623) != 1 {
		t.Fatal("lost jade")
	}
	talk("event69_4", 30602, 47, 23)
	w.Do(func() {
		if !w.players[id].eventNow(70) {
			t.Error("missing next quest")
		}
	})
	if exCount(w, id, 19623) != 0 {
		t.Fatal("jade not turned in")
	}

	stage("confirm")
	panel(shinzoJade, "已交黑玉，再和新藏")
	panel(shinzoExit, "再和新藏")
	talk("event69_4", 30602, 47, 23)
	w.Do(func() {
		if !w.players[id].eventDone(69) || !w.players[id].eventNow(70) {
			t.Error("missing final dialogue")
		}
	})
	stage("return")
	panel(shinzoExit, "祖母")
	walk(shinzoExit, 5000, 45, 41)
	gold = 50000
	w.Do(func() { w.players[id].char.Gold = gold })
	panel(shinzoGrandma, "使用渔村羽毛")
	entry := gapEntry(t, w, cl, id, shinzoGrandma)
	if !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == "return_hub" }) {
		t.Fatalf("no return action: %s %+v", entry.Reason, entry.Gaps)
	}
	plan := func(action, key string) *proto.AssistPlanResult {
		cl.take()
		w.AssistPlan(id, proto.AssistPlanReq{Parts: []string{shinzoGrandma}, Action: action, PlanID: key})
		r, ok := find[*proto.AssistPlanResult](cl.take())
		if !ok || r.Gap != "" {
			t.Fatalf("hub %s: %+v", action, r)
		}
		return r
	}
	quote := plan("hub", "").Preview
	if !strings.Contains(quote.Title, "祖母") || quote.GoldBudget != 0 || quote.Ticket == "" {
		t.Fatalf("quote %+v", quote)
	}
	w.Do(func() {
		if w.players[id].char.Gold != gold {
			t.Error("preview spent money")
		}
	})
	if !plan("confirm-hub", quote.ID).Started {
		t.Fatal("no return")
	}
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("missing hub task")
			return
		}
		if k := w.assistHelpPlan(e, e.assistTask).QuestKnowledge; k == nil || k.Phase != "grandma" {
			t.Errorf("hub knowledge %+v", k)
		}
	})
	gold -= quote.GoldBudget
	w.Do(func() {
		e := w.players[id]
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for i := 0; i < 400 && e.assistTask != nil; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.char.Gold != gold || e.floor != 2000 || e.assistTask != nil || e.eventDone(70) {
			t.Errorf("return %d %d", e.floor, e.char.Gold)
		}
	})
	if t.Failed() {
		return
	}
	walk(shinzoGrandma, 2000, 48, 48)
	talk("event69_7", 2000, 49, 47)
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(70) || !hasShinzoMarefia(e) || w.countItem(e, 19624) != 1 {
			t.Error("missing quest rewards")
		}
	})
	stage("done")
	panel(shinzoGrandma, "已完成领取")
}

// A helper may be left in the original room, or travel with the winner.
// Neither route should require the leader's quest or consume an item.
func TestShinzoHelperExit(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, tc := range []struct {
		key      string
		floor, y int
	}{{shinzoReturn, 30605, 10}, {shinzoJade, 30607, 11}} {
		t.Run(tc.key, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "froghelper", tc.floor, 7, tc.y)
			cl := &fakeClient{}
			id := int(c.ID)
			w.Enter(c, cl)
			var gold int
			var bag string
			w.Do(func() {
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e := w.players[id]
				e.char.Level = 100
				entry := proto.AssistScript{ID: tc.key}
				w.describeShinzo(e, &entry)
				if !strings.Contains(entry.Purpose, "帮打") || strings.Contains(entry.Purpose, "接委托") {
					t.Errorf("helper hint: %s", entry.Purpose)
				}
				e.setEventNow(69)
				w.describeShinzo(e, &entry)
				if !strings.Contains(entry.Purpose, "帮打") || !strings.Contains(entry.Purpose, "⑦") {
					t.Errorf("helper with quest: %s", entry.Purpose)
				}
				setFlag(&e.char.NowEvents, 69, false)
				gold, bag = e.char.Gold, e.inv.String()
				w.Rules.EncounterRate = 0
			})
			if t.Failed() {
				return
			}
			runAntelopeWalk(t, w, id, gold, tc.key, 30602, 47, 24, 0)
			if t.Failed() {
				return
			}
			runAntelopeWalk(t, w, id, gold, shinzoExit, 5000, 45, 41, 0)
			w.Do(func() {
				e := w.players[id]
				if e.inv.String() != bag || e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) {
					t.Error("helper inventory or quest changed")
				}
			})
		})
	}
}

func TestShinzoGuide(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "guide", 2000, 64, 58)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.inv = &inventory{}
		task := &playerAssistTask{start: proto.AssistTaskControl{ID: shinzoGrandma}}
		check := func(phase string) assistHelpPlan {
			p := w.assistHelpPlan(e, task)
			if k := p.QuestKnowledge; k == nil || k.Phase != phase || k.summary() == "" {
				t.Errorf("want %s got %+v", phase, k)
			}
			return p
		}
		if importedQuestGuide(shinzoFlight) != "" || w.questKnowledgeFor(e, shinzoFlight) != nil {
			t.Error("flight alone is not a quest")
		}
		check("adult")
		e.setEventDone(4)
		check("accept")
		e.setEventNow(69)
		check("amulet")
		w.addItem(e.inv, w.newItem(w.game.Items[19621]))
		check("gate")
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[19623]))
		check("amulet")
		w.addItem(e.inv, w.newItem(w.game.Items[19621]))
		check("gate")
		w.placeOnFloor(e, 30602, 47, 24, 0)
		check("jade")
		if h := w.questKnowledgeFor(e, importedQuestGuide(shinzoHelp)); h == nil || h.Phase != "helper" {
			t.Error(h)
		}
		e.inv = &inventory{}
		e.setEventNow(70)
		before := check("confirm")
		w.placeOnFloor(e, 5000, 45, 41, 0)
		check("amulet")
		w.placeOnFloor(e, 2000, 64, 58, 0)
		e.setEventDone(69)
		ready := check("grandma")
		if before.matches(ready) {
			t.Error("stale hand-in suggestion")
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[1507])
		}
		full := check("grandma")
		if ready.matches(full) || !strings.Contains(full.QuestKnowledge.summary(), "还差 1 格") {
			t.Error("bag")
		}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{TempNo: 2}
		}
		if full.matches(check("pet-space")) {
			t.Error("pet slots")
		}
		e.setEventDone(70)
		check("done")
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestShinzoPlayerHelp(t *testing.T) {
	for _, choice := range []string{"keep", "check"} {
		t.Run(choice, func(t *testing.T) { testShinzoPlayerHelp(t, choice) })
	}
}
func testShinzoPlayerHelp(t *testing.T, choice string) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "private", 30607, 7, 11)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var m scriptHelpModel
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.char.Level = 100
		e.setEventDone(4)
		e.setEventNow(69)
		w.addItem(e.inv, w.newItem(w.game.Items[19622]))
		m = useTestScriptHelp(w, t.Context())
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: shinzoJade, Action: "start"})
	var pause string
	var task *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		task = e.assistTask
		if task == nil {
			t.Error("route not started")
			return
		}
		w.pausePlayerAssistTaskFor(e, assistReasonNPC, "private")
		pause = task.help.pauseID
	})
	if pause == "" {
		t.Fatal("no help offered")
	}
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause})
	facts := nextScriptHelpFacts(t, m)
	if facts.QuestKnowledge == nil || facts.QuestKnowledge.Phase != "exchange" || facts.Checkpoint.Script != shinzoJade || !slices.Equal(facts.Options, []string{"keep", "check"}) {
		t.Fatalf("unexpected facts %+v", facts)
	}
	raw, _ := json.Marshal(facts)
	t.Logf("synthetic facts %s", raw)
	m.reply <- `{"goal":"` + choice + `"}`
	waitActorCondition(t, w, func() bool { return task.help.request == nil })
	w.Do(func() {
		e := w.players[id]
		if task.state != "paused" || e.assistTask != task || !w.hasItem(e, 19622) || w.hasItem(e, 19623) {
			t.Error("unexpected advancement")
		}
	})
	for _, ev := range cl.take() {
		if status, ok := ev.(*proto.AssistHelpStatus); ok && strings.Contains(status.Detail, "金珠换黑玉") && status.PreviewID == "" {
			return
		}
	}
	t.Fatal("missing exchange hint")
}

func TestShinzoHelperRecovery(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, tc := range []struct {
		id       string
		floor, y int
		mode     string
	}{
		{shinzoJade, 30607, 11, "supply"}, {shinzoReturn, 30605, 10, "supply"},
		{shinzoJade, 30607, 11, "timeout"}, {shinzoJade, 30607, 11, "quest"},
		{shinzoJade, 30607, 11, "prepared"}, {shinzoJade, 30607, 11, "rejoin"}, {shinzoJade, 30607, 11, "landing"},
	} {
		t.Run(tc.id+tc.mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.RecordAIHistory = true
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.aiActors.nextTick = now.Add(time.Hour)
				w.Rules.EncounterRate = 0
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, tc.floor, 7, tc.y)
				prepareSharedAssistResident(w, e)
				e.char.HP = 1
				gold := e.char.Gold
				if tc.mode == "quest" {
					e.setEventNow(69)
				}
				if !w.startResidentSharedAssist(e, tc.id, tc.id) {
					t.Error("start")
					return
				}
				run := p.resident.sharedAssist
				give := func() {
					hp, _ := w.maxHPMP(e)
					for _, d := range game.Items {
						if d != nil && d.UseFunc == "ITEM_useRecovery" && d.Field != 1 && strings.HasPrefix(d.Argument, "体") && argNum(d.Argument, "体", 1)*9 >= hp*10 {
							e.inv[data.EquipSlots] = w.newItem(d)
							return
						}
					}
					t.Error("missing strong recovery item")
				}
				if tc.mode == "prepared" {
					give()
				}
				w.tickPlayerAssistTasks()
				if tc.mode != "prepared" {
					if run.task.reason != assistReasonPlayerHP || !strings.Contains(run.task.detail, "%") {
						t.Errorf("pause %+v", run.task.result())
						return
					}
					held := w.stepResidentSharedAssist(e)
					if tc.mode == "quest" {
						if held || p.resident.sharedAssist != nil {
							t.Error("quest held")
						}
						return
					}
					if !held || e.assistTask != run.task {
						t.Error("lost cursor")
						return
					}
					if !w.stepResidentSharedAssist(e) || residentHistoryCount(p, tc.id) != 1 {
						t.Error("expected one wait record")
					}
					if tc.mode == "landing" || tc.mode == "rejoin" {
						if tc.mode == "landing" {
							w.placeOnFloor(e, 30602, 47, 24, e.dir)
						}
						floor, x, y := e.floor, e.x, e.y
						leader := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], floor, x+1, y)
						w.attachCompanion(leader, p)
						now = now.Add(residentSharedAssistPatience)
						give()
						w.tickConfiguredFieldRecovery()
						w.tickPlayerAssistTasks()
						if p.owner != leader || e.party == nil || p.resident.sharedAssist != nil || e.assistTask != nil || !run.closed || e.floor != floor || e.x != x || e.y != y {
							t.Error("old route survived recruitment")
						}
						return
					}
					if tc.mode == "timeout" {
						now = now.Add(residentSharedAssistPatience)
						e.char.HP = -1
						w.tickPlayerAssistTasks()
						if run.task.state != "paused" {
							t.Error("late heal restarted expired walk")
						}
						if w.stepResidentSharedAssist(e) || p.resident.sharedAssist != nil || e.assistTask != nil {
							t.Error("infinite wait")
						}
						return
					}
					now = now.Add(10 * time.Second)
					give()
				}
				for i := 0; i < 4000 && p.resident.sharedAssist != nil; i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = StepBurst
					w.tickConfiguredFieldRecovery()
					w.tickPlayerAssistTasks()
					w.stepResidentSharedAssist(e)
				}
				if run.task.result().State != assistTaskCompleted || e.floor != 30602 || e.x != 47 || e.y != 24 || e.char.HP != -1 || e.inv[data.EquipSlots] != nil || e.char.Gold != gold || e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) {
					t.Errorf("arrival %d %d %d hp %d result %+v", e.floor, e.x, e.y, e.char.HP, run.task.result())
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestShinzoHandoff(t *testing.T) {
	w, db, _ := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "shinzohint", 5000, 45, 41)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		e.inv = &inventory{}
		original := e.floor
		defer func() { e.floor = original }()
		check := func(floor int, script, text string) {
			e.floor = floor
			for _, h := range w.assistHandoffs(e) {
				if h.Group == "shinzo" {
					if h.Script != script || !strings.Contains(h.Hint, text) {
						t.Errorf("floor=%d want %q %s got %+v", floor, script, text, h)
					}
					return
				}
			}
			t.Error("no handoff")
		}
		check(30607, shinzoJade, "帮打")
		check(30605, shinzoReturn, "帮打")
		check(30602, shinzoExit, "帮打")
		e.setEventDone(4)
		check(fishingElderHouse, "", "步行出门")
		check(2000, shinzoStart, "祖父")
		e.setEventNow(69)
		check(2000, "", "渔村-福村")
		check(5000, shinzoFord, "护身符")
		check(30600, "", "护身符")
		w.addItem(e.inv, w.newItem(w.game.Items[19621]))
		check(30600, shinzoGate, "单独")
		check(30606, "", "卡卡金宝")
		e.inv = &inventory{}
		check(30601, shinzoFirst, "金珠")
		w.addItem(e.inv, w.newItem(w.game.Items[19622]))
		check(30602, shinzoBoss, "带队")
		check(30607, "", "换黑玉")
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(w.game.Items[19623]))
		check(30607, shinzoJade, "交付")
		e.setEventNow(70)
		check(5000, "", "核对")
		if w.questKnowledgeFor(e, shinzoQuest).Phase != "unconfirmed" {
			t.Error("conflicting items")
		}
		e.inv = &inventory{}
		check(5000, shinzoFord, "已交黑玉")
		check(30601, shinzoFirst, "再和新藏")
		row := proto.AssistScript{ID: shinzoFirst}
		w.describeShinzo(e, &row)
		if strings.Contains(row.Purpose, "领取金珠") || !strings.Contains(row.Purpose, "再和新藏") {
			t.Error(row.Purpose)
		}
		check(30602, "", "再和新藏")
		e.setEventDone(69)
		check(30602, shinzoExit, "出洞")
		check(fishingElderHouse, "", "步行出门")
		check(2000, shinzoGrandma, "玛蕾菲雅")
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[1507])
		}
		check(2000, "", "还差")
		e.setEventDone(70)
		check(2000, "", "已完成")
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestShinzoDepartureAdvice(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "advice", 2000, 64, 58)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.inv = &inventory{}
		e.char.Gold = 0
		e.setEventDone(4)
		back, out := w.playerFeatherOffer(e, fishingVillage), w.playerFeatherOffer(e, 5000)
		if back.shop == nil || out.shop == nil || back.good.price <= 0 || out.good.price <= 0 {
			t.Error("missing shop")
			return
		}
		total := back.good.price + out.good.price
		k := w.shinzoKnowledge(e, shinzoStart)
		if k.Phase != "accept" || !strings.Contains(k.Next, fmt.Sprintf("补齐需 %d 石币，可用石币还差 %d", total, total)) || !strings.Contains(k.Next, "单挑") || e.char.Gold != 0 || w.countItem(e, back.good.def.ID) != 0 {
			t.Error(k.Next)
		}
		e.setEventNow(69)
		w.addItem(e.inv, w.newItem(back.good.def))
		e.char.Gold = out.good.price
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{TempNo: 2}
		}
		k = w.shinzoKnowledge(e, shinzoFirst)
		if !strings.Contains(k.Next, fmt.Sprintf("还缺福村羽毛，补齐需 %d 石币", out.good.price)) || strings.Contains(k.Next, "还差") || !strings.Contains(k.Next, "宠栏已满") {
			t.Error(k.Next)
		}
		w.addItem(e.inv, w.newItem(out.good.def))
		if hint := w.shinzoDepartureAdvice(e); !strings.Contains(hint, "往返羽毛已备齐") || strings.Contains(hint, "补齐需") {
			t.Error(hint)
		}
		if h := w.shinzoKnowledge(e, shinzoHelp); strings.Contains(h.Next, "单挑") || strings.Contains(h.Next, "羽毛") {
			t.Error(h.Next)
		}
		e.setEventDone(69)
		if w.shinzoDepartureAdvice(e) != "" {
			t.Error("finished")
		}
	})
}

// A player returning to the elder's house still has to walk outside. The
// street guide ends beside the grandmother; only the player may claim MM.
func TestPlayerShinzoElderHandoffAfterRelog(t *testing.T) {
	for side, door := range fishingCircuit.leaveHome {
		for tickets := 0; tickets <= 1; tickets++ {
			t.Run(fmt.Sprintf("door-%d/tickets-%d", side, tickets), func(t *testing.T) {
				testPlayerShinzoElderHandoff(t, door, tickets)
			})
		}
	}
}

func testPlayerShinzoElderHandoff(t *testing.T, door aiWaypoint, tickets int) {
	w, db, game := setup(t)
	loadSealLibrary(t, w, false)
	exit, ok := game.WarpAt(fishingElderHouse, door.x, door.y)
	if !ok || exit.ToFloor != fishingVillage {
		t.Fatal("missing village exit")
	}
	const gold = 15000
	c := newChar(t, db, "elderwalk", fishingElderHouse, door.x, door.y-5)
	c.Level, c.Gold = 100, gold
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		e.inv = &inventory{}
		if tickets == 1 {
			w.addItem(e.inv, w.newItem(game.Items[13062]))
		}
		// Persist the prepared bag through the same path as an item change.
		w.itemsChanged(e)
	})
	relog := func() {
		t.Helper()
		<-w.Leave(id, cl)
		if !w.Flush(5 * time.Second) {
			t.Fatal("save timeout")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		cl = &fakeClient{}
		w.Enter(saved, cl)
	}
	checkFare := func(e *entity) {
		t.Helper()
		if e.char.Gold != gold || w.countItem(e, 13062) != tickets || w.residentQuestFeatherCount(e, "feather:2000") != tickets {
			t.Errorf("return fare changed: gold delta %d, tickets %d", e.char.Gold-gold, w.countItem(e, 13062))
		}
	}
	pending := func(e *entity) {
		t.Helper()
		checkFare(e)
		if !e.eventDone(69) || !e.eventNow(70) || e.eventDone(70) || hasShinzoMarefia(e) || w.hasItem(e, 19624) || e.window != nil || e.assistTask != nil {
			t.Error("expected an unclaimed reward without an automatic dialogue or trip")
		}
	}
	handoff := func(script, hint string) {
		t.Helper()
		cl.take()
		w.AssistCatalog(id)
		cat, ok := find[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("missing catalog")
		}
		for _, entry := range cat.Scripts {
			if entry.ID == shinzoGrandma && slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == "return_hub" }) {
				t.Fatal("quoted a second return trip")
			}
		}
		for _, h := range cat.Handoffs {
			if h.Group == "shinzo" && h.Script == script && strings.Contains(h.Hint, hint) {
				return
			}
		}
		t.Fatalf("missing Shinzo handoff for %q (%s)", script, hint)
	}
	exChar(w, id, pending)
	relog()
	exChar(w, id, pending)
	if t.Failed() {
		return
	}
	handoff("", "步行出门")
	for y := door.y - 5; y < door.y; y++ {
		exChar(w, id, func(e *entity) {
			if e.floor != fishingElderHouse || e.x != door.x || e.y != y {
				t.Errorf("unexpected position before door step %d", y)
			}
			checkFare(e)
			e.stepTokens = StepBurst
		})
		w.Move(id, door.x, y, 7)
	}
	exChar(w, id, func(e *entity) {
		pending(e)
		if e.floor != exit.ToFloor || e.x != exit.ToX || e.y != exit.ToY {
			t.Error("not at the native exit destination")
		}
	})
	handoff(shinzoGrandma, "祖母")
	cl.take()
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: shinzoGrandma})
	var grandma *entity
	exChar(w, id, func(e *entity) {
		clock, now := w.now, w.now()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 250 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			checkFare(e)
			if e.floor != fishingVillage {
				t.Error("guide left the village")
				return
			}
			if e.assistTask == nil {
				break
			}
		}
		grandma = w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
		if grandma == nil || chebyshev(e, grandma) > 1 {
			t.Error("guide missed grandmother")
		}
		pending(e)
	})
	status, ok := findLast[*proto.AssistTaskStatus](cl.take())
	if !ok || status.ID != shinzoGrandma || status.State != "done" {
		t.Fatal("street walk did not finish")
	}
	if t.Failed() {
		return
	}

	// Simulate the player's own NPC interaction only after the guide stops.
	win, _ := exTalk(w, cl, id, grandma)
	if win == nil {
		t.Fatal("missing manual claim dialogue")
	}
	exFinish(w, cl, id, grandma, win)
	claimed := func(e *entity) {
		checkFare(e)
		owned := 0
		for _, pet := range e.pets.Pets {
			if pet != nil && pet.TempNo == 718 && pet.Owner == e.char.ID {
				owned++
			}
		}
		if !e.eventDone(70) || owned != 1 || w.countItem(e, 19624) != 1 {
			t.Error("expected one owned MM and one necklace")
		}
	}
	exChar(w, id, claimed)
	relog()
	exChar(w, id, claimed)
	handoff("", "已完成")
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
