package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestPlayerKatanTraining(t *testing.T) {
	checkKatanTraining(t, false)
}
func TestPlayerKatanRoundTrip(t *testing.T) {
	checkKatanTraining(t, true)
}
func checkKatanTraining(t *testing.T, catch bool) {
	t.Helper()
	initWorld := setup
	if catch {
		initWorld = func(t *testing.T) (*World, store.Store, *data.Game) {
			w, db := setupQuestChains(t)
			return w, db, w.game
		}
	}
	w, db, g := initWorld(t)
	n := findNPC(t, w, "ExChangeMan", "seimu/event/event02_1")
	c := newChar(t, db, "trainfish", 10001, 40, 7)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	main := -1
	if catch {
		main = givePet(t, w, id, g.Battle.Enemies[308], 65)
	}
	var now time.Time
	w.Do(func() {
		e := w.players[id]
		now = w.now()
		w.now = func() time.Time { return now }
		w.rnd = rand.New(rand.NewPCG(35, 2607))
		w.Rules.ShareExp = true
		w.Rules.EncounterRate = 1
		e.char.Level, e.char.Charm, e.char.Str, e.char.Dex, e.char.Vital, e.char.Tgh = 80, 100, 350, 100, 200, 200
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if catch {
			w.addItem(e.inv, w.newItem(g.Items[2422]))
			requestKatan(t, w, e, n, &now)
		} else {
			e.setEventNow(35)
		}
	})
	reload := func() {
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	if catch {
		if t.Failed() || w.Panics() != 0 {
			t.Fatal("request")
		}
		reload()
	}
	for stage, pair := range [][2]int{{223, 224}, {222, 221}} {
		for _, temp := range pair {
			k := katanHunts[0]
			for _, candidate := range katanHunts {
				if candidate.temp == temp {
					k = candidate
				}
			}
			slot := -1
			if catch {
				w.Do(func() {
					e := w.players[id]
					e.pets.Battle = main
					pet := w.petAt(e, main)
					pet.Skills[0], pet.VariableAI = g.Battle.Skills[626].ID, 10000
					pet.HP = w.petMaxHP(pet)
					if !walkKatanSite(t, w, e, k, &now) {
						return
					}
					pet.HP = w.petMaxHP(pet)
					captureKatanFish(t, w, e, cl, k, &now)
					w.battleDone(e, e.battleScreenSeq)
					for i, p := range e.pets.Pets {
						if p != nil && p.TempNo == temp {
							slot = i
						}
					}
				})
				if slot < 0 || t.Failed() || w.Panics() != 0 {
					t.Fatal("capture", temp)
				}
				reload()
				w.Do(func() { checkKatanAbu(t, w, w.players[id], k, &now) })
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("return", temp)
				}
			} else {
				slot = givePet(t, w, id, enemyOfTemp(t, g, temp), k.low)
			}
			w.Do(func() {
				e := w.players[id]
				if !catch {
					w.placeOnFloor(e, 10001, 40, 7, 0)
				}
				p := e.pets.Pets[slot]
				p.HP = w.petMaxHP(p)
				p.VariableAI = 10000
				e.assist.fieldRecovery = fieldRecovery{medicine: true, healHP: 75, petHP: 75}
				for range 30 {
					if w.freeBagSlots(e) < 3 {
						break
					}
					w.addItem(e.inv, w.newItem(g.Items[1501]))
				}
				if !w.requestPetState(e, slot, "battle") {
					t.Error("select")
					return
				}
				if w.freeBagSlots(e) == 0 {
					t.Error("full bag")
					return
				}
				entry := w.fishPracticeEntry(e, k)
				if entry.Reason != "" {
					t.Error("entry", entry.Reason)
					return
				}
				if stage == 0 {
					receipt := w.addItem(e.inv, w.newItem(g.Items[2607]))
					if w.fishPracticeBlock(e, k) == "" {
						t.Error("receipt")
					}
					e.inv[receipt] = nil
				}
				rate := w.Rules.ExpRate
				w.Rules.ExpRate = 10000000
				if !strings.Contains(w.fishPracticeBlock(e, k), "超过") {
					t.Error("overflow guard")
				}
				w.Rules.ExpRate = rate
				task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: entry.ID})
				if task == nil {
					t.Error("start", r)
					return
				}
				battles, bonus := 0, 0
				for step := 0; step < 5000 && task.state == "running"; step++ {
					now = now.Add(11 * time.Second)
					w.tickPlayerAssistTasks()
					if e.fight == nil {
						continue
					}
					battles++
					if _, train := w.playerAssistWildPolicy(e, e.fight.room.practiceArea); !train || e.fight.pet != slot {
						t.Error("policy")
						return
					}
					b := e.fight.b
					trainee := b.F[e.fight.slot+5]
					normal := 0
					for _, foe := range b.F {
						if foe.Alive() && foe.Enemy() {
							normal += battle.KillExp(foe.Exp, p.Level, foe.Level)
						}
					}
					ceiling := battle.EncounterExpCeiling(g.Battle, e.fight.room.practiceArea, p.Level)
					if ceiling < 2*normal {
						t.Error("combo ceiling")
						return
					}
					for turn := 0; turn < 80 && e.fight != nil; turn++ {
						ft := e.fight
						for _, foe := range ft.b.F {
							if foe.Alive() && foe.Enemy() {
								ft.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
								ft.petCmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
								break
							}
						}
						w.resolveTurn(ft.room)
					}
					if e.fight != nil {
						t.Error("fight")
						return
					}
					if trainee.SharedExp > normal {
						bonus++
					}
					if trainee.SharedExp > ceiling {
						t.Error("award exceeded bound")
						return
					}
					if p.Level >= 25 && (task.state != "done" || e.pets.Battle != -1) {
						t.Error("settlement")
						return
					}
					w.battleDone(e, e.battleScreenSeq)
					// Simulate clearing ordinary meat between battles. This is
					// not an authorization for the training task to discard loot.
					for i, it := range e.inv {
						if it != nil && residentMeat(w.itemDef(it)) && !it.QuestReward {
							e.inv[i] = nil
						}
					}
					cl.take()
				}
				if bonus == 0 {
					t.Error("no combo award")
				}
				t.Log(k.pet, battles, "bonus battles", bonus, p.Level, p.Exp, task.state, task.detail)
				if task.state != "done" || p.Level != 25 || e.pets.Battle != -1 || battles == 0 {
					t.Error("practice")
				}
			})
			if w.Panics() != 0 || t.Failed() {
				t.Fatal("practice", temp)
			}
			reload()
			w.Do(func() {
				e := w.players[id]
				if e.pets.Battle != -1 || e.pets.Pets[slot].Level != 25 || w.fishPracticeBlock(e, k) == "" {
					t.Error("reload")
				}
			})
		}
		w.Do(func() {
			e := w.players[id]
			if e.floor != 10001 {
				t.Error("missing camp", e.floor)
				return
			}
			for slot, p := range e.pets.Pets {
				if !katanProspect(p) {
					continue
				}
				w.requestPetState(e, slot, "battle")
				if w.katanVisitEntry(e).Reason == "" {
					t.Error("active fish")
				}
				w.requestPetState(e, slot, "rest")
				break
			}
			walkPlayerToKatan(t, w, e, n, &now)
		})
		if w.Panics() != 0 || t.Failed() {
			t.Fatal("walk", stage)
		}
		cl.take()
		offer, _ := exTalk(w, cl, id, n)
		if offer == nil || !strings.Contains(offer.Text, "交出以下 2 只") {
			t.Fatal("offer", stage)
		}
		exReply(w, cl, id, n, offer, BtnNo)
		offer, _ = exTalk(w, cl, id, n)
		if offer == nil || !strings.Contains(offer.Text, "交出以下 2 只") {
			t.Fatal("cancel")
		}
		win, _ := exReply(w, cl, id, n, offer, BtnYes)
		if win == nil || win.Seq == offer.Seq {
			t.Fatal("confirm")
		}
		exReply(w, cl, id, n, win, BtnOK)
		reload()
		w.Do(func() {
			e := w.players[id]
			if (stage == 0) != (w.countItem(e, 2607) == 1) || e.eventDone(35) != (stage == 1) {
				t.Error("stage", stage)
			}
			if stage == 1 {
				for _, p := range e.pets.Pets {
					if p != nil && p.EnemyID == 93 && p.Level == 1 {
						return
					}
				}
				t.Error("reward")
			}
		})
		if w.Panics() != 0 || t.Failed() {
			t.Fatal(stage)
		}
	}
}

