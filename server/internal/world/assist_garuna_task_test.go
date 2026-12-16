package world

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestGarunaTrip(t *testing.T) {
	for _, ai := range []bool{false, true} {
		for _, id := range []string{garunaBon, garunaParu} {
			t.Run(fmt.Sprintf("%t_%s", ai, id), func(t *testing.T) {
				w, db, _ := setup(t)
				f, x, y := 5000, 45, 53
				if ai && id == garunaParu {
					f, x, y = 31001, 24, 40
				}
				c := newChar(t, db, "ore", f, x, y)
				if !ai {
					w.Enter(c, &fakeClient{})
				}
				w.Do(func() {
					e := w.players[int(c.ID)]
					if ai {
						if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Error(err)
							return
						}
						w.EnableAIResidentExpeditions()
						e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], f, x, y)
					}
					w.Rules.EncounterRate = 0
					e.char.Level, e.char.Gold = 90, 50000
					e.char.HP, e.char.MP = w.maxHPMP(e)
					if ai {
						w.chooseResidentIntent(e)
						bid := residentSelectedBid(e.aiActor.resident.intent)
						if bid.Quest != id || !w.runResidentScoredAction(e, bid) {
							a, v := w.residentOre(e)
							t.Errorf("bid %s %s ore %v %s", bid.Goal, bid.Quest, v, a.Reason)
							return
						}
					} else {
						a, _ := w.oreEntry(e, id)
						if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: id, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: 3000}); task == nil {
							t.Error(out)
							return
						}
					}
					advanceOre(t, w, e, 0)
					if w.countItem(e, 2506) != 1 || !w.hasItem(e, 2414) || e.char.Gold != 47000 {
						t.Errorf("wrong settlement %d", e.char.Gold)
					}
				})
				if w.Panics() != 0 {
					t.Error("panic")
				}
			})
		}
	}
}

func advanceOre(t *testing.T, w *World, e *entity, stage garunaStage) {
	t.Helper()
	task := e.assistTask
	now, clock := w.now(), w.now
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	for range 6000 {
		if task == nil || task.state != "running" {
			break
		}
		if task.ore.stage == stage {
			return
		}
		now = now.Add(time.Second)
		e.stepTokens = 2
		if isResident(e) {
			w.advanceAssistTask(e, task)
			w.stepResidentSharedAssist(e)
		} else {
			w.tickPlayerAssistTasks()
		}
	}
	if task == nil {
		t.Error("no task")
		return
	}
	if stage != 0 || task.state != "done" {
		t.Errorf("at %d %d,%d stage %+v goal %+v result %+v", e.floor, e.x, e.y, task.ore, task.goal, task.result())
	}
}

func TestGarunaGuard(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "guard", 5000, 45, 53)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level, e.char.Gold = 31, 3000
		a, _ := w.oreEntry(e, garunaBon)
		if a.Reason != "" || a.GoldBudget != 3000 || !sameIntSet(a.MaterialIDs, []int{2500, 2501, 2503, 2504}) {
			t.Errorf("offer %+v", a)
			return
		}
		cmd := proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: a.GoldBudget}
		reject := func(msg string, ctrl proto.AssistTaskControl) {
			if task, _ := w.startAssistTask(e, ctrl); task != nil || e.eventNow(23) || w.hasItem(e, 2414) {
				t.Error(msg)
			}
		}
		bad := cmd
		bad.ConfirmGold = false
		reject("no consent", bad)
		bad = cmd
		bad.ID = garunaParu
		reject("wrong branch", bad)
		bad = cmd
		bad.GoldLimit = 4200
		reject("stale quote", bad)
		e.char.Level = 30
		reject("too young", cmd)
		e.char.Level = 31
		e.char.Gold = 2999
		reject("no money", cmd)
		e.char.Gold = 3000
		e.party = &party{slots: [partyMax]*entity{e, {}}}
		reject("party", cmd)
		e.party = nil
		for w.freeBagSlots(e) > 0 {
			w.addItem(e.inv, w.newItem(g.Items[1206]))
		}
		reject("full bag", cmd)
	})
}

func TestGarunaPayments(t *testing.T) {
	for _, cost := range []int{0, 1200, 3000, 4200} {
		t.Run(fmt.Sprint(cost), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "cost", 31103, 17, 9)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				w.Rules.EncounterRate = 0
				e.char.Level, e.char.Gold = 31, cost
				e.setEventDone(23)
				e.setEventDone(26)
				w.addItem(e.inv, w.newItem(g.Items[2503]))
				if cost < 3000 {
					w.addItem(e.inv, w.newItem(g.Items[2504]))
				}
				if cost == 0 || cost == 3000 {
					w.addItem(e.inv, w.newItem(g.Items[2414]))
				}
				a, _ := w.oreEntry(e, garunaBon)
				if a.Reason != "" || a.GoldBudget != cost || !sameIntSet(a.MaterialIDs, []int{2503, 2504}) {
					t.Errorf("cost %+v", a)
					return
				}
				cmd := proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: cost != 0, GoldLimit: cost}
				if task, out := w.startAssistTask(e, cmd); task == nil {
					t.Error(out)
					return
				}
				advanceOre(t, w, e, 0)
				if w.countItem(e, 2506) != 1 || !w.hasItem(e, 2414) || e.char.Gold != 0 || w.hasItem(e, 2503) || w.hasItem(e, 2504) {
					t.Error("wrong exchange")
				}
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Error("duplicate")
				}
			})
		})
	}
}

