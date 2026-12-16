package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSOTDCrossing(t *testing.T) {
	for _, ai := range []bool{false, true} {
		for _, fly := range []bool{false, true} {
			t.Run(fmt.Sprintf("resident=%t/flight=%t", ai, fly), func(t *testing.T) {
				path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
				if path == "" {
					t.Skip("set script library")
				}
				w, db, g := setup(t)
				c := newChar(t, db, "sotd", 1000, 33, 57)
				id := int(c.ID)
				cl := &fakeClient{}
				if !ai {
					w.Enter(c, cl)
				}
				w.Do(func() {
					e := w.players[id]
					if ai {
						e = arrivalHunter(t, w, arrivalTarget{floor: 1000, x: 33, y: 57})
						w.addItem(e.inv, w.newItem(g.Items[2575]))
					}
					if _, err := w.LoadAIResidentScripts(path); err != nil {
						t.Error(err)
						return
					}
					if !ai {
						if plan := w.previewAssistScriptParts(e, []string{sotDFirst, sotDSecond}); plan.Gap == "" {
							t.Error("plan bypass")
						}
						if a := w.playerTrainingEntry(e, w.importedAssistRoutes[sotDSecond]); a.Reason != sotDStoneHint || a.StartAnyway {
							t.Errorf("wrong catalog reason %q", a.Reason)
						}
					}
					if ai || fly {
						w.addItem(e.inv, w.newItem(g.Items[13052]))
					}
					if fly {
						w.addItem(e.inv, w.newItem(g.Items[13072]))
					}
					w.itemsChanged(e)
					w.rnd = rand.New(rand.NewPCG(1464, 1))
					e.char.Level = 90
					e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
					e.char.HP, e.char.MP = w.maxHPMP(e)
					gold := e.char.Gold
					now := w.now()
					w.now = func() time.Time { return now }
					w.Rules.EncounterRate = 0
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotDSecond}); task != nil {
						t.Error("wrong stone")
						return
					}
					run := func(name string, items ...int) bool {
						walk := name == sotDFirst || name == sotDSecond
						var task *playerAssistTask
						if ai {
							if walk {
								detail := w.assignResidentScript(e, name)
								if e.aiActor.resident.script == nil {
									t.Errorf("%s %s", name, detail)
									return false
								}
							} else {
								w.chooseResidentIntent(e)
								bid := residentSelectedBid(e.aiActor.resident.intent)
								if bid.Quest != name || !w.stepResidentSelectedSkill(e) {
									t.Errorf("choice %s %+v", name, bid)
									return false
								}
								task = e.assistTask
							}
						} else {
							tt, res := w.startAssistTask(e, proto.AssistTaskControl{ID: name, ConfirmItems: items})
							if tt == nil {
								t.Errorf("start %s %+v", name, res)
								return false
							}
							task = tt
						}
						if task == nil && !walk {
							t.Error("no quest")
							return false
						}
						bridge, hotel := false, false
						for i := 0; i < 4500; i++ {
							now = now.Add(300 * time.Millisecond)
							e.stepTokens = StepBurst
							if ai && walk {
								if e.aiActor.resident.script == nil {
									break
								}
								w.stepResidentScript(e)
							} else {
								if task.state != "running" {
									break
								}
								w.advanceAssistTask(e, task)
								if ai {
									w.stepResidentSharedAssist(e)
								}
								if !ai && name == sotDSecond && task.state == "paused" && task.detail == katanBattle.prompt {
									guard := w.blockingBridgeGuard(100, 472, 297)
									if guard == nil || e.x != 472 || e.y != 298 {
										t.Error("wrong pause")
										return false
									}
									w.face(e, guard)
									w.npcEnemyTalk(e, guard)
									if e.window == nil || e.window.seq != seqNpcEnemyStart {
										t.Error("challenge")
										return false
									}
									w.npcWindowReply(e.id, guard.id, e.window.seq, BtnYes, "")
								}
							}
							if e.fight != nil {
								if name != sotDSecond || !sotBridgeWin(t, w, e, ai) {
									return false
								}
								bridge = true
								if !ai {
									w.resumePlayerAssistTask(e, task, "继续")
								}
							}
							if e.floor == 1300 && e.x == 27 && e.y == 23 {
								hotel = true
							}
						}
						t.Logf("%s %d (%d,%d) bridge=%t flight=%t", name, e.floor, e.x, e.y, bridge, hotel)
						if task != nil && task.state != "done" {
							t.Errorf("%+v", task.result())
							return false
						}
						return !e.eventDone(17) && e.char.Gold == gold && bridge == (name == sotDSecond) && hotel == (fly && name == sotPrefix+"D-2")
					}
					if !ai && !run(sotPrefix+"D-0") {
						t.Error("registration")
						return
					}
					if countItem(e, 2575) != 1 || !strings.Contains(w.sotEntry(e).Reason, "报名到第一站") || !run(sotDFirst) || !nearSOT(e, sotStops[1][1], 1) || !run(sotPrefix+"D-1", 2575) || countItem(e, 2576) != 1 {
						t.Errorf("D1 %+v", w.sotEntry(e))
						return
					}
					if fly {
						if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "D-2", ConfirmItems: []int{2576}}); task != nil {
							t.Error("unconfirmed flight")
							return
						}
						if !run(sotPrefix+"D-2", 2576, 13072) {
							t.Error("D2 flight")
							return
						}
					} else if !strings.Contains(w.sotEntry(e).Reason, "第一站到第二站") || !run(sotDSecond) || !nearSOT(e, sotStops[1][2], 1) || !run(sotPrefix+"D-2", 2576) {
						t.Errorf("D2 walk %+v", w.sotEntry(e))
						return
					}
					if countItem(e, 2577) != 1 || countItem(e, 2576) != 0 || countItem(e, 13072) != 0 || (ai || fly) && countItem(e, 13052) != 1 || w.sotEntry(e).ID != sotPrefix+"D-3" {
						t.Error("D2 handoff")
					}
					if ai {
						w.saveAIActor(e)
					}
				})
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("crossing failed")
				}
				if ai {
					flushSaves(w)
					next := New(g, db, w.log, 1)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Fatal(err)
					}
					next.EnableAIResidentExpeditions()
					a := next.aiActors.profiles[aiCompanionProfiles]
					e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
					if countItem(e, 2577) != 1 || countItem(e, 13052) != 1 || next.sotEntry(e).ID != sotPrefix+"D-3" {
						t.Error("resident reload")
					}
				} else {
					<-w.Leave(id, cl)
					saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					w.Enter(saved, cl)
					w.Do(func() {
						e := w.players[id]
						if countItem(e, 2577) != 1 || w.sotEntry(e).ID != sotPrefix+"D-3" {
							t.Error("player reload")
						}
					})
				}
			})
		}
	}
}

