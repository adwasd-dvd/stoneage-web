package world

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// South Island collections 35 and 38 disagree on dropping the charm.
// Keep it through the actual flight, pet exchange and reply on one character.
func TestHaroGoaya(t *testing.T) {
	for _, kind := range []string{"player", "resident"} {
		t.Run(kind, func(t *testing.T) {
			ai := kind == "resident"
			if ai && os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
				t.Skip("set STONEAGE_SCRIPT_TEST_DATA")
			}
			w, db, g := setup(t)
			c := newChar(t, db, "south", 3100, 81, 70)
			id := int(c.ID)
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			freePets := 0
			check := func(w *World, e *entity) {
				t.Helper()
				if e.pets.freeCount() != freePets-1 || !e.eventDone(1) || !e.eventDone(6) || w.countItem(e, 2427) != 1 || w.hasItem(e, 13064) || w.hasItem(e, 13069) || w.hasItem(e, 2401) {
					t.Errorf("wrong settlement floor=%d charm=%d gold=%d", e.floor, w.countItem(e, 2427), e.char.Gold)
				}
				checkMailReward(t, w, e)
				janEndCheck(t, w, e, 48000)
			}
			w.Do(func() {
				e := w.players[id]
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3100, 81, 70)
					e.aiActor.resident.disposition.Style = "养宠"
				}
				freePets = e.pets.freeCount()
				w.Rules.EncounterRate = 0
				e.char.Level, e.char.Gold = 95, 50000
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				for _, ticket := range []int{13069, 13064, 13066} {
					w.addItem(e.inv, w.newItem(g.Items[ticket]))
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				tick := func() { now = now.Add(3 * time.Second); e.stepTokens = 2 }
				run := func(command proto.AssistTaskControl) bool {
					t.Helper()
					if ai {
						w.chooseResidentIntent(e)
						bid := residentSelectedBid(e.aiActor.resident.intent)
						if bid.Quest != command.ID || !w.runResidentScoredAction(e, bid) {
							t.Errorf("wanted %s got %s/%s", command.ID, bid.Goal, bid.Quest)
							return false
						}
					} else if task, out := w.startAssistTask(e, command); task == nil {
						t.Errorf("start %s: %+v", command.ID, out)
						return false
					}
					task := e.assistTask
					for range 3200 {
						if task == nil || task.state != "running" {
							break
						}
						tick()
						w.advanceAssistTask(e, task)
						if ai {
							w.stepResidentSharedAssist(e)
						}
					}
					if task == nil || task.state != "done" {
						t.Errorf("failed %s at %d (%d,%d)", command.ID, e.floor, e.x, e.y)
						return false
					}
					return true
				}
				if !run(proto.AssistTaskControl{ID: haroID, ConfirmItems: []int{2401, 13069}, ConfirmTicket: true}) {
					return
				}
				if e.floor != 3110 || !e.eventDone(1) || w.countItem(e, 2427) != 1 {
					t.Error("missing handoff at the herb recipient")
					return
				}
				now = now.Add(4 * time.Minute)
				if !ai {
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:goaya", ConfirmTicket: true}); task != nil || !w.hasItem(e, 13064) {
						t.Error("started without shell consent")
						return
					}
				}
				if ai {
					w.chooseResidentIntent(e)
					b := residentSelectedBid(e.aiActor.resident.intent)
					if b.Quest != "goaya" || !w.runResidentScoredAction(e, b) {
						t.Error("no goaya selection")
						return
					}
					for range 3200 {
						tick()
						if e.aiActor.resident.script != nil {
							w.stepResidentScript(e)
						} else if e.eventDone(6) {
							break
						} else {
							w.runResidentScoredAction(e, b)
						}
					}
				} else if !run(proto.AssistTaskControl{ID: "quest:goaya", ConfirmItems: []int{2414}, ConfirmTicket: true}) {
					return
				}
				if !e.eventDone(6) || w.countItem(e, 2414) != 1 || w.countItem(e, 2427) != 1 {
					t.Errorf("pet stage at %d (%d,%d) shells=%d charm=%d", e.floor, e.x, e.y, w.countItem(e, 2414), w.countItem(e, 2427))
					return
				}
				now = now.Add(4 * time.Minute)
				if !run(proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}}) {
					return
				}
				now = now.Add(4 * time.Minute)
				a, phase := w.janEntry(e)
				if phase != janFlower || a.Reason != "" || a.GoldBudget != janFare || countIntValue(a.MaterialIDs, 13066) != 2 || e.char.Gold != 50000 {
					t.Errorf("jan departure at %d: %s, items %v cost %d", e.floor, a.Reason, a.MaterialIDs, a.GoldBudget)
					return
				}
				if ai {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != janID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("expected jan, got %s/%s", bid.Goal, bid.Quest)
						return
					}
				} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: janFare}); task == nil {
					t.Errorf("start jan %+v", out)
					return
				}
				janAdvance(t, w, e, 0, 0)
				check(w, e)
				if ai {
					w.saveAIActor(e)
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("route failed")
			}
			if !ai {
				<-w.Leave(id, cl)
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, &fakeClient{})
				exChar(w, id, func(e *entity) { check(w, e) })
				return
			}
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			next := New(g, db, slog.Default(), 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			p := next.aiActors.profiles[aiCompanionProfiles]
			check(next, next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y))
		})
	}
}
