package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSOTFlight(t *testing.T) {
	for _, mode := range []string{"player", "manual", "party feather", "resident", "stale", "cargo"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "sotfly", 1200, 85, 96)
			if mode != "resident" {
				w.Enter(c, &fakeClient{})
			}
			w.Do(func() {
				e := w.players[int(c.ID)]
				if mode == "resident" {
					e = arrivalHunter(t, w, arrivalTarget{floor: 1200, x: 85, y: 96})
				}
				e.setEventDone(17)
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				gold := e.char.Gold
				w.addItem(e.inv, w.newItem(g.Items[2583]))
				w.addItem(e.inv, w.newItem(g.Items[13052]))
				w.itemsChanged(e)
				if mode == "resident" {
					if _, v := w.residentSOT(e); v != 0 {
						t.Error("would use group feather")
					}
				}
				feather := 13072
				if mode != "party feather" {
					w.addItem(e.inv, w.newItem(g.Items[13072]))
				} else {
					feather = 13052
				}
				w.itemsChanged(e)
				a := w.sotEntry(e)
				if a.Reason != "" || a.ID != sotPrefix+"C-9" || !sameIntSet(a.MaterialIDs, []int{2583, feather}) {
					t.Errorf("flight preview %+v", a)
					return
				}
				if mode == "resident" {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != a.ID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("flight choice %+v", bid)
						return
					}
				} else {
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: []int{2583}}); task != nil {
						t.Error("missing consent")
						return
					}
					if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}); task == nil {
						t.Errorf("start %+v", res)
						return
					}
				}
				task := e.assistTask
				if mode == "manual" {
					w.itemUse(e, w.sotFlightSlot(e, 0, 9), 0)
				}
				if mode == "stale" {
					e.inv[w.sotFlightSlot(e, 0, 9)] = nil
					w.itemsChanged(e)
				}
				if mode == "cargo" {
					w.addItem(e.inv, w.newItem(g.Items[2609]))
					w.itemsChanged(e)
				}
				w.advanceAssistTask(e, task)
				if mode == "stale" || mode == "cargo" {
					if task.state != "stopped" || e.floor != 1200 || countItem(e, 2583) != 1 || countItem(e, 13052) != 1 || mode == "cargo" && (countItem(e, 2609) != 1 || countItem(e, 13072) != 1) {
						t.Error("unsafe flight")
					}
					return
				}
				if e.floor != 1300 || mode != "manual" && (e.x != 27 || e.y != 23) || !sameIntSet(task.start.ConfirmItems, []int{2583}) || countItem(e, feather) != 0 || countItem(e, 2583) != 1 {
					t.Errorf("landing %d (%d,%d) %+v", e.floor, e.x, e.y, task.result())
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				for i := 0; i < 400 && task.state == "running"; i++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
					if mode == "resident" {
						w.stepResidentSharedAssist(e)
					}
				}
				if task.state != "done" || countItem(e, 2584) != 1 || countItem(e, 2583) != 0 || e.char.Gold != gold || feather == 13072 && countItem(e, 13052) != 1 {
					t.Errorf("flight exchange %d,%d %+v", e.x, e.y, task.result())
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

// Interrupt between the paid flight and the stone exchange. An extra
// single-person feather makes any repeat charge observable.
func TestSOTFlightReconnect(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "sotresume", 1200, 85, 96)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[id]
		e.setEventDone(17)
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, item := range []int{2583, 13072, 13072} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
		w.itemsChanged(e)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "C-9", ConfirmItems: []int{2583, 13072}})
		if task == nil {
			t.Errorf("start %+v", res)
			return
		}
		w.advanceAssistTask(e, task)
		if e.floor != 1300 || e.x != 27 || e.y != 23 || countItem(e, 13072) != 1 || countItem(e, 2583) != 1 || task.state != "running" {
			t.Error("flight failed")
		}
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	flushSaves(w)
	w.Do(func() {
		e := w.players[id]
		cp := e.assistOffer
		if cp == nil || cp.Assist == nil || cp.Program != sotPrefix+"C-9" || !sameIntSet(cp.Assist.Command.ConfirmItems, []int{2583}) || e.assistTask != nil {
			t.Error("missing or stale C9 checkpoint")
			return
		}
		w.resumeAssistCheckpoint(e)
		task := e.assistTask
		if task == nil || e.assistOffer != nil {
			t.Error("cannot resume after flight")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 400 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
		}
		if task.state != "done" || countItem(e, 13072) != 1 || countItem(e, 2583) != 0 || countItem(e, 2584) != 1 || w.sotEntry(e).ID != sotPrefix+"C-10" {
			t.Errorf("resume %+v", task.result())
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestSOTPrizeFlightGuards(t *testing.T) {
	for _, mode := range []string{"full", "stale", "group", "resident"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "sotprize", 1400, 109, 81)
			if mode != "resident" {
				w.Enter(c, &fakeClient{})
			}
			w.Do(func() {
				e := w.players[int(c.ID)]
				if mode == "resident" {
					e = arrivalHunter(t, w, arrivalTarget{floor: 1400, x: 109, y: 81})
				}
				e.setEventDone(17)
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				for _, id := range []int{2587, 13041} {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				w.itemsChanged(e)
				if mode == "resident" {
					if _, score := w.residentSOT(e); score != 0 || w.sotEntry(e).Reason == "" {
						t.Error("reserved party feather")
					}
					return
				}
				id := sotPrefix + "C-13"
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: id, ConfirmItems: []int{2587}}); task != nil {
					t.Error("missing confirmation")
					return
				}
				task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: id, ConfirmItems: []int{2587, 13041}})
				if task == nil {
					t.Errorf("start %+v", res)
					return
				}
				switch mode {
				case "full":
					for i := range e.pets.Pets {
						e.pets.Pets[i] = &Pet{TempNo: 292}
					}
					if w.sotEntry(e).Reason != "领奖前请留一个宠物空位" {
						t.Error("missing roster guard")
					}
				case "stale":
					w.addItem(e.inv, w.newItem(g.Items[13061]))
					w.itemsChanged(e)
				}
				w.advanceAssistTask(e, task)
				if mode == "group" {
					if e.floor != 1000 || countItem(e, 13041) != 0 || countItem(e, 2587) != 1 {
						t.Error("party feather failed")
					}
				} else if task.state != "stopped" || e.floor != 1400 || countItem(e, 13041) != 1 || countItem(e, 2587) != 1 || mode == "stale" && countItem(e, 13061) != 1 {
					t.Error("unsafe claim")
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}
