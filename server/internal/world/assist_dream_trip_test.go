package world

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestDreamTrip(t *testing.T) {
	for _, ev := range []int{32, 33, 34} {
		for _, second := range []int{10, 2100} {
			for _, ai := range []bool{false, true} {
				t.Run(itoa(ev)+"/"+itoa(second)+map[bool]string{false: "player", true: "resident"}[ai], func(t *testing.T) {
					w, db, _ := setup(t)
					gemLibrary(t, w)
					c := newChar(t, db, "dream", 5000, 45, 48)
					id := int(c.ID)
					w.Enter(c, &fakeClient{})
					exChar(w, id, func(e *entity) {
						if ai {
							if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
								t.Error(err)
								return
							}
							w.EnableAIResidentExpeditions()
							e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5000, 45, 48)
						}
						equipGemTraveller(t, w, e)
						for prev := 32; prev < ev; prev++ {
							e.setEventDone(prev)
						}
						removeAntelopeFeather(e)
						if ai {
							// Handing over the letter releases its slot for the reward. The longer quarry
							// expedition requires more space in this starting inventory.
							for w.freeBagSlots(e) > 1 {
								if w.addItem(e.inv, w.newItem(w.game.Items[1052])) < 0 {
									t.Error("slots")
									return
								}
							}
						}
						now := time.Unix(saEra+int64(second), 0)
						w.now = func() time.Time { return now }
						if !dreamStart(t, w, e) {
							return
						}
						dreamRunUntil(t, w, e, &now, 0, ev, second)

					})
					if w.Panics() != 0 {
						t.Fatal("panic")
					}
				})
			}
		}
	}
}
func dreamStart(t *testing.T, w *World, e *entity) bool {
	a := w.dreamCatalog(e)
	if a.Reason != "" {
		t.Error(a.Reason)
		return false
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != dreamTripID || !w.runResidentScoredAction(e, bid) {
			_, v := w.residentDreamTrip(e)
			t.Errorf("bid %+v %v", bid, v)
			return false
		}
	} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: dreamTripID, ConfirmItems: a.MaterialIDs}); task == nil {
		t.Error(out)
		return false
	}
	return true
}

const (
	dreamAfterGuard    = -1
	dreamOutside       = -2
	dreamReceived      = -3
	dreamAwaitDecision = -4
)

func dreamRunUntil(t *testing.T, w *World, e *entity, now *time.Time, until, ev, second int) {
	ai := isResident(e)
	task := e.assistTask
	guards := 0
	want := 1
	if w.dreamPastGuard(e) && w.hasItem(e, 2603) {
		want = 0
	}
	for range 2400 {
		if until > 0 && e.floor == until && e.fight == nil && (until != 41 && until != 42 || e.x == 61 && e.y == 59) || until == dreamAfterGuard && guards == 1 || until == dreamOutside && e.floor == 400 && w.hasItem(e, 2603) {
			return
		}
		if until == dreamAwaitDecision && task.state == "paused" && e.floor == 6000 {
			return
		}
		if until == dreamReceived && e.floor == 6000 && w.hasItem(e, 2603) {
			return
		}

		if task.state != "running" {
			break
		}
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		if ai {
			w.advanceAssistTask(e, task)
		} else {
			w.tickPlayerAssistTasks()
		}
		if e.fight != nil {
			if dreamGuard(e.fight.room.npc) {
				guards++
				if second == 2100 && e.floor != 42 || second == 10 && e.floor != 41 {
					t.Error("wrong door", e.floor)
				}
				t.Log("guard", e.floor, w.saHour(), e.char.HP)
			}
			rexBattle(w, e)
		}
		if ai {
			w.stepResidentSharedAssist(e)
		}
	}
	if until != 0 || guards != want || task.state != "done" || w.countItem(e, 2638-ev) != 1 || w.hasItem(e, 2603) || !e.eventDone(ev) || e.char.Gold != 50000 {
		t.Errorf("result %d %d %d %d %s %s %s %d hp=%d light=%d", e.floor, e.x, e.y, guards, task.state, task.detail, task.dream.road, task.dream.index, e.char.HP, w.countItem(e, 2603))
	}
}

