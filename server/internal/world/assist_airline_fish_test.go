package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestAirlineFishWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{airlineFishSam: 10201, airlineFishKuo: 10201, airlineFishQika: 200}, false, 200*time.Millisecond)
}

func TestAirlineFishSupply(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "fish-buy", 3400, 63, 48)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
		}
		e := w.players[id]
		e.char.Gold, e.noenemy = 10000, 1<<30
		e.inv = &inventory{}
	})
	q := gapEntry(t, w, cl, id, airlineFishPrepared)
	if q.FillGold != 2000 || !slices.Equal(q.FillItems, []int{13066}) {
		t.Fatalf("quote %+v", q)
	}
	cmd := proto.AssistTaskControl{ID: q.ID, Action: "fill", FillItems: q.FillItems, FillGold: q.FillGold}
	w.Do(func() { w.addItem(w.players[id].inv, w.newItem(g.Items[13046])) })
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.char.Gold != 10000 || w.hasItem(e, 13066) {
			t.Error("stale order accepted")
		}
		e.inv = &inventory{}
	})
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		task := e.assistTask
		if task == nil {
			t.Error("no purchase")
			return
		}
		for range 4000 {
			if e.assistTask == nil {
				break
			}
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if w.countItem(e, 13066) != 1 || e.char.Gold != 8000 || e.floor != 200 || e.x != 174 || e.y != 781 {
			t.Errorf("gold=%d count=%d pos=%d,%d,%d result=%+v", e.char.Gold, w.countItem(e, 13066), e.floor, e.x, e.y, task.result())
		}
	})
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, 13066) != 1 || e.char.Gold != 8000 || e.assistTask != nil {
			t.Error("purchase changed on relog")
		}
	})
}

func TestAirlineFishResidentSupply(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 3400, 63, 48)
		prepareSharedAssistResident(w, e)
		e.char.Gold = 100000
		e.inv = &inventory{}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.adaptiveTraining = true
		starts := w.aiActors.scriptStarts[3400]
		w.aiActors.scriptStarts[3400] = slices.DeleteFunc(slices.Clone(starts), func(x residentScriptEntry) bool {
			return x.program.ID != airlineFishPrepared && x.program.ID != airlineFishQika
		})
		for i := data.EquipSlots; i < data.ItemSlots-2; i++ {
			e.inv[i] = &Item{ID: 1}
		}
		bid := residentBid{Goal: "script", Script: airlineFishPrepared}
		if w.runResidentScoredAction(e, bid) || e.aiActor.resident.sharedAssist != nil || e.char.Gold != 100000 {
			t.Error("bought without room for departure")
			return
		}
		e.inv[data.ItemSlots-3] = nil
		p, score := w.residentScriptOffer(e, w.residentDecisionState(e))
		if p == nil || p.ID != airlineFishPrepared || score <= 0 {
			t.Errorf("no offer score=%v entries=%d", score, len(w.aiActors.scriptStarts[3400]))
			return
		}
		remedies, blocked := w.residentScriptPreparation(e, p)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedyBuy || remedies[0].gold != 2000 || !w.runResidentScoredAction(e, bid) {
			t.Errorf("prep %+v blocked=%+v", remedies, blocked)
			return
		}
		clock := w.now
		defer func() { w.now = clock }()
		runResidentSupply(t, w, e)
		if w.countItem(e, 13066) != 1 || e.char.Gold != 98000 {
			t.Errorf("gold=%d count=%d", e.char.Gold, w.countItem(e, 13066))
		}
		if next, blocked := w.residentScriptPreparation(e, p); blocked != nil || len(next) != 0 {
			t.Error("repeated purchase")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		r := e.aiActor.resident
		if r.afterSupply == nil {
			t.Error("no continuation booked")
			return
		}
		for range 30 {
			if r.afterSupply == nil {
				break
			}
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = StepBurst
			w.stepAIResident(e)
		}
		if r.sharedAssist == nil || r.afterSupply != nil {
			t.Logf("goal=%s script=%v pending=%v history=%+v", e.aiActor.goal, r.script != nil, r.afterSupply != nil, e.aiActor.history)
			t.Errorf("no automatic handoff after supply, at %d,%d slots=%d", e.x, e.y, w.freeBagSlots(e))
			return
		}
		for range 4000 {
			if r.sharedAssist == nil {
				break
			}
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			w.stepResidentSharedAssist(e)
		}
		if e.floor != 200 || e.x != 174 || e.y != 781 || r.sharedAssist != nil || w.countItem(e, 13066) != 1 || e.char.Gold != 98000 {
			t.Errorf("resident %d (%d,%d) gold=%d", e.floor, e.x, e.y, e.char.Gold)
		}
	})
}

func TestAirlineFishEncounters(t *testing.T) {
	g := testWorldGame(t)
	for _, tc := range []struct {
		at       [3]int
		min, max int
		targets  map[int]string
	}{
		{[3]int{200, 174, 781}, 15, 17, map[int]string{221: "克邦凯斯", 224: "邦恩吉"}},
		{[3]int{10201, 7, 7}, 18, 22, map[int]string{222: "加克拉", 223: "加格"}},
	} {
		r := sampleSpot(g, tc.at, 8192)
		for id, e := range r.Enemies {
			en := g.Battle.Enemies[id]
			if e.Capturable && len(e.CaptureItems) == 0 && e.Template == tc.targets[e.TempNo] && en.LvMin == tc.min && en.LvMax == tc.max {
				delete(tc.targets, e.TempNo)
			}
		}
		if len(tc.targets) != 0 {
			t.Errorf("%v missing %v", tc.at, tc.targets)
		}
	}
}
