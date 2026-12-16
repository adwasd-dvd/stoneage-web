package world

import (
	"os"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestJiajiaMouse(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "mouse", 3000, 91, 98)
			if role == "player" {
				w.Enter(c, &fakeClient{})
			}
			w.Do(func() {
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				ai := role == "resident"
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3000, 91, 98)
				}
				w.Rules.EncounterRate = 1
				e.char.Level = 95
				e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				plan, ok := playerAssistPlan(playerQuestPrefix + mousePlan)
				if !ok {
					t.Error("mouse plan missing")
					return
				}
				if s, ok := w.nativeActivityStep(e, plan); !ok || s.Lack == nil || s.Lack.ID != 2414 {
					t.Errorf("shell: %+v", s)
					return
				}
				w.addItem(e.inv, w.newItem(w.game.Items[2414]))
				w.itemsChanged(e)
				s, ok := w.nativeActivityStep(e, plan)
				if !ok || s.Blocked != "" {
					t.Errorf("unexpected start %+v", s)
					return
				}
				n := w.residentActivityNPC(s.Target)
				if n == nil {
					t.Error("missing farmer")
					return
				}
				arg := n.npc.Arg
				n.npc.Arg += "|DelItem:2414"
				changed, _ := w.nativeActivityStep(e, plan)
				n.npc.Arg = arg
				if changed.Blocked == "" {
					t.Error("accepted changed NPC")
				}
				var task *playerAssistTask
				if ai {
					if !w.tryResidentActivityScript(e, &residentMouseScript, mousePlan, true) {
						t.Error("resident did not start")
						return
					}
				} else {
					cmd := proto.AssistTaskControl{ID: playerQuestPrefix + mousePlan}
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
				battles := 0
				for i := 0; i < 1800; i++ {
					now = now.Add(250 * time.Millisecond)
					e.stepTokens = 2
					if ft := e.fight; ft != nil {
						if e.floor != 3006 || !w.hasItem(e, 1697) || ai && w.residentEscapesWildEncounter(e, ft) {
							t.Errorf("wrong battle at %d", e.floor)
							return
						}
						battles++
						ft.b.F[ft.slot].FixAtk = 10000
						for _, f := range ft.b.F {
							if f != nil && !f.Player && f.HP > 0 {
								ft.cmd = &battle.Command{Kind: battle.Attack, Target: f.Slot}
								break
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
							break
						}
						w.advanceAssistTask(e, task)
					}
				}
				if ai && e.aiActor.resident.script != nil || !ai && task.state != "done" || !e.eventDone(140) || w.countItem(e, 1699)+w.countItem(e, 1700)+w.countItem(e, 1701) != 1 || !w.hasItem(e, 2414) || battles == 0 {
					step, _ := w.nativeActivityStep(e, plan)
					t.Errorf("at %d (%d,%d), stage %s blocked %s battles=%d inventory=%v", e.floor, e.x, e.y, step.Task, step.Blocked, battles, residentScriptItemCounts(e))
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