func TestDreamTripLogin(t *testing.T) {
	for _, second := range []int{10, 2100} {
		w, db, _ := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "dreamer", 5000, 45, 48)
		id := int(c.ID)
		now := time.Unix(saEra+int64(second), 0)
		floor := 41
		if second == 2100 {
			floor = 42
		}
		cl := &fakeClient{}
		w.Enter(c, cl)
		exChar(w, id, func(e *entity) {
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			w.now = func() time.Time { return now }
			if !dreamStart(t, w, e) {
				return
			}
			dreamRunUntil(t, w, e, &now, floor, 32, second)
		})
		for _, next := range []int{dreamAfterGuard, 0} {
			if w.Panics() != 0 || t.Failed() {
				t.Fatal("run")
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
			if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != dreamTripID || cp.State != "checkpoint" {
				t.Fatalf("checkpoint %+v next %d", cp, next)
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			exChar(w, id, func(e *entity) {
				if e.assistTask == nil || e.assistTask.resumed == nil || w.countItem(e, 2603) != 0 {
					t.Error("resume", next, e.floor, e.x, e.y, w.countItem(e, 2603))
					return
				}
				task := e.assistTask
				e.char.Charm = 23
				dreamRunUntil(t, w, e, &now, dreamAwaitDecision, 32, 0)
				if t.Failed() {
					return
				}
				if !e.eventNow(32) || e.char.Charm != 23 {
					t.Error("auto abandoned")
					return
				}
				n := w.mineNPC(e, 73, 54, "fe821f71c21a6f90bfddcea8eda290222cb7b80a0a9e7c614c6b53b85596102f")
				for _, button := range []int{BtnNo, BtnYes} {
					w.face(e, n)
					w.talkNPC(e, n)
					if e.window == nil || e.window.seq != seqExNowEvent {
						t.Error("choice")
						return
					}
					w.npcWindowReply(e.id, n.id, e.window.seq, button, "")
					if e.window != nil {
						w.dismissWindow(e)
					}
					if button == BtnNo && (!e.eventNow(32) || e.char.Charm != 23) {
						t.Error("decline")
						return
					}
				}
				if e.eventNow(32) || e.char.Charm != 22 {
					t.Error("abandon")
					return
				}
				w.resumePlayerAssistTask(e, task, "resume")
				dreamRunUntil(t, w, e, &now, next, 32, 0)
			})
		}
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}

func TestDreamTripResidentSave(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "dream.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Unix(saEra+2100, 0)
	for i, until := range []int{31301, dreamReceived, 42, dreamAfterGuard, 0, 0} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if i == 0 {
			e := w.placeAIActor(p, 5000, 45, 48)
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			for w.freeBagSlots(e) > 1 {
				if w.addItem(e.inv, w.newItem(w.game.Items[1052])) < 0 {
					t.Fatal("slots")
				}
			}
		} else {
			w.startAIResident(p)
			p.resident.intent = residentIntent{}
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing resident")
		}
		if i == 4 && (!w.dreamPastGuard(e) || !w.belowEncounterHP(e, 65)) {
			t.Fatal("wounded save", e.floor, e.x, e.y, e.char.HP)
		}
		if i == 5 {
			if !e.eventDone(32) || w.hasItem(e, 2603) || w.countItem(e, 2606) != 1 {
				t.Fatal("reward")
			}
			return
		}
		if !dreamStart(t, w, e) {
			return
		}
		dreamRunUntil(t, w, e, &now, until, 32, 2100)
		if t.Failed() {
			return
		}
		for slot, item := range e.inv {
			if item != nil && item.ID == 2603 && (!residentReservesQuestItem(e, 2603) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatal("unprotected")
			}
		}
		if until == dreamAfterGuard {
			hp, _ := w.maxHPMP(e)
			e.char.HP = hp * 55 / 100
			pet := w.petAt(e, e.pets.Battle)
			pet.HP = w.petMaxHP(pet) * 55 / 100
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}
func TestDreamTripChangeDoor(t *testing.T) {
	for _, second := range []int{10, 2100} {
		w, db, _ := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "transition", 6000, 73, 55)
		id := int(c.ID)
		w.Enter(c, &fakeClient{})
		exChar(w, id, func(e *entity) {
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			now := time.Unix(saEra+int64(second), 0)
			w.now = func() time.Time { return now }
			if !dreamStart(t, w, e) {
				return
			}
			dreamRunUntil(t, w, e, &now, dreamOutside, 32, second)
			other := 2110 - second
			now = time.Unix(saEra+int64(other)+saDay, 0)
			dreamRunUntil(t, w, e, &now, 0, 32, other)
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
	}
}

// Keep both return trips outside the order. Each delivery requires new consent.
func TestDreamTripThreeOrders(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "three", 5000, 45, 48)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		now := time.Unix(saEra+10, 0)
		w.now = func() time.Time { return now }
		for ev := 32; ev <= 34; ev++ {
			if !dreamStart(t, w, e) {
				return
			}
			dreamRunUntil(t, w, e, &now, 0, ev, 0)
			if t.Failed() {
				return
			}
			if ev < 34 {
				if e.eventNow(ev+1) || e.eventDone(ev+1) || e.assistTask != nil {
					t.Error("chained order")
					return
				}
				for i, it := range e.inv {
					if it != nil && it.ID == 13065 {
						w.useWarp(e, i, w.itemDef(it))
						break
					}
				}
				if e.floor != 5000 {
					t.Error("return", e.floor)
					return
				}
			}
		}
		if w.dreamCatalog(e).Reason == "" || w.hasItem(e, 13065) {
			t.Error("repeat")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
func TestDreamTripConsent(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "consent", 6000, 73, 55)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		if w.dreamCatalog(e).Reason == "" {
			t.Error("adult")
		}
		equipGemTraveller(t, w, e)
		before := cloneInventory(e.inv)
		for w.freeBagSlots(e) > 0 {
			if w.addItem(e.inv, w.newItem(w.game.Items[1052])) < 0 {
				t.Error("fill")
				return
			}
		}
		if w.dreamCatalog(e).Reason == "" {
			t.Error("full bag")
		}
		e.inv = before
		for _, items := range [][]int{nil, {2603, 2603}, {2604}} {
			if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: dreamTripID, ConfirmItems: items}); task != nil {
				t.Error("consent")
				return
			}
		}
		now := time.Unix(saEra+10, 0)
		w.now = func() time.Time { return now }
		if !dreamStart(t, w, e) {
			return
		}
		dreamRunUntil(t, w, e, &now, dreamReceived, 32, 10)
		if t.Failed() {
			return
		}
		task := e.assistTask
		w.addItem(e.inv, w.newItem(w.game.Items[2603]))
		if w.dreamCatalog(e).Reason == "" || w.assistTaskCheckpoint(e, task) != nil {
			t.Error("duplicate")
		}
		w.stepDreamTrip(e, task)
		if task.state != "stopped" || w.countItem(e, 2603) != 2 || e.eventDone(32) {
			t.Error("unexpected handoff")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestDreamTripManualExit(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "manual", 41, 11, 8)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		e.setEventNow(32)
		if !dreamStart(t, w, e) {
			return
		}
		task := e.assistTask
		e.stepTokens = StepBurst
		w.stepDreamTrip(e, task)
		if task.dream.retreat.exitFloor != 400 || e.floor != 41 {
			t.Error("return door", task.dream.retreat, e.floor)
			return
		}
		path := w.aiResidentPath(e, task.dream.retreat)
		if len(path) != 1 {
			t.Error("manual approach", e.x, e.y, len(path))
			return
		}
		w.pausePlayerAssist(e, assistPause{kind: assistReasonUser, reason: "已由玩家接管移动"})
		w.movePlayer(e, e.x, e.y, path[0])
		if e.floor != 400 || task.state != "paused" {
			t.Error("manual exit", e.floor, task.state)
			return
		}
		w.resumePlayerAssistTask(e, task, "continue")
		now := w.now()
		w.now = func() time.Time { return now }
		dreamRunUntil(t, w, e, &now, dreamAwaitDecision, 32, 0)
		if e.floor != 6000 || !e.eventNow(32) {
			t.Error("elder", e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestDreamTripLastStepDoor(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "clock", 400, 97, 121)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		e.setEventNow(32)
		w.addItem(e.inv, w.newItem(w.game.Items[2603]))
		now := time.Unix(saEra+4100, 0)
		w.now = func() time.Time { return now }
		if !dreamStart(t, w, e) {
			return
		}
		task := e.assistTask
		if !w.dreamGateOpen(dreamDayMaze) || lsSection(w.saHour()) != 1 {
			t.Error("morning")
			return
		}
		// The pending step aimed for the morning door. Noon has just arrived.
		now = time.Unix(saEra+saDay+10, 0)
		e.stepTokens = StepBurst
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: 400, To: 41, At: activities.Point{97, 120}, Action: "walk"}, aiWaypoint{x: 97, y: 120, exitFloor: 41})
		if task.state != "running" || e.floor != 400 {
			t.Error("stale door", task.state, e.floor)
			return
		}
		dreamRunUntil(t, w, e, &now, 0, 32, 10)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestDreamTripOccupiedGuard(t *testing.T) {
	for _, mode := range []string{"pause", "move", "recovery", "resident-timeout", "resident-release"} {
		t.Run(mode, func(t *testing.T) {
			w, db, _ := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "waiting", 41, 33, 42)
			first := newChar(t, db, "first", 41, 32, 41)
			w.Enter(c, &fakeClient{})
			w.Enter(first, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				now := time.Unix(saEra+10, 0)
				w.now = func() time.Time { return now }
				ai := mode == "resident-timeout" || mode == "resident-release"
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 41, 33, 42)
				}
				equipGemTraveller(t, w, e)
				e.setEventNow(32)
				w.addItem(e.inv, w.newItem(w.game.Items[2603]))
				if ai {
					if !w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: dreamTripID}) {
						t.Error("shared start")
						return
					}
					if err := w.EnableResidentWorkLedger("on"); err != nil {
						t.Error(err)
						return
					}
					w.EnableResidentLedgerModel()
					w.observeResidentWorkLedger(e)
					r := e.aiActor.resident
					r.workLedger.planner.assist = r.sharedAssist
				} else if !dreamStart(t, w, e) {
					return
				}
				task := e.assistTask
				n := w.mineNPC(e, 33, 41, dreamGuardDigest)
				other := w.players[int(first.ID)]
				if !dreamGuard(n) || !w.npcEnemyBattleIn(other, n) {
					t.Error("other")
					return
				}
				w.advanceAssistTask(e, task)
				if task.state != "paused" || task.resume.guard == nil || e.fight != nil {
					t.Error(task.result())
					return
				}
				now = now.Add(29 * time.Second)
				if ai && !w.stepResidentSharedAssist(e) {
					t.Error("did not wait")
					return
				}
				switch mode {
				case "move":
					w.placeOnFloor(e, 41, 33, 42, 0)
				case "pause":
					w.pausePlayerAssistTaskFor(e, assistReasonUser, "手动暂停")
				case "resident-timeout":
					now = now.Add(time.Second)
					w.advanceAssistTask(e, task)
					w.stepResidentSharedAssist(e)
					l := e.aiActor.resident.workLedger
					if l.planner.assist != nil || l.planner.recentFailure != "" || w.aiActors.workLedgerStats.Model.AssistFailed != 0 {
						t.Error("guard wait counted as failure", l.planner.recentFailure)
					}
					if e.aiActor.resident.sharedAssist != nil || e.assistTask != nil {
						t.Error("not returned", task.result())
					}
					return
				}
				if mode == "recovery" {
					e.assist.fieldRecovery = fieldRecovery{medicine: true, healHP: 95}
					e.char.HP = 1
					w.addItem(e.inv, w.newItem(w.game.Items[1500]))
				}
				rexBattle(w, other)
				w.advanceAssistTask(e, task) // Must claim the guard before another player can act.
				if mode == "recovery" {
					if e.char.HP <= 1 || task.resume.guard == nil || !task.resume.guard.until.Equal(now.Add(time.Second)) {
						t.Error("lost original timeout after medicine", task.result(), e.char.HP)
						return
					}
					if !w.npcEnemyBattleIn(other, n) {
						t.Error("second challenge")
						return
					}
					now = now.Add(time.Second)
					w.advanceAssistTask(e, task)
					if task.resume.auto() || task.state != "paused" || e.fight != nil {
						t.Error("renewed after recovery", task.result())
					}
					return
				}
				if ai {
					if e.fight == nil || e.fight.room.npc != n {
						t.Error("no own battle", task.result())
					}
				} else if task.state != "paused" || task.resume.auto() || e.fight != nil {
					t.Error("unexpected continue", task.result())
				}
				if e.eventDone(32) || e.char.Gold != 50000 || !w.hasItem(e, 2603) {
					t.Error("changed progress")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
