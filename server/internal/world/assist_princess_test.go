package world

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPrincessJourney(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			ai := role == "resident"
			cl := &fakeClient{}
			char := newChar(t, db, "escort", 7200, 93, 34)
			if !ai {
				w.Enter(char, cl)
			}
			w.Do(func() {
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				e := w.players[int(char.ID)]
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7200, 93, 34)
					w.aiActors.nextTick = now.Add(10 * time.Hour)
				}
				e.char.Level = 91
				e.char.HP, e.char.MP = w.maxHPMP(e)
				for _, flag := range []int{4, 81, 112} {
					e.setEventDone(flag)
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
					if back == nil || back.eventDone(116) != done || !back.eventDone(124) {
						t.Error("lost quest progress")
						return
					}
					if done {
						if next.countItem(back, 20180) != 1 || exPetCheck(back, "PET>0-946", "", false) {
							t.Error("lost ring or pet returned")
						}
					} else if princessCandidate(back) == nil {
						t.Error("lost grant proof")
					}
				}
				run := func(name string) bool {
					t.Helper()
					plan := activityPlanByID(t, name)
					now = now.Add(time.Minute)
					var task *playerAssistTask
					if ai {
						bid := w.rankResidentActions(e, w.residentDecisionState(e))[0]
						if bid.Quest != name || !w.runResidentScoredAction(e, bid) {
							step, ok := w.residentActivityStep(e, plan)
							t.Errorf("wanted %s got %s %s %s step=%t %+v", name, bid.Goal, bid.Quest, bid.Reason, ok, step)
							return false
						}
					} else {
						if name == princessKidd {
							if bad, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + name, StartAnyway: true}); bad != nil {
								t.Error("lack of consent")
								return false
							}
						}
						var out assistTaskResult
						task, out = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + name, ConfirmPet: name == princessKidd})
						if task == nil {
							t.Error(name, out.Detail)
							return false
						}
					}
					battles := 0

					for range 40000 {
						now = now.Add(time.Second)
						e.stepTokens = 2
						if e.fight != nil {
							ft := e.fight
							room := ft.room
							for _, enemy := range room.b.F[battle.SideOffset:] {
								if enemy.Alive() {
									ft.cmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
									ft.petCmd = &battle.Command{Kind: battle.Guard}
									w.tryResolve(room)
									break
								}
							}
							if e.fight == nil {
								battles++
								e.closeBattleScreen()
							}
							continue
						}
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
					if name == princessTraining {
						_, trained := activityPracticePet(e, 1893)
						if trained == nil || battles == 0 {
							t.Errorf("no training battles %d", battles)
						}
						if trained != nil {
							t.Logf("battles=%d level=%d limit=%d hp=%d loyalty=%d", battles, trained.Level, petMaxLevel(trained), trained.HP, w.petLoyalty(e, trained))
						}
					}
					if !ai && name == princessKidd {
						win := e.window
						if win == nil || win.seq != seqExAccMain || !strings.Contains(win.text, "交出以下 1 只") || e.eventDone(116) {
							t.Errorf("no player preview %s", task.result().Detail)
							return false
						}
						w.npcWindowReply(e.id, win.npc, win.seq, BtnYes, "")
						if e.window == nil || e.window.seq != seqExAccThankNew {
							t.Error("missing final OK")
							return false
						}
						w.npcWindowReply(e.id, e.window.npc, e.window.seq, BtnOK, "")
						if e.assistTask != nil {
							t.Error("script still controlling player hand-in")
						}
					}
					if !w.nativeActivityComplete(e, plan) {
						step, ok := w.nativeActivityStep(e, plan)
						why := ""
						if ai {
							why = e.aiActor.goal
						} else {
							why = task.result().Detail
						}
						t.Errorf("%s stopped %d (%d,%d) %s step=%t %+v", name, e.floor, e.x, e.y, why, ok, step)
						return false
					}
					return true
				}
				if !run(princessEscort) {
					return
				}
				slot, p := activityPracticePet(e, 1893)
				if p == nil || p.Level != 1 || p.PrincessRecipient != e.char.ID || !e.eventNow(116) || ai && !w.residentPetSlotProtected(e, slot) {
					t.Error("missing recruit or provenance")
					return
				}
				// Pre-position the long transfers. Exercise normal battle XP and all local legs.
				// (599,568) is a three-tile pocket. Stay in encounter area 65
				// on the side connected to the Abu approach.
				w.placeOnFloor(e, 100, 598, 567, 0)
				if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area == nil || area.Index != 65 {
					t.Error("wrong starting encounter area")
					return
				}
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 500, 240, 350, 240
				e.char.Charm, e.char.Luck = 100, 5
				e.char.HP, e.char.MP = w.maxHPMP(e)
				bow := w.newItem(w.game.Items[24140])
				weapon := data.EquipSlot(w.itemDef(bow).Type)
				if err := w.canEquip(e, bow, weapon); err != nil {
					t.Error(err)
					return
				}
				e.inv[weapon] = bow
				e.assist.spirits = true
				e.assist.medicine, e.assist.healHP, e.assist.petHP = true, 90, 90
				for range 6 {
					w.addItem(e.inv, w.newItem(w.game.Items[12531]))
				}
				w.Rules.ShareExp = true
				w.Rules.DropRate = 0.000001
				w.Rules.EncounterRate = 1
				veteran := w.petAt(e, e.pets.Battle)
				if !run(princessTraining) {
					return
				}
				w.Rules.EncounterRate = 0
				if w.petAt(e, e.pets.Battle) != veteran {
					t.Error("did not restore battle pet after training")
				}
				w.placeOnFloor(e, 7400, 96, 51, 0)
				if princessCandidate(e) != p {
					t.Errorf("candidate unavailable battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
					return
				}
				if ai {
					checkReload(false)
				}
				before := e.pets.String()
				restored := parsePets(before)
				if restored.Pets[slot] == nil || restored.Pets[slot].PrincessRecipient != e.char.ID {
					t.Error("lost grant in pet archive")
				}
				traded := parsePets("")
				giveTradePets(traded, e.char.ID, []*Pet{p})
				if traded.Pets[0].PrincessRecipient != 0 {
					t.Error("trade retained hand-in authorization")
				}
				p.PrincessRecipient = 0
				if princessCandidate(e) != nil || w.nativeActivityComplete(e, activityPlanByID(t, princessTraining)) {
					t.Error("unknown grant accepted")
				}
				p.PrincessRecipient = e.char.ID
				p.FreeName = "留用"
				if princessCandidate(e) != nil {
					t.Error("renamed pet allowed")
				}
				p.FreeName = ""
				private := *p
				private.PrincessRecipient = 0
				spare := e.pets.free()
				e.pets.Pets[spare] = &private
				if princessCandidate(e) != nil {
					t.Error("ambiguous hand-in")
				}
				e.pets.Pets[spare] = nil
				if !run(princessKidd) {
					return
				}
				if e.pets.Pets[slot] != nil {
					t.Error("no hand-in")
					return
				}
				w.placeOnFloor(e, 7217, 15, 14, 0)
				e.setEventNow(175)
				e.setEventNow(176)
				if step, ok := w.nativeActivityStep(e, activityPlanByID(t, princessRing)); !ok || step.Blocked == "" {
					t.Error("redirect ignored")
				}
				e.clearEventNow(175)
				e.clearEventNow(176)
				w.placeOnFloor(e, 7215, 44, 18, 0)
				if !run(princessRing) {
					return
				}
				if ai {
					checkReload(true)
				}
				if w.countItem(e, 20180) != 1 || e.floor != 60215 {
					t.Error("no ring")
				}
			})
		})
	}
}
