package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Stage each native endpoint independently. No route, battle or drop is
// credited for the injected travel, experience and inventory below.
func TestPlayerMMClaimAndSightseeing(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "ExChangeMan", "king/event69_7")
	c, _ := besideNPC(t, w, db, "mm-claim", n)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.HP = 100, -1
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmClaim})
		if task == nil {
			t.Error(result)
			return
		}
		w.advanceAssistTask(e, task)
		m := e.pets.Pets[0]
		if task.state != "done" || !e.eventDone(70) || !w.hasItem(e, 19624) || m == nil || m.Owner != c.ID {
			t.Errorf("native claim failed: %s", task.detail)
			return
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: mmClaim}); task != nil {
			t.Error("claimed twice")
			return
		}
		m.Level, m.LimitLevel = 10, 10
		w.placeOnFloor(e, 1000, 93, 101, 0)
		task, result = w.startAssistTask(e, proto.AssistTaskControl{ID: mmRaise})
		if task == nil {
			t.Error(result)
			return
		}
		w.pausePlayerAssistTask(e, "manual")
		w.advanceAssistTask(e, task)
		if m.LimitLevel != 10 {
			t.Error("acted while paused")
		}
		w.resumePlayerAssistTask(e, task, "continue")
		w.advanceAssistTask(e, task)
		if m.LimitLevel != 15 || e.pets.Pets[0] != m || w.groundMarefia(e) || e.window != nil || e.savingFollowTalk {
			t.Errorf("scenery result: %d %s", m.LimitLevel, task.detail)
		}
		m.Level, m.LimitLevel = 65, 65
		w.placeOnFloor(e, 30703, 40, 33, 0)
		w.advanceAssistTask(e, task)
		if m.LimitLevel != 70 || w.countItem(e, 19688) != 3 || w.groundMarefia(e) {
			t.Errorf("65 scenery: %d %s", m.LimitLevel, task.detail)
		}
		copyPet := *m
		e.pets.Pets[0] = &copyPet
		w.advanceAssistTask(e, task)
		if task.state != "stopped" || e.assistTask != nil {
			t.Error("same-slot replacement kept old goal")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestPlayerMMSpend(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "king/event69_7")
	c, _ := besideNPC(t, w, db, "mm-spend", n)
	id := int(c.ID)
	m := enemyPet(t, w, 1479, 70, c.ID)
	m.LimitLevel, m.Alloc = 70, [4]int{49, 49, 48, 50}
	var token string
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.HP = 100, -1
		for _, ev := range []int{4, 69, 70} {
			e.setEventDone(ev)
		}
		e.pets.Pets[0] = m
		e.inv[9] = w.newItem(g.Items[19624])
		e.inv[10] = w.newItem(g.Items[19625])
		e.inv[11] = w.newItem(g.Items[19625]) // A single consent may spend only one.
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmFull, ConfirmItems: []int{19625}})
		if task == nil {
			t.Error(result)
			return
		}
		w.advanceAssistTask(e, task)
		token = task.ticketPrompt
		if task.reason != mmConsent || token == "" || !strings.Contains(task.detail, "地灵石") || w.countItem(e, 19625) != 2 {
			t.Errorf("missing socket offer: %s", task.detail)
		}
	})
	if t.Failed() {
		return
	}
	confirm := func(hash string) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmFull, Action: "mm-confirm", RouteHash: hash})
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true})
	confirm("stale")
	w.Do(func() {
		e := w.players[id]
		if e.assistTask.state != "paused" || w.countItem(e, 19625) != 2 {
			t.Error("generic or stale approval spent a stone")
		}
	})
	confirm(token)
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, 19625) != 1 || e.window != nil {
			t.Error("native socket failed")
		}
		if m.Alloc != [4]int{49, 49, 48, 50} {
			t.Error("feeding bundled with socket")
		}
		// Replace the random result with known rolls to check selection.
		e.inv = &inventory{}
		e.inv[9] = w.newItem(g.Items[19624])
		e.inv[10] = w.newItem(g.Items[19630])
		e.inv[11] = w.newItem(g.Items[19629])
		e.inv[12] = w.newItem(g.Items[19631])
		e.inv[12].Mods[data.ModDef] = -1
		task := e.assistTask
		if task.state == "paused" {
			w.resumePlayerAssistTask(e, task, "new inventory")
		}
		w.advanceAssistTask(e, task)
		if task.reason != mmConsent || task.mm.offer.slot != 11 || !strings.Contains(task.detail, "净增 2") {
			t.Errorf("unsafe necklace selection: %s", task.detail)
			return
		}
		token = task.ticketPrompt
		e.inv[11] = w.newItem(g.Items[19629])
	})
	if t.Failed() {
		return
	}
	confirm(token)
	w.Do(func() {
		task := w.players[id].assistTask
		if task.ticketPrompt == token || task.reason != mmConsent || m.Alloc[2] != 48 {
			t.Error("accepted a replacement stack")
		}
		token = task.ticketPrompt
	})
	confirm(token)
	confirm(token)
	w.Do(func() {
		e := w.players[id]
		if m.Alloc != [4]int{49, 49, 50, 50} || e.inv[10] == nil || e.inv[11] != nil || e.inv[12] == nil {
			t.Error("expected exactly one safe feed")
		}
		w.cancelAssistTask(e, e.assistTask)
		m.Level, m.LimitLevel = 74, 75
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: mmFull}); task != nil || e.inv[10] == nil {
			t.Error("late feed")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestPlayerMMHuntSelection(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mm-hunt", 21001, 23, 10)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.HP = 100, -1
		e.setEventDone(4)
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel = c.ID, 70, 70
		e.pets.Pets[0] = m
		w.Rules.EncounterRate = 1
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: mmCollect + "earth"}); task != nil {
			t.Error("missing #19624")
		}
		e.inv[9] = w.newItem(g.Items[19624])
		for _, s := range MarefiaStoneReferences() {
			w.placeOnFloor(e, s.Floor, s.X, s.Y, 0)
			e.inv[10] = w.newItem(g.Items[s.Item])
			task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmCollect + strings.TrimPrefix(s.Script, "mm-stone-")})
			if task == nil {
				t.Error(s.Name, result)
				return
			}
			w.advanceAssistTask(e, task)
			if flee, train := w.playerAssistWildPolicy(e, g.Battle.AreaAt(e.floor, e.x, e.y)); flee || !train || task.nextEncounter.IsZero() || task.state != "running" {
				t.Errorf("%s: %s", s.Name, task.detail)
			}
			e.inv[11] = w.newItem(g.Items[s.Item])
			w.advanceAssistTask(e, task)
			if task.state != "done" || e.assistTask != nil || w.countItem(e, s.Item) != 2 {
				t.Error(s.Name, "did not stop on extra stone")
			}
			e.inv[11] = nil
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestPlayerMMBlessingNeedsNativeConfirmation(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		w, db, g := setup(t)
		n := transNPC(t, w)
		c, _ := besideNPC(t, w, db, "mm-bless", n)
		id := int(c.ID)
		m := enemyPet(t, w, 1479, 79, c.ID)
		m.LimitLevel = 79
		p := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID)
		other := *p
		var seq int
		w.Do(func() {
			e := w.players[id]
			e.char.Level, e.char.HP = 100, -1
			for _, ev := range []int{4, 69, 70} {
				e.setEventDone(ev)
			}
			e.pets.Pets[0], e.pets.Pets[1], e.pets.Pets[2], e.pets.Battle = m, &other, p, 2
			task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmBless, ConfirmPet: true, ConfirmRebirth: "yes"})
			if task == nil {
				t.Error(result)
				return
			}
			w.advanceAssistTask(e, task)
			if e.assistTask != nil || task.state != "done" || e.window == nil || e.window.petTrans == nil || e.window.petTrans.step != seqPetTransMain1 || e.window.petTrans.slot != 2 || e.pets.Pets[0] != m || p.Trans != 0 || e.char.Trans != 0 {
				t.Errorf("expected native confirmation only: %s", task.detail)
				return
			}
			seq = e.window.seq
		})
		if seq == 0 {
			t.Fatal("missing native confirmation")
		}
		answer := BtnNo
		if confirm {
			answer = BtnYes
		}
		w.NpcWindowReply(id, n.id, seq, answer, "")
		w.Do(func() {
			e := w.players[id]
			if e.char.Trans != 0 || e.char.Level != 100 || other.Trans != 0 || (p.Trans == 1) != confirm || (e.pets.Pets[0] == nil) != confirm {
				t.Error("wrong target, no consent or character rebirth")
			}
		})
		if w.Panics() != 0 {
			t.Fatal("world panic")
		}
	}
}

