package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestMarefiaHuntRoad(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, true)
	for key, s := range mmHunts {
		t.Run(key, func(t *testing.T) {
			d := w.importedAssistRoutes[key]
			if d.script == nil {
				t.Fatalf("missing %s gate=%v road=%v", key, s.keeper(w) != nil, w.importedAssistRoutes[s.road].program != nil)
			}
			c := newChar(t, db, key, d.program.Floor, d.program.Anchor[0], d.program.Anchor[1])
			cl := &fakeClient{}
			w.Enter(c, cl)
			id := int(c.ID)
			w.Do(func() {
				e := w.players[id]
				e.char.Level = s.Gate.MinLevel
				blocked := func(reason string) {
					if code, _ := w.script2StartBlock(e, d, true); code == "" {
						t.Errorf("bypassed %s", reason)
					}
				}
				e.inv = &inventory{}
				e.inv[9] = w.newItem(g.Items[19624])
				blocked("rite")
				e.setEventDone(4)
				e.char.Level--
				blocked("level")
				e.char.Level++
				e.party = &party{}
				blocked("party")
				e.party = nil
				necklace := e.inv[9]
				e.inv[9] = nil
				blocked("necklace")
				e.inv[9] = necklace
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 500, 300, 300, 160
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.char.Gold = 1000
			})
			var task *playerAssistTask
			var now time.Time
			w.Do(func() {
				e := w.players[id]
				w.Rules.EncounterRate = 1
				w.rnd = rand.New(rand.NewPCG(2219, 7))
				now = w.now()
				w.now = func() time.Time { return now }
				task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: key})
			})
			if task == nil {
				t.Fatal("start")
			}
			checked := false
			for i := 0; i < 4000; i++ {
				fighting, stop := false, false
				w.Do(func() {
					e := w.players[id]
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					if e.fight == nil {
						if !checked && e.floor == s.Gate.Floor && chebyshev(e, s.keeper(w)) == 1 {
							necklace := e.inv[9]
							e.inv[9] = nil
							w.advanceAssistTask(e, task)
							e.inv[9] = necklace
							if e.floor != s.Gate.Floor {
								t.Error("crossed without necklace")
							}
							if task.state == "paused" {
								checked = true
								w.resumePlayerAssistTask(e, task, "恢复任务项链")
							}
						} else {
							w.advanceAssistTask(e, task)
						}
					}
					fighting = e.fight != nil
					stop = task.state != "running"
				})
				if fighting {
					w.BattleCommand(id, "escape", -1, -1)
				}
				if stop {
					break
				}
			}
			w.Do(func() {
				e := w.players[id]
				if !checked || task.state != "done" || e.floor != s.Floor || e.x != s.X || e.y != s.Y || e.char.Gold != 1000 {
					t.Errorf("gate checked=%v at %d (%d,%d) %+v", checked, e.floor, e.x, e.y, task.result())
				}
			})
			if t.Failed() {
				return
			}
			// Replay the real encounter tables with a strong character and a fixed
			// random stream. Send player commands until a drop or the fixture limit.
			w.Do(func() { w.Rules.EncounterRate = 1; w.rnd = rand.New(rand.NewPCG(2219, 1)) })
			for i := 0; i < 96; i++ {
				done := false
				w.Do(func() {
					e := w.players[id]
					done = w.hasItem(e, s.Item)
					if !done {
						for n := 0; n < 300 && e.fight == nil; n++ {
							w.rollEncounter(e)
						}
						if e.fight == nil {
							t.Error("no encounter")
						}
					}
				})
				if done || t.Failed() {
					break
				}
				for turn := 0; turn < 80; turn++ {
					target := -1
					w.Do(func() {
						if e := w.players[id]; e.fight != nil {
							target, _ = trainingAim(e)
						}
					})
					if target < 0 {
						break
					}
					w.BattleCommand(id, "attack", target, -1)
				}
				cl.take()
			}
			w.Do(func() {
				w.Rules.EncounterRate = 0
				e := w.players[id]
				t.Logf("pre-save stone=%d space=%d hp=%d", w.countItem(e, s.Item), w.freeBagSlots(e), e.char.HP)
			})
			w.Leave(id, cl)
			flushSaves(w)
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			w.Do(func() {
				e := w.players[id]
				if !w.hasItem(e, s.Item) || !w.hasItem(e, 19624) {
					t.Error("missing stone or necklace after relog")
				}
			})
		})
	}
}

