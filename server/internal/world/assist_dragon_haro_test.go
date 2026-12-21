package world

import (
	"os"
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func TestDragonHaro(t *testing.T) {
	for _, role := range []string{"player", "group", "resident", "resident-reload"} {
		t.Run(role, func(t *testing.T) {
			w, db, g := setup(t)
			ai, group := strings.HasPrefix(role, "resident"), role == "group"
			if os.Getenv("STONEAGE_SHARED_TEST_LIBRARY") == "" {
				t.Skip("needs scripts")
			}
			c := newChar(t, db, "dragon-haro", 3300, 69, 51)
			id, cl := int(c.ID), &fakeClient{}
			if !ai {
				gemLibrary(t, w)
				w.Enter(c, cl)
			}
			var actor int64
			var reward *dragonReward
			cost, ticket := 2000, 13069
			if group {
				cost, ticket = 0, 13049
			}
			verify := func(w *World, e *entity) {
				if e.char.ID != actor || !e.eventDone(1) || e.eventNow(1) || countItem(e, 2427) != 1 || w.hasItem(e, 2401) || w.hasItem(e, 13069) || w.hasItem(e, 13049) || w.hasItem(e, dragonJajaFeather) {
					t.Error("herb settlement")
				}
				dragonSettlement(t, w, e, reward, 50000-cost)
			}
			w.Do(func() {
				w := w // The reload case continues in a new, isolated world.
				e := w.players[id]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")); err != nil {
						t.Error(err)
						return
					}
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3300, 69, 51)
				}
				actor = e.char.ID
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				w.addItem(e.inv, w.newItem(g.Items[dragonJajaFeather]))
				if group {
					w.addItem(e.inv, w.newItem(g.Items[ticket]))
				}
				w.Rules.EncounterRate = 1
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func(original *World) { original.now = clock }(w)
				syncClock := func() {
					// The long hunting helper temporarily advances its own clock.
					for _, at := range []time.Time{e.lastStep, e.battleScreenUntil} {
						if now.Before(at) {
							now = at
						}
					}
				}
				start := func(cmd proto.AssistTaskControl) bool {
					syncClock()
					now = now.Add(time.Second)
					if ai {
						w.chooseResidentIntent(e)
						b := residentSelectedBid(e.aiActor.resident.intent)
						if cmd.ID == "" {
							reward = dragonChoice(b.Quest)
							cmd.ID = b.Quest
						}
						if reward == nil || b.Quest != cmd.ID || !w.runResidentScoredAction(e, b) {
							t.Errorf("expected %s got %s/%s %s floor %d hp %d", cmd.ID, b.Goal, b.Quest, b.Reason, e.floor, e.char.HP)
							return false
						}
					} else if task, res := w.startAssistTask(e, cmd); task == nil {
						t.Error(res)
						return false
					}
					return true
				}
				if ai {
					if !start(proto.AssistTaskControl{}) {
						return
					}
				} else {
					reward = &dragonRewards[0]
					if !dragonStart(t, w, e, reward) {
						return
					}
				}
				runGemTest(t, w, e, 0)
				if t.Failed() {
					return
				}
				dragonEnd(t, w, e, reward)
				if !start(proto.AssistTaskControl{ID: dragonReturnID, ConfirmItems: []int{dragonJajaFeather}}) {
					return
				}
				now = now.Add(time.Second)
				w.advanceAssistTask(e, e.assistTask)
				if ai {
					w.stepResidentSharedAssist(e)
				}
				if t.Failed() || e.floor != 3000 || e.x != 94 || e.y != 97 || w.hasItem(e, dragonJajaFeather) {
					t.Error("landing")
					return
				}
				if role == "resident-reload" {
					deadline := now.Add(residentFollowUpWindow)
					if !w.Flush(8 * time.Second) {
						t.Error("landing flush")
						return
					}
					now = now.Add(time.Second)
					w = New(g, db, w.log, 1)
					defer close(w.saves)
					defer w.Flush(8 * time.Second)
					w.now = func() time.Time { return now }
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")); err != nil {
						t.Error(err)
						return
					}
					w.Rules.EncounterRate = 1
					p := w.aiActors.profiles[aiCompanionProfiles]
					e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
					if e.floor != 3000 || e.x != 94 || e.y != 97 || w.hasItem(e, dragonJajaFeather) || e.char.Gold != 50000 || !w.hasItem(e, reward.item) {
						t.Error("incorrect landing after reload")
						return
					}
					if !p.resident.followUpUntil.Equal(deadline) || p.resident.lastScript != dragonReturnID {
						t.Error("dragon return deadline changed")
						return
					}
					probe := *e
					probe.x++
					if _, score := w.residentHaro(&probe); score != 0 || w.southFollowUp(&probe, nil) != nil {
						t.Error("unrelated village walk")
					}
				}
				if k := w.questKnowledgeFor(e, haroID); k == nil || k.Phase != "walk" || !strings.Contains(k.Next, "73,57") || strings.Contains(k.Next, "2000") == group {
					t.Errorf("landing instructions %+v", k)
				}
				probe := *e
				probe.clearEvent(17)
				if phase, _ := w.haroProgress(&probe); phase != 0 {
					t.Error("missing dragon completion")
				}
				probe = *e
				probe.setEventNow(87)
				if phase, _ := w.haroProgress(&probe); phase != 0 {
					t.Error("salt conflict")
				}
				probe = *e
				bag := *e.inv
				probe.inv = &bag
				for slot, it := range bag {
					if it != nil && it.ID == reward.item {
						bag[slot] = nil
					}
				}
				if phase, _ := w.haroProgress(&probe); phase != 0 {
					t.Error("missing dragon reward")
				}
				a, _ := w.haroEntry(e)
				if a.Reason != "" || a.GoldBudget != cost || !sameIntSet(a.MaterialIDs, []int{2401, ticket}) {
					t.Errorf("entry %+v", a)
					return
				}
				cmd := proto.AssistTaskControl{ID: haroID, ConfirmItems: a.MaterialIDs, ConfirmTicket: !group, ConfirmGold: !group, GoldLimit: cost}
				if !ai && !group {
					low := cmd
					low.GoldLimit--
					if task, _ := w.startAssistTask(e, low); task != nil {
						t.Error("short budget")
						return
					}
				}
				if ai {
					// No simulated wait or manual choice after landing.
					probe, actor, resident := *e, *e.aiActor, *e.aiActor.resident
					probe.aiActor, actor.resident = &actor, &resident
					resident.followUpUntil = time.Time{}
					if _, v := w.residentHaro(&probe); v != 0 {
						t.Error("unrelated flight")
					}
					for range 10 {
						now = now.Add(800 * time.Millisecond)
						e.stepTokens = 2
						w.maintainAIActorMount(e)
						w.improveResidentBattlePet(e)
						w.stepAIResident(e)
						if e.assistTask != nil {
							break
						}
					}
					if e.assistTask == nil || e.assistTask.start.ID != haroID || residentSelectedBid(e.aiActor.resident.intent).Quest != haroID {
						t.Errorf("after landing %d %d,%d goal=%s choice=%s", e.floor, e.x, e.y, e.aiActor.goal, residentSelectedBid(e.aiActor.resident.intent).Quest)
						return
					}
				} else if !start(cmd) {
					return
				}
				runGemTest(t, w, e, 200)
				if t.Failed() {
					return
				}
				if k := w.assistQuestKnowledge(e, e.assistTask); k == nil || k.Phase != "walk" || !strings.Contains(k.Next, "480,94") {
					t.Errorf("field instructions %+v", k)
				}
				if e.eventNow(1) || e.char.Gold != 50000 || w.hasItem(e, 13069) {
					t.Error("early purchase")
					return
				}
				if !ai {
					syncClock()
					for range 1000 {
						if e.assistTask == nil || e.y < 270 {
							break
						}
						now = now.Add(11 * time.Second)
						e.stepTokens = StepBurst
						w.tickPlayerAssistTasks()
						if e.fight != nil {
							rexBattle(w, e)
						}
					}
					if e.floor != 200 || e.y >= 270 || e.assistTask == nil {
						t.Errorf("mid-route %d %d,%d", e.floor, e.x, e.y)
						if e.assistTask != nil {
							t.Log(e.assistTask.result())
						}
					}
					return
				}
				runGemTest(t, w, e, 3100)
				if t.Failed() {
					return
				}
				runGemTest(t, w, e, 0)
				if t.Failed() {
					return
				}
				verify(w, e)
				w.saveAIActor(e)
				if !w.Flush(8 * time.Second) {
					t.Error("flush")
					return
				}
				next := New(g, db, w.log, 1)
				defer close(next.saves)
				defer next.Flush(8 * time.Second)
				if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				p := next.aiActors.profiles[aiCompanionProfiles]
				verify(next, next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y))
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
			if ai || t.Failed() {
				return
			}
			for i := range 2 {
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
				if i == 1 {
					exChar(w, id, func(e *entity) { verify(w, e) })
					return
				}
				cp := waitAssistCheckpointOffer(t, w, cl)
				if cp == nil || cp.ID != haroID || saved.Floor != 200 || saved.Gold != 50000 {
					t.Fatalf("checkpoint %+v floor %d", cp, saved.Floor)
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
				exChar(w, id, func(e *entity) {
					if e.assistTask == nil || e.assistTask.resumed == nil || e.assistTask.goldRemaining != cost {
						t.Error("resume")
						return
					}
					runGemTest(t, w, e, 3100)
					if t.Failed() {
						return
					}
					runGemTest(t, w, e, 0)
					if !t.Failed() {
						verify(w, e)
					}
				})
				if t.Failed() {
					return
				}
			}
		})
	}
}
