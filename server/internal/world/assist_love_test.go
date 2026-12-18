package world

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestLoveJourney(t *testing.T) {
	for _, role := range []string{"player-power", "player-heart", "resident-power", "resident-heart"} {
		name := lovePower
		if strings.HasSuffix(role, "heart") {
			name = loveHeart
		}
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			ai := strings.HasPrefix(role, "resident")
			c := newChar(t, db, "love", 7200, 56, 51)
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7200, 56, 51)
					w.aiActors.nextTick = now.Add(10 * time.Hour)
				}
				plan := activityPlanByID(t, name)
				e.char.Level = 100
				e.setEventDone(81)
				if ai {
					e.char.Str, e.char.Dex = 150, 50
					if name == loveHeart {
						e.char.Str, e.char.Dex = 50, 150
					}
				}
				e.char.HP, e.char.MP = w.maxHPMP(e)
				for _, id := range plan.Reward.SpendItems {
					w.addItem(e.inv, w.newItem(w.game.Items[id]))
				}
				if !ai {
					for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
						if e.inv[slot] == nil {
							e.inv[slot] = &Item{ID: 1}
						}
					}
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + name, ConfirmItems: plan.Reward.SpendItems, StartAnyway: true}); task != nil || e.eventNow(92) {
						t.Error("full bag accepted")
						return
					}
					for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
						if e.inv[slot] != nil && e.inv[slot].ID == 1 {
							e.inv[slot] = nil
						}
					}
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + name, StartAnyway: true}); task != nil {
						t.Error("missing confirmation")
						return
					}
				}
				if k := w.questKnowledgeFor(e, name); k == nil || !strings.Contains(k.Next, "喀尔斯") {
					t.Errorf("initial guide %+v", k)
				}
				var task *playerAssistTask
				if ai {
					bid := w.rankResidentActions(e, w.residentDecisionState(e))[0]
					if bid.Quest != name || !w.runResidentScoredAction(e, bid) {
						t.Errorf("bid %s %s %s", bid.Goal, bid.Quest, bid.Reason)
						return
					}
				} else {
					var out assistTaskResult
					task, out = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + name, ConfirmItems: plan.Reward.SpendItems})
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
					if back == nil || back.floor != e.floor || back.eventDone(plan.Event) != done || len(next.playerAssistSpendItems(back, plan)) != 0 {
						t.Error("resident reload lost progress")
						return
					}
					if done {
						if next.countItem(back, plan.Reward.Item) != 1 {
							t.Error("lost reward")
						}
					} else {
						if next.countItem(back, 20136) != 1 {
							t.Error("lost necklace")
						}
						step, ok := next.residentActivityStep(back, plan)
						if !ok || step.Blocked != "" {
							t.Errorf("cannot resume %s", step.Blocked)
						}
					}
				}
				checked := false
				last := 0
				for i := 0; i < 3000; i++ {
					if ai && !checked && w.hasItem(e, 20136) {
						checked = true
						checkReload(false)
					}
					if e.floor != last {
						last = e.floor
						t.Logf("step %d floor %d at %d,%d active=%v", i, e.floor, e.x, e.y, e.eventNow(92))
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

				for _, id := range plan.Reward.SpendItems {
					if w.countItem(e, id) != 0 {
						t.Errorf("remaining %d", id)
					}
				}
				if ai && e.eventDone(plan.Event) {
					if !checked {
						t.Error("no necklace checkpoint")
					}
					checkReload(true)
				}
				if !e.eventDone(plan.Event) || w.countItem(e, plan.Reward.Item) != 1 {
					step, ok := w.nativeActivityStep(e, plan)
					t.Logf("next %t %+v", ok, step)
					why := ""
					if ai {
						why = e.aiActor.goal
					} else {
						why = task.result().Detail
					}
					t.Errorf("stop at %d %d,%d now=%t done=%t %s", e.floor, e.x, e.y, e.eventNow(92), e.eventDone(92), why)
				}
			})
		})
	}
}

func TestLoveHandInGuards(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "lovelock", 7200, 56, 51)
	w.Enter(c, &fakeClient{})
	power, heart := activityPlanByID(t, lovePower), activityPlanByID(t, loveHeart)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 100
		e.setEventDone(81)
		e.setEventDone(92)
		e.setEventNow(94)
		e.setEventNow(95)
		rejected := func(id string) {
			t.Helper()
			if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + id, ConfirmItems: heart.Reward.SpendItems, StartAnyway: true}); task != nil {
				t.Error("unsafe hand-in accepted", id)
			}
		}
		rejected(loveHeart)
		for _, id := range heart.Reward.SpendItems {
			w.addItem(e.inv, w.newItem(w.game.Items[id]))
		}
		w.addItem(e.inv, w.newItem(w.game.Items[20135]))
		if w.loveGap(e, heart) != "" || w.loveGap(e, power) == "" {
			t.Error("branch changed")
		}
		rejected(lovePower)
		w.addItem(e.inv, w.newItem(w.game.Items[20136]))
		if w.loveGap(e, heart) == "" || len(w.playerAssistSpendItems(e, heart)) != 4 {
			t.Error("foreign necklace suppressed confirmation")
		}
		e.clearEventNow(95)
		e.setEventDone(95)
		wp, ok := w.game.WarpAt(7200, 60, 85)
		if !ok {
			t.Error("missing entrance")
			return
		}
		if _, ok := w.loveExit(e, wp, 7207); ok {
			t.Error("entered wrong version of Matt's house")
		}
		if _, ok := w.loveExit(e, wp, 7213); !ok {
			t.Error("missing letter room")
		}
		wp.Free = strings.ReplaceAll(wp.Free, "7213,0,5", "7213,1,5")
		if _, ok := w.loveExit(e, wp, 7213); ok {
			t.Error("changed landing allowed")
		}
		w.addItem(e.inv, w.newItem(w.game.Items[20136]))
		if w.countItem(e, 20136) != 2 || w.loveGap(e, heart) == "" {
			t.Error("duplicate necklace not protected")
		}
	})
}
