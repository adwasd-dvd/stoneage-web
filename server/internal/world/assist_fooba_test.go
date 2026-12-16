package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestFoobaAntidote(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "fooba", 3200, 84, 53)
			id := int(c.ID)
			ai := role == "resident"
			if !ai {
				w.Enter(c, &fakeClient{})
			}
			plan, ok := playerAssistPlan(playerQuestPrefix + foobaPlan)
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

					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3200, 84, 53)
					// A prepared expedition, not a level-one starter pet.
					for _, pet := range e.pets.Pets {
						if pet != nil {
							pet.Level, pet.Str, pet.Tgh, pet.Vital = 80, 15000, 12000, 10000
							pet.HP = w.petMaxHP(pet)
						}
					}
				}
				w.Rules.EncounterRate = 1
				e.char.Level = 80
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.addItem(e.inv, w.newItem(w.game.Items[13071]))
				w.itemsChanged(e)
				n := w.residentActivityNPC(plan.Stage[0].Target)
				if n == nil || n.npc.Name != "吉萨拉奇" {
					t.Error("wrong issuer")
					return
				}
				original := n.npc.Arg
				n.npc.Arg += "|DelItem:2447"
				changed, _ := w.nativeActivityStep(e, plan)
				n.npc.Arg = original
				if changed.Blocked == "" {
					t.Error("unreviewed exchange")
				}

				if ai {
					r := w.rankResidentActions(e, w.residentDecisionState(e))
					if r[0].Quest != foobaPlan || !w.runResidentScoredAction(e, r[0]) {
						t.Errorf("not chosen %+v", r[0])
						return
					}
				} else {
					if run, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + foobaPlan}); run != nil {
						t.Error("missing consent")
						return
					}
					var res assistTaskResult
					task, res = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + foobaPlan, ConfirmItems: plan.Reward.SpendItems})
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
							encounters++
							ft := e.fight
							if ai {
								w.aiBattleCommands(e)
							} else if flee, _ := w.playerAssistWildPolicy(e, ft.room.practiceArea); flee {
								ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
							} else {
								for _, foe := range ft.b.F {
									if foe.Alive() && foe.Enemy() {
										ft.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
										break
									}
								}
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
				if !slices.Equal(floors, []int{3200, 200, 3300, 3305}) || encounters == 0 {
					t.Errorf("floors %v encounters %d", floors, encounters)
				}
				t.Log(floors, encounters)
				if _, ok := w.nativeActivityStep(e, plan); ok {
					t.Error("completed task offered again")
				}
				if !w.hasItem(e, 2447) || w.hasItem(e, 2446) || w.countItem(e, 2449) != 1 || (!ai && (task.state != "done" || tickets != 1)) || ai && e.aiActor.resident.script != nil {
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

func TestFoobaRejoin(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "fooba-again", 200, 668, 652)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	plan, _ := playerAssistPlan(playerQuestPrefix + foobaPlan)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 50
		for _, item := range []int{2447, 2446, 2446, 2446, 2446, 13071} {
			w.addItem(e.inv, w.newItem(w.game.Items[item]))
		}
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
		if s, ok := w.nativeActivityStep(e, plan); !ok || s.Blocked != "" || s.Target.Encounter != 138 || !w.hasItem(e, 2447) || w.countItem(e, 2446) != 4 {
			t.Errorf("after login %+v", s)
		}
	})
}

func TestFoobaResidentSave(t *testing.T) {
	w, db := setupQuestChains(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 200, 668, 652)
		e.char.Level = 50
		for _, id := range []int{2447, 2446, 2446, 2446, 2446, 13071} {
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
	plan, _ := playerAssistPlan(playerQuestPrefix + foobaPlan)
	if s, ok := next.residentActivityStep(e, plan); !ok || s.Blocked != "" || s.Target.Encounter != 138 || !next.hasItem(e, 2447) || next.countItem(e, 2446) != 4 {
		t.Errorf("reloaded at %d stage %+v", e.floor, s)
	}
}

func TestFoobaEquipmentAndBag(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "fooba-equip", 3200, 84, 53)
	w.Enter(c, &fakeClient{})
	plan, _ := playerAssistPlan(playerQuestPrefix + foobaPlan)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 50
		for w.freeBagSlots(e) > 10 {
			w.addItem(e.inv, w.newItem(w.game.Items[13071]))
		}
		if s, ok := w.nativeActivityStep(e, plan); !ok || s.Blocked == "" || s.BagNeed != 11 {
			t.Errorf("need eleven slots %+v", s)
		}
		def := w.game.Items[2447]
		slot := w.autoEquipSlot(e, def)
		e.inv[slot] = w.newItem(def)
		w.itemsChanged(e)
		if s, ok := w.nativeActivityStep(e, plan); !ok || s.Blocked != "" || s.Phase != "collect" {
			t.Errorf("equipped harp %+v", s)
		}
	})
}

func TestFoobaAllBones(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "fooba-bones", 3305, 11, 14)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	moveBeside(w, cl, id, npcAt(t, w, 3305, 12, 14, "乌鲁力的药剂师"))
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 50
		for range 11 {
			w.addItem(e.inv, w.newItem(w.game.Items[2446]))
		}
		w.itemsChanged(e)
		ctrl := proto.AssistTaskControl{ID: playerQuestPrefix + foobaPlan}
		if run, _ := w.startAssistTask(e, ctrl); run != nil || w.countItem(e, 2446) != 11 {
			t.Error("started without approval")
			return
		}
		ctrl.ConfirmItems = []int{2446}
		run, res := w.startAssistTask(e, ctrl)
		if run == nil {
			t.Errorf("start %+v", res)
			return
		}
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 50 && run.state == "running"; i++ {
			now = now.Add(time.Second)
			w.advanceAssistTask(e, run)
		}
		if run.state != "done" || w.countItem(e, 2446) != 0 || w.countItem(e, 2449) != 1 {
			t.Errorf("all bones %+v inv %v", run.result(), residentScriptItemCounts(e))
		}
	})
}
