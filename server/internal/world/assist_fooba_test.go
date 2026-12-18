package world

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestFoobaAntidote(t *testing.T) {
	for _, role := range []string{"player", "resident", "player-cedar", "resident-cedar", "player-dragon", "resident-dragon"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			cedar := strings.HasSuffix(role, "-cedar")
			dragon := strings.HasSuffix(role, "-dragon")
			ai := strings.HasPrefix(role, "resident")
			if dragon && !ai {
				gemLibrary(t, w)
			}
			floor, x, y := 3200, 84, 53
			if cedar || dragon {
				floor, x, y = 3000, 113, 70
			}
			cl := &fakeClient{}
			c := newChar(t, db, "fooba", floor, x, y)
			id := int(c.ID)
			if !ai {
				w.Enter(c, cl)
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

					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
				}
				if dragon {
					equipGemTraveller(t, w, e)
					removeAntelopeFeather(e)
					// Start with the logging bracelet and both Fooba flights.
					w.addItem(e.inv, w.newItem(w.game.Items[2481]))
					w.addItem(e.inv, w.newItem(w.game.Items[13071]))
					e.setEventDone(18)
					e.setEventDone(19)
					w.rnd = rand.New(rand.NewPCG(1744, 1))
				} else {
					if ai {
						// A prepared expedition, not a level-one starter pet.
						for _, pet := range e.pets.Pets {
							if pet != nil {
								pet.Level, pet.Str, pet.Tgh, pet.Vital = 80, 15000, 12000, 10000
								pet.HP = w.petMaxHP(pet)
							}
						}
					}
					e.char.Level = 80
					e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
					e.char.HP, e.char.MP = w.maxHPMP(e)
				}
				w.Rules.EncounterRate = 1
				w.addItem(e.inv, w.newItem(w.game.Items[13071]))
				if cedar {
					w.rnd = rand.New(rand.NewPCG(1744, 1))
					if step, ok := w.nativeActivityStep(e, plan); !ok || step.Blocked == "" {
						t.Error("spent the return ticket")
					}
					if ai {
						r := e.aiActor.resident
						home := r.circuit
						circuit := *home
						circuit.villageFloor = 3000
						r.circuit = &circuit
						if _, ok := w.residentQuestTravelQuote(e, plan); ok || w.stepResidentQuestTravel(e, plan) {
							t.Error("offered a one-ticket departure")
						}
						r.circuit = home
						flight := &activities.Script{StartFeather: 3300}
						if _, _, objective := w.residentTransportOpportunity(e, flight, w.residentDecisionState(e)); objective == foobaPlan {
							t.Error("transport counted ticket twice")
						}
					}
					e.char.Gold = 68000
					for _, id := range []int{1, 6, 7, 8, 18, 19, 20, 21, 22} {
						e.setEventDone(id)
					}
					for _, id := range []int{2481, 2414, 2484, 2489, 2427, 1206, 13071} {
						w.addItem(e.inv, w.newItem(w.game.Items[id]))
					}
				}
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
				if floor == 3200 && changed.Blocked == "" {
					t.Error("unreviewed exchange")
				}

				if ai {
					r := w.rankResidentActions(e, w.residentDecisionState(e))
					if r[0].Quest != foobaPlan || !w.runResidentScoredAction(e, r[0]) {
						t.Errorf("not chosen %+v, reward=%v", r[0], w.residentQuestOpportunity(e, plan, changed, w.residentDecisionState(e)))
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
			runFoobaTrip(t, w, e, id, floor, task, &now)
			if (cedar || dragon) && !t.Failed() {
				var chosen *dragonReward
				var actor int64
				verify := func(w *World, e *entity) {
					t.Helper()
					if dragon {
						if e.char.ID != actor || w.hasItem(e, 2449) || w.hasItem(e, 2446) || w.hasItem(e, 13071) || countItem(e, 2447) != 1 || countItem(e, 1264) != 1 || countItem(e, 2481) != 1 {
							t.Error("changed Fooba settlement")
						}
						if chosen != nil {
							if e.floor != 20807 {
								t.Errorf("dragon finish %d", e.floor)
							}
							dragonSettlement(t, w, e, chosen, 50000)
						} else if e.floor != 3305 {
							t.Error("not at clinic")
						}
						return
					}
					if e.floor != 3305 || w.hasItem(e, 2449) || w.hasItem(e, 2446) || w.hasItem(e, 13071) || e.char.Gold != 68000 {
						t.Errorf("wrong father settlement floor=%d gold=%d", e.floor, e.char.Gold)
					}
					for _, id := range []int{1264, 2447, 2481, 2414, 2484, 2489, 2427, 1206} {
						if countItem(e, id) != 1 {
							t.Errorf("expected one %d", id)
						}
					}
				}
				w.Do(func() {
					now = now.Add(4 * time.Minute)
					actor = e.char.ID
					runFoobaFather(t, w, e, &now)
					verify(w, e)
					if dragon && !t.Failed() {
						now = now.Add(4 * time.Minute)
						chosen = clinicDragon(t, w, e)
						verify(w, e)
					}
					if ai {
						w.saveAIActor(e)
					}
				})
				if t.Failed() {
					return
				}
				if ai {
					flushSaves(w)
					next := New(w.game, db, w.log, 1)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Fatal(err)
					}
					p := next.aiActors.profiles[aiCompanionProfiles]
					verify(next, next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y))
				} else {
					<-w.Leave(id, cl)
					saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					w.Enter(saved, cl)
					exChar(w, id, func(e *entity) { verify(w, e) })
				}
			}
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
		if k := w.questKnowledgeFor(e, foobaPlan); k == nil || k.NeedFree != 6 || !strings.Contains(k.Next, "还需 6 根") {
			t.Errorf("login knowledge %+v", k)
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
	if k := next.questKnowledgeFor(e, playerQuestPrefix+foobaPlan); k == nil || k.NeedFree != 6 || !strings.Contains(k.Next, "还需 6 根") {
		t.Errorf("resident guide %+v", k)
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
		before := w.questKnowledgeFor(e, foobaPlan)
		if before == nil || before.NeedFree != 11 || !strings.Contains(before.Next, "还差 1 格") {
			t.Errorf("gap %+v", before)
		}
		def := w.game.Items[2447]
		slot := w.autoEquipSlot(e, def)
		e.inv[slot] = w.newItem(def)
		if k := w.questKnowledgeFor(e, foobaPlan); k == nil || k.NeedFree != 10 || k.Phase == "unconfirmed" {
			t.Errorf("equipped %+v", k)
		}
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
		for range 10 {
			w.addItem(e.inv, w.newItem(w.game.Items[2446]))
		}
		probe := &playerAssistTask{}
		probe.plan.ID = foobaPlan
		field, bag := *e, *e.inv
		field.inv = &bag
		field.floor, field.x, field.y = 200, 668, 652
		blocked := w.assistHelpPlan(&field, probe)
		w.addItem(field.inv, w.newItem(w.game.Items[2446]))
		changed := w.assistHelpPlan(&field, probe)
		if k := changed.QuestKnowledge; k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "11 根") || blocked.matches(changed) {
			t.Errorf("blocked hand-in %+v", k)
		}
		before := w.assistHelpPlan(e, probe)
		w.addItem(e.inv, w.newItem(w.game.Items[2446]))
		plan, _ := playerAssistPlan(playerQuestPrefix + foobaPlan)
		var entry proto.AssistScript
		w.describeAssistQuestStep(e, plan, &entry)
		if entry.Reason != "" || !strings.Contains(entry.Purpose, "11 根") {
			t.Errorf("catalog %s %s", entry.Purpose, entry.Reason)
		}
		after := w.assistHelpPlan(e, probe)
		if k := after.QuestKnowledge; k == nil || k.Phase != "submit" || !strings.Contains(k.Next, "11 根") || !strings.Contains(k.Next, "全部") || before.matches(after) {
			t.Errorf("changed hand-in %+v", k)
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

func TestFoobaFatherOneDose(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "fooba-dose", 3305, 15, 15)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	plan, ok := playerAssistPlan(playerQuestPrefix + foobaFatherPlan)
	if !ok {
		t.Fatal("missing father")
	}
	exChar(w, id, func(e *entity) {
		if _, ok := w.nativeActivityStep(e, plan); ok {
			t.Error("requested medicine without antidote")
		}
		if k := w.questKnowledgeFor(e, foobaFatherPlan); k == nil || !strings.Contains(k.Next, "制药") {
			t.Errorf("missing dose %+v", k)
		}
		for range 2 {
			w.addItem(e.inv, w.newItem(w.game.Items[2449]))
		}
		w.itemsChanged(e)
		checkSouthNext(t, w, e, southEight, southFather)
		n := w.residentActivityNPC(plan.Stage[0].Target)
		if n == nil || n.npc.Name != "小孩的父亲" {
			t.Error("wrong contact")
			return
		}
		original := n.npc.Arg
		n.npc.Arg = strings.Replace(original, "2449*1", "2449*2", 1)
		step, _ := w.nativeActivityStep(e, plan)
		n.npc.Arg = original
		if step.Blocked == "" {
			t.Error("unreviewed exchange")
		}
	})
	a := gapEntry(t, w, cl, id, playerQuestPrefix+foobaFatherPlan)
	if a.Reason != "" || !slices.Equal(a.MaterialIDs, []int{2449}) {
		t.Fatalf("catalog %v %s", a.MaterialIDs, a.Reason)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: a.ID, ConfirmItems: a.MaterialIDs})
	exChar(w, id, func(e *entity) {
		for range 10 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			w.advanceAssistTask(e, e.assistTask)
		}
		if w.countItem(e, 2449) != 1 || countItem(e, 1264) != 1 {
			t.Errorf("expected one dose left and one prize %v", residentScriptItemCounts(e))
		}
		if _, ok := w.nativeActivityStep(e, plan); ok {
			t.Error("repeated hand-in")
		}
		e.setEventDone(18)
		e.setEventDone(19)
		w.addItem(e.inv, w.newItem(w.game.Items[2481]))
		if a := w.southNext(e, southEight); !slices.Contains(a.choices, dragonRewards[0].id) || !strings.Contains(a.hint, "保留余药") {
			t.Error(a)
		}
		for _, id := range []string{foobaPlan, foobaFatherPlan} {
			if k := w.questKnowledgeFor(e, id); k == nil || k.Phase != "done" || !strings.Contains(k.Next, "无需重复送药") {
				t.Errorf("completed %+v", k)
			}
		}
	})
}

func runFoobaFather(t *testing.T, w *World, e *entity, now *time.Time) {
	t.Helper()
	ai := isResident(e)
	if ai {
		w.chooseResidentIntent(e)
		b := residentSelectedBid(e.aiActor.resident.intent)
		if b.Quest != foobaFatherPlan || !w.runResidentScoredAction(e, b) {
			t.Errorf("expected father got %s/%s", b.Goal, b.Quest)
			return
		}
	} else {
		cmd := proto.AssistTaskControl{ID: playerQuestPrefix + foobaFatherPlan}
		if run, _ := w.startAssistTask(e, cmd); run != nil || !w.hasItem(e, 2449) {
			t.Error("unconfirmed hand-in")
			return
		}
		cmd.ConfirmItems = []int{2449}
		if run, out := w.startAssistTask(e, cmd); run == nil {
			t.Error(out)
			return
		}
	}
	for range 100 {
		*now = now.Add(time.Second)
		if ai {
			if e.aiActor.resident.script == nil {
				break
			}
			w.stepResidentScript(e)
		} else {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			w.advanceAssistTask(e, e.assistTask)
		}
	}
}

// The resident can use its first ticket while accepting the bid. Record
// the starting floor before dispatch so this transition is also checked.
func runFoobaTrip(t *testing.T, w *World, e *entity, id, floor int, task *playerAssistTask, now *time.Time) {
	t.Helper()
	replayFoobaTrip(t, w, e, id, floor, task, now, w.Do)
}

func replayFoobaTrip(t *testing.T, w *World, e *entity, id, floor int, task *playerAssistTask, now *time.Time, do func(func())) {
	t.Helper()
	plan, ok := playerAssistPlan(playerQuestPrefix + foobaPlan)
	if !ok {
		t.Fatal("missing plan")
	}
	ai := task == nil
	cedar := floor == 3000
	floors := []int{floor}
	tickets, encounters := 0, 0
	for part := 0; part < 4; part++ {
		var prompt string
		do(func() {
			for i := 0; i < 9000; i++ {
				if len(floors) == 0 || floors[len(floors)-1] != e.floor {
					floors = append(floors, e.floor)
				}
				*now = now.Add(250 * time.Millisecond)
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
	do(func() {
		want := []int{3200, 200, 3300, 3305}
		if cedar {
			want = append([]int{3000, 3300, 200}, want...)
		}
		if !slices.Equal(floors, want) || encounters == 0 {
			t.Errorf("floors %v encounters %d", floors, encounters)
		}
		t.Log(floors, encounters)
		if _, ok := w.nativeActivityStep(e, plan); ok {
			t.Error("completed task offered again")
		}
		if !w.hasItem(e, 2447) || w.hasItem(e, 2446) || w.countItem(e, 2449) != 1 || (!ai && (task.state != "done" || tickets != 1+boolInt(cedar))) || ai && e.aiActor.resident.script != nil {
			step, _ := w.nativeActivityStep(e, plan)
			t.Errorf("floor %d %d,%d step %s blocked %s inv %v", e.floor, e.x, e.y, step.Task, step.Blocked, residentScriptItemCounts(e))
			if ai {
				t.Errorf("review %s", e.aiActor.resident.review)
			} else {
				t.Errorf("task %+v", task.result())
			}
		}
	})
}

func clinicDragon(t *testing.T, w *World, e *entity) *dragonReward {
	t.Helper()
	d := &dragonRewards[0]
	for i := range dragonRewards {
		a, trip := w.dragonEntry(e, &dragonRewards[i])
		if a.Reason != "" || trip == nil || !slices.Equal(a.MaterialIDs, dragonInputs) || trip.legs[0].route.Action != "walk" || trip.legs[0].route.To != 3300 {
			t.Errorf("clinic offer %s %s %v", a.ID, a.Reason, a.MaterialIDs)
			return nil
		}
	}
	if k := w.questKnowledgeFor(e, d.id); k == nil || k.Phase != "walk" || !strings.Contains(k.Next, "医院") {
		t.Errorf("clinic instructions %+v", k)
	}
	if isResident(e) {
		probe, bag := *e, *e.inv
		probe.inv = &bag
		for slot, it := range bag {
			if it != nil && it.ID == 1264 {
				bag[slot] = nil
			}
		}
		if _, score := w.residentDragon(&probe); score != 0 {
			t.Error("clinic visitor with no delivery reward")
		}
		bag = *e.inv
		// Only the control can catch a tiger. Leave the actual traveller unchanged.
		probe.char.Charm = 100
		pets := *e.pets
		pets.Ride = -1
		pet := *pets.Pets[pets.Battle]
		pet.Skills[0], pet.VariableAI = 626, 10000
		pets.Pets[pets.Battle] = &pet
		probe.pets = &pets
		w.addItem(&bag, w.newItem(w.game.Items[13066]))
		if _, ok := w.planMarlonDeparture(&probe); !ok {
			t.Errorf("missing Marlon control: %s loyalty=%d free=%d", w.marlonFlightGap(&probe), w.petLoyalty(&probe, &pet), probe.pets.freeCount())
		}
		if _, score := w.residentDragon(&probe); score != 0 {
			t.Error("interrupted Marlon")
		}
		// A valid landing alone is insufficient if the first door is blocked.
		door := marlonFirstDoor(false)
		blocked := w.blockingGround
		w.blockingGround = map[[3]int]int{{3400, door.x, door.y}: 1}
		_, score := w.residentDragon(&probe)
		w.blockingGround = blocked
		if score == 0 {
			t.Error("unreachable Marlon blocked dragon hunt")
		}

		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		d = dragonChoice(bid.Quest)
		if d == nil || !w.runResidentScoredAction(e, bid) {
			a, v := w.residentDragon(e)
			t.Errorf("clinic bid %s/%s offer %s %f meds %d hp %d ready %t items %v", bid.Goal, bid.Quest, a.Reason, v, w.gemDoses(e), e.char.HP, w.residentHuntReady(e, 3), residentScriptItemCounts(e))
			return nil
		}
	} else if !dragonStart(t, w, e, d) {
		return nil
	}
	runGemTest(t, w, e, 3300)
	if e.floor != 3300 {
		t.Errorf("clinic exit %d", e.floor)
		return nil
	}
	runGemTest(t, w, e, 0)
	return d
}