func TestSOTDFlightReconnect(t *testing.T) {
	t.Run("Hotel", func(t *testing.T) { checkSOTLanding(t, 100, 726, 500, 1300, 2576, 13052, sotPrefix+"D-2") })
	t.Run("Katan", func(t *testing.T) { checkSOTLanding(t, 11103, 44, 16, 1400, 2578, 13050, sotPrefix+"D-4") })
}
func checkSOTLanding(t *testing.T, from, x, y, to, stone, feather int, name string) {
	w, db, g := setup(t)
	c := newChar(t, db, "sotreturn", from, x, y)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, n := range []int{stone, feather, feather} {
			w.addItem(e.inv, w.newItem(g.Items[n]))
		}
		w.itemsChanged(e)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: name, ConfirmItems: []int{stone, feather}})
		if task == nil {
			t.Errorf("flight %+v", res)
			return
		}
		w.advanceAssistTask(e, task)
		if task.state != "running" || e.floor != to || countItem(e, feather) != 1 || countItem(e, stone) != 1 {
			t.Error("group flight")
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("flight failed")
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
		if cp == nil || cp.Assist == nil || cp.Program != name || !sameIntSet(cp.Assist.Command.ConfirmItems, []int{stone}) {
			t.Error("stale flight checkpoint")
			return
		}
		w.resumeAssistCheckpoint(e)
		task := e.assistTask
		if task == nil {
			t.Error("no resumed task")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		for i := 0; i < 450 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
		}
		if task.state != "done" || countItem(e, feather) != 1 || countItem(e, stone+1) != 1 || countItem(e, stone) != 0 {
			t.Errorf("resumed %+v", task.result())
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestSOTDResidentLandingReload(t *testing.T) {
	w, db, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 100, x: 726, y: 500})
		for _, n := range []int{2576, 13072, 13052} {
			w.addItem(e.inv, w.newItem(g.Items[n]))
		}
		w.itemsChanged(e)
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.chooseResidentIntent(e)
		if residentSelectedBid(e.aiActor.resident.intent).Quest != sotPrefix+"D-2" || !w.stepResidentSelectedSkill(e) || e.assistTask == nil {
			t.Error("flight choice")
			return
		}
		w.advanceAssistTask(e, e.assistTask)
		if e.floor != 1300 || countItem(e, 13072) != 0 {
			t.Error("landing")
			return
		}
		w.saveAIActor(e)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("departure failed")
	}
	flushSaves(w)
	next := New(g, db, w.log, 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	a := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	if e.floor != 1300 || countItem(e, 2576) != 1 {
		t.Fatal("landing not saved")
	}
	next.chooseResidentIntent(e)
	bid := residentSelectedBid(e.aiActor.resident.intent)
	if bid.Quest != sotPrefix+"D-2" || !next.stepResidentSelectedSkill(e) || e.assistTask == nil {
		t.Fatalf("restart choice %+v", bid)
	}
	task := e.assistTask
	now := next.now()
	next.now = func() time.Time { return now }
	next.Rules.EncounterRate = 0
	for i := 0; i < 450 && task.state == "running"; i++ {
		now = now.Add(300 * time.Millisecond)
		e.stepTokens = StepBurst
		next.advanceAssistTask(e, task)
		next.stepResidentSharedAssist(e)
	}
	if task.state != "done" || countItem(e, 13052) != 1 || countItem(e, 2577) != 1 || countItem(e, 2576) != 0 {
		t.Errorf("restart %+v", task.result())
	}
}

