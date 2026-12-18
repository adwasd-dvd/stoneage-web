package world

import (
	"math/rand/v2"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestPlayerKatanCapture(t *testing.T) {
	if len(katanHunts) != 4 {
		t.Fatal(len(katanHunts))
	}
	for _, k := range katanHunts {
		t.Run(k.pet, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "fish", k.floor, k.x, k.y)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			main := givePet(t, w, id, w.game.Battle.Enemies[308], 65)
			mercy := w.game.Battle.Skills[626]
			var now time.Time
			w.Do(func() {
				e := w.players[id]
				now = w.now()
				w.now = func() time.Time { return now }
				e.char.Level, e.char.Charm, e.char.Str, e.char.Dex, e.char.Vital, e.char.Tgh = 120, 100, 350, 100, 200, 200
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets.Battle = main
				pet := w.petAt(e, main)
				pet.Skills[0], pet.VariableAI = mercy.ID, 10000
				pet.HP = w.petMaxHP(pet)
				w.Rules.EncounterRate = 1
				if w.playerCaptureBlock(e, k.spot()) == "" {
					t.Error("missing quest")
				}
				e.setEventNow(35)
				receipt := w.addItem(e.inv, w.newItem(w.game.Items[2607]))
				if k.temp >= 223 {
					if w.playerCaptureBlock(e, k.spot()) == "" {
						t.Error("stale first")
					}
					e.inv[receipt] = nil
				} else {
					it := e.inv[receipt]
					e.inv[receipt] = nil
					if w.playerCaptureBlock(e, k.spot()) == "" {
						t.Error("stale second")
					}
					e.inv[receipt] = it
				}
				old := e.pets.Pets
				for i := range e.pets.Pets {
					e.pets.Pets[i] = pet
				}
				if w.playerCaptureBlock(e, k.spot()) == "" {
					t.Error("full")
				}
				e.pets.Pets = old
				entries := w.appendKatanHunts(nil, e)
				if len(entries) != 1 || entries[0].ID != k.spot().assistID() || entries[0].Reason != "" {
					t.Error("entry", entries)
					return
				}
				if task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: entries[0].ID}); task == nil {
					t.Error(r)
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("start")
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
			w.Do(func() {
				e := w.players[id]
				now = now.Add(time.Minute)
				w.tickPlayerAssistTasks()
				if e.fight != nil || e.assistTask != nil && e.assistTask.state == "running" {
					t.Error("stop")
					return
				}
				captureKatanFish(t, w, e, cl, k, &now)
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("hunt")
			}
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			w.Do(func() {
				e := w.players[id]
				count := 0
				for _, p := range e.pets.Pets {
					if p != nil && p.TempNo == k.temp && p.Level >= k.low && p.Level <= k.high && !p.KatanCatch {
						count++
					}
				}
				if count != 1 || !e.eventNow(35) || w.hasItem(e, 2607) != (k.temp <= 222) || w.playerCaptureBlock(e, k.spot()) == "" {
					t.Error("reload", count)
					return
				}
				checkKatanAbu(t, w, e, k, &now)
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func captureKatanFish(t *testing.T, w *World, e *entity, cl *fakeClient, k katanCatch, now *time.Time) {
	t.Helper()
	mercy := w.game.Battle.Skills[626]
	task, r := w.startAssistTask(e, proto.AssistTaskControl{ID: k.spot().assistID()})
	if task == nil {
		t.Error(r)
		return
	}
	*now = now.Add(time.Second)
	w.tickPlayerAssistTasks()
	a := w.game.Battle.AreaAt(k.floor, k.x, k.y)
	found := false
	for seed := uint64(1); seed < 10000 && !found; seed++ {
		for _, s := range battle.PickEnemies(w.game.Battle, a, rand.New(rand.NewPCG(seed, 17)), w.encounterCharacter(e)) {
			if s.Temp.TempNo == k.temp && s.Level >= k.low && s.Level <= k.high {
				w.rnd = rand.New(rand.NewPCG(seed, 17))
				found = true
				break
			}
		}
	}
	cl.take()
	*now = now.Add(11 * time.Second)
	w.tickPlayerAssistTasks()
	start, ok := find[*proto.BattleStart](cl.take())
	if !found || !ok || start.AssistCapture != k.pet || e.fight == nil {
		t.Error("battle", found, ok, task.state, task.detail)
		return
	}
	for _, f := range start.Fighters {
		if f.Slot >= 10 && !f.CaptureDenied && (f.Name != k.pet || f.Level < k.low || f.Level > k.high) {
			t.Error("wrong offer", f.Name)
		}
	}
	for range 160 {
		ft := e.fight
		if ft == nil {
			break
		}
		ft.cmd = &battle.Command{Kind: battle.Escape}
		if ft.pet >= 0 && ft.b.F[ft.slot+5].Alive() {
			ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
		}
		if !task.capture.caught {
			for _, foe := range ft.b.F {
				if k.matches(foe) && foe.Alive() && foe.Enemy() {
					if ft.petCmd != nil && foe.HP > 1 && battle.CaptureRate(ft.b.F[ft.slot], foe) < 25 {
						ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
						ft.petCmd = &battle.Command{Kind: battle.Attack, Skill: mercy, Target: foe.Slot}
					} else {
						ft.cmd = &battle.Command{Kind: battle.Capture, Target: foe.Slot}
						w.lockFishCapture(e, task.capture, k, ft.cmd)
						if ft.cmd.CaptureOnly != foe {
							t.Error("target")
							return
						}
					}
					break
				}
			}
		}
		w.tryResolve(ft.room)
		*now = now.Add(time.Second)
	}
	if task.state != "done" || !task.capture.caught {
		t.Error("catch", task.state, task.detail)
	}
}
