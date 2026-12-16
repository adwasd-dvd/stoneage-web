package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestCatalogHekiseiPausedPurchase(t *testing.T) {
	t.Run("purchase", func(t *testing.T) { testCatalogHekiseiPausedPurchase(t, false) })
	t.Run("already supplied", func(t *testing.T) { testCatalogHekiseiPausedPurchase(t, true) })
}

func testCatalogHekiseiPausedPurchase(t *testing.T, alreadySupplied bool) {
	t.Helper()
	w, db, g := setup(t)
	c := newChar(t, db, "catalog-fill", 2000, 91, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	var now time.Time
	w.Do(func() {
		path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
		if path == "" {
			path = "../activities/imports/script2-pilot.json"
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		now = w.now()
		w.now = func() time.Time { return now }
		e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 90, 100000, -1, 1<<30
		e.setEventDone(4)
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
		e.inv = &inventory{}
		for range 2 {
			w.addItem(e.inv, w.newItem(g.Items[13046]))
		}
	})
	entry := gapEntry(t, w, cl, id, caveCampaignID)
	if entry.FillGold != 7500 || !slices.Equal(entry.FillItems, []int{13045}) {
		t.Fatalf("missing quote: %v %d %s", entry.FillItems, entry.FillGold, entry.Reason)
	}
	// Lose the destination feather between the successful preflight and
	// the first step. Keep both operations on the world thread.
	var original *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		w.addItem(e.inv, w.newItem(g.Items[13045]))
		if _, result := w.startAssistTask(e, proto.AssistTaskControl{ID: entry.ID, Action: "start", ConfirmTicket: true}); e.assistTask == nil {
			t.Errorf("preflight: %v", result)
			return
		}
		for i, item := range e.inv {
			if item != nil && item.ID == 13045 {
				e.inv[i] = nil
			}
		}
		w.tickPlayerAssistTasks()
		original = e.assistTask
		// Keep the buyer away from the shop while cancellation and duplicate
		// confirmation are checked, even if a background tick intervenes.
		e.stepTokens, e.lastStep = 0, now
	})
	if original == nil {
		t.Fatal("missing paused campaign")
	}
	var paused *proto.AssistTaskStatus
	for _, msg := range cl.take() {
		if status, ok := msg.(*proto.AssistTaskStatus); ok && status.State == "paused" && status.ID == entry.ID {
			paused = status
		}
	}
	if paused == nil || paused.FillGold != entry.FillGold || !slices.Equal(paused.FillItems, entry.FillItems) {
		t.Fatalf("paused order differs from catalog: %+v", paused)
	}
	cmd := proto.AssistTaskControl{ID: entry.ID, Action: "fill", FillItems: paused.FillItems, FillGold: paused.FillGold}
	checkPaused := func() {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if e.assistTask != original || original.state != "paused" || original.gap == nil || e.char.Gold != 100000 || w.hasItem(e, 13045) || w.countItem(e, 13046) != 2 {
				t.Errorf("not paused without spend: %s %s gold=%d", original.state, original.detail, e.char.Gold)
			}
		})
	}
	checkPaused()
	for _, items := range [][]int{{13046}, {13045, 13045}} {
		bad := cmd
		bad.FillItems = items
		w.AssistTaskControl(id, bad)
		checkPaused()
	}
	for _, delta := range []int{-1, 1} {
		bad := cmd
		bad.FillGold += delta
		w.AssistTaskControl(id, bad)
		checkPaused()
	}
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		if task := w.players[id].assistTask; task == nil || task.after == nil || task.after.resume != original {
			t.Error("not buying for the paused campaign")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	checkPaused()
	wantGold := 100000 - paused.FillGold
	if alreadySupplied {
		// The player obtained the missing feather after cancelling the order.
		wantGold = 100000
		w.Do(func() {
			e := w.players[id]
			// A flight consumes the feather without a walking token. Keep it
			// parked until the first explicit tick after both resume checks.
			original.retryAt = now.Add(time.Second)
			w.addItem(e.inv, w.newItem(g.Items[13045]))
		})
		w.AssistTaskControl(id, cmd)
		w.Do(func() {
			e := w.players[id]
			if e.assistTask != original || original.state != "running" || original.gap != nil ||
				e.char.Gold != wantGold || w.countItem(e, 13045) != 1 {
				t.Error("already filled gap did not immediately resume the original campaign without spending")
			}
		})
	} else {
		w.AssistTaskControl(id, cmd)
		var order *playerAssistTask
		w.Do(func() {
			order = w.players[id].assistTask
			if order == nil || order.after == nil || order.after.resume != original {
				t.Error("no purchase linked to original campaign")
				return
			}
			order.retryAt = now.Add(time.Second)
		})
		w.AssistTaskControl(id, cmd)
		w.Do(func() {
			e := w.players[id]
			if order == nil || e.assistTask != order || e.char.Gold != 100000 || w.hasItem(e, 13045) {
				t.Error("duplicate confirmation replaced or prematurely executed the order")
				return
			}
		})
	}
	w.Do(func() {
		e := w.players[id]
		tick := func() {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		for i := 0; i < 800 && e.assistTask != original; i++ {
			tick()
		}
		if e.assistTask != original || original.state != "running" || original.gap != nil || w.countItem(e, 13045) != 1 || e.char.Gold != wantGold {
			t.Errorf("resume: %s %s floor=%d gold=%d feather=%d", original.state, original.detail, e.floor, e.char.Gold, w.countItem(e, 13045))
			return
		}
		for i := 0; i < 800 && e.floor != 5000; i++ {
			tick()
		}
		if e.assistTask != original || e.floor != 5000 || !e.eventNow(46) || w.hasItem(e, 13045) || w.countItem(e, 13046) != 1 || e.char.Gold != wantGold {
			t.Errorf("after flight: %s %s floor=%d gold=%d", original.state, original.detail, e.floor, e.char.Gold)
		}
	})
	// After the destination feather is consumed, the old quote must not
	// start a second supply trip or replace the resumed campaign.
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != original || original.state != "running" || original.gap != nil ||
			e.char.Gold != wantGold || w.hasItem(e, 13045) || w.countItem(e, 13046) != 1 {
			t.Errorf("stale fill after flight: %s %s floor=%d gold=%d", original.state, original.detail, e.floor, e.char.Gold)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestPlayerCaveCampaignShinkuCheckout(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "three-fares", fishingVillage, 91, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 100, 23000, -1, 1<<30
		for _, event := range []int{4, 42, 39} {
			e.setEventDone(event)
		}
	})
	entry := gapEntry(t, w, cl, id, caveCampaignID)
	if entry.FillGold != 23000 || len(entry.FillItems) != 3 {
		t.Fatalf("quote: %v %d %s", entry.FillItems, entry.FillGold, entry.Reason)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: entry.ID, Action: "fill", ConfirmTicket: true, FillItems: entry.FillItems, FillGold: entry.FillGold})
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 800 && e.floor != 5106; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		_, first := w.playerHeldFeather(e, 3300)
		_, second := w.playerHeldFeather(e, 30502)
		_, flight := w.playerHeldFeather(e, 5106)
		if e.floor != 5106 || e.char.Gold != 0 || first == nil || second == nil || flight != nil {
			t.Errorf("floor=%d gold=%d tickets=%t/%t/%t", e.floor, e.char.Gold, first != nil, second != nil, flight != nil)
		}
	})
}
