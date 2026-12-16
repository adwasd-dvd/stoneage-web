package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestSOTDWell(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, ai := range []bool{false, true} {
		for _, direct := range []bool{false, true} {
			t.Run(fmt.Sprintf("resident=%t/direct=%t", ai, direct), func(t *testing.T) {
				w, db, g := setup(t)
				c := newChar(t, db, "sotwell", 11103, 44, 16)
				id := int(c.ID)
				cl := &fakeClient{}
				if !ai {
					w.Enter(c, cl)
				}
				w.Do(func() {
					e := w.players[id]
					if ai {
						e = arrivalHunter(t, w, arrivalTarget{floor: 11103, x: 44, y: 16})
					}
					if _, err := w.LoadAIResidentScripts(path); err != nil {
						t.Error(err)
						return
					}
					e.char.Level = 90
					e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
					e.char.HP, e.char.MP = w.maxHPMP(e)
					gold := e.char.Gold
					feather := 13061
					for _, n := range []int{2578, 13061, 13041} {
						w.addItem(e.inv, w.newItem(g.Items[n]))
					}
					if ai || direct {
						w.addItem(e.inv, w.newItem(g.Items[13050]))
					}
					if direct {
						feather = 13070
						w.addItem(e.inv, w.newItem(g.Items[feather]))
					}
					w.itemsChanged(e)
					now := w.now()
					w.now = func() time.Time { return now }
					w.rnd = rand.New(rand.NewPCG(1472, 2))
					w.Rules.EncounterRate = 0
					const name = sotPrefix + "D-4"
					if !sameIntSet(w.sotEntry(e).MaterialIDs, []int{2578, feather}) {
						t.Errorf("flight %+v", w.sotEntry(e))
						return
					}
					if x, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: name, ConfirmItems: []int{2578}}); x != nil {
						t.Error("unconfirmed")
						return
					}
					gate, cave, bridge := false, false, false
					run := func(walk bool, items ...int) bool {
						var task *playerAssistTask
						if ai {
							if walk {
								if e.aiActor.resident.script == nil {
									t.Error("no autonomous bridge walk")
									return false
								}
							} else {
								w.chooseResidentIntent(e)
								bid := residentSelectedBid(e.aiActor.resident.intent)
								if bid.Quest != name || !w.stepResidentSelectedSkill(e) || e.assistTask == nil {
									t.Errorf("D4 choice %+v %+v", bid, w.sotEntry(e))
									return false
								}
								task = e.assistTask
							}
						} else {
							target := name
							if walk {
								target = sotDFourth
							}
							var res any
							task, res = w.startAssistTask(e, proto.AssistTaskControl{ID: target, ConfirmItems: items})
							if task == nil {
								t.Errorf("start %+v", res)
								return false
							}
						}
						for i := 0; i < 3500; i++ {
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
								if walk && task.state == "paused" && task.detail == katanBattle.prompt {
									n := w.blockingBridgeGuard(100, 472, 297)
									if n == nil || e.x != 472 || e.y != 298 {
										t.Error("bad guard")
										return false
									}
									w.face(e, n)
									w.npcEnemyTalk(e, n)
									if e.window == nil || e.window.seq != seqNpcEnemyStart {
										t.Error("bad challenge")
										return false
									}
									w.npcWindowReply(e.id, n.id, e.window.seq, BtnYes, "")
								}
							}
							if e.fight != nil {
								if !walk || !sotBridgeWin(t, w, e, ai) {
									return false
								}
								bridge = true
								if !ai {
									w.resumePlayerAssistTask(e, task, "继续")
								}
							}
							if e.floor == 10402 && e.x == 25 && e.y == 19 {
								gate = true
							}
							if e.floor == 10404 && e.x == 44 && e.y == 16 {
								cave = true
							}
						}
						if task != nil && task.state != "done" {
							t.Errorf("at %d (%d,%d) %+v", e.floor, e.x, e.y, task.result())
							return false
						}
						return true
					}
					if !run(false, 2578, feather) {
						return
					}
					if !direct {
						if e.floor != 1000 || countItem(e, 2578) != 1 || !run(true) || e.floor != 1400 || !run(false, 2578) {
							t.Errorf("bridge handoff %d (%d,%d)", e.floor, e.x, e.y)
							return
						}
					}
					if !gate || !cave || bridge == direct || e.char.Gold != gold || countItem(e, 2579) != 1 || countItem(e, 2578) != 0 || countItem(e, feather) != 0 || countItem(e, 13041) != 1 || (ai || direct) && countItem(e, 13050) != 1 || direct && countItem(e, 13061) != 1 || w.sotEntry(e).ID != sotPrefix+"D-5" {
						t.Errorf("D4 gate=%t cave=%t bridge=%t %+v", gate, cave, bridge, w.sotEntry(e))
					}
					if ai {
						w.saveAIActor(e)
					}
				})
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("D4 failed")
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
					if e.floor != 10404 || countItem(e, 2579) != 1 || next.sotEntry(e).ID != sotPrefix+"D-5" {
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
						if e.floor != 10404 || countItem(e, 2579) != 1 || w.sotEntry(e).ID != sotPrefix+"D-5" {
							t.Error("player handoff")
						}
					})
				}
			})
		}
	}
}
