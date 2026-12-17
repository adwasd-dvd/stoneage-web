package world

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestMengTrip(t *testing.T) {
	for _, tc := range []struct{ ai, alternate bool }{{false, false}, {true, false}, {false, true}} {
		ai := tc.ai
		w, db, _ := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "traveller", 2000, 64, 58)
		id := int(c.ID)
		w.Enter(c, &fakeClient{})
		w.Do(func() {
			e := w.players[id]
			if tc.alternate {
				n := w.mineNPC(&entity{floor: 11107}, 24, 6, mengNPCs[[3]int{11107, 24, 6}])
				from, to := "风的竖琴", "风之竖琴"
				if n == nil {
					n = w.mineNPC(&entity{floor: 11107}, 24, 6, "6853b6ab3725abdd74c3a5022fb37af730118e954a6242ecd3de1a157050cb9c")
					from, to = to, from
				}
				if n == nil {
					t.Error("missing chief")
					return
				}
				copyNPC := *n.npc
				copyNPC.Arg = strings.Replace(copyNPC.Arg, from, to, 1)
				if copyNPC.Arg == n.npc.Arg {
					t.Error("chief line not found")
					return
				}
				n.npc = &copyNPC
			}
			if ai {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2000, 64, 58)
			}
			equipGemTraveller(t, w, e)
			removeMengFeather(e)
			if !mengStart(t, w, e) {
				return
			}
			guards := runGemTest(t, w, e, 0)
			mengEnd(t, w, e)
			if guards != 2 {
				t.Error("expected two guards", guards)
			}
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}

func mengEnd(t *testing.T, w *World, e *entity) {
	t.Helper()
	mengEndGold(t, w, e, 38500)
}

func mengEndGold(t *testing.T, w *World, e *entity, gold int) {
	for i := 9; i <= 12; i++ {
		if !e.eventDone(i) || e.eventNow(i) {
			t.Error("event", i)
		}
	}
	for _, id := range []int{1052, 1357, 2421} {
		if w.countItem(e, id) != 1 {
			t.Error("reward", id)
		}
	}
	for _, id := range []int{2419, 2420, 13070, 13052, 13062} {
		if w.hasItem(e, id) {
			t.Error("retained", id)
		}
	}
	if e.char.Gold != gold || w.mengEntry(e).Reason == "" {
		t.Error("gold or duplicate", e.char.Gold)
	}
}
func mengStart(t *testing.T, w *World, e *entity) bool {
	a := w.mengEntry(e)
	if a.Reason != "" {
		t.Error(a.Reason)
		return false
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != mengID || !w.runResidentScoredAction(e, bid) {
			t.Errorf("bid %+v", bid)
			return false
		}
	} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: mengID, ConfirmItems: a.MaterialIDs, ConfirmGold: a.GoldBudget > 0, GoldLimit: a.GoldBudget}); task == nil {
		t.Error(out)
		return false
	}
	return true
}
func TestMengLogin(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "meng", 2000, 64, 58)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeMengFeather(e)
		if mengStart(t, w, e) {
			runHuntTest(t, w, e, 0, 13052, 1)
		}
	})
	if w.Panics() != 0 || t.Failed() {
		t.Fatal("start")
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl = &fakeClient{}
	w.Enter(saved, cl)
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != mengID || cp.State != "checkpoint" {
		t.Fatalf("checkpoint %+v", cp)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.countItem(e, 13052) != 1 || e.assistTask.goldRemaining != 2000 || e.char.Gold != 40500 {
			t.Error("resume")
			return
		}
		runGemTest(t, w, e, 0)
		mengEnd(t, w, e)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
func TestMengResident(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "meng.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, until := range []int{2419, 1052, 0, 0} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if i == 0 {
			equipGemTraveller(t, w, w.placeAIActor(p, 2000, 64, 58))
			removeMengFeather(p.entity)
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing resident")
		}
		if i == 3 {
			mengEnd(t, w, e)
			return
		}
		if !mengStart(t, w, e) {
			return
		}
		if until > 0 {
			runHuntTest(t, w, e, 0, until, 1)
		} else {
			runGemTest(t, w, e, 0)
		}
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && mengReserved(e, it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatal("unprotected material")
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func removeMengFeather(e *entity) {
	for i, it := range e.inv {
		if it != nil && it.ID == 13062 {
			e.inv[i] = nil
		}
	}
}
func TestMengConsent(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "reject", 2000, 64, 58)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		e.char.Gold = 50000
		e.char.Level = 30
		if w.mengEntry(e).Reason == "" {
			t.Error("adult")
		}
		e.setEventDone(4)
		a := w.mengEntry(e)
		if a.Reason != "" || a.GoldBudget != 11500 {
			t.Error(a.Reason, a.GoldBudget)
			return
		}
		for _, cmd := range []proto.AssistTaskControl{{ID: mengID, ConfirmItems: a.MaterialIDs, GoldLimit: 11500}, {ID: mengID, ConfirmGold: true, GoldLimit: 11500}, {ID: mengID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: 11501}} {
			if task, _ := w.startAssistTask(e, cmd); task != nil || e.char.Gold != 50000 {
				t.Error("consent")
			}
		}
		e.char.Gold = 11499
		if w.mengEntry(e).Reason == "" {
			t.Error("money")
		}
		e.char.Gold = 50000
		w.addItem(e.inv, w.newItem(w.game.Items[13072]))
		if a := w.mengEntry(e); a.GoldBudget != 4000 || a.Reason != "" {
			t.Error("single", a)
		}
		if !mengStart(t, w, e) {
			return
		}
		task := e.assistTask
		w.addItem(e.inv, w.newItem(w.game.Items[13062]))
		w.stepMeng(e, task)
		if task.state != "stopped" || e.char.Gold != 50000 {
			t.Error("changed inventory")
		}
		for w.freeBagSlots(e) > 0 {
			if w.addItem(e.inv, w.newItem(w.game.Items[1507])) < 0 {
				t.Error("full setup")
				return
			}
		}
		if w.mengEntry(e).Reason == "" {
			t.Error("space")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// A second player at the bridge may not borrow an ongoing victory.
func TestMengBusy(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "waiting", 100, 472, 298)
	first := newChar(t, db, "first", 100, 472, 298)
	cl := &fakeClient{}
	w.Enter(c, &fakeClient{})
	w.Enter(first, cl)
	n := findNPC(t, w, "NPCEnemy", "sb_ganzo.arg")
	talkYes(t, w, int(first.ID), cl, n)
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		e.setEventNow(9)
		w.addItem(e.inv, w.newItem(w.game.Items[13052]))
		if !mengStart(t, w, e) {
			return
		}
		task := e.assistTask
		w.stepMeng(e, task)
		w.stepMeng(e, task)
		if task.state != "paused" || task.reason != assistReasonGuardBusy || e.eventNow(10) || e.fight != nil || e.char.Gold != 50000 || !w.hasItem(e, 13052) {
			t.Error("busy guard", task.result())
			return
		}
		rexBattle(w, w.players[int(first.ID)])
		w.advanceAssistTask(e, task)
		if e.eventNow(10) || e.fight == nil || e.fight.room.npc != n || e.char.Gold != 50000 {
			t.Error("missing own fight", task.result())
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestMengProtectCargo(t *testing.T) {
	for _, ai := range []bool{false, true} {
		for _, item := range []int{2609, 2704} {
			w, db, _ := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "cargo", 11107, 24, 7)
			id := int(c.ID)
			w.Enter(c, &fakeClient{})
			exChar(w, id, func(e *entity) {
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 11107, 24, 7)
					equipGemTraveller(t, w, e)
					removeMengFeather(e)
				} else {
					e.char.Level = 30
				}
				e.setEventDone(4)
				for i := 9; i <= 11; i++ {
					e.setEventNow(i)
				}
				for _, v := range []int{2419, 2420, 13062, 13070, 13052} {
					w.addItem(e.inv, w.newItem(w.game.Items[v]))
				}
				if !mengStart(t, w, e) {
					return
				}
				task := e.assistTask
				w.addItem(e.inv, w.newItem(w.game.Items[item]))
				if w.mengEntry(e).Reason == "" {
					t.Error("unsafe flight offered")
				}
				w.stepMeng(e, task)
				if task.state != "stopped" || e.floor != 11107 || !w.hasItem(e, item) || !w.hasItem(e, 13070) {
					t.Error("unsafe warp", item, task.state, e.floor)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		}
	}
}

func TestMengPausedMoveCannotAddFlight(t *testing.T) {
	for _, spent := range []bool{false, true} {
		w, db, _ := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "paused", 1400, 71, 77)
		id := int(c.ID)
		w.Enter(c, &fakeClient{})
		exChar(w, id, func(e *entity) {
			e.char.Level = 30
			e.setEventDone(4)
			for i := 9; i <= 11; i++ {
				e.setEventNow(i)
			}
			for _, v := range []int{2419, 2420, 13062, 13070, 13052} {
				w.addItem(e.inv, w.newItem(w.game.Items[v]))
			}
			if spent {
				w.placeOnFloor(e, 11107, 24, 7, 0)
				w.addItem(e.inv, w.newItem(w.game.Items[13070]))
			}
			if !mengStart(t, w, e) {
				return
			}
			task := e.assistTask
			if spent {
				w.stepMeng(e, task)
				if e.floor != 1400 || w.countItem(e, 13070) != 1 {
					t.Error("first flight")
					return
				}
			}
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "暂停")
			if task.state != "paused" || w.assistTaskCheckpoint(e, task) == nil {
				t.Error("valid paused route")
				return
			}
			w.placeOnFloor(e, 100, 260, 176, 0)
			if a := w.mengEntry(e); a.Reason != "" || len(a.MaterialIDs) != 5 || a.MaterialIDs[0] != 13070 {
				t.Error("expected extra flight", a.Reason)
			}
			if w.assistTaskCheckpoint(e, task) != nil || !w.hasItem(e, 13070) {
				t.Error("checkpoint expanded consent")
			}
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}