func TestPlayerMMNursery(t *testing.T) {
	for _, start := range []struct {
		name               string
		floor, x, y, level int
	}{
		{"village", fishingVillage, 48, 48, 100},
		{"elder", fishingElderHouse, 20, 16, 20},
		{"market", fishingVillage, 92, 77, 20},
	} {
		t.Run(start.name, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "mm-nursery", start.floor, start.x, start.y)
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				e.char.Level, e.char.HP = start.level, -1
				e.inv[10] = w.newItem(g.Items[13062])
				cash := e.char.Gold
				e.char.Str, e.char.Dex = 100, 100
				m := w.petFromEnemy(g.Battle.Enemies[1479])
				m.Owner, m.Level, m.LimitLevel = c.ID, 1, 10
				m.HP = w.petMaxHP(m)
				e.pets.Pets[0], e.pets.Battle = m, 0
				w.Rules.ShareExp = true
				now := w.now()
				w.now = func() time.Time { return now }
				task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmRaise})
				if task == nil {
					t.Error(result)
					return
				}
				w.Rules.EncounterRate = 0
				for i := 0; i < 500 && task.state == "running"; i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if e.floor == fishingOutskirts && fishingCircuit.training[0].reached(e.x, e.y) {
						w.Rules.EncounterRate = 1
					}
					w.advanceAssistTask(e, task)
					if !task.nextEncounter.IsZero() {
						break
					}
				}
				if w.countItem(e, 13062) != 1 || e.char.Gold != cash {
					t.Error("paid to leave home")
				}
				if task.nextEncounter.IsZero() || e.floor != fishingOutskirts || task.mm.encounter == nil {
					t.Errorf("nursery at %d (%d,%d): %s", e.floor, e.x, e.y, task.detail)
				}
				w.cancelAssistTask(e, task)
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