func TestMarefiaHuntResident(t *testing.T) {
	for key, s := range mmHunts {
		t.Run(key, func(t *testing.T) {
			// Each seed is an independent outing with normal encounters and
			// combat. A second fixture starts with a reserved stone.
			collected := false
			for seed := uint64(1); seed <= 12 && !collected; seed++ {
				w, _, g := setup(t)
				loadSealLibrary(t, w, true)
				w.Do(func() {
					d := w.importedAssistRoutes[key]
					if d.program == nil {
						t.Error("missing")
						return
					}

					a := w.aiActors.profiles[aiCompanionProfiles]
					a.char.Level = 79
					e := w.placeAIActor(a, d.program.Floor, d.program.Anchor[0], d.program.Anchor[1])
					e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 600, 600, 600, 300
					e.char.HP, e.char.MP = w.maxHPMP(e)
					e.inv = &inventory{}
					e.pets = parsePets("")
					p := w.petFromEnemy(g.Battle.Enemies[1479])
					p.Owner = e.char.ID
					p.Level = 65
					p.Alloc = [4]int{40, 40, 40, 40}
					w.addPet(e, p)
					for _, flag := range []int{4, 69, 70} {
						e.setEventDone(flag)
					}
					e.inv[9] = w.newItem(g.Items[19624])
					w.Rules.EncounterRate = 1
					now := w.now()
					w.now = func() time.Time { return now }
					w.rnd = rand.New(rand.NewPCG(2219, seed))
					p.Level = 74
					if s.needsGrowth(e) || s.wanted(w, e) {
						t.Error("past feeding limit")
					}
					p.Level = 65
					p.Alloc[s.stat] = 50
					if s.wanted(w, e) {
						t.Error("full growth still wanted")
					}
					p.Alloc[s.stat] = 40
					e.inv[10] = w.newItem(g.Items[19629])
					if s.wanted(w, e) {
						t.Error("held necklace")
					}
					e.inv[10] = nil
					if s.Item != 19625 {
						e.inv[10] = w.newItem(g.Items[19625])
						if s.wanted(w, e) {
							t.Error("earlier stone wins")
						}
						e.inv[10] = nil
					}
					before := 0
					if seed > 1 {
						e.inv[10] = w.newItem(g.Items[s.Item])
						before = 1
					}
					choice, score := w.residentScriptOffer(e, w.residentDecisionState(e))
					if choice == nil || choice.ID != key {
						got := "none"
						_, b := w.residentScriptPreparation(e, d.program)
						t.Logf("trial=%t starts=%v rebirth=%t block=%+v", residentScriptTrialReady(d.program), w.aiActors.scripts[key] != nil, w.fixedResidentReadyForRebirth(e), b)
						if choice != nil {
							got = choice.ID
						}
						t.Errorf("offer %s %v wanted=%v ready=%v departure=%s", got, score, s.wanted(w, e), w.residentScriptReady(e, d.program), w.arrivalDeparture(e, d.program))
						return
					}
					if why := w.arrivalDeparture(e, choice); why != "" {
						t.Errorf("departure: %s", why)
						return
					}
					if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: choice.ID}) {
						t.Error("bid rejected")
						return
					}
					r := a.resident
					run := r.script
					if run == nil {
						t.Errorf("no run %s", a.goal)
						return
					}
					for i := 0; i < 4000 && r.script != nil; i++ {
						now = now.Add(300 * time.Millisecond)
						e.stepTokens = StepBurst
						w.stepResidentScript(e)
						for turn := 0; turn < 80 && e.fight != nil; turn++ {
							w.aiBattleCommands(e)
							if e.fight != nil {
								w.tryResolve(e.fight.room)
							}
						}
					}
					j := run.arrival
					if j == nil || !j.at(e) || run.huntBattles < 1 || run.huntBattles > 12 || r.script != nil || e.fight != nil {
						t.Errorf("incomplete hunt at %d (%d,%d) pc=%d battles=%d", e.floor, e.x, e.y, run.pc, run.huntBattles)
						return
					}
					got := w.countItem(e, s.Item)
					collected = got >= 2
					t.Logf("seed=%d battles=%d before=%d received=%d held=%d", seed, run.huntBattles, before, j.received, got)
					if j.need != 2-before || j.received != got-before || r.scriptExperience[key].Useful != collected || !collected && run.huntBattles != 12 {
						t.Error("wrong credit or stopping point")
					}
					if collected && s.wanted(w, e) {
						t.Error("already has spare")
					}
				})
				if t.Failed() {
					return
				}
			}
			if !collected {
				t.Error("no successful outing")
			}
		})
	}
}
