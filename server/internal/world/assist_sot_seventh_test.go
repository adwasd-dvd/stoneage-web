package world

import (
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSOTDSeventh(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "sotseven", 1000, 92, 99)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[id]
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.char.Gold = 5000
		for _, item := range []int{2580, 13041} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
		w.itemsChanged(e)
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		if w.sotReturnEntry(e).GoldBudget != 2000 || !strings.Contains(w.sotReturnEntry(e).Progress, "已有萨姆吉尔集体羽毛") || strings.Contains(w.sotEntry(e).Reason, "补购") || !strings.Contains(w.sotEntry(e).Progress, "无需另买") {
			t.Errorf("shop ready=%t entry=%+v", w.sotSeventhReady(), w.sotEntry(e))
			return
		}
		for _, cmd := range []proto.AssistTaskControl{{ID: sotReturnPurchase, GoldLimit: 2000}, {ID: sotReturnPurchase, ConfirmGold: true, GoldLimit: 1999}, {ID: sotDSeventh}} {
			if task, _ := w.startAssistTask(e, cmd); task != nil {
				t.Error("unauthorized")
				return
			}
		}
		run := func(cmd proto.AssistTaskControl) bool {
			task, res := w.startAssistTask(e, cmd)
			if task == nil {
				t.Errorf("start %s %+v", cmd.ID, res)
				return false
			}
			for i := 0; i < 2200 && task.state == "running"; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
			}
			if task.state != "done" {
				t.Errorf("%s %d %d %d %+v", cmd.ID, e.floor, e.x, e.y, task.result())
				return false
			}
			return true
		}
		buy := proto.AssistTaskControl{ID: sotReturnPurchase, ConfirmGold: true, GoldLimit: 2000}
		if !run(buy) || e.char.Gold != 3000 || countItem(e, 13061) != 1 || countItem(e, 2580) != 1 || e.x != 93 || e.y != 101 {
			t.Error("purchase")
			return
		}
		if task, _ := w.startAssistTask(e, buy); task != nil {
			t.Error("duplicate")
			return
		}
		if !run(proto.AssistTaskControl{ID: sotDMine}) || !run(proto.AssistTaskControl{ID: sotDInside}) || !run(proto.AssistTaskControl{ID: sotPrefix + "D-6", ConfirmItems: []int{2580}}) {
			return
		}
		flight := proto.AssistTaskControl{ID: sotPrefix + "D-7", ConfirmItems: []int{2581, 13061}}
		if !run(flight) || e.floor != 1000 || countItem(e, 13061) != 0 || countItem(e, 2581) != 1 || !strings.Contains(w.sotEntry(e).Reason, "萨村到第七站") {
			t.Error("flight")
			return
		}
		if task, _ := w.startAssistTask(e, flight); task != nil {
			t.Error("duplicate flight")
			return
		}
		if !run(proto.AssistTaskControl{ID: sotDSeventh}) || !nearSOT(e, sotStops[1][7], 1) || !run(proto.AssistTaskControl{ID: sotPrefix + "D-7", ConfirmItems: []int{2581}}) || e.char.Gold != 3000 || countItem(e, 2582) != 1 || countItem(e, 13041) != 1 {
			t.Errorf("seventh %+v", w.sotEntry(e))
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("journey")
	}
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if !nearSOT(e, sotStops[1][7], 1) || countItem(e, 2582) != 1 || e.char.Gold != 3000 || w.sotEntry(e).ID != sotPrefix+"D-8" {
			t.Error("reload")
		}
	})
}

func continueSOTSeventh(t *testing.T, w *World, e *entity, path string) {
	t.Helper()
	if _, err := w.LoadAIResidentScripts(path); err != nil {
		t.Fatal(err)
	}
	now := w.now()
	w.now = func() time.Time { return now }
	w.Rules.EncounterRate = 0
	gold := e.char.Gold
	for tick := 0; tick < 2400; tick++ {
		now = now.Add(300 * time.Millisecond)
		e.stepTokens = StepBurst
		if task := e.assistTask; task != nil {
			w.advanceAssistTask(e, task)
		}
		w.stepAIResident(e)
		if countItem(e, 2582) == 1 && e.aiActor.resident.sharedAssist == nil {
			break
		}
	}
	if !nearSOT(e, sotStops[1][7], 1) || countItem(e, 2582) != 1 || countItem(e, 13041) != 1 || countItem(e, 13061) != 1 || e.char.Gold != gold-2000 || w.sotEntry(e).ID != sotPrefix+"D-8" {
		r := e.aiActor.resident
		t.Fatalf("resident seventh at %d %d %d bid=%s last=%s entry=%+v", e.floor, e.x, e.y, residentSelectedBid(r.intent).Quest, r.lastScript, w.sotEntry(e))
	}
}