// Replay with the original library, free gates, solo feathers and a strong
// player. Skip random encounters on walks. At each hunting point use
// the corresponding positive encounter seed from TestMarefiaStoneDrops.
// Only the real carrier's defeat can deliver a stone and stop the goal.
func TestPlayerMMGoalJourneys(t *testing.T) {
	for _, goal := range []string{mmClaim, mmCollect + "earth", mmCollect + "water", mmCollect + "fire", mmCollect + "wind"} {
		t.Run(goal, func(t *testing.T) {
			w, db, g := setup(t)
			loadSealLibrary(t, w, false)
			c := newChar(t, db, "mm-journey", fishingVillage, 64, 58)
			if goal == mmClaim {
				c.Floor, c.X, c.Y = fishingElderHouse, 20, 16
			}
			cl := &fakeClient{}
			w.Enter(c, cl)
			id := int(c.ID)
			var task *playerAssistTask
			var now time.Time
			h := mmHuntForGoal(goal)
			w.Do(func() {
				e := w.players[id]
				e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 3500, 3500, 600, 1400
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventDone(4)
				if goal != mmClaim {
					m := w.petFromEnemy(g.Battle.Enemies[1479])
					m.Owner, m.Level, m.LimitLevel = c.ID, 70, 70
					e.pets.Pets[0] = m
					e.setEventDone(69)
					e.setEventDone(70)
					e.inv[9] = w.newItem(g.Items[19624])
				}
				for i, ticket := range []int{13062, 13065, 13071, 13066, 13067, 13070} {
					e.inv[10+i] = w.newItem(g.Items[ticket])
				}
				now = w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				var result assistTaskResult
				task, result = w.startAssistTask(e, proto.AssistTaskControl{ID: goal})
				if task == nil {
					t.Error(result)
				}
			})
			if task == nil {
				return
			}
			seeded := false
			for range 32 {
				var done bool
				var token string
				w.Do(func() {
					e := w.players[id]
					for range 5000 {
						current := e.assistTask
						if current == nil || e.fight != nil || current.state != "running" {
							break
						}
						now = now.Add(300 * time.Millisecond)
						e.stepTokens = StepBurst
						if h.Item != 0 && current == task && e.floor == h.Floor {
							w.Rules.EncounterRate = 1
						}
						w.advanceAssistTask(e, current)
						if task.mm.encounter != nil && !seeded {
							if e.floor != h.Floor || e.x != h.X || e.y != h.Y {
								t.Error("encounter outside the designated hunting point")
								return
							}
							seed := [4]uint64{127, 505, 172, 42}[h.Item-19625]
							w.rnd = rand.New(rand.NewPCG(816, seed))
							now = now.Add(11 * time.Second)
							seeded = true
						}
					}
					switch {
					case e.fight != nil:
						for range 100 {
							if e.fight == nil {
								break
							}
							target, _ := trainingAim(e)
							if target < 0 {
								break
							}
							e.fight.cmd = &battle.Command{Kind: battle.Attack, Target: target}
							w.resolveTurn(e.fight.room)
						}
					case e.assistTask == task && task.reason == mmConsent:
						token = task.ticketPrompt
					case goal == mmClaim && task.state == "done" && e.eventDone(70) && w.hasItem(e, 19624) && hasShinzoMarefia(e):
						done = true
					case h.Item != 0 && e.assistTask == nil && task.state == "done" && w.countItem(e, h.Item) == 1:
						done = true
					default:
						t.Errorf("stalled on %d (%d,%d), parent=%+v", e.floor, e.x, e.y, task.result())
						if e.assistTask != nil {
							t.Errorf("step %s %+v", e.assistTask.start.ID, e.assistTask.result())
						}
					}
				})
				cl.take()
				if w.Panics() != 0 {
					t.Fatal("world panic")
				}
				if done || t.Failed() {
					return
				}
				if token != "" {
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "mm-confirm", ID: goal, RouteHash: token})
				}
			}
			t.Error("did not finish goal")
		})
	}
}

