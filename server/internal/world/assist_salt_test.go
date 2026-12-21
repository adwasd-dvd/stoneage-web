package world

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSaltMine(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			ai := role == "resident"
			c := newChar(t, db, "salt", 7112, 14, 6)
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			w.Do(func() {
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				e := w.players[int(c.ID)]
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7112, 14, 6)
					w.aiActors.nextTick = now.Add(10 * time.Hour)
				}
				plan := activityPlanByID(t, saltPlan)
				e.char.Level = 91
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventDone(4)
				w.addItem(e.inv, w.newItem(w.game.Items[2401]))
				if _, ok := w.nativeActivityStep(e, plan); ok {
					t.Error("missing airline")
				}
				e.setEventDone(81)
				e.char.Level = 90
				if _, ok := w.nativeActivityStep(e, plan); ok {
					t.Error("level 90")
				}
				if !ai {
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + saltPlan, StartAnyway: true}); task != nil {
						t.Error("level bypass")
						return
					}
				}
				e.char.Level = 91
				if k := w.questKnowledgeFor(e, saltPlan); k == nil || !strings.Contains(k.Next, "沙尔特") {
					t.Errorf("initial guidance %+v", k)
					return
				}
				var task *playerAssistTask
				if ai {
					bid := w.rankResidentActions(e, w.residentDecisionState(e))[0]
					if bid.Quest != saltPlan || !w.runResidentScoredAction(e, bid) {
						t.Errorf("bid %s %s %s", bid.Goal, bid.Quest, bid.Reason)
						return
					}
				} else {
					var out assistTaskResult
					task, out = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + saltPlan})
					if task == nil {
						t.Error(out.Detail)
						return
					}
				}
				checkReload := func(done bool) {
					w.saveAIActor(e)
					if !w.Flush(8 * time.Second) {
						t.Error("flush")
						return
					}
					next := New(w.game, db, slog.Default(), 1)
					defer close(next.fam.saves)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					if _, err := next.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
						t.Error(err)
						return
					}
					next.EnableAIResidentExpeditions()
					actor := next.aiActors.profiles[aiCompanionProfiles]
					back := next.placeAIActor(actor, actor.char.Floor, actor.char.X, actor.char.Y)
					if back == nil || back.floor != e.floor || back.eventDone(86) != done || next.countItem(back, 2401) != 1 {
						t.Error("lost progress or herb")
						return
					}
					step, ok := next.residentActivityStep(back, plan)
					if done && ok || !done && (!ok || step.Blocked != "" || (e.floor == 708 && step.Target.To != 701) || !back.eventNow(86)) {
						t.Errorf("reload done=%t step=%+v", done, step)
						return
					}
					if !done {
						choices := next.rankResidentActions(back, next.residentDecisionState(back))
						bid := choices[0]
						if back.floor == 708 {
							t.Logf("field reload first choice %s %s", bid.Goal, bid.Quest)
							for _, option := range choices {
								if option.Quest == saltPlan {
									bid = option
									break
								}
							}
						}
						if bid.Quest != saltPlan || !next.runResidentScoredAction(back, bid) {
							t.Errorf("reload choice %s %s %s", bid.Goal, bid.Quest, bid.Reason)
							return
						}
						run := back.aiActor.resident.script
						if run == nil {
							t.Error("missing script")
							return
						}
						help, ok := next.interpreterPlan(back, run)
						if !ok || help.QuestKnowledge == nil || !strings.Contains(help.QuestKnowledge.Next, "比兹") {
							t.Error("missing merchant guide")
						}
					}
				}
				last := 0
				for i := 0; i < 3000; i++ {
					if e.floor != last {
						last = e.floor
						if ai && (last == 708 || last == 7019) {
							checkReload(false)
						}
						t.Logf("step %d floor %d at %d,%d active=%v", i, e.floor, e.x, e.y, e.eventNow(86))
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					if ai {
						if e.aiActor.resident.script == nil {
							break
						}
						w.stepResidentScript(e)
					} else {
						if task.state != "running" {
							break
						}
						w.advanceAssistTask(e, task)
					}
				}
				if ai && e.eventDone(86) {
					checkReload(true)
				}
				if k := w.questKnowledgeFor(e, saltPlan); k == nil || k.Phase != "done" || !strings.Contains(k.Next, "香草") {
					t.Errorf("final guidance %+v", k)
				}
				if !e.eventDone(86) || e.eventNow(87) || w.countItem(e, 2401) != 1 || e.floor != 7019 {
					why := ""
					if ai {
						why = e.aiActor.goal
					} else {
						why = task.result().Detail
					}
					t.Errorf("stop at %d %d,%d now=%t done=%t %s", e.floor, e.x, e.y, e.eventNow(86), e.eventDone(86), why)
				}
			})
			if !ai && !t.Failed() {
				id := int(c.ID)
				<-w.Leave(id, cl)
				if !w.Flush(8 * time.Second) {
					t.Fatal("flush")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, &fakeClient{})
				w.Do(func() {
					e := w.players[id]
					if e == nil || !e.eventDone(86) || e.eventNow(87) || w.countItem(e, 2401) != 1 || e.assistTask != nil {
						t.Error("player lost progress or herb on relog")
						return
					}
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + saltPlan, StartAnyway: true}); task != nil {
						t.Error("replayed completed commission")
					}
				})
			}
		})
	}
}
