package world

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// Leave after the supply script has handed back to a standalone cave,
// before the first departure. A checkpoint may carry the step, not consent.
func TestSingleCaveSupplyLogin(t *testing.T) {
	for _, tc := range []struct {
		cave string
		cost int
	}{
		{"ruri-cave", 7500},
		{"shinku-cave", 23000},
		{"hekisei-cave", 22500},
	} {
		for _, legacy := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/legacy=%t", tc.cave, legacy), func(t *testing.T) {
				checkSingleCaveSupplyLogin(t, tc.cave, tc.cost, legacy)
			})
		}
	}
}

func checkSingleCaveSupplyLogin(t *testing.T, cave string, cost int, legacy bool) {
	w, db, _ := setup(t)
	plan := activityPlanByID(t, cave)
	key := playerQuestPrefix + cave
	c := newChar(t, db, "cave-login", fishingVillage, 91, 90)
	c.Hometown, c.Elder, c.Level, c.Gold = 1, -1, 100, 100000
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var now time.Time
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.inv = &inventory{}
		e.noenemy = 1 << 30
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(4)
		for _, p := range caveCampaignPlans {
			if p.ID == cave {
				break
			}
			e.setEventDone(p.Event)
		}
	})
	entry := gapEntry(t, w, cl, id, key)
	if entry.FillGold != cost || len(entry.FillItems) != 1+len(plan.EntryFeathers) {
		t.Fatalf("unexpected quote: %d for %d tickets", entry.FillGold, len(entry.FillItems))
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "fill", ConfirmTicket: true, FillItems: entry.FillItems, FillGold: cost})
	tick := func(e *entity) {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
	// Some routes need another ticket for the same destination.
	tickets := map[int]int{plan.StartFeather: 1}
	for _, floor := range plan.EntryFeathers {
		tickets[floor]++
	}
	check := func(e *entity, flown bool) {
		t.Helper()
		floor := fishingVillage
		if flown {
			floor = plan.StartFeather
		}
		if e.floor != floor || e.char.Gold != 100000-cost || e.eventNow(plan.Event) || e.eventDone(plan.Event) {
			t.Errorf("unexpected progress: floor=%d balance=%d", e.floor, e.char.Gold)
		}
		for dest, want := range tickets {
			if flown && dest == plan.StartFeather {
				want--
			}
			if got := w.residentQuestFeatherCount(e, fmt.Sprintf("feather:%d", dest)); got != want {
				t.Errorf("destination %d: held %d, want %d", dest, got, want)
			}
		}
	}
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 800 && e.assistTask != nil && e.assistTask.after != nil; i++ {
			tick(e)
		}
		task := e.assistTask
		if task == nil || task.after != nil || task.state != "running" || task.start.ID != key || task.plan.ID != cave || !task.confirmCaveFeather {
			t.Error("missing authorized handback before logout")
			return
		}
		check(e, false)
		task.retryAt = now.Add(time.Hour)
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	raw, err := db.GetKV(t.Context(), assistCheckpointKey(id))
	var cp scriptCheckpoint
	if err != nil || json.Unmarshal([]byte(raw), &cp) != nil || cp.Program != key || cp.Step != 1 || cp.Assist == nil || cp.Assist.Command.ID != key {
		t.Fatal("missing acceptance checkpoint")
	}
	if legacy {
		cp.Assist.Command.ConfirmTicket = true
		data, err := json.Marshal(cp)
		if err != nil || db.PutKV(t.Context(), assistCheckpointKey(id), string(data)) != nil {
			t.Fatal("cannot prepare old checkpoint")
		}
	} else if cp.Assist.Command.ConfirmTicket {
		t.Error("persisted ticket consent")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	flushSaves(w)
	w.Do(func() {
		e := w.players[id]
		offer := e.assistOffer
		if e.assistTask != nil || offer == nil || offer.Program != key || offer.Step != cp.Step || offer.Assist == nil || offer.Assist.Command.ConfirmTicket {
			t.Error("missing or preauthorized login offer")
		}
		check(e, false)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "resume_checkpoint"})
	w.Do(func() {
		e := w.players[id]
		tick(e)
		check(e, false)
		task := e.assistTask
		if task == nil || task.plan.ID != cave || task.state != "paused" || task.ticket == "" || task.confirmCaveFeather || task.confirmTravelTicket {
			t.Error("expected original task waiting for fresh consent")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "resume", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		tick(e)
		check(e, true)
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