// Supply XP and travel directly. Each cap still requires the native
// dialogue. A single full-stone session stops at 70 until its final
// missing point is actually earned with the player's consent.
func TestPlayerMMCapSequence(t *testing.T) {
	for _, template := range []int{transPetRebel, transPetRebl2} {
		w, db, g := setup(t)
		grandma := findNPC(t, w, "ExChangeMan", "king/event69_7")
		c, _ := claimGrowthSpirit(t, w, db, g, grandma, template)
		id := int(c.ID)
		floors := []int{1000, 1400, 1200, 5542, 4000, 20301, 3300, 21201, 20105, 6000, 31901, 30703, 31201, 40}
		if template == transPetRebl2 {
			floors[0], floors[1], floors[3] = 3000, 3400, 5577
		}
		var task *playerAssistTask
		w.Do(func() {
			e := w.players[id]
			e.char.HP = w.stats(e).MaxHP
			e.pets.Pets[0].Alloc = [4]int{50, 50, 49, 50}
			task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: mmFull})
			if task != nil {
				w.pausePlayerAssistTask(e, "fixture")
			}
		})
		if task == nil {
			t.Fatal("no full-stone goal")
		}
		for i, floor := range append(floors, 40) {
			x, y, d := petTalkSpot(t, g, floor)
			level := min(10+5*i, 79)
			var token string
			w.Do(func() {
				e, m := w.players[id], task.mm.pet
				for m.Level < level {
					if w.petGainExp(e, m, g.Battle.NextLevelExp(m.Level)-m.Exp) != 1 {
						t.Errorf("unexpected cap %d before level %d", m.LimitLevel, level)
						return
					}
				}
				e.char.HP = w.stats(e).MaxHP
				w.healPets(e)
				w.placeOnFloor(e, floor, x, y, d)
				if level == 70 {
					w.addItem(e.inv, w.newItem(g.Items[19629]))
				}
				w.resumePlayerAssistTask(e, task, "arrived")
				w.advanceAssistTask(e, task)
				if level == 70 {
					if task.reason != mmConsent || m.LimitLevel != 70 || m.Alloc[2] != 49 {
						t.Error("raised cap before feeding")
					}
					token = task.ticketPrompt
				}
			})
			if token != "" {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "mm-confirm", ID: mmFull, RouteHash: token})
			}
			w.Do(func() {
				e, m := w.players[id], task.mm.pet
				if level == 70 && m.LimitLevel == 70 {
					w.advanceAssistTask(e, task)
				}
				if m.LimitLevel != min(79, level+5) || e.pets.Pets[0] != m || e.char.Trans != 0 {
					t.Errorf("template %d level %d: %s", template, level, task.detail)
					return
				}
				if level == 79 {
					if task.state != "done" || m.Alloc != [4]int{50, 50, 50, 50} || w.countItem(e, 19688) != 3 {
						t.Error("incomplete goal")
					}
				} else {
					w.pausePlayerAssistTask(e, "fixture")
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("cap sequence interrupted")
			}
		}
	}
}

