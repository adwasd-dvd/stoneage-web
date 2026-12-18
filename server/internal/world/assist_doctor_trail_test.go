package world

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestDoctorTrail(t *testing.T) {
	for _, mode := range []string{"walk", "flight", "keep"} {
		t.Run(mode, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "north", 2000, 65, 58)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			old := givePet(t, w, id, w.game.Battle.Enemies[172], 14)
			main := givePet(t, w, id, w.game.Battle.Enemies[308], 65)
			mercy := w.game.Battle.Skills[626]
			var task *playerAssistTask
			var now time.Time
			var key string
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
				if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
					t.Error(err)
					return
				}
				e.setEventNow(15)
				w.addItem(e.inv, w.newItem(w.game.Items[13062]))
				w.itemsChanged(e)
				if mode != "walk" {
					w.addItem(e.inv, w.newItem(w.game.Items[13070]))
				}
				if mode == "keep" {
					slot := w.addItem(e.inv, w.newItem(w.game.Items[2609]))
					if slot < 0 {
						t.Error("no slot")
						return
					}
					if w.newDoctorApproach(e).flight || w.doctorHuntBlock(e) != "" {
						t.Error("unsafe flight or lost walking choice")
					}
					e.inv[slot] = nil
				}
				entry := w.doctorHuntEntry(e)
				if key, hint := w.doctorJourney(e); key != entry.ID {
					t.Error("first hunt", key, hint)
				}
				if entry.Reason != "" || entry.ID != "capture:74" {
					t.Error("entry", entry.Reason)
					return
				}
				var r assistTaskResult
				task, r = w.startAssistTask(e, proto.AssistTaskControl{ID: entry.ID, ConfirmTicket: true})
				if task == nil {
					t.Error(r)
					return
				}
				if mode != "walk" {
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
					key = task.ticketPrompt
					if key == "" || e.floor != 2000 || !w.hasItem(e, 13070) {
						t.Error("flight consent", task.state, task.detail)
					}
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("start")
			}
			if mode != "walk" {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: "stale"})
				w.Do(func() {
					if task.state != "paused" {
						t.Error("stale consent")
					}
				})
				if mode == "keep" {
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "doctor-walk", RouteHash: "stale"})
					w.Do(func() {
						if task.state != "paused" {
							t.Error("stale walk")
						}
					})
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "doctor-walk", RouteHash: key})
				} else {
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: key})
				}
			}
			w.Do(func() {
				e := w.players[id]
				challenge := false
				for range 4500 {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if e.fight != nil {
						doctorTransitBattle(t, w, e)
						continue
					}
					if task.state == "paused" && strings.Contains(task.detail, "愿藏") && !challenge {
						challenge = true
						n := w.blockingBridgeGuard(100, 472, 297)
						w.face(e, n)
						w.talkNPC(e, n)
						if e.window != nil && e.window.seq == seqNpcEnemyStart {
							w.npcWindowReply(e.id, n.id, e.window.seq, BtnYes, "")
						}
						if e.fight == nil {
							t.Error("bridge challenge", e.window)
							return
						}
						doctorTransitBattle(t, w, e)
						w.resumePlayerAssistTask(e, task, "愿藏桥")
					}
					if task.state != "running" || !task.capture.startedAt.IsZero() {
						break
					}
					w.tickPlayerAssistTasks()
				}
				if task.capture.startedAt.IsZero() || e.floor != 100 || e.x != 475 || e.y != 178 || w.hasItem(e, 13070) != (mode == "keep") || challenge != (mode != "flight") {
					t.Error("arrival", e.floor, e.x, e.y, task.state, task.detail, challenge, task.capture.approach.next, e.fight != nil, e.char.HP, e.pets.Battle)
					return
				}
				area := w.game.Battle.AreaAt(100, 475, 178)
				// Select a reproducible group from the live tables, including an ineligible lookalike.
				for seed := uint64(1); seed < 50000; seed++ {
					yes, no := false, false
					for _, spec := range battle.PickEnemies(w.game.Battle, area, rand.New(rand.NewPCG(seed, 17)), w.encounterCharacter(e)) {
						if spec.Temp.TempNo == 74 {
							if spec.Level >= 15 {
								yes = true
							} else {
								no = true
							}
						}
					}
					if yes && no {
						w.rnd = rand.New(rand.NewPCG(seed, 17))
						break
					}
				}
				cl.take()
				now = now.Add(11 * time.Second)
				w.tickPlayerAssistTasks()
				start, ok := find[*proto.BattleStart](cl.take())
				if !ok || start.AssistCapture != "鲁尼帖斯" || e.fight == nil {
					t.Error("hunt")
					return
				}
				yes, no := false, false
				for _, f := range start.Fighters {
					if f.Name == "鲁尼帖斯" {
						if f.Level < 15 {
							no = true
							if !f.CaptureDenied {
								t.Error("young offered")
							}
						} else if !f.CaptureDenied {
							yes = true
						}
					}
				}
				if !yes || !no {
					t.Error("unexpected group", yes, no)
					return
				}
				for _, foe := range e.fight.b.F {
					if foe.Alive() && foe.Enemy() && foe.Level < 15 {
						cmd := battle.Command{Kind: battle.Capture, Target: foe.Slot}
						w.lockDoctorCapture(e, &cmd, 46)
						if cmd.Kind == battle.Capture {
							t.Error("underlevel capture")
						}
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
							if foe.Alive() && foe.Enemy() && foe.Seed != nil && foe.Seed.TempNo == 74 && foe.Level >= 15 {
								if ft.petCmd != nil && foe.HP > 1 && battle.CaptureRate(ft.b.F[ft.slot], foe) < 25 {
									ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
									ft.petCmd = &battle.Command{Kind: battle.Attack, Skill: mercy, Target: foe.Slot}
								} else {
									ft.cmd = &battle.Command{Kind: battle.Capture, Target: foe.Slot}
									w.lockDoctorCapture(e, ft.cmd, 46)
									if ft.cmd.CaptureOnly != foe {
										t.Error("missing slot protection")
										return
									}
								}
								break
							}
						}
					}
					w.tryResolve(ft.room)
					now = now.Add(time.Second)
				}
				if task.state != "done" || !task.capture.caught || e.pets.Pets[old] == nil || e.pets.Pets[old].Level != 14 {
					t.Error("capture", task.state, task.detail)
					return
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("travel or capture")
			}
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
			reload()
			n := findNPC(t, w, "ExChangeMan", "sainasu/event/event15_1")
			back := -1
			exChar(w, id, func(e *entity) {
				for i, it := range e.inv {
					if it != nil && it.ID == 13062 {
						back = i
						break
					}
				}
			})
			if back < 0 {
				t.Fatal("missing return ticket")
			}
			w.ItemUse(id, back, 0)
			exChar(w, id, func(e *entity) {
				if key, hint := w.doctorJourney(e); key != doctorReturn || !strings.Contains(hint, "第") {
					t.Error("first return", key, hint)
				}
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: doctorReturn})
			w.Do(func() {
				e := w.players[id]
				task := e.assistTask
				if task == nil {
					t.Error("no return", e.floor, e.x, e.y)
					return
				}
				for range 4500 {
					if task.state != "running" {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if e.fight != nil {
						doctorTransitBattle(t, w, e)
						continue
					}
					w.tickPlayerAssistTasks()
				}
				if task.state != "done" || e.floor != 11006 || chebyshev(e, n) > 1 || w.hasItem(e, 13062) {
					t.Error("return", e.floor, e.x, e.y, task.detail)
					return
				}
				w.face(e, n)
			})
			if t.Failed() {
				return
			}
			for _, b := range []int{BtnNo, BtnYes} {
				win, _ := exTalk(w, cl, id, n)
				if win == nil || !strings.Contains(win.Text, "鲁尼帖斯") || strings.Contains(win.Text, "Lv14") {
					t.Fatal("wrong offer", win)
				}
				thanks, _ := exReply(w, cl, id, n, win, b)
				if b == BtnYes {
					if thanks == nil {
						t.Fatal("thanks")
					}
					exReply(w, cl, id, n, thanks, BtnOK)
				}
			}
			reload()
			exChar(w, id, func(e *entity) {
				awards := 0
				for _, reward := range firstDoctorRewards {
					awards += w.countItem(e, reward)
				}
				if !e.eventDone(15) || e.pets.Pets[old] == nil || e.pets.Pets[old].Level != 14 || awards != 1 {
					t.Error("hand in", awards)
				}
			})
		})
	}
}