func TestSOTDPurchaseGuards(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 1000, x: 92, y: 99})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[2580]))
		w.itemsChanged(e)
		e.aiActor.resident.credit.Principal = 1000
		e.char.Gold = w.residentProtectedGold(e) + 1999
		if w.sotReturnEntry(e).ID != "" {
			t.Error("reserved money")
		}
		e.char.Gold++
		if w.sotReturnEntry(e).ID != sotReturnPurchase {
			t.Error("budget")
			return
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotBridgePurchase, ConfirmGold: true, GoldLimit: 2000}); task != nil {
			t.Error("stale stage")
			return
		}
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sotReturnPurchase, ConfirmGold: true, GoldLimit: 2000})
		if task == nil {
			t.Errorf("buy %+v", res)
			return
		}
		gold := e.char.Gold
		shop := w.sotReturnOffer(e).shop
		original := shop.npc
		other := *original
		other.Source = "other"
		shop.npc = &other
		defer func() { shop.npc = original }()
		w.advanceAssistTask(e, task)
		if task.state != "stopped" || e.char.Gold != gold || countItem(e, 13061) != 0 || countItem(e, 2580) != 1 {
			t.Error("shop changed")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestSOTDHomeResume(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 2006, x: 20, y: 16})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, id := range []int{2580, 13041} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		w.itemsChanged(e)
		if _, v := w.residentSOT(e); v != 0 {
			t.Error("group")
		}
		w.addItem(e.inv, w.newItem(g.Items[13061]))
		w.itemsChanged(e)
		a, v := w.residentSOT(e)
		if v == 0 || a.ID != sotPrefix+"D-6" {
			t.Errorf("home %+v", a)
			return
		}
		w.chooseResidentIntent(e)
		if !w.stepResidentSelectedSkill(e) || e.assistTask == nil {
			t.Error("home dispatch")
			return
		}
		w.advanceAssistTask(e, e.assistTask)
		if e.floor != 1000 || countItem(e, 13061) != 0 || countItem(e, 13041) != 1 || countItem(e, 2580) != 1 {
			t.Errorf("home flight %d", e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestSOTDRejoinShop(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 1000, x: 33, y: 57})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.char.Gold = 50000
		w.addItem(e.inv, w.newItem(g.Items[2575]))
		w.itemsChanged(e)
		now := w.now()
		w.now = func() time.Time { return now }
		w.stepAIResident(e)
		for i := 0; i < 30; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			if e.assistTask == nil || e.assistTask.start.ID != sotStartPurchase {
				t.Error("missing purchase")
				return
			}
			w.advanceAssistTask(e, e.assistTask)
			if !nearSOT(e, sotStops[1][0], 15) {
				break
			}
		}
		if nearSOT(e, sotStops[1][0], 12) || countItem(e, 13061) != 0 {
			t.Error("midway")
			return
		}
		w.aiActors.nextTick = now.Add(time.Hour)
		w.saveAIActor(e)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("shop walk")
	}
	flushSaves(w)
	next := New(g, db, w.log, 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	a := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	if _, err := next.LoadAIResidentScripts(path); err != nil {
		t.Fatal(err)
	}
	if entry, v := next.residentSOT(e); v == 0 || entry.ID != sotStartPurchase {
		t.Fatalf("rejoin %+v", entry)
	}
	e.char.Gold = 0
	if entry, v := next.residentSOT(e); v == 0 || entry.ID != sotFirstQuest {
		t.Fatalf("walk fallback %+v", entry)
	}
}

func TestSOTNewGroupBeforePayment(t *testing.T) {
	game := *testWorldGame(t)
	game.Items = maps.Clone(game.Items)
	w, db, g := setupWithGame(t, &game)
	gemLibrary(t, w)
	c := newChar(t, db, "sot-paid", 1000, 92, 99)
	w.Enter(c, &fakeClient{})
	checked := false
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Gold = 5000
		e.char.Level = 90
		for _, id := range []int{2580, 13042} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if a := w.sotEntry(e); !strings.Contains(a.Reason, "补购") {
			t.Errorf("other village %+v", a)
		}
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sotReturnPurchase, ConfirmGold: true, GoldLimit: 2000})
		if task == nil {
			t.Error(res)
			return
		}
		cp := w.assistTaskCheckpoint(e, task)
		if cp == nil {
			t.Error("missing purchase checkpoint")
			return
		}
		if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase != "purchase" || !strings.Contains(k.Next, "2000") {
			t.Errorf("purchase guide %+v", k)
		}
		w.addItem(e.inv, w.newItem(g.Items[13041]))
		original := game.Items[13041]
		wrong := *original
		wrong.Argument = "1 1000 93 99"
		game.Items[13041] = &wrong
		if w.sotReturnGroup(e, sotShop(6, 1000)) {
			t.Error("wrong landing accepted")
		}
		game.Items[13041] = original
		if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase != "unconfirmed" {
			t.Errorf("stale guide %+v", k)
		}
		w.stepSOT(e, task)
		if task.state != "stopped" {
			t.Error("stale purchase still active")
		}
		e.assistOffer, e.assistCheckpointStored = cp, true
		w.resumeAssistCheckpoint(e)
		if e.assistTask != nil || e.char.Gold != 5000 || !w.hasItem(e, 2580) || !w.hasItem(e, 13041) || w.hasItem(e, 13061) {
			t.Error("unexpected purchase")
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("incomplete group check")
	}
}
