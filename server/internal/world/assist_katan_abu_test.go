package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func checkKatanAbu(t *testing.T, w *World, e *entity, k katanCatch, now *time.Time) {
	t.Helper()
	flight := k.temp == 221
	if e.floor == 200 {
		if !w.hasItem(e, 2422) && w.fishTripBlock(e, false) == "" {
			t.Error("missing pass")
			return
		}
		if flight {
			w.addItem(e.inv, w.newItem(w.game.Items[13062]))
			if task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: fishAbuFlight}); task != nil || r.Reason != assistReasonConfirmation || !w.hasItem(e, 13062) {
				t.Error("unconfirmed", r)
				return
			}
		} else if !w.hasItem(e, 2422) {
			w.addItem(e.inv, w.newItem(w.game.Items[2422]))
		}
	}
	entry := w.fishAbuEntry(e, flight)
	if entry.Reason != "" {
		t.Error(entry.Reason)
		return
	}
	task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: entry.ID, ConfirmTicket: flight})
	if task == nil {
		t.Error("start", r)
		return
	}
	seen := map[int]bool{}
	gold := e.char.Gold
	steps := 0
	for ; steps < 3600 && task.state == "running"; steps++ {
		seen[e.floor] = true
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		if e.fight != nil {
			doctorTransitBattle(t, w, e)
			w.battleDone(e, e.battleScreenSeq)
			continue
		}
		w.tickPlayerAssistTasks()
		if task.state == "paused" && task.detail == kinzoBridgePrompt {
			confirmFishBridge(t, w, e, task)
		}
	}
	t.Log("trip", k.pet, steps, seen, e.floor, e.x, e.y, task.state, task.detail)
	if task.state != "done" || e.floor != 10001 || e.x != 40 || e.y != 7 || !seen[100] || e.char.Gold != gold {
		t.Error("arrival")
		return
	}
	if flight {
		if !seen[2000] || w.hasItem(e, 13062) {
			t.Error("flight")
		}
	} else if !seen[1100] || !seen[10201] || k.floor == 200 && (!seen[10203] || !seen[10202] || !w.hasItem(e, 2422)) {
		t.Error("gate")
	}
	for i, p := range e.pets.Pets {
		if p != nil && p.TempNo == k.temp {
			if !w.requestPetState(e, i, "battle") || w.fishPracticeBlock(e, k) != "" {
				t.Error("practice", w.fishPracticeBlock(e, k))
			}
			return
		}
	}
	t.Error("lost fish")
}

func TestPlayerKatanAbuProtectTicket(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "ticketfish", 200, 174, 781)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	givePet(t, w, id, enemyOfTemp(t, w.game, 224), 17)
	w.Do(func() {
		e := w.players[id]
		e.setEventNow(35)
		slot := w.addItem(e.inv, w.newItem(w.game.Items[13062]))
		if slot < 0 {
			t.Error("no ticket")
			return
		}
		task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: fishAbuFlight, ConfirmTicket: true})
		if task == nil {
			t.Error(r)
			return
		}
		e.inv[slot] = w.newItem(w.game.Items[13062])
		w.tickPlayerAssistTasks()
		if task.state != "stopped" || !w.hasItem(e, 13062) || e.floor != 200 {
			t.Error("replaced ticket")
		}
		w.addItem(e.inv, w.newItem(w.game.Items[2422]))
		gate := w.fishGate(e, false)
		if gate == nil {
			t.Error("pass")
			return
		}
		orig := gate.npc.Arg
		defer func() { gate.npc.Arg = orig }()
		gate.npc.Arg += "|DelItem:2422"
		if w.fishGate(e, false) != nil {
			t.Error("changed gate")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestPlayerKatanSiteRechecks(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "sitefish", 1100, 85, 107)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 80
		e.setEventNow(35)
		cmd := proto.AssistTaskControl{ID: "quest:katan-site-224"}
		if task, _ := w.startAssistTask(e, cmd); task != nil {
			t.Error("missing pass")
			return
		}
		w.addItem(e.inv, w.newItem(w.game.Items[2422]))
		gate := w.fishGate(e, true)
		if gate == nil {
			t.Error("gate")
			return
		}
		orig := gate.npc.Arg
		defer func() { gate.npc.Arg = orig }()
		gate.npc.Arg += "|DelItem:2422"
		if w.fishGate(e, true) != nil {
			t.Error("changed outbound gate")
		}
		gate.npc.Arg = orig
		task, r := w.startAssistTask(e, cmd)
		if task == nil {
			t.Error(r)
			return
		}
		w.addItem(e.inv, w.newItem(w.game.Items[2607]))
		w.tickPlayerAssistTasks()
		if task.state != "paused" || e.floor != 1100 || e.x != 85 || e.y != 107 {
			t.Error("stale target", task.state, e.x, e.y)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestPlayerKatanSiteNorthBridge(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "bridgefish", 100, 472, 296)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 80
		e.setEventNow(35)
		task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:katan-site-223"})
		if task == nil {
			t.Error(r)
			return
		}
		w.tickPlayerAssistTasks()
		if task.state != "paused" || task.detail != bridgePrompt || e.fight != nil || e.window != nil {
			t.Error("manual challenge", task.state, task.detail)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