func doctorTransitBattle(t *testing.T, w *World, e *entity) {
	t.Helper()
	for range 100 {
		ft := e.fight
		if ft == nil {
			return
		}
		ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
		if ft.room.npc != nil {
			for _, f := range ft.b.F {
				if f.Alive() && f.Enemy() {
					ft.cmd = &battle.Command{Kind: battle.Attack, Target: f.Slot}
					break
				}
			}
		}
		if ft.pet >= 0 && ft.b.F[ft.slot+5].Alive() {
			ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
		}
		w.tryResolve(ft.room)
	}
	t.Error("transit stalled", e.floor, e.x, e.y)
}

func TestDoctorTrailLevelRing(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "ringdoctor", 2000, 65, 58)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	giveItem(w, id, 1975)
	check := func(want bool) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			e.char.Level = 9
			enemy := enemyFighter(w, w.game.Battle.Enemies[172], 15, 15)
			if got := w.offerCapture(e, w.playerFighter(e, 0), enemy); got != want {
				t.Error("battle offer", got, want)
			}
			if reason := w.doctorHuntEntry(e).Reason; (reason == "") != want {
				t.Error("catalog", reason, want)
			}
			e.char.Level = 10
			if !w.offerCapture(e, w.playerFighter(e, 0), enemy) {
				t.Error("level plus five boundary")
			}
		})
	}
	check(false)
	w.ItemMove(id, data.EquipSlots, data.SlotDeco1)
	check(true)
	w.ItemMove(id, data.SlotDeco1, data.EquipSlots)
	check(false)
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
