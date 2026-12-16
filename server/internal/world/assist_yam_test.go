package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestYamAxe(t *testing.T) {
	for _, role := range []string{"player", "manual-flight", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "yam", 1400, 74, 104)
			if role != "resident" {
				client := &fakeClient{}
				w.Enter(c, client)
				w.AssistCatalog(int(c.ID))
				catalog, ok := findLast[*proto.AssistCatalog](client.take())
				if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
					return entry.ID == playerQuestPrefix+yamPlan && entry.Native && entry.Folder == "版本任务 › 1.82" && slices.Equal(entry.MaterialIDs, []int{2416, 2423})
				}) {
					t.Fatal("missing versioned quest or material list")
				}
			}
			var clock func() time.Time
			var now time.Time
			var e *entity
			var task *playerAssistTask
			ai := role == "resident"
			plan, ok := playerAssistPlan(playerQuestPrefix + yamPlan)
			if !ok {
				t.Fatal("yam plan missing")
			}
			w.Do(func() {
				clock, now = w.now, w.now()
				w.now = func() time.Time { return now }
				e = w.players[int(c.ID)]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1400, 74, 104)
				}
				e.char.Level = 95
				e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				if s, ok := w.nativeActivityStep(e, plan); !ok || s.Lack == nil || s.Lack.Name != "feather:1300" {
					t.Errorf("missing flight %+v", s)
				}
				for _, id := range []int{13070, 13072} {
					w.addItem(e.inv, w.newItem(w.game.Items[id]))
				}
				w.itemsChanged(e)
				n := w.residentActivityNPC(plan.Stage[0].Target)
				if n == nil {
					t.Error("missing issuer")
					return
				}
				original := n.npc.Arg
				n.npc.Arg += "|DelItem:2448"
				changed, _ := w.nativeActivityStep(e, plan)
				n.npc.Arg = original
				if changed.Blocked == "" {
					t.Error("changed exchange allowed")
				}
				if ai {
					ranking := w.rankResidentActions(e, w.residentDecisionState(e))
					bid := ranking[0]
					if bid.Quest != yamPlan || bid.Script != residentYamScript.ID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("resident did not start, first bid %+v", bid)
						return
					}
				} else {
					cmd := proto.AssistTaskControl{ID: playerQuestPrefix + yamPlan}
					if run, _ := w.startAssistTask(e, cmd); run != nil {
						t.Error("missing consent")
						return
					}
					cmd.ConfirmItems = plan.Reward.SpendItems
					var result assistTaskResult
					task, result = w.startAssistTask(e, cmd)
					if task == nil {
						t.Errorf("start %+v", result)
						return
					}
				}
			})
			defer w.Do(func() { w.now = clock })
			if t.Failed() {
				return
			}
			tickets := 0
			fullReturn := false
			var previous string
			for part := 0; part < 4; part++ {
				var prompt string
				w.Do(func() {
					for i := 0; i < 500; i++ {
						now = now.Add(250 * time.Millisecond)
						e.stepTokens = 2
						if !ai && task.state == "paused" && task.ticket != "" {
							prompt = task.ticketPrompt
							break
						}
						if ai {
							if e.aiActor.resident.script == nil {
								break
							}
							e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
							w.stepResidentScript(e)
						} else {
							if task.state != "running" {
								break
							}
							if !fullReturn && e.floor == 1400 && w.hasItem(e, 2423) {
								// The hand-in consumes the letter before giving the improved axe.
								for w.addItem(e.inv, w.newItem(w.game.Items[2414])) >= 0 {
								}
								w.itemsChanged(e)
								fullReturn = w.freeBagSlots(e) == 0
							}
							w.advanceAssistTask(e, task)
						}
					}
				})
				if prompt == "" {
					break
				}
				tickets++
				if prompt == previous {
					t.Fatal("reused flight prompt")
				}
				id := int(c.ID)
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: previous})
				w.Do(func() {
					if task.state != "paused" {
						t.Error("stale ticket accepted")
					}
				})

				if role == "manual-flight" && tickets == 1 {
					w.Do(func() {
						if slot, item := w.playerHeldFeather(e, 1300); item != nil {
							w.useWarp(e, slot, w.itemDef(item))
						} else {
							t.Error("missing outgoing feather")
						}
					})
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: prompt})
				previous = prompt
			}
			w.Do(func() {
				if !ai && !fullReturn {
					t.Error("did not exercise full bag hand-in")
				}
				if !ai && tickets != 2 {
					t.Errorf("flight prompts %d", tickets)
				}
				if _, ok := w.nativeActivityStep(e, plan); ok && e.eventDone(5) {
					t.Error("completed task offered again")
				}
				if ai && e.aiActor.resident.script != nil || !ai && task.state != "done" || !e.eventDone(3) || !e.eventDone(5) || w.countItem(e, 2448) != 1 || w.hasItem(e, 2416) || w.hasItem(e, 2423) {
					step, _ := w.nativeActivityStep(e, plan)
					t.Errorf("at %d (%d,%d), stage %s blocked %s inventory=%v", e.floor, e.x, e.y, step.Task, step.Blocked, residentScriptItemCounts(e))
					if ai {
						t.Errorf("review: %s", e.aiActor.resident.review)
					} else {
						t.Errorf("task %+v", task.result())
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

func TestYamRejoin(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "rejoin", 1300, 18, 43)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	plan, _ := playerAssistPlan(playerQuestPrefix + yamPlan)
	w.Do(func() {
		e := w.players[id]
		e.setEventNow(3)
		for i := 0; i < 2; i++ {
			w.addItem(e.inv, w.newItem(w.game.Items[2416]))
		}
		w.itemsChanged(e)
		if s, ok := w.nativeActivityStep(e, plan); !ok || s.Blocked == "" {
			t.Errorf("duplicate axes %+v", s)
		}
		w.exDelItem(e, "2416*1", false)
		w.itemsChanged(e)
	})
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if s, ok := w.nativeActivityStep(e, plan); !ok || s.Blocked != "" || s.DialogueEvent != 3 || s.Phase != "collect" || w.countItem(e, 2416) != 1 {
			t.Errorf("after login %+v", s)
		}
	})
}

func TestYamWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{yamStart: 1400, yamShop: 1302, yamShopExit: 1300, "yam-out": 1300, "yam-back": 1400, "yam-local": 1300}, false, 200*time.Millisecond)
	w, db, _ := setup(t)
	c := newChar(t, db, "yamwalker", 1400, 70, 101)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	var gold int
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
		}
		w.Rules.EncounterRate = 0
		e := w.players[id]
		gold = e.char.Gold
		e.inv = &inventory{}
	})
	walk := classicWalkReplay(t, w, id, gold)
	yam := npcAt(t, w, 1400, 69, 89, "亚姆亚姆")
	mati := npcAt(t, w, 1300, 18, 42, "马提")
	talk := func(n *entity) { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
	walk(yamStart, 1400, 69, 90)
	talk(yam)
	if exCount(w, id, 2416) != 1 {
		t.Fatal("no axe")
	}
	walk("yam-out", 1300, 18, 43)
	talk(mati)
	if exCount(w, id, 2416) != 0 {
		t.Fatal("axe not delivered")
	}
	talk(mati)
	if exCount(w, id, 2423) != 1 {
		t.Fatal("no letter")
	}
	walk("yam-back", 1400, 69, 90)
	talk(yam)
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(3) || !e.eventDone(5) || w.countItem(e, 2423) != 0 || w.countItem(e, 2448) != 1 || e.char.Gold != gold {
			t.Error("wrong delivery or charge")
		}
	})
}
