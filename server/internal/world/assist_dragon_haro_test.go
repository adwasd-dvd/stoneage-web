package world

import (
	"os"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestDragonHaro(t *testing.T) {
	for _, role := range []string{"player", "group", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db, g := setup(t)
			ai, group := role == "resident", role == "group"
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
				defer func() { w.now = clock }()
				start := func(cmd proto.AssistTaskControl) bool {
					now = now.Add(4 * time.Minute)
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
				runGemTest(t, w, e, 0)
				if t.Failed() || e.floor != 3000 || e.x != 94 || e.y != 97 || w.hasItem(e, dragonJajaFeather) {
					t.Error("landing")
					return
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
				if !start(cmd) {
					return
				}
				runGemTest(t, w, e, 200)
				if t.Failed() {
					return
				}
				if e.eventNow(1) || e.char.Gold != 50000 || w.hasItem(e, 13069) {
					t.Error("early purchase")
					return
				}
				if !ai {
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