func TestPlayerKatanTrainingSlotReuse(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "fishslot", 10001, 40, 7)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	slot := givePet(t, w, id, enemyOfTemp(t, g, 223), 19)
	w.Do(func() {
		e := w.players[id]
		w.Rules.ShareExp = true
		w.Rules.EncounterRate = 1
		e.setEventNow(35)
		w.requestPetState(e, slot, "battle")
		task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:katan-train-223"})
		if task == nil {
			t.Error(r)
			return
		}
		other := *e.pets.Pets[slot]
		e.pets.Pets[slot] = &other
		w.tickPlayerAssistTasks()
		if task.state != "stopped" || e.fight != nil || e.pets.Battle != slot {
			t.Error("replacement", task.state)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func walkKatanSite(t *testing.T, w *World, e *entity, k katanCatch, now *time.Time) bool {
	t.Helper()
	listed := false
	for _, entry := range w.appendKatanHunts(nil, e) {
		if entry.ID == k.siteID() && entry.Reason == "" {
			listed = true
		}
	}
	if !listed {
		t.Error("missing site", k.temp)
		return false
	}
	task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: k.siteID()})
	if task == nil {
		t.Error("site start", r)
		return false
	}
	gold := e.char.Gold
	crossed, guard, village := false, false, false
	for step := 0; step < 3600; step++ {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		if e.fight != nil {
			doctorTransitBattle(t, w, e)
			w.battleDone(e, e.battleScreenSeq)
			continue
		}
		if task.state == "paused" && strings.Contains(task.detail, "愿藏") && !guard {
			if !challengeKatanGuard(t, w, e) {
				return false
			}
			guard = true
			w.resumePlayerAssistTask(e, task, "手动过桥")
		}
		if task.state != "running" {
			break
		}
		w.tickPlayerAssistTasks()
		if task.state == "paused" && task.detail == kinzoBridgePrompt {
			confirmFishBridge(t, w, e, task)
		}
		crossed = crossed || e.floor == 10202 && e.x == 21 && e.y == 33
		village = village || e.floor == 1100
	}
	t.Log("site", k.temp, e.floor, e.x, e.y, guard, crossed, task.state, task.detail)
	if !k.at(e) || task.state != "done" || e.assistTask != nil || !village || crossed != (k.floor == 200) || !w.hasItem(e, 2422) || gold != e.char.Gold {
		t.Error("site walk")
		return false
	}
	return true
}
