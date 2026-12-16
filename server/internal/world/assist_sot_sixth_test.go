package world

import (
	"os"
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func TestSOTDSixth(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "sotsix", 100, 289, 96)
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
		gold := e.char.Gold
		for _, item := range []int{2580, 13041, 13061} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
		w.itemsChanged(e)
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		const name = sotPrefix + "D-6"
		n := w.sotMiner(e)
		if n == nil || !w.sotMineReady(e) {
			t.Errorf("miner=%t inside=%t route=%t entry=%+v", n != nil, w.sotInsideReady(), w.importedAssistRoutes[sotDMine].program != nil, w.sotEntry(e))
			return
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: name, ConfirmItems: []int{2580, 13041}}); task != nil {
			t.Error("swapped authorization")
			return
		}
		orig := n.npc
		temp := *orig
		n.npc = &temp
		defer func() { n.npc = orig }()
		arg := n.npc.Arg
		priced := strings.Replace(arg, "MONEY:-1", "MONEY:123", 1)

		n.npc.Arg = priced
		if w.sotFlightSlot(e, 1, 6) >= 0 || w.sotEntry(e).Reason == "" {
			t.Error("price change")
			return
		}
		n.npc.Arg = arg
		landed := false
		run := func(leg string, items ...int) bool {
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: leg, ConfirmItems: items})
			if task == nil {
				t.Errorf("start %s %+v", leg, res)
				return false
			}
			for i := 0; i < 2200 && task.state == "running"; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
				if e.floor == 10601 && e.x == 28 && e.y == 49 {
					landed = true
				}
			}
			if task.state != "done" {
				t.Errorf("%s %d %d %d %+v", leg, e.floor, e.x, e.y, task.result())
				return false
			}
			return true
		}
		if !run(name, 2580, 13061) || !strings.Contains(w.sotEntry(e).Reason, "萨村到坑道") || !run(sotDMine) || !landed || e.floor != 10601 || e.x != 29 || e.y != 40 || !strings.Contains(w.sotEntry(e).Reason, "坑道到第六站") || !run(sotDInside) || !nearSOT(e, sotStops[1][6], 1) || !run(name, 2580) {
			t.Errorf("handoff landed=%t at %d %d %d %+v", landed, e.floor, e.x, e.y, w.sotEntry(e))
			return
		}
		if e.char.Gold != gold || countItem(e, 2580) != 0 || countItem(e, 2581) != 1 || countItem(e, 13041) != 1 || countItem(e, 13061) != 0 {
			t.Error("cost or stone")
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("sixth")
	}
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 10602 || countItem(e, 2581) != 1 || w.sotEntry(e).ID != sotPrefix+"D-7" {
			t.Error("reload")
		}
	})
}

func continueSOTSixth(t *testing.T, w *World, e *entity, path string) {
	t.Helper()
	if _, err := w.LoadAIResidentScripts(path); err != nil {
		t.Fatal(err)
	}
	if countItem(e, 13061) != 1 {
		t.Fatal("lost single feather before sixth")
	}
	now := w.now()
	w.now = func() time.Time { return now }
	w.Rules.EncounterRate = 0
	gold := e.char.Gold
	landed, joined := false, false
	for tick := 0; tick < 2400; tick++ {
		now = now.Add(300 * time.Millisecond)
		e.stepTokens = StepBurst
		if task := e.assistTask; task != nil {
			w.advanceAssistTask(e, task)
		}
		w.stepAIResident(e)
		if e.floor == 10601 && e.x == 28 && e.y == 49 {
			landed = true
		}
		if e.floor == 10601 && e.x == 29 && e.y == 40 {
			joined = true
		}
		if countItem(e, 2581) == 1 && e.aiActor.resident.sharedAssist == nil {
			break
		}
	}
	if !landed || !joined || !nearSOT(e, sotStops[1][6], 1) || countItem(e, 2581) != 1 || countItem(e, 13041) != 1 || countItem(e, 13061) != 1 || e.char.Gold != gold-2000 || w.sotEntry(e).ID != sotPrefix+"D-7" {
		r := e.aiActor.resident
		t.Fatalf("resident mine landed=%t joined=%t at %d %d %d bid=%s last=%s entry=%+v", landed, joined, e.floor, e.x, e.y, residentSelectedBid(r.intent).Quest, r.lastScript, w.sotEntry(e))
	}
}

func TestSOTDSixthPriceDrift(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "sotprice", 1000, 92, 99)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e.char.Level = 90
		e.char.Gold = 1000
		w.addItem(e.inv, w.newItem(g.Items[2579]))
		w.itemsChanged(e)
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotDMine}); task != nil {
			t.Error("wrong stone")
			return
		}
		for _, it := range e.inv {
			if it != nil && it.ID == 2579 {
				it.ID = 2580
			}
		}
		w.itemsChanged(e)
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sotDMine})
		if task == nil {
			t.Errorf("start %+v", res)
			return
		}
		changed := false
		for i := 0; i < 1800 && task.state == "running"; i++ {
			if !changed && e.floor == 100 && e.x == 411 && e.y == 339 {
				n := w.sotMiner(e)
				if n == nil {
					t.Error("miner missing")
					return
				}
				orig := n.npc
				temp := *orig
				temp.Arg = strings.Replace(temp.Arg, "MONEY:-1", "MONEY:123", 1)
				n.npc = &temp
				defer func() { n.npc = orig }()
				changed = true
			}
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
		}
		if !changed || task.state != "stopped" || e.floor != 100 || e.char.Gold != 1000 || countItem(e, 2580) != 1 || e.window != nil {
			t.Errorf("changed=%t at %d %d %d %+v", changed, e.floor, e.x, e.y, task.result())
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
