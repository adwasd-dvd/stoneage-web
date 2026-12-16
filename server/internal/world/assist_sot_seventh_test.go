package world

import (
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
		if w.sotReturnEntry(e).GoldBudget != 2000 || !strings.Contains(w.sotEntry(e).Reason, "补购") {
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
	if !nearSOT(e, sotStops[1][7], 1) || countItem(e, 2582) != 1 || countItem(e, 13041) != 1 || countItem(e, 13061) != 0 || w.sotEntry(e).ID != sotPrefix+"D-8" {
		r := e.aiActor.resident
		t.Fatalf("resident seventh at %d %d %d bid=%s last=%s entry=%+v", e.floor, e.x, e.y, residentSelectedBid(r.intent).Quest, r.lastScript, w.sotEntry(e))
	}
}