func TestSOTDThief(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, ai := range []bool{false, true} {
		t.Run(fmt.Sprintf("resident=%t", ai), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "sotthird", 100, 670, 246)
			id := int(c.ID)
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			w.Do(func() {
				e := w.players[id]
				if ai {
					e = arrivalHunter(t, w, arrivalTarget{floor: 100, x: 669, y: 244})
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.addItem(e.inv, w.newItem(g.Items[2577]))
				w.itemsChanged(e)
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				cmd := proto.AssistTaskControl{ID: sotPrefix + "D-3", ConfirmItems: []int{2577}}
				if !strings.Contains(w.sotEntry(e).Reason, "第二站到盗贼入口") {
					t.Errorf("missing hint %+v", w.sotEntry(e))
					return
				}
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Error("remote gate")
					return
				}
				tick := func() { now = now.Add(300 * time.Millisecond); e.stepTokens = StepBurst }
				var task *playerAssistTask
				if ai {
					detail := w.assignResidentScript(e, sotDThird)
					if e.aiActor.resident.script == nil {
						t.Error(detail)
						return
					}
					for i := 0; i < 1800 && e.aiActor.resident.script != nil; i++ {
						tick()
						w.stepResidentScript(e)
					}
				} else {
					walk, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sotDThird})
					if walk == nil {
						t.Errorf("walk %+v", res)
						return
					}
					for i := 0; i < 1800 && walk.state == "running"; i++ {
						tick()
						w.advanceAssistTask(e, walk)
					}
					if walk.state != "done" {
						t.Errorf("walk %+v", walk.result())
						return
					}
				}
				if !atSOTThief(e) || countItem(e, 2577) != 1 {
					t.Errorf("gate %d (%d,%d)", e.floor, e.x, e.y)
					return
				}
				if ai {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != cmd.ID || !w.stepResidentSelectedSkill(e) {
						t.Errorf("choice %+v", bid)
						return
					}
					task = e.assistTask
				} else {
					if unconfirmed, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: cmd.ID}); unconfirmed != nil {
						t.Error("missing confirmation")
						return
					}
					task, _ = w.startAssistTask(e, cmd)
				}
				if task == nil {
					t.Error("missing D3")
					return
				}
				floors := []int{}
				for i := 0; i < 1500 && task.state == "running"; i++ {
					tick()
					w.advanceAssistTask(e, task)
					if ai {
						w.stepResidentSharedAssist(e)
					}
					if len(floors) == 0 || floors[len(floors)-1] != e.floor {
						floors = append(floors, e.floor)
					}
				}
				if task.state != "done" || fmt.Sprint(floors) != "[11101 11102 11103]" || countItem(e, 2577) != 0 || countItem(e, 2578) != 1 || w.sotEntry(e).ID != sotPrefix+"D-4" {
					t.Errorf("D3 %v %+v", floors, task.result())
					return
				}
				if ai {
					w.saveAIActor(e)
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("D3 failed")
			}
			if ai {
				flushSaves(w)
				next := New(g, db, w.log, 1)
				defer close(next.saves)
				defer next.Flush(8 * time.Second)
				if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				next.EnableAIResidentExpeditions()
				a := next.aiActors.profiles[aiCompanionProfiles]
				e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
				if e.floor != 11103 || countItem(e, 2578) != 1 || next.sotEntry(e).ID != sotPrefix+"D-4" {
					t.Error("resident handoff")
				}
			} else {
				<-w.Leave(id, cl)
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, cl)
				w.Do(func() {
					e := w.players[id]
					if e.floor != 11103 || countItem(e, 2578) != 1 || w.sotEntry(e).ID != sotPrefix+"D-4" {
						t.Error("player handoff")
					}
				})
			}
		})
	}
}
