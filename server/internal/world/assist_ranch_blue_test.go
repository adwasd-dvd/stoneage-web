package world

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestRanchBlueTrip(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "blue", 201, 11, 23)
			ai := role == "resident"
			if !ai {
				w.Enter(c, &fakeClient{})
			}
			var mercy *data.Skill
			for _, s := range w.game.Battle.Skills {
				if s.Func == "PETSKILL_ShowMercy" && s.Field != 2 && (mercy == nil || s.ID < mercy.ID) {
					mercy = s
				}
			}
			if mercy == nil {
				t.Fatal("mercy")
			}
			enemy := petEnemy(t, w.game, 1)
			w.Do(func() {
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 201, 11, 23)
				}
				w.Rules.EncounterRate = 1
				e.char.Level, e.char.Charm = 120, 100
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 250
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := petFromFighter(enemyFighter(w, enemy, 100, 15), e.char.ID)
				e.pets.Battle = w.addPet(e, pet)
				pet.Skills[0], pet.VariableAI = mercy.ID, 10000
				w.petsChanged(e)
				if ai {
					ranked := w.rankResidentActions(e, w.residentDecisionState(e))
					if len(ranked) == 0 || ranked[0].Quest != ranchID || !w.runResidentScoredAction(e, ranked[0]) {
						t.Errorf("not chosen %v ready=%t", ranked[:min(2, len(ranked))], w.residentRanchReady(e))
						return
					}
				} else {
					ctrl := proto.AssistTaskControl{ID: ranchID}
					if task, _ := w.startAssistTask(e, ctrl); task != nil {
						t.Error("no consent")
						return
					}
					ctrl.ConfirmItems = []int{2589}
					if task, res := w.startAssistTask(e, ctrl); task == nil {
						t.Errorf("start %+v", res)
						return
					}
				}
				task := e.assistTask
				var floors []int
				confirmed, turns := 0, 0
				gold := -1
				for i := 0; i < 5500 && task.state == "running"; i++ {
					now = now.Add(500 * time.Millisecond)
					e.stepTokens = 2
					if len(floors) == 0 || floors[len(floors)-1] != e.floor {
						floors = append(floors, e.floor)
					}
					if ft := e.fight; ft != nil {
						turns++
						if ai {
							w.aiBattleCommands(e)
							if w.ranchEnemy(e) >= 0 && ft.petCmd != nil && ft.petCmd.Kind == battle.Attack && (ft.petCmd.Skill == nil || ft.petCmd.Skill.Func != "PETSKILL_ShowMercy") {
								t.Error("pet attack could retarget the ranch catch")
								return
							}
						} else {
							ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
							ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
							if name, temp := task.assistCaptureTarget(ft); temp == 558 {
								for _, f := range ft.b.F {
									if !ranchTarget(f) || f.Name != name {
										continue
									}
									if f.HP > 1 {
										ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
										ft.petCmd = &battle.Command{Kind: battle.Attack, Target: f.Slot, Skill: mercy}
									} else {
										ft.cmd = &battle.Command{Kind: battle.Capture, Target: f.Slot}
									}
									break
								}
							}
						}
						w.resolveTurn(ft.room)
						continue
					}
					if win := e.window; win != nil && !ai {
						button := BtnOK
						if win.buttons&BtnYes != 0 {
							if win.exchange == nil || win.exchange.ranch != task.ranch || !strings.Contains(win.text, "第") || !strings.Contains(win.text, "克克洛斯") {
								t.Errorf("unsafe prompt %s", win.text)
								return
							}
							confirmed++
							button = BtnYes
						}
						w.answerNpcWindow(e.id, win.npc, win.seq, button, "")
						continue
					}
					if task.ranch.certified && gold < 0 {
						gold = e.char.Gold
					}
					w.advanceAssistTask(e, task)
				}
				t.Log(floors, turns, confirmed)

				if !slices.Equal(floors, []int{201, 200, 20901, 20903, 20901, 200, 201}) || turns == 0 || task.state != "done" || confirmed != boolInt(!ai) || gold < 0 || e.char.Gold != gold+450 || w.hasItem(e, 2589) || !w.hasItem(e, 2596) || !w.hasItem(e, 2593) {
					t.Errorf("at %d %d,%d task %v bag %v gold %d->%d", e.floor, e.x, e.y, task.result(), residentScriptItemCounts(e), gold, e.char.Gold)
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

func TestRanchBlueConsent(t *testing.T) {
	w, db := setupQuestChains(t)
	for i, change := range []string{"decline", "battle", "ride", "rename", "swap", "second", "old-proof", "stopped", "timeout", "full", "restart", "standby", "wallet", "gear", "rare", "auto", "expired"} {
		c := newChar(t, db, "protect"+change, 201, 17, 15)
		id := int(c.ID)
		cl := &fakeClient{}
		w.Enter(c, cl)
		slot := givePet(t, w, id, w.game.Battle.Enemies[1077], 25)
		w.Do(func() {
			e := w.players[id]
			e.char.Level = 60
			for _, item := range []int{2593, 2596} {
				w.addItem(e.inv, w.newItem(w.game.Items[item]))
			}
			w.itemsChanged(e)
			pet := e.pets.Pets[slot]
			cmd := proto.AssistTaskControl{ID: ranchID, ConfirmItems: []int{2589}}
			if run, _ := w.startAssistTask(e, cmd); run != nil {
				t.Errorf("%s adopted an old catch", change)
				return
			}
			if change == "restart" {
				return
			}
			// The full trip proves provenance. Here supply only the in-session
			// reference so that every mutation can exercise the same real NPC.
			trip := &ranchTrip{caught: pet, until: w.now().Add(time.Minute)}
			task := &playerAssistTask{start: cmd, state: "running", ranch: trip}
			e.assistTask = task
			w.advanceAssistTask(e, task)
			win := e.window
			if win == nil || win.seq != seqExAccMain || win.exchange == nil || win.exchange.ranch != trip {
				t.Errorf("%s missing offer %v", change, task.result())
				return
			}
			button := BtnYes
			if change == "decline" {
				button = BtnNo
			} else if i%2 == 0 {
				w.answerNpcWindow(id, win.npc, win.seq, BtnYes, "")
				win = e.window
				if win == nil || win.seq != seqExAccThankNew {
					t.Errorf("%s no second page", change)
					return
				}
				button = BtnOK
			}
			before := 0
			switch change {
			case "battle":
				e.pets.Battle = slot
			case "ride":
				e.pets.Ride = slot
			case "standby":
				e.pets.Standby |= 1 << slot
			case "rename":
				pet.FreeName = "保留"
			case "swap":
				copyPet := *pet
				e.pets.Pets[slot] = &copyPet
			case "second":
				copyPet := *pet
				w.addPet(e, &copyPet)
			case "old-proof":
				w.addItem(e.inv, w.newItem(w.game.Items[2589]))
				before = 1
			case "stopped":
				w.finishPlayerAssistTask(e, "stopped", "已取消")
			case "expired":
				trip.until = w.now()
				w.advanceAssistTask(e, task)
				if e.window != nil || e.assistTask != nil {
					t.Error("expired offer still open")
				}
			case "timeout":
				trip.until = w.now()
			case "auto":
				pet.AutoSwap = true
			case "rare":
				pet.Rare = 1
			case "gear":
				pet.MailItem = w.newItem(w.game.Items[13071])
			case "wallet":
				e.char.Gold = maxGold(e.char.Trans) - 450
			case "full":
				for w.freeBagSlots(e) > 0 {
					w.addItem(e.inv, w.newItem(w.game.Items[13071]))
				}
			}
			expected := e.pets.Pets
			w.answerNpcWindow(id, win.npc, win.seq, button, "")
			if e.window != nil {
				w.answerNpcWindow(id, e.window.npc, e.window.seq, BtnOK, "")
			}
			if trip.certified || e.pets.Pets != expected || w.countItem(e, 2589) != before {
				t.Errorf("unsafe hand-in %s", change)
			}
		})
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// A certificate is durable evidence. A similar-looking pet is not.
func TestRanchBlueLogin(t *testing.T) {
	w, db := setupQuestChains(t)
	// Leave the previous player at (17,24) to exercise a busy counter.
	for _, state := range []string{"letter", "catch", "certificate"} {
		c := newChar(t, db, "blue-"+state, 201, 17, 24)
		id := int(c.ID)
		cl := &fakeClient{}
		w.Enter(c, cl)
		if state == "catch" {
			givePet(t, w, id, w.game.Battle.Enemies[1077], 25)
		}
		w.Do(func() {
			e := w.players[id]
			e.char.Level = 50
			w.addItem(e.inv, w.newItem(w.game.Items[2593]))
			if state != "letter" {
				w.addItem(e.inv, w.newItem(w.game.Items[2596]))
			}
			if state == "certificate" {
				w.addItem(e.inv, w.newItem(w.game.Items[2589]))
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
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: ranchID, ConfirmItems: []int{2589}})
			if state == "catch" {
				if task != nil || e.pets.freeCount() != PetSlots-1 || w.hasItem(e, 2589) {
					t.Errorf("reused catch %v", res)
				}
				return
			}
			if task == nil {
				t.Errorf("start %s %v", state, res)
				return
			}
			if state == "certificate" {
				if w.hasItem(e, 2596) || !w.hasItem(e, 2593) || !w.hasItem(e, 2589) {
					t.Errorf("wrong logout items %v", residentScriptItemCounts(e))
					return
				}
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				visited := false
				w.Rules.EncounterRate = 0
				for i := 0; i < 600 && task.state == "running"; i++ {
					now = now.Add(time.Second)
					e.stepTokens = 2
					if e.floor == 20903 {
						t.Error("repeat hunt")
						return
					}
					if e.floor == 20901 && w.hasItem(e, 2596) {
						visited = true
					}
					w.advanceAssistTask(e, task)
				}
				if !visited || e.pets.freeCount() != PetSlots {
					t.Errorf("no wristband replacement %v", task.result())
				}
				if task.state != "done" || e.char.Gold != 450 || w.hasItem(e, 2589) {
					t.Errorf("pay %v gold %d", task.result(), e.char.Gold)
				}
			} else if w.advanceAssistTask(e, task); task.state != "running" || w.countItem(e, 2593) != 1 || task.goal.exitFloor != 200 {
				t.Errorf("letter %v goal %v", task.result(), task.goal)
			}
		})
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
func TestRanchBlueWornRing(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "blue-worn", 201, 17, 24)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 50
		for _, id := range []int{2593, 2589} {
			w.addItem(e.inv, w.newItem(w.game.Items[id]))
		}
		ring := w.game.Items[2596]
		slot := w.autoEquipSlot(e, ring)
		e.inv[slot] = w.newItem(ring)
		w.itemsChanged(e)
		ctrl := proto.AssistTaskControl{ID: ranchID, ConfirmItems: []int{2589}}
		if task, res := w.startAssistTask(e, ctrl); task != nil || res.Detail != ranchWorn || !w.hasItem(e, 2593) {
			t.Errorf("worn ring %+v", res)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