// Begin at the real reward. Supply a strong solo trainer, one feather,
// full recovery between encounters and normal attack orders. Keep native
// XP, all travel, all dialogue and a manual challenge at the bridge.
func TestPlayerMMEarlyPractice(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, false)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	guard := findNPC(t, w, "NPCEnemy", "sb_ganzo.arg")
	id := int(c.ID)
	var task *playerAssistTask
	var now time.Time
	w.Do(func() {
		e := w.players[id]
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex, e.char.Charm = 3500, 3500, 600, 1400, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		w.addItem(e.inv, w.newItem(g.Items[13061]))
		now = w.now()
		w.now = func() time.Time { return now }
	})
	w.PetState(id, 0, "battle")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmRaise, Action: "start"})
	guardWon, flown := false, false
	wins := 0
	for range 8 {
		var challenge, done bool
		var token string
		w.Do(func() {
			e := w.players[id]
			if task == nil {
				task = e.assistTask
			}
			if task == nil || task.mm == nil {
				t.Error("no goal")
				return
			}
			last := 0
			for range 20000 {
				m := task.mm.pet
				if m.Level != last {
					t.Log("level", m.Level, "battles", wins, "on", e.floor, e.x, e.y)
					last = m.Level
				}
				if m.LimitLevel == 25 && e.floor == 10103 && m.Level == 25 {
					done = true
					return
				}
				current := e.assistTask
				if e.fight != nil {
					for range 100 {
						if e.fight == nil {
							break
						}
						target, skill := trainingAim(e)
						if target < 0 {
							break
						}
						ft := e.fight
						ft.cmd = &battle.Command{Kind: battle.Attack, Target: target}
						if skill >= 0 {
							ft.petCmd = &battle.Command{Kind: battle.Attack, Target: target, Skill: ft.b.F[ft.slot+5].Skills[skill]}
						}
						w.resolveTurn(ft.room)
					}
					if e.fight != nil || m.HP <= 0 {
						t.Error("battle failed")
						return
					}
					cl.take()
					wins++
					w.healPets(e)
					e.char.HP = w.stats(e).MaxHP
					continue
				}
				if current == nil {
					break
				}
				if current.state == "paused" {
					if current.detail == katanBattle.prompt && !guardWon {
						w.face(e, guard)
						challenge = true
						return
					}
					if current.detail == katanBattle.prompt && guard.hidden() {
						w.resumePlayerAssistTask(e, current, "guard passed")
						continue
					}
					if current.reason == mmConsent && task.mm.offer.id == 13061 {
						token = task.ticketPrompt
						return
					}
					break
				}
				now = now.Add(300 * time.Millisecond)
				if task.mm.encounter != nil {
					now = now.Add(10 * time.Second)
				}
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, current)
			}
			t.Errorf("stalled at %d (%d,%d), after %d battles, parent=%+v", e.floor, e.x, e.y, wins, task.result())
			if e.assistTask != nil {
				t.Errorf("step %s %+v", e.assistTask.start.ID, e.assistTask.result())
			}
		})
		if w.Panics() != 0 {
			t.Fatal("world panic")
		}
		if t.Failed() {
			return
		}
		if done {
			if !guardWon || !flown || wins == 0 {
				t.Error("missing encounters, guard or return")
			}
			return
		}
		cl.take()
		if challenge {
			talkYes(t, w, id, cl, guard)
			guardWon = true
		}
		if token != "" {
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "mm-confirm", ID: mmRaise, RouteHash: token})
			flown = true
		}
	}
	t.Fatal("incomplete training")
}