func checkOreResult(t *testing.T, w *World, e *entity, id string) {
	t.Helper()
	intro, mail := 23, 26
	if id == garunaParu {
		intro, mail = 24, 25
	}
	if w.countItem(e, 2506) != 1 || w.countItem(e, 2414) != 1 || !e.eventDone(intro) || !e.eventDone(mail) || e.eventNow(intro) || e.eventNow(mail) || e.char.Gold != 47000 {
		t.Errorf("final %v flags=%v/%v gold=%d", id, e.eventDone(intro), e.eventDone(mail), e.char.Gold)
	}
	for i := 2499; i <= 2504; i++ {
		if w.hasItem(e, i) {
			t.Errorf("leftover %d", i)
		}
	}
	if _, why := w.oreProgress(e, id); why == "" {
		t.Error("duplicate")
	}
}

func TestGarunaPlayerResume(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "playerore", 5000, 45, 53)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold = 31, 50000
		a, _ := w.oreEntry(e, garunaBon)
		if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: 3000}); task == nil {
			t.Error(out)
		}
	})
	for _, p := range []garunaStage{oreMeet, oreTake, oreSend, oreReply, oreBuy, oreCombine, 0} {
		exChar(w, id, func(e *entity) { advanceOre(t, w, e, p) })
		if t.Failed() {
			return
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
		if p == 0 {
			exChar(w, id, func(e *entity) { checkOreResult(t, w, e, garunaBon) })
			return
		}
		offer := waitAssistCheckpointOffer(t, w, cl)
		if offer == nil || offer.ID != garunaBon || offer.Step != int(p) {
			t.Fatalf("offer %d %+v", p, offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			a, _ := w.oreEntry(e, garunaBon)
			if task := e.assistTask; task == nil || task.resumed == nil || task.ore.stage != p || task.goldRemaining != a.GoldBudget || !sameIntSet(task.start.ConfirmItems, a.MaterialIDs) {
				t.Errorf("resume phase %v", p)
			}
		})
	}
}

func TestGarunaResidentReload(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ore.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for k, p := range []garunaStage{oreTake, oreSend, oreReply, oreBuy, oreCombine, 0, 0} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		w.Rules.EncounterRate = 0
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		if k == 0 {
			e := w.placeAIActor(profile, 31001, 24, 40)
			e.char.Level, e.char.Gold = 90, 50000
			e.char.HP, e.char.MP = w.maxHPMP(e)
		} else {
			w.startAIResident(profile)
		}
		e := profile.entity
		if e == nil {
			t.Fatal("resident missing")
		}
		for slot, it := range e.inv {
			if it != nil && (it.ID >= 2499 && it.ID <= 2504 || it.ID == 2506) && (w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Errorf("unprotected %d", it.ID)
			}
		}
		if k == 6 {
			checkOreResult(t, w, e, garunaParu)
			if _, v := w.residentOre(e); v != 0 {
				t.Error("completed bid")
			}
			return
		}
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != garunaParu || !w.runResidentScoredAction(e, bid) {
			a, v := w.residentOre(e)
			t.Fatalf("step %d selected %s %s at %d %d,%d ore %v %s", k, bid.Goal, bid.Quest, e.floor, e.x, e.y, v, a.Reason)
		}
		advanceOre(t, w, e, p)
		if t.Failed() {
			return
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func TestGarunaOwnOre(t *testing.T) {
	for _, direct := range []bool{true, false} {
		w, db, g := setup(t)
		c := newChar(t, db, "own", 5000, 45, 53)
		w.Enter(c, &fakeClient{})
		exChar(w, int(c.ID), func(e *entity) {
			w.Rules.EncounterRate = 0
			e.char.Level, e.char.Gold = 31, 0
			w.addItem(e.inv, w.newItem(g.Items[2504]))
			if direct {
				w.addItem(e.inv, w.newItem(g.Items[2414]))
				w.addItem(e.inv, w.newItem(g.Items[2503]))
			}
			a, _ := w.oreEntry(e, garunaBon)
			if a.Reason != "" || a.GoldBudget != 0 {
				t.Errorf("unexpected offer %+v", a)
				return
			}
			if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}); task == nil {
				t.Error(out)
				return
			}
			advanceOre(t, w, e, 0)
			if w.countItem(e, 2506) != 1 || w.countItem(e, 2414) != 1 || e.char.Gold != 0 || e.eventDone(26) == direct || e.eventDone(23) == direct {
				t.Errorf("wrong own ore result (direct=%t)", direct)
			}
		})
	}
}

func TestGarunaLostShellBeforeMail(t *testing.T) {
	for _, id := range []string{garunaBon, garunaParu} {
		w, db, _ := setup(t)
		c := newChar(t, db, "missing", 5000, 45, 53)
		w.Enter(c, &fakeClient{})
		exChar(w, int(c.ID), func(e *entity) {
			w.Rules.EncounterRate = 0
			e.char.Level, e.char.Gold = 31, 4200
			e.setEventDone(23)
			a, r := w.oreEntry(e, id)
			if a.Reason != "" || a.GoldBudget != 4200 || r.stage != oreTake {
				t.Errorf("unexpected offer %+v", a)
				return
			}
			cmd := proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: 3000}
			if task, _ := w.startAssistTask(e, cmd); task != nil {
				t.Error("accepted stale budget")
				return
			}
			cmd.GoldLimit = 4200
			if task, out := w.startAssistTask(e, cmd); task == nil {
				t.Error(out)
				return
			}
			advanceOre(t, w, e, 0)
			if w.countItem(e, 2506) != 1 || w.countItem(e, 2414) != 1 || e.char.Gold != 0 {
				t.Errorf("wrong lost shell result %s", id)
			}
		})
	}
}
