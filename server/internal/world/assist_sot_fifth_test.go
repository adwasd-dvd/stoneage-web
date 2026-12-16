package world

import (
	"fmt"
	"os"
	"sa/server/internal/proto"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSOTDFifth(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, ai := range []bool{false, true} {
		for _, fly := range []bool{false, true} {
			t.Run(fmt.Sprintf("resident=%t/flight=%t", ai, fly), func(t *testing.T) {
				w, db, g := setup(t)
				c := newChar(t, db, "sotfive", 10404, 36, 7)
				id := int(c.ID)
				cl := &fakeClient{}
				if !ai {
					w.Enter(c, cl)
				}
				w.Do(func() {
					e := w.players[id]
					if ai {
						e = arrivalHunter(t, w, arrivalTarget{floor: 10404, x: 36, y: 7})
					}
					if _, err := w.LoadAIResidentScripts(path); err != nil {
						t.Error(err)
						return
					}
					e.char.Level = 90
					e.char.HP, e.char.MP = w.maxHPMP(e)
					gold := e.char.Gold
					w.addItem(e.inv, w.newItem(g.Items[2579]))
					if ai || fly {
						w.addItem(e.inv, w.newItem(g.Items[13050]))
					}
					if fly {
						w.addItem(e.inv, w.newItem(g.Items[13070]))
					}
					w.itemsChanged(e)
					now := w.now()
					w.now = func() time.Time { return now }
					w.Rules.EncounterRate = 0
					const name = sotPrefix + "D-5"
					if !w.sotOutReady(e) || !w.sotFifthReady() {
						t.Errorf("handoff unavailable out=%t fifth=%t", w.sotOutReady(e), w.sotFifthReady())
						return
					}
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: name, ConfirmItems: []int{2579}}); task != nil {
						t.Error("unconfirmed")
						return
					}
					floors := []int{e.floor}
					run := func(leg string, items ...int) bool {
						walk := leg != name
						var task *playerAssistTask
						if ai {
							w.chooseResidentIntent(e)
							bid := residentSelectedBid(e.aiActor.resident.intent)
							if walk && sotWalkForBid(bid.Quest) != leg || !walk && bid.Quest != name || !w.stepResidentSelectedSkill(e) {
								t.Errorf("choice for %s at %d (%d,%d) got %s last %s", leg, e.floor, e.x, e.y, bid.Quest, e.aiActor.resident.lastScript)
								return false
							}
							if walk && e.aiActor.resident.script == nil {
								t.Error("no walk")
								return false
							}
							task = e.assistTask
						} else {
							var res any
							task, res = w.startAssistTask(e, proto.AssistTaskControl{ID: leg, ConfirmItems: items})
							if task == nil {
								t.Errorf("start %s %+v", leg, res)
								return false
							}
						}
						if task == nil && !walk {
							t.Error("no quest")
							return false
						}
						for i := 0; i < 2500; i++ {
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
							}
							if e.floor != floors[len(floors)-1] {
								floors = append(floors, e.floor)
							}
						}
						if task != nil && task.state != "done" {
							t.Errorf("run %s at %d (%d,%d) %+v", leg, e.floor, e.x, e.y, task.result())
							return false
						}
						return true
					}
					if fly {
						if !run(name, 2579, 13070) || e.floor != 1400 || e.x != 74 || e.y != 104 {
							t.Error("flight")
							return
						}
					} else if !strings.Contains(w.sotEntry(e).Reason, "出井到卡坦") || !run(sotDOut) || e.floor != 1400 || e.x != 72 || e.y != 98 {
						t.Errorf("out at %d (%d,%d) %+v", e.floor, e.x, e.y, w.sotEntry(e))
						return
					}
					if countItem(e, 2579) != 1 || !strings.Contains(w.sotEntry(e).Reason, "卡坦村到第五站") || !run(sotDFifth) || !nearSOT(e, sotStops[1][5], 1) || !run(name, 2579) {
						t.Errorf("fifth at %d (%d,%d) %+v", e.floor, e.x, e.y, w.sotEntry(e))
						return
					}
					want := []int{10404, 10402, 10407, 10408, 1400, 100}
					if fly {
						want = []int{10404, 1400, 100}
					}
					if !slices.Equal(floors, want) || e.char.Gold != gold || countItem(e, 2579) != 0 || countItem(e, 2580) != 1 || countItem(e, 13070) != 0 || (ai || fly) && countItem(e, 13050) != 1 || w.sotEntry(e).ID != sotPrefix+"D-6" {
						t.Errorf("handoff %v %+v", floors, w.sotEntry(e))
					}
					if ai {
						w.saveAIActor(e)
					}
				})
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("D5 failed")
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
					if e.floor != 100 || countItem(e, 2580) != 1 || next.sotEntry(e).ID != sotPrefix+"D-6" {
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
						if e.floor != 100 || countItem(e, 2580) != 1 || w.sotEntry(e).ID != sotPrefix+"D-6" {
							t.Error("player handoff")
						}
					})
				}
			})
		}
	}
}
