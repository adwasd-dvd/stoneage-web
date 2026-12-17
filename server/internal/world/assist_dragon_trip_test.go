package world

import (
	"log/slog"
	"path/filepath"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"strings"
	"testing"
	"time"
)

func dragonEnd(t *testing.T, w *World, e *entity, d *dragonReward) {
	t.Helper()
	t.Helper()
	dragonSettlement(t, w, e, d, 50000)
}
func dragonSettlement(t *testing.T, w *World, e *entity, d *dragonReward, gold int) {
	t.Helper()
	if !e.eventDone(17) || w.countItem(e, d.item) != 1 || e.char.Gold != gold {
		t.Errorf("end %d %s gold %d", e.floor, d.name, e.char.Gold)
	}
	for _, id := range dragonInputs {
		if w.hasItem(e, id) {
			t.Errorf("retained %d", id)
		}
	}
	for i, other := range dragonRewards {
		if other.item != d.item && w.hasItem(e, other.item) {
			t.Error("extra reward")
		}
		if a, _ := w.dragonEntry(e, &dragonRewards[i]); a.Reason == "" {
			t.Error("repeat")
		}
	}
}
func dragonStart(t *testing.T, w *World, e *entity, d *dragonReward) bool {
	t.Helper()
	a, _ := w.dragonEntry(e, d)
	if a.Reason != "" {
		t.Error(a.Reason)
		return false
	}
	if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID}); task != nil {
		t.Error("unconfirmed")
		return false
	}
	if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}); task == nil {
		t.Error(out)
		return false
	}
	return true
}
func TestDragonTrip(t *testing.T) {
	for i, d := range dragonRewards {
		t.Run(d.name, func(t *testing.T) {
			w, db, _ := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "dragon-trip", 3300, 69, 51)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			until := []int{0, 20805, 20807}[i]
			exChar(w, id, func(e *entity) {
				equipGemTraveller(t, w, e)
				if i == 0 {
					w.addItem(e.inv, w.newItem(w.game.Items[dragonJajaFeather]))
				}
				if dragonStart(t, w, e, &d) {
					k := w.assistQuestKnowledge(e, e.assistTask)
					if k == nil || k.NeedFree != 4 || !strings.Contains(k.Next, d.name) || !strings.Contains(k.Next, "一楼领龙之魅笛") || !strings.Contains(k.Next, "4楼找疾速之龙") {
						t.Errorf("player guide %+v", k)
					}
					runGemTest(t, w, e, until)
					if until == 0 {
						dragonEnd(t, w, e, &d)
						if e.floor != 20807 || !w.hasItem(e, dragonJajaFeather) {
							t.Error("automatic return")
						}
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
			if t.Failed() {
				return
			}
			if until == 0 {
				a := gapEntry(t, w, cl, id, dragonReturnID)
				if a.Reason != "" || len(a.MaterialIDs) != 1 || a.MaterialIDs[0] != dragonJajaFeather {
					t.Fatalf("return catalog %+v", a)
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: a.ID, ConfirmItems: a.MaterialIDs})
				exChar(w, id, func(e *entity) {
					if e.assistTask != nil {
						runGemTest(t, w, e, 0)
					}
					checkDragonReturn(t, w, e, &d)
				})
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
			if until == 0 {
				exChar(w, id, func(e *entity) { checkDragonReturn(t, w, e, &d) })
				return
			}
			if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != d.id || cp.State != "checkpoint" {
				t.Fatalf("checkpoint %+v", cp)
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			exChar(w, id, func(e *entity) {
				if e.assistTask == nil || e.assistTask.resumed == nil || !w.hasItem(e, 2457) || !w.hasItem(e, 2505) {
					t.Error("resume")
					return
				}
				runGemTest(t, w, e, 0)
				dragonEnd(t, w, e, &d)
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
func TestDragonResidentReload(t *testing.T) { replayDragonResident(t, false) }
func TestDragonAfterTiger(t *testing.T)     { replayDragonResident(t, true) }
func replayDragonResident(t *testing.T, afterTiger bool) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "dragon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var d *dragonReward
	for i, until := range []int{20804, 20806, 20807, 0, 0, 0} {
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
			if afterTiger {
				e := w.placeAIActor(p, 3400, 63, 48)
				equipGemTraveller(t, w, e)
				w.addItem(e.inv, w.newItem(g.Items[dragonUliFeather]))
				if _, v := w.residentDragon(e); v > 0 {
					t.Error("unrelated errand")
				}
				w.addItem(e.inv, w.newItem(g.Items[2451]))
				w.addItem(e.inv, w.newItem(g.Items[dragonJajaFeather]))
			} else {
				equipGemTraveller(t, w, w.placeAIActor(p, 3300, 69, 51))
			}
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing actor")
		}
		if i == 5 {
			checkDragonReturn(t, w, e, d)
			return
		}
		if i == 4 {
			if afterTiger && (w.hasItem(e, dragonUliFeather) || !w.hasItem(e, 2451)) {
				t.Error("ticket or grape")
			}
			dragonEnd(t, w, e, d)
			if !afterTiger {
				if _, v := w.residentDragon(e); v > 0 {
					t.Error("missing ticket")
				}
				return
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != dragonReturnID || !w.runResidentScoredAction(e, bid) {
				a, v := w.residentDragon(e)
				t.Fatalf("return bid %+v offer %s %f floor %d", bid, a.Reason, v, e.floor)
			}
			if k := w.currentQuestKnowledge(e); k == nil || k.Phase != "return" || !strings.Contains(k.Next, "加加村单人羽毛") {
				t.Fatalf("return guide %+v", k)
			}
			runGemTest(t, w, e, 0)
			checkDragonReturn(t, w, e, d)
			w.saveAIActor(e)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush return")
			}
			continue
		}
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		d = dragonChoice(bid.Quest)
		if d == nil || !w.runResidentScoredAction(e, bid) {
			a, v := w.residentDragon(e)
			t.Errorf("bid %+v offer %+v %f", bid, a, v)
			return
		}
		k := w.currentQuestKnowledge(e)
		if k == nil || !strings.Contains(k.Next, d.name) || (k.Phase == "feather") != (i == 0 && afterTiger) || k.NeedFree != []int{4, 3, 1, 0}[i] {
			t.Fatalf("resident guide %+v", k)
		}
		if i == 1 {
			trip := e.assistTask.gems
			saved := *trip
			for len(trip.legs) > 0 && trip.legs[0].route.Action == "walk" {
				trip.advance()
			}
			if k := w.currentQuestKnowledge(e); k == nil || k.Phase != "encounter" || !strings.Contains(k.Next, "疾速之龙") {
				t.Fatalf("encounter guide %+v", k)
			}
			*trip = saved
		}
		if i == 0 && afterTiger {
			runGemTest(t, w, e, 3300)
		}
		runGemTest(t, w, e, until)
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && dragonReserved(it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatalf("unprotected gem %d", it.ID)
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

// These fixtures isolate rejection and settlement. Only the travel tests
// above establish that all three stones can be earned in battle.
func TestDragonHandIn(t *testing.T) {
	for _, mode := range []string{"bag", "flute", "duplicate", "missing", "full", "party"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "dragon-check", 20807, 13, 35)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				d := &dragonRewards[1]
				e.char.Gold = 50000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				fill := func() {
					for i := data.EquipSlots; i < data.ItemSlots; i++ {
						if e.inv[i] == nil {
							e.inv[i] = w.newItem(g.Items[1507])
						}
					}
				}
				if mode == "bag" {
					w.placeOnFloor(e, 3300, 69, 51, 0)
					fill()
					if a, _ := w.dragonEntry(e, d); a.Reason == "" {
						t.Error("full bag on request")
					}
					return
				}
				e.setEventNow(17)
				if mode == "flute" {
					if a, _ := w.dragonEntry(e, d); a.Reason == "" {
						t.Error("lost flute")
					}
					return
				}
				for _, id := range dragonInputs {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				if mode == "full" {
					fill()
				}
				if !dragonStart(t, w, e, d) {
					return
				}
				task := e.assistTask
				if task.gems.legs[0].title == "⑤ 三玉齐到七层守卫" {
					t.Error("walk back across gate")
				}
				switch mode {
				case "full":
					runGemTest(t, w, e, 0)
					dragonEnd(t, w, e, d)
					return
				case "duplicate":
					w.addItem(e.inv, w.newItem(g.Items[2457]))
				case "missing":
					for i, it := range e.inv {
						if it != nil && it.ID == 2458 {
							e.inv[i] = nil
							break
						}
					}
					if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "已移出，请重新确认") {
						t.Errorf("removed jade guide %+v", k)
					}
				case "party":
					e.party = &party{}
				}
				w.stepDragon(e, task, d)
				if task.state != "stopped" || !e.eventNow(17) || w.hasItem(e, d.item) || !w.hasItem(e, 2505) || mode == "duplicate" && w.countItem(e, 2457) != 2 {
					t.Errorf("unexpected hand-in %+v", task.result())
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestDragonDefeat(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "dragon-defeat", 20804, 15, 39)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 1
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventNow(17)
		w.addItem(e.inv, w.newItem(g.Items[2505]))
		if !dragonStart(t, w, e, &dragonRewards[0]) {
			return
		}
		task := e.assistTask
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 1000 {
			if task.state != "running" {
				break
			}
			now = now.Add(11 * time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			if e.fight != nil {
				rexBattle(w, e)
			}
		}
		if task.state != "paused" || task.reason != assistReasonBattleLost || w.hasItem(e, 2460) || !e.eventNow(17) {
			t.Errorf("defeat %+v", task.result())
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestDragonTicketGuard(t *testing.T) {
	for _, change := range []string{"group", "cargo", "full"} {
		t.Run(change, func(t *testing.T) {
			w, db, g := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "dragon-guard", 3412, 14, 15)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				equipGemTraveller(t, w, e)
				d := &dragonRewards[0]
				w.addItem(e.inv, w.newItem(g.Items[13051]))
				if a, _ := w.dragonEntry(e, d); a.Reason == "" {
					t.Error("accepted group ticket")
				}
				blocked := w.questKnowledgeFor(e, d.id)
				if blocked == nil || blocked.Phase != "unconfirmed" || !strings.Contains(blocked.Next, "乌鲁力单人羽毛") {
					t.Fatalf("ticket guide %+v", blocked)
				}
				w.addItem(e.inv, w.newItem(g.Items[dragonUliFeather]))
				if k := w.questKnowledgeFor(e, d.id); k == nil || *k.forRecheck() == *blocked.forRecheck() || k.Phase != "feather" || !w.hasItem(e, dragonUliFeather) {
					t.Errorf("flight guide %+v", k)
				}
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: d.id, ConfirmItems: dragonInputs, ConfirmTicket: true}); task != nil {
					t.Error("stale approval")
					return
				}
				if !dragonStart(t, w, e, d) {
					return
				}
				task := e.assistTask
				if w.assistTaskCheckpoint(e, task) != nil {
					t.Error("stored flight approval")
				}
				slot, why := w.dragonTicket(e)
				if why != "" {
					t.Error(why)
					return
				}
				switch change {
				case "group":
					e.inv[slot] = nil
				case "cargo":
					w.addItem(e.inv, w.newItem(g.Items[2609]))
				case "full":
					for i := data.EquipSlots; i < data.ItemSlots; i++ {
						if e.inv[i] == nil {
							e.inv[i] = w.newItem(g.Items[1507])
						}
					}
				}
				w.stepDragon(e, task, d)
				if e.floor != 3412 || !w.hasItem(e, 13051) || change != "group" && !w.hasItem(e, dragonUliFeather) || task.state == "running" {
					t.Errorf("unsafe departure floor %d state %s", e.floor, task.state)
				}
			})
		})
	}
}

func checkDragonReturn(t *testing.T, w *World, e *entity, d *dragonReward) {
	t.Helper()
	dragonEnd(t, w, e, d)
	if e.floor != 3000 || e.x != 94 || e.y != 97 || w.hasItem(e, dragonJajaFeather) || w.dragonReturnEntry(e).Reason == "" {
		t.Errorf("return %d (%d,%d) tickets %d", e.floor, e.x, e.y, w.countItem(e, dragonJajaFeather))
	}
}

func TestDragonReturnGuard(t *testing.T) {
	for _, change := range []string{"group", "cargo", "party"} {
		t.Run(change, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "return-guard", 20807, 23, 9)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				w.addItem(e.inv, w.newItem(g.Items[13043]))
				w.addItem(e.inv, w.newItem(g.Items[dragonJajaFeather]))
				if w.dragonReturnEntry(e).Reason == "" {
					t.Error("before reward")
				}
				e.setEventDone(17)
				cmd := proto.AssistTaskControl{ID: dragonReturnID, ConfirmTicket: true, ConfirmItems: dragonInputs}
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Error("accepted award confirmation")
					return
				}
				cmd.ConfirmItems = []int{dragonJajaFeather}
				task, res := w.startAssistTask(e, cmd)
				if task == nil {
					t.Error(res)
					return
				}
				if w.assistTaskCheckpoint(e, task) != nil {
					t.Error("saved return approval")
				}
				slot, why := w.dragonReturnSlot(e)
				if why != "" {
					t.Error(why)
					return
				}
				switch change {
				case "group":
					e.inv[slot] = nil
				case "cargo":
					w.addItem(e.inv, w.newItem(g.Items[2609]))
				case "party":
					e.party = &party{}
					defer func() { e.party = nil }()
				}
				w.stepDragonReturn(e)
				if task.state != "stopped" || e.floor != 20807 || !w.hasItem(e, 13043) || change != "group" && !w.hasItem(e, dragonJajaFeather) {
					t.Errorf("changed return %d %s", e.floor, task.state)
				}
			})
		})
	}
}
