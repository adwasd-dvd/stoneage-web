package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestMarjuMail(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "marju", 1300, 69, 51)
			id := int(c.ID)
			ai := role == "resident"
			if !ai {
				w.Enter(c, &fakeClient{})
			}
			plan, ok := playerAssistPlan(playerQuestPrefix + marjuPlan)
			if !ok {
				t.Fatal("missing plan")
			}
			var e *entity
			var task *playerAssistTask
			var now time.Time
			var clock func() time.Time
			w.Do(func() {
				clock, now = w.now, w.now()
				w.now = func() time.Time { return now }
				e = w.players[id]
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1300, 69, 51)
				}
				w.Rules.EncounterRate = 1
				e.char.Level = 49
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				for _, item := range []int{13061, 13072} {
					w.addItem(e.inv, w.newItem(w.game.Items[item]))
				}
				w.itemsChanged(e)
				if _, ok := w.nativeActivityStep(e, plan); ok {
					t.Error("level 49 admitted")
				}
				e.char.Level = 50
				e.party = &party{}
				if s, ok := w.nativeActivityStep(e, plan); ok && s.Blocked == "" {
					t.Error("party admitted")
				}
				e.party = nil
				n := w.residentActivityNPC(plan.Stage[0].Target)
				if n == nil || n.npc.Name != "马祖" {
					t.Error("wrong issuer")
					return
				}
				original := n.npc.Arg
				n.npc.Arg += "|DelItem:2697"
				changed, _ := w.nativeActivityStep(e, plan)
				n.npc.Arg = original
				if changed.Blocked == "" {
					t.Error("unreviewed exchange")
				}

				if ai {
					r := w.rankResidentActions(e, w.residentDecisionState(e))
					if r[0].Quest != marjuPlan || !w.runResidentScoredAction(e, r[0]) {
						t.Error("not chosen")
						return
					}
				} else {
					if run, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + marjuPlan}); run != nil {
						t.Error("missing consent")
						return
					}
					var res assistTaskResult
					task, res = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + marjuPlan, ConfirmItems: plan.Reward.SpendItems})
					if task == nil {
						t.Errorf("start %+v", res)
					}
				}
			})
			defer w.Do(func() { w.now = clock })
			if t.Failed() {
				return
			}
			var floors []int
			tickets, encounters := 0, 0
			for part := 0; part < 4; part++ {
				var prompt string
				w.Do(func() {
					for i := 0; i < 9000; i++ {
						if len(floors) == 0 || floors[len(floors)-1] != e.floor {
							floors = append(floors, e.floor)
						}
						now = now.Add(250 * time.Millisecond)
						e.stepTokens = 2
						if e.fight != nil {
							if e.fight.room.npc != nil || ai && !w.residentEscapesWildEncounter(e, e.fight) {
								t.Error("unexpected combat policy")
								break
							}
							encounters++
							ft := e.fight
							if ai {
								w.aiBattleCommands(e)
								if ft.cmd == nil || ft.cmd.Kind != battle.Escape {
									t.Error("resident did not flee")
									break
								}
							} else {
								if flee, _ := w.playerAssistWildPolicy(e, ft.room.practiceArea); !flee {
									t.Error("not travel")
									break
								}
								ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
							}
							w.resolveTurn(ft.room)
							continue
						}
						if ai {
							if e.aiActor.resident.script == nil {
								break
							}
							e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
							w.stepResidentScript(e)
						} else {
							if task.state != "running" {
								prompt = task.ticketPrompt
								break
							}
							w.advanceAssistTask(e, task)
						}
					}
				})
				if prompt == "" {
					break
				}
				tickets++
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: prompt})
			}
			w.Do(func() {
				if !slices.Equal(floors, []int{1300, 1000, 100, 120, 122, 118, 119, 1300}) || encounters == 0 {
					t.Errorf("floors %v encounters %d", floors, encounters)
				}
				t.Log(floors, encounters)
				if _, ok := w.nativeActivityStep(e, plan); ok {
					t.Error("completed task offered again")
				}
				if !e.eventDone(37) || !e.eventDone(38) || w.hasItem(e, 2687) || !w.hasItem(e, 2697) || w.countItem(e, 2688)+w.countItem(e, 2689)+w.countItem(e, 2690) != 1 || (!ai && (task.state != "done" || tickets != 2)) || ai && e.aiActor.resident.script != nil {
					step, _ := w.nativeActivityStep(e, plan)
					t.Errorf("floor %d %d,%d step %s blocked %s inv %v", e.floor, e.x, e.y, step.Task, step.Blocked, residentScriptItemCounts(e))
					if ai {
						t.Errorf("review %s", e.aiActor.resident.review)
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

func TestMarjuRejoin(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "marju-again", 118, 232, 16)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	plan, _ := playerAssistPlan(playerQuestPrefix + marjuPlan)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 50
		e.setEventNow(37)
		for _, item := range []int{2687, 2687, 13072} {
			w.addItem(e.inv, w.newItem(w.game.Items[item]))
		}
		w.itemsChanged(e)
		if s, ok := w.nativeActivityStep(e, plan); !ok || s.Blocked == "" {
			t.Errorf("duplicate mail %+v", s)
		}
		w.exDelItem(e, "2687*1", false)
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
		if s, ok := w.nativeActivityStep(e, plan); !ok || s.Blocked != "" || s.Target.Floor != 118 || s.Target.To != 119 || !e.eventNow(37) || w.countItem(e, 2687) != 1 {
			t.Errorf("after login %+v", s)
		}
	})
}

func TestMarjuResidentSave(t *testing.T) {
	w, db := setupQuestChains(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 118, 232, 16)
		e.char.Level = 50
		e.setEventNow(37)
		for _, id := range []int{2687, 13072} {
			w.addItem(e.inv, w.newItem(w.game.Items[id]))
		}
		w.itemsChanged(e)
		w.saveAIActor(e)
	})
	if t.Failed() {
		return
	}
	flushSaves(w)
	next := New(w.game, db, w.log, 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	p := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
	plan, _ := playerAssistPlan(playerQuestPrefix + marjuPlan)
	if s, ok := next.residentActivityStep(e, plan); !ok || s.Blocked != "" || s.Target.Floor != 118 || s.Target.To != 119 || next.countItem(e, 2687) != 1 || !e.eventNow(37) {
		t.Errorf("reloaded at %d stage %+v", e.floor, s)
	}
}

