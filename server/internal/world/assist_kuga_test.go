package world

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestKugaJourney(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			ai := role == "resident"
			c := newChar(t, db, "kuga", 7112, 14, 6)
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
				plan := activityPlanByID(t, kugaPlan)
				e.char.Level = 101
				e.char.HP, e.char.MP = w.maxHPMP(e)
				for _, id := range []int{4, 81, 72, 86} {
					e.setEventDone(id)
				}
				for _, id := range plan.Reward.SpendItems {
					w.addItem(e.inv, w.newItem(w.game.Items[id]))
				}
				if _, ok := w.nativeActivityStep(e, plan); ok {
					t.Error("missing event 84")
				}
				e.setEventDone(84)
				e.char.Level = 100
				if _, ok := w.nativeActivityStep(e, plan); ok {
					t.Error("level 100")
				}
				e.char.Level = 101
				if !ai {
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + kugaPlan, StartAnyway: true}); task != nil {
						t.Error("missing confirmation")
						return
					}
				}
				if k := w.questKnowledgeFor(e, kugaPlan); k == nil || !strings.Contains(k.Next, "古瓜") {
					t.Errorf("initial guidance %+v", k)
					return
				}
				var task *playerAssistTask
				if ai {
					bid := w.rankResidentActions(e, w.residentDecisionState(e))[0]
					if bid.Quest != kugaPlan || !w.runResidentScoredAction(e, bid) {
						t.Errorf("bid %s %s %s", bid.Goal, bid.Quest, bid.Reason)
						return
					}
				} else {
					var out assistTaskResult
					task, out = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + kugaPlan, ConfirmItems: plan.Reward.SpendItems})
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
					if back == nil || back.floor != e.floor || !back.eventDone(98) || back.eventDone(103) != e.eventDone(103) || back.eventNow(99) != done || kugaCount(back) != kugaCount(e) || len(next.playerAssistSpendItems(back, plan)) != 0 {
						t.Error("reload lost progress")
						return
					}
					step, ok := next.residentActivityStep(back, plan)
					if done && ok || !done && (!ok || step.Blocked != "" || step.DialogueEvent != 103 && step.DialogueEvent != 99) {
						t.Errorf("reload done=%t step=%+v", done, step)
					}
				}
				last := 0
				for i := 0; i < 3000; i++ {
					if e.floor != last {
						last = e.floor
						if ai && (last == 7129 && e.eventDone(98) || last == 708) {
							checkReload(false)
						}
						t.Logf("step %d floor %d at %d,%d active=%v", i, e.floor, e.x, e.y, e.eventNow(99))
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
				if ai && e.eventNow(99) {
					checkReload(true)
				}
				if k := w.questKnowledgeFor(e, kugaPlan); k == nil || k.Phase != "done" || !strings.Contains(k.Next, "伊吉欧") {
					t.Errorf("final guidance %+v", k)
				}
				for _, id := range plan.Reward.SpendItems {
					if w.countItem(e, id) != 0 {
						t.Errorf("remaining %d", id)
					}
				}
				if !kugaAccepted(e) || e.floor != 7000 {
					why := ""
					if ai {
						why = e.aiActor.goal
					} else {
						why = task.result().Detail
					}
					t.Errorf("stop at %d %d,%d now=%t done=%t %s", e.floor, e.x, e.y, e.eventNow(99), e.eventDone(98), why)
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
					if e == nil || !kugaAccepted(e) || e.assistTask != nil {
						t.Error("player lost progress or pet on relog")
						return
					}
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + kugaPlan, StartAnyway: true}); task != nil {
						t.Error("replayed completed commission")
					}
				})
			}
		})
	}
}

func kugaCount(e *entity) int {
	n := 0
	for _, p := range e.pets.Pets {
		if p != nil && p.TempNo == 913 && !p.EventPet && p.Level == 1 {
			n++
		}
	}
	return n
}
func kugaAccepted(e *entity) bool {
	return e.eventDone(98) && e.eventDone(103) && e.eventNow(99) && !e.eventDone(99) && !e.eventNow(100) && kugaCount(e) == 1
}

func TestKugaHandInGuards(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "guards", 7130, 12, 6)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 101
		e.setEventDone(81)
		e.setEventNow(98)
		p := activityPlanByID(t, kugaPlan)
		blocked := func(label string) {
			t.Helper()
			if s, ok := w.nativeActivityStep(e, p); ok && s.Blocked == "" {
				t.Errorf("%s not protected", label)
			}
		}
		blocked("missing ingredients")
		for _, id := range p.Reward.SpendItems {
			w.addItem(e.inv, w.newItem(w.game.Items[id]))
		}
		for _, it := range e.inv {
			if it != nil && it.ID == 12201 {
				it.Pile = 2
				blocked("stack")
				it.Pile = 1
			}
		}
		old := e.inv[0]
		e.inv[0] = &Item{ID: 12144}
		blocked("equipment")
		e.inv[0] = old
		pets := e.pets.Pets
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{TempNo: 914, EventPet: true, Level: 1}
		}
		blocked("full roster")
		e.pets.Pets = pets
		if s, ok := w.nativeActivityStep(e, p); !ok || s.Blocked != "" || s.DialogueEvent != 98 || s.DialogueType != "exchange" {
			t.Errorf("resume at hand-in %+v", s)
		}
		wp, ok := w.game.WarpAt(7129, 32, 29)
		if !ok {
			t.Error("missing gate")
			return
		}
		changed := wp
		changed.Free = strings.ReplaceAll(wp.Free, "7130,10,3", "7131,10,3")
		if _, ok := w.kugaExit(e, changed); ok {
			t.Error("changed gate accepted")
		}
		e.clearEventNow(98)
		e.setEventDone(98)
		if _, ok := w.kugaExit(e, wp); ok {
			t.Error("wrong dining room")
		}
		if len(w.playerAssistSpendItems(e, p)) != 0 {
			t.Error("duplicate confirmation")
		}
		e.setEventDone(103)
		e.pets.Pets[0] = &Pet{TempNo: 913, EventPet: true, Level: 1}
		blocked("event pet")
		e.pets.Pets[0].EventPet = false
		e.setEventNow(100)
		blocked("later events")
	})
}