// A new owner can talk to the spirit even without the original owner's
// quest flags. One request must not train it or unlock a second cap.
func TestPlayerMMSceneryOnly(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "mm-scene", 1000, 93, 101)
	w.Enter(c, &fakeClient{})
	m := enemyPet(t, w, 1479, 10, c.ID)
	m.LimitLevel = 10
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.HP = 100, -1
		e.pets.Pets[0] = m
		w.healPets(e)
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmSceneryOnly})
		if task == nil {
			t.Error(result)
			return
		}
		w.advanceAssistTask(e, task)
		if task.state != "done" || e.assistTask != nil || m.Level != 10 || m.LimitLevel != 15 || e.pets.Pets[0] != m || w.groundMarefia(e) || !task.nextEncounter.IsZero() {
			t.Errorf("single stop failed: %+v", task.result())
			return
		}
		if next, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: mmSceneryOnly}); next != nil {
			t.Error("accepted before reaching the cap")
			return
		}
		m.Level = 15
		next, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmSceneryOnly})
		if next == nil {
			t.Error(result)
			return
		}
		m.Level, m.LimitLevel = 20, 20
		w.advanceAssistTask(e, next)
		if next.state != "stopped" || e.assistTask != nil {
			t.Error("consent followed a different cap")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestPlayerMMFeedOnly(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "king/event69_7")
	c, _ := besideNPC(t, w, db, "mm-feed", n)
	id := int(c.ID)
	m := enemyPet(t, w, 1479, 10, c.ID)
	m.LimitLevel, m.Alloc = 10, [4]int{47, 45, 45, 46}
	var token string
	var task *playerAssistTask
	confirm := func() {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmFeedOnly, Action: "mm-confirm", RouteHash: token})
	}
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.HP = 100, -1
		e.pets.Pets[0] = m
		e.inv[9] = w.newItem(g.Items[19624])
		e.inv[10] = w.newItem(g.Items[19625])
		var result assistTaskResult
		task, result = w.startAssistTask(e, proto.AssistTaskControl{ID: mmFeedOnly})
		if task == nil {
			t.Error(result)
			return
		}
		w.advanceAssistTask(e, task)
		if task.reason == mmConsent || task.state != "paused" || !strings.Contains(task.detail, "成人礼") || !w.hasItem(e, 19625) {
			t.Error("inherited another owner's quest eligibility")
			return
		}
		// Using a necklace already in hand has no event prerequisite.
		e.inv[11] = w.newItem(g.Items[19629])
		w.resumePlayerAssistTask(e, task, "feed")
		w.advanceAssistTask(e, task)
		if task.reason != mmConsent || task.mm.offer.id != 19629 || task.mm.offer.effect.safeGain() != 2 {
			t.Error(task.detail)
			return
		}
		token = task.ticketPrompt
	})
	if token == "" {
		t.Fatal("missing feeding confirmation")
	}
	confirm()
	w.Do(func() {
		e := w.players[id]
		if m.Alloc[2] != 47 || e.inv[11] != nil || w.countItem(e, 19625) != 1 {
			t.Error("wrong feed or bundled socket")
			return
		}
		for _, flag := range []int{4, 69, 70} {
			e.setEventDone(flag)
		}
		if w.mmPlayerStone(e) != 0 {
			t.Error("early MM enabled the late return walk")
			return
		}
		w.advanceAssistTask(e, task)
		if task.reason != mmConsent || task.mm.offer.id != 19625 || task.ticketPrompt == token {
			t.Error("missing separate socket confirmation", task.detail)
			return
		}
		token = task.ticketPrompt
	})
	if t.Failed() {
		return
	}
	confirm()
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, 19625) != 0 || m.Alloc[2] != 47 {
			t.Error("socket and feed must be separate")
			return
		}
		// Simulate putting the randomized result away. The selected goal
		// has no authority to fight, even at an eligible hunt point.
		e.inv = &inventory{}
		e.inv[9] = w.newItem(g.Items[19624])
		m.Level, m.LimitLevel = 70, 70
		w.placeOnFloor(e, 21001, 23, 10, 0)
		w.Rules.EncounterRate = 1
		w.advanceAssistTask(e, task)
		if e.assistTask != nil || task.state != "done" || !task.nextEncounter.IsZero() || !strings.Contains(task.detail, "没有灵石") {
			t.Errorf("continued without materials: %+v", task.result())
			return
		}
		retry, result := w.startAssistTask(e, proto.AssistTaskControl{ID: mmFeedOnly})
		if retry == nil {
			t.Error(result)
			return
		}
		w.advanceAssistTask(e, retry)
		if retry.state != "paused" || !retry.nextEncounter.IsZero() || retry.mm.encounter != nil || !strings.Contains(retry.detail, "没有灵石") {
			t.Error("started hunt without consent", retry.detail)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestPlayerMMStandaloneGuide(t *testing.T) {
	for q, detail := range map[string]string{"MM 专训": "暂停", "自动带MM看风景": "只解当前上限", "MM智能喂养": "不会打石", "自动镶嵌与智能喂养": "无减项"} {
		note, ok := publicGameGuide(q)
		if !ok || !strings.Contains(note.Text, "MM · 专训") || !strings.Contains(note.Text, detail) || len([]rune(note.Text))+19 > MaxChatRunes {
			t.Errorf("%s: %+v", q, note)
		}
	}
}

// Declining revokes one prompt. Neither a delayed answer nor a generic
// resume can turn the old trip into a paid exchange after manual travel.
func TestPlayerMMDeclineTakeover(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mm-decline", 1000, 93, 101)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	m := enemyPet(t, w, 1479, 70, c.ID)
	m.LimitLevel, m.Alloc = 70, [4]int{49, 49, 48, 50}
	var task *playerAssistTask
	var ticket, second string
	reply := func(action, token string) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmFeedOnly, Action: action, RouteHash: token})
	}
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.HP = 100, -1
		for _, event := range []int{4, 69, 70} {
			e.setEventDone(event)
		}
		e.pets.Pets[0] = m
		for i, item := range []int{19624, 19625, 13062} {
			e.inv[data.EquipSlots+i] = w.newItem(g.Items[item])
		}
		var result assistTaskResult
		task, result = w.startAssistTask(e, proto.AssistTaskControl{ID: mmFeedOnly})
		if task == nil {
			t.Error(result)
			return
		}
		w.advanceAssistTask(e, task)
		ticket = task.ticketPrompt
		if task.reason != mmConsent || ticket == "" || task.mm.offer.id != 13062 {
			t.Error("missing flight prompt", task.detail)
		}
	})
	if task == nil || t.Failed() {
		return
	}
	reply("mm-decline", "stale")
	w.Do(func() {
		if task.reason != mmConsent || task.ticketPrompt != ticket {
			t.Error("stale decline revoked the current prompt")
		}
	})
	reply("mm-decline", ticket)
	reply("mm-confirm", ticket)
	w.Do(func() {
		e := w.players[id]
		w.advanceAssistTask(e, task)
		if task.state != "paused" || task.reason != assistReasonUser || task.mm.approved || task.mm.offer != (mmOffer{}) || task.ticketPrompt != "" || task.resume.auto() || !strings.Contains(task.detail, "继续") || !strings.Contains(task.detail, "停止") || e.floor != 1000 || w.countItem(e, 13062) != 1 {
			t.Error("decline failed to leave manual control", task.result())
		}
	})
	// A resume without traveling first needs a completely new approval.
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: ticket})
	w.Do(func() {
		e := w.players[id]
		w.advanceAssistTask(e, task)
		second = task.ticketPrompt
		if task.reason != mmConsent || task.mm.offer.id != 13062 || second == "" || second == ticket || task.confirmTravelTicket || e.floor != 1000 {
			t.Error("inherited prior approval", task.result())
		}
	})
	reply("mm-confirm", ticket)
	reply("mm-decline", ticket)
	w.Do(func() {
		if task.reason != mmConsent || task.ticketPrompt != second {
			t.Error("late reply affected new prompt")
		}
	})
	// A manual move revokes the pending prompt even without a dialog reply.
	w.Move(id, 93, 101, 0)
	reply("mm-confirm", second)
	w.Do(func() {
		e := w.players[id]
		if task.reason != assistReasonUser || task.ticketPrompt != "" || e.floor != 1000 || w.countItem(e, 13062) != 1 {
			t.Error("move failed to revoke", task.result())
		}
		w.placeOnFloor(e, fishingVillage, 48, 48, 0)
	})
	reply("resume", "")
	w.Do(func() {
		e := w.players[id]
		w.advanceAssistTask(e, task)
		if task.reason != mmConsent || task.mm.offer.id != 19625 || task.ticketPrompt == second || w.countItem(e, 19625) != 1 || w.countItem(e, 13062) != 1 {
			t.Error("did not recheck at the new position", task.result())
		}
		ticket = task.ticketPrompt
	})
	reply("mm-decline", ticket)
	reply("stop", "")
	reply("mm-confirm", ticket)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || w.countItem(e, 19625) != 1 || w.countItem(e, 13062) != 1 {
			t.Error("late confirmation after stop")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
