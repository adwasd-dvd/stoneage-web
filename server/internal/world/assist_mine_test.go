package world

import (
	"log/slog"
	"path/filepath"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"testing"
	"time"
)

func TestMineTrip(t *testing.T) {
	for _, ai := range []bool{false, true} {
		w, db, _ := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "miner", 1000, 85, 100)
		id := int(c.ID)
		w.Enter(c, &fakeClient{})
		w.Do(func() {
			e := w.players[id]
			if ai {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 85, 100)
			}
			equipGemTraveller(t, w, e)
			if !ai {
				for w.freeBagSlots(e) > 6 {
					if w.addItem(e.inv, w.newItem(w.game.Items[1507])) < 0 {
						t.Error("bag setup")
						return
					}
				}
				if w.freeBagSlots(e) != 6 {
					t.Error("need exactly six free slots")
					return
				}
			}
			if !mineStart(t, w, e) {
				return
			}
			guards := runGemTest(t, w, e, 0)
			mineEnd(t, w, e)
			if guards != 1 {
				t.Error("expected one rock battle", guards)
			}
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}

func mineEnd(t *testing.T, w *World, e *entity) {
	if w.countItem(e, 2474) != 1 || w.countItem(e, 2477) != 1 || e.char.Gold != 49000 || w.mineEntry(e).Reason == "" || e.eventNow(55) || e.eventNow(64) {
		t.Errorf("mine end %d ore %d book %d certificate %d gold %d", e.floor, w.countItem(e, 2471), w.countItem(e, 2477), w.countItem(e, 2474), e.char.Gold)
	}
}
func mineStart(t *testing.T, w *World, e *entity) bool {
	a := w.mineEntry(e)
	if a.Reason != "" {
		t.Error(a.Reason)
		return false
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != mineID || !w.runResidentScoredAction(e, bid) {
			t.Errorf("bid %+v", bid)
			return false
		}
	} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: mineID, ConfirmItems: a.MaterialIDs, ConfirmGold: a.GoldBudget > 0, GoldLimit: a.GoldBudget}); task == nil {
		t.Error(out)
		return false
	}
	return true
}
func TestMineLogin(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "mine", 1000, 85, 100)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		if mineStart(t, w, e) {
			if runHuntTest(t, w, e, 0, 2471, 1) != 1 || e.floor != 10603 || max(abs(e.x-45), abs(e.y-23)) > 1 || w.countItem(e, 2471) != 1 {
				t.Error("worker not reached after rock")
				return
			}
			worker := w.mineNPC(e, 45, 23, "8e8e9e7ce8e2c1d89227d2309e70f9cec0a227e48c14a20cdba924e7bfdfadaa")
			if worker == nil || worker.hidden() {
				t.Error("missing worker")
				return
			}
			w.mineTalk(e, e.assistTask, worker, "exchange")
			if w.countItem(e, 2471) != 1 {
				t.Error("duplicate gift")
			}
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
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != mineID || cp.State != "checkpoint" {
		t.Fatalf("checkpoint %+v", cp)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.countItem(e, 2471) != 1 || e.assistTask.goldRemaining != 0 {
			t.Error("resume")
			return
		}
		runGemTest(t, w, e, 0)
		mineEnd(t, w, e)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
func TestMineResident(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "mine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, until := range []int{1, 5, 0, 0} {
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
			equipGemTraveller(t, w, w.placeAIActor(p, 1000, 85, 100))
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing resident")
		}
		if i == 3 {
			mineEnd(t, w, e)
			return
		}
		if !mineStart(t, w, e) {
			return
		}
		if until > 0 {
			if guards := runHuntTest(t, w, e, 0, 2471, until); guards != 1 {
				t.Errorf("rock battles at %d ore: %d", until, guards)
			}
		} else {
			runGemTest(t, w, e, 0)
		}
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && mineReserved(it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatal("unprotected material")
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func TestMineConsent(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "permit", 100, 411, 337)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		e.char.Gold = 1000
		for _, cmd := range []proto.AssistTaskControl{
			{ID: mineID, ConfirmItems: []int{2471}},
			{ID: mineID, ConfirmGold: true, GoldLimit: 1000},
			{ID: mineID, ConfirmGold: true, GoldLimit: 1001, ConfirmItems: []int{2471}},
		} {
			if task, _ := w.startAssistTask(e, cmd); task != nil {
				t.Error("unconfirmed purchase")
				return
			}
		}
		if !mineStart(t, w, e) {
			return
		}
		e.char.Gold = 999
		w.stepMine(e, e.assistTask)
		if e.char.Gold != 999 || w.hasItem(e, 2477) {
			t.Error("paid without funds")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestMineTiers(t *testing.T) {
	for _, k := range []int{4, 5, 6, 7, 8, 11, 14} {
		w, db, _ := setup(t)
		c := newChar(t, db, "tiers", 10605, 40, 36)
		id := int(c.ID)
		w.Enter(c, &fakeClient{})
		exChar(w, id, func(e *entity) {
			for range k {
				w.addItem(e.inv, w.newItem(w.game.Items[2471]))
			}
			if k < 5 || k >= 8 {
				if w.mineEntry(e).Reason == "" {
					t.Error("accepted wrong tier", k)
				}
				return
			}
			gold := e.char.Gold
			if !mineStart(t, w, e) {
				return
			}
			w.stepMine(e, e.assistTask)
			if w.countItem(e, 2471) != k-5 || w.countItem(e, 2474) != 1 || e.char.Gold != gold {
				t.Error("wrong tier", k)
			}
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}

func TestMineRock(t *testing.T) {
	for _, mode := range []string{"busy", "cleared", "returned", "defeat", "full"} {
		t.Run(mode, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "miner", 10603, 41, 24)
			other := newChar(t, db, "other", 10603, 41, 25)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			w.Enter(other, &fakeClient{})
			n := npcAt(t, w, 10603, 42, 24, "落石")
			exChar(w, id, func(e *entity) {
				equipGemTraveller(t, w, e)
				w.addItem(e.inv, w.newItem(w.game.Items[2477]))
				if mode == "full" {
					for w.freeBagSlots(e) > 0 {
						w.addItem(e.inv, w.newItem(w.game.Items[1507]))
					}
					if w.mineEntry(e).Reason == "" {
						t.Error("no room")
					}
					return
				}
				if !mineStart(t, w, e) {
					return
				}
				task := e.assistTask
				switch mode {
				case "busy":
					equipGemTraveller(t, w, w.players[int(other.ID)])
					if !w.npcEnemyBattleIn(w.players[int(other.ID)], n) {
						t.Error("other fight")
						return
					}
				case "defeat":
					e.char.Elder = -1
					e.char.Hometown = 0
					e.char.Level = 1
					e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 1, 1, 1, 1
					e.char.HP, e.char.MP = w.maxHPMP(e)
					w.stepMine(e, task)
					if e.fight == nil {
						t.Error("missing rock battle")
						return
					}
					rexBattle(w, e)
					if task.state != "paused" || task.reason != assistReasonBattleLost || n.hidden() || w.hasItem(e, 2471) {
						t.Errorf("defeat %+v", task.result())
						return
					}
					e.char.HP, e.char.MP = w.maxHPMP(e)
					if task.mine.challenged {
						t.Error("challenge still locked")
						return
					}
					e.char.Level = 125
					e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 600, 600, 600, 600
					e.char.HP, e.char.MP = w.maxHPMP(e)
					gold := e.char.Gold
					w.resumePlayerAssistTask(e, task, "整备后继续")
					if runHuntTest(t, w, e, 0, 2471, 1) != 1 || e.char.Gold != gold {
						t.Errorf("cannot retry %+v", task.result())
					}
					return
				case "cleared", "returned":
					w.npcEnemyHide(n)
					if mode == "returned" {
						npcEnemyDied.Store(n, w.now().Add(-w.npcEnemyRevivalTime(n)-time.Second))
						w.npcEnemyLoop(n)
						if n.hidden() {
							t.Error("did not reappear")
							return
						}
					} else {
						if guards := runHuntTest(t, w, e, 0, 2471, 1); guards != 0 || w.countItem(e, 2471) != 1 {
							t.Error("cleared rock", guards)
						}
						return
					}
				}
				w.stepMine(e, task)
				if mode == "returned" {
					if start, ok := find[*proto.BattleStart](cl.take()); !ok || !start.Event || !start.AssistTraining || start.AssistEscape {
						t.Error("missing mine event combat signal")
					}
					if e.fight == nil || e.fight.room.npc != n {
						t.Error("ignored returned rock")
						return
					}
					for w.freeBagSlots(e) > 5 {
						w.addItem(e.inv, w.newItem(w.game.Items[1507]))
					}
					if len(w.giveDrops(e, []int{1235}, nil)) != 0 || w.freeBagSlots(e) != 5 {
						t.Error("lost reserved ore slot")
					}
					rexBattle(w, e)
					if task.mine.rock != nil || w.freeBagSlots(e) != 5 {
						t.Error("rock settlement")
					}
					if len(w.giveDrops(e, []int{1235}, nil)) != 1 {
						t.Error("reserved outside rock")
					}
				} else if mode == "busy" {
					gold := e.char.Gold
					w.advanceAssistTask(e, task)
					if task.state != "paused" || task.reason != assistReasonGuardBusy || e.fight != nil || task.mine.challenged || w.hasItem(e, 2471) {
						t.Error(task.result())
						return
					}
					rexBattle(w, w.players[int(other.ID)])
					w.advanceAssistTask(e, task)
					if !n.hidden() || task.state != "running" || w.hasItem(e, 2471) {
						t.Error("release", task.result())
						return
					}
					if guards := runHuntTest(t, w, e, 0, 2471, 1); guards != 0 || w.countItem(e, 2471) != 1 || e.char.Gold != gold {
						t.Error("shared cleared rock", guards, task.result())
					}
				} else if task.state != "stopped" || e.fight != nil || w.hasItem(e, 2471) {
					t.Error("passed blocked rock", task.state)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestMineResidentChecksRockBeforeBuying(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.adaptiveTraining = true
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 63, 116)
		e.char.Level, e.char.HP, e.char.Gold = 61, -1, 1800
		e.setEventDone(4)
		rock := w.mineRock()
		if rock == nil || len(enemyNo(rock.npc.Arg, 64)) != 5 {
			t.Error("missing native rock fight")
			return
		}
		risk := w.guardAttackRisk(e, rock, "落石")
		t.Log(risk)
		if risk == "" {
			t.Error("expected a dangerous rock fight")
			return
		}
		for _, cost := range []int{1000, 0} {
			if cost == 0 {
				w.addItem(e.inv, w.newItem(w.game.Items[2477]))
			}
			if a := w.mineEntry(e); a.Reason != "" || a.GoldBudget != cost {
				t.Errorf("manual entry changed: %s cost %d", a.Reason, a.GoldBudget)
			}
			if a, score := w.residentMine(e); score != 0 || a.ID != "" || e.char.Gold != 1800 || w.hasItem(e, 2477) != (cost == 0) {
				t.Error("unsafe trip or changed supplies")
			}
		}
		w.addItem(e.inv, w.newItem(w.game.Items[2471]))
		for _, floor := range []int{1000, 10601, 10602} {
			w.placeOnFloor(e, floor, 7, 5, 0)
			if a, score := w.residentMine(e); score <= 0 || a.ID != mineID {
				t.Errorf("blocked returning miner with ore on floor %d", floor)
			}
		}
		w.placeOnFloor(e, 10603, 44, 23, 0)
		if _, score := w.residentMine(e); score != 0 {
			t.Error("ignored the rock between the worker and the ore hunt")
		}
		w.placeOnFloor(e, 10603, 33, 10, 0)
		if a, score := w.residentMine(e); score <= 0 || a.ID != mineID {
			t.Error("blocked the ore hunt after crossing the rock")
		}
		for range 4 {
			w.addItem(e.inv, w.newItem(w.game.Items[2471]))
		}
		w.placeOnFloor(e, 10603, 44, 23, 0)
		if _, score := w.residentMine(e); score != 0 {
			t.Error("five ores do not bypass a rock still blocking the exit")
		}
		w.placeOnFloor(e, 10605, 40, 36, 0)
		if a, score := w.residentMine(e); score <= 0 || a.ID != mineID {
			t.Error("blocked already collected ore")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