func TestMarjuReturnConsent(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "return-mail", 119, 96, 88)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 50
		e.setEventNow(37)
		for _, item := range []int{2687, 13072} {
			w.addItem(e.inv, w.newItem(w.game.Items[item]))
		}
		w.itemsChanged(e)
	})
	talkThrough(w, cl, id, npcAt(t, w, 119, 97, 88, "卡伊特"))
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(37) || e.eventNow(38) || !w.hasItem(e, 2697) || w.hasItem(e, 2687) {
			t.Error("invalid mail exchange")
		}
	})
	w.AssistCatalog(id)
	catalog, ok := findLast[*proto.AssistCatalog](cl.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(s proto.AssistScript) bool {
		return s.ID == playerQuestPrefix+marjuPlan && s.Progress != "" && s.Ticket == "" && len(s.MaterialIDs) == 0 && s.Folder == "版本任务 › 1.82" && s.Reason == ""
	}) {
		t.Fatal("return trip should only request a ticket at the flight")
	}
	w.Do(func() {
		e := w.players[id]
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + marjuPlan, ConfirmTicket: true})
		if task == nil {
			t.Errorf("return unavailable %+v", res)
			return
		}
		w.advanceAssistTask(e, task)
		if task.state != "paused" || task.ticketPrompt == "" || e.floor != 119 || !w.hasItem(e, 13072) {
			t.Error("unbound flight confirmation accepted")
		}
	})
}
