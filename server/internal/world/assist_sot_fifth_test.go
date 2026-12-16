package world

import (
	"fmt"
	"os"
	"sa/server/internal/proto"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSOTDFifth(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, ai := range []bool{false, true} {
		for _, fly := range []bool{false, true} {
			t.Run(fmt.Sprintf("resident=%t/flight=%t", ai, fly), func(t *testing.T) {
				w, db, g := setup(t)
				c := newChar(t, db, "sotfive", 10404, 36, 7)
				id := int(c.ID)
				cl := &fakeClient{}
				if !ai {
					w.Enter(c, cl)
				}
				w.Do(func() {
					e := w.players[id]
					if ai {
						e = arrivalHunter(t, w, arrivalTarget{floor: 10404, x: 36, y: 7})
					}
					if _, err := w.LoadAIResidentScripts(path); err != nil {
						t.Error(err)
						return
					}
					e.char.Level = 90
					e.char.HP, e.char.MP = w.maxHPMP(e)
					gold := e.char.Gold
					w.addItem(e.inv, w.newItem(g.Items[2579]))
					if ai || fly {
						w.addItem(e.inv, w.newItem(g.Items[13050]))
					}
					if fly {
						w.addItem(e.inv, w.newItem(g.Items[13070]))
					}
					w.itemsChanged(e)
					now := w.now()
					w.now = func() time.Time { return now }
					w.Rules.EncounterRate = 0
					const name = sotPrefix + "D-5"
					if !w.sotOutReady(e) || !w.sotFifthReady() {
						t.Errorf("handoff unavailable out=%t fifth=%t", w.sotOutReady(e), w.sotFifthReady())
						return
					}
					if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: name, ConfirmItems: []int{2579}}); task != nil {
						t.Error("unconfirmed")
						return
					}
					floors := []int{e.floor}
					run := func(leg string, items ...int) bool {
						walk := leg != name
						var task *playerAssistTask
						if ai {
							w.chooseResidentIntent(e)
							bid := residentSelectedBid(e.aiActor.resident.intent)
							if walk && sotWalkForBid(bid.Quest) != leg || !walk && bid.Quest != name || !w.stepResidentSelectedSkill(e) {
								t.Errorf("choice for %s at %d (%d,%d) got %s last %s", leg, e.floor, e.x, e.y, bid.Quest, e.aiActor.resident.lastScript)
								return false
							}
							if walk && e.aiActor.resident.script == nil {
								t.Error("no walk")
								return false
							}
							task = e.assistTask
						} else {
							var res any
							task, res = w.startAssistTask(e, proto.AssistTaskControl{ID: leg, ConfirmItems: items})
							if task == nil {
								t.Errorf("start %s %+v", leg, res)
								return false
							}
						}
						if task == nil && !walk {
							t.Error("no quest")
							return false
						}
						for i := 0; i < 2500; i++ {
							now = now.Add(300 * time.Millisecond)
							e.stepTokens = StepBurst
							if ai && walk {
								if e.aiActor.resident.script == nil {
									break
								}
								w.stepResidentScript(e)
							} else {
								if task.state != "running" {
									break
								}
								w.advanceAssistTask(e, task)
								if ai {
									w.stepResidentSharedAssist(e)
								}
							}
							if e.floor != floors[len(floors)-1] {
								floors = append(floors, e.floor)
							}
						}
						if task != nil && task.state != "done" {
							t.Errorf("run %s at %d (%d,%d) %+v", leg, e.floor, e.x, e.y, task.result())
							return false
						}
						return true
					}
					if fly {
						if !run(name, 2579, 13070) || e.floor != 1400 || e.x != 74 || e.y != 104 {
							t.Error("flight")
							return
						}
					} else if !strings.Contains(w.sotEntry(e).Reason, "出井到卡坦") || !run(sotDOut) || e.floor != 1400 || e.x != 72 || e.y != 98 {
						t.Errorf("out at %d (%d,%d) %+v", e.floor, e.x, e.y, w.sotEntry(e))
						return
					}
					if countItem(e, 2579) != 1 || !strings.Contains(w.sotEntry(e).Reason, "卡坦村到第五站") || !run(sotDFifth) || !nearSOT(e, sotStops[1][5], 1) || !run(name, 2579) {
						t.Errorf("fifth at %d (%d,%d) %+v", e.floor, e.x, e.y, w.sotEntry(e))
						return
					}
					want := []int{10404, 10402, 10407, 10408, 1400, 100}
					if fly {
						want = []int{10404, 1400, 100}
					}
					if !slices.Equal(floors, want) || e.char.Gold != gold || countItem(e, 2579) != 0 || countItem(e, 2580) != 1 || countItem(e, 13070) != 0 || (ai || fly) && countItem(e, 13050) != 1 || w.sotEntry(e).ID != sotPrefix+"D-6" {
						t.Errorf("handoff %v %+v", floors, w.sotEntry(e))
					}
					if ai {
						w.saveAIActor(e)
					}
				})
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("D5 failed")
				}
				if ai {
					flushSaves(w)
					next := New(g, db, w.log, 1)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Fatal(err)
					}
					next.EnableAIResidentExpeditions()
					a := next.aiActors.profiles[aiCompanionProfiles]
					e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
					if e.floor != 100 || countItem(e, 2580) != 1 || next.sotEntry(e).ID != sotPrefix+"D-6" {
						t.Error("resident handoff")
					}
				} else {
					<-w.Leave(id, cl)
					saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					w.Enter(saved, cl)
					w.Do(func() {
						e := w.players[id]
						if e.floor != 100 || countItem(e, 2580) != 1 || w.sotEntry(e).ID != sotPrefix+"D-6" {
							t.Error("player handoff")
						}
					})
				}
			})
		}
	}
}

func TestSOTDFifthDeparture(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "fifthstop", 10404, 36, 7)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		r := arrivalHunter(t, w, arrivalTarget{floor: 10404, x: 36, y: 7})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		for _, actor := range []*entity{r, e} {
			actor.char.Level = 90
			actor.char.HP, actor.char.MP = w.maxHPMP(actor)
			for _, id := range []int{2579, 13050} {
				w.addItem(actor.inv, w.newItem(g.Items[id]))
			}
			w.itemsChanged(actor)
		}
		w.aiActors.activeScriptTrials = 6
		if _, v := w.residentSOT(r); v != 0 {
			t.Error("no slot")
		}
		w.Rules.EncounterRate = 0
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 24 && nearSOT(r, sotStops[1][4], 4); i++ {
			now = now.Add(time.Second)
			r.stepTokens = StepBurst
			w.walkAIResident(r, aiWaypoint{x: 29, y: 8})
		}
		if nearSOT(r, sotStops[1][4], 4) || r.floor != 10404 {
			t.Errorf("waiting position %d (%d,%d)", r.floor, r.x, r.y)
			return
		}
		w.aiActors.activeScriptTrials = 0
		w.addItem(r.inv, w.newItem(g.Items[13070]))
		w.itemsChanged(r)
		w.chooseResidentIntent(r)
		if residentSelectedBid(r.aiActor.resident.intent).Quest != sotOutQuest || !w.stepResidentSelectedSkill(r) || r.aiActor.resident.script == nil || countItem(r, 13070) != 1 {
			t.Error("failed to rejoin free walk")
		}
		a := w.sotEntry(e)
		if !sameIntSet(a.MaterialIDs, []int{2579, 13050}) || len(a.Materials) != 1 || !strings.Contains(a.Materials[0], "全体") {
			t.Errorf("group fee %+v", a)
			return
		}
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs})
		if task == nil {
			t.Errorf("flight %+v", res)
			return
		}
		p := w.importedAssistRoutes[sotDFifth].program
		old := p.Code
		p.Code = append(slices.Clone(old), []string{"end"})
		defer func() { p.Code = old }()
		w.advanceAssistTask(e, task)
		if task.state != "stopped" || e.floor != 10404 || countItem(e, 13050) != 1 || countItem(e, 2579) != 1 {
			t.Errorf("stale walk %+v", task.result())
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

// Do not explicitly save before reloading. Test exactly what the automatic
// exit save records, especially at the two-way door on (44,16).
func TestSOTDFifthExitReload(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, mode := range []string{"return", "Katan", "alternate"} {
		flight := mode != "return"
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			from := arrivalTarget{floor: 10404, x: 36, y: 7}
			target, leg := 10402, sotDOut
			if flight {
				from = arrivalTarget{floor: 1400, x: 74, y: 104}
				target, leg = 100, sotDFifth
				if mode == "alternate" {
					w.Enter(newChar(t, db, "occupant", 1400, 71, 116), &fakeClient{})
				}
			}
			var travel string
			if mode == "alternate" {
				travel = os.Getenv("STONEAGE_TEST_RESIDENT_TRAVEL")
				if travel == "" {
					// Relevant entry from docs/居民流程/脚本索引.json, checked against the real warp table by the production loader.
					travel = t.TempDir() + "/travel.json"
					if err := os.WriteFile(travel, []byte(`{"files":[{"native_warp_hints":[{"floor":1400,"at":[72,116],"to_floor":100,"landing":[260,171]}]}]}`), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			w.Do(func() {
				e := arrivalHunter(t, w, from)
				if mode == "alternate" {
					if n, err := w.LoadResidentScriptTravel(travel); n < 1 || err != nil {
						t.Errorf("script travel %d %v", n, err)
						return
					}
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.addItem(e.inv, w.newItem(g.Items[2579]))
				w.itemsChanged(e)
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				w.chooseResidentIntent(e)
				if sotWalkForBid(residentSelectedBid(e.aiActor.resident.intent).Quest) != leg || !w.stepResidentSelectedSkill(e) {
					t.Error("walk choice")
					return
				}
				for i := 0; i < 600 && e.floor == from.floor; i++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.stepResidentScript(e)
				}
				if mode == "alternate" && (e.x != 260 || e.y != 171) {
					t.Error("did not use alternate entrance")
				}
				if e.floor != target {
					t.Errorf("exit %d", e.floor)
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("departure failed")
			}
			flushSaves(w)
			next := New(g, db, w.log, 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			next.EnableAIResidentExpeditions()
			if _, err := next.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			a := next.aiActors.profiles[aiCompanionProfiles]
			e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
			if e.floor != target || countItem(e, 2579) != 1 || !next.resumeResidentScript(e) {
				t.Fatalf("resume %d (%d,%d)", e.floor, e.x, e.y)
			}
			r := e.aiActor.resident
			run := r.script
			if run == nil || run.entryID != leg || run.pc >= len(run.script.Code) || run.script.Code[run.pc][0] != "waitmap" {
				t.Fatal("wrong exit cursor")
			}
			now := next.now()
			next.now = func() time.Time { return now }
			next.Rules.EncounterRate = 0
			for i := 0; i < 1600 && r.script != nil; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				next.stepResidentScript(e)
				if e.floor == from.floor {
					t.Fatal("replayed reverse exit")
				}
			}
			if r.script != nil || countItem(e, 2579) != 1 || flight && !nearSOT(e, sotStops[1][5], 1) || !flight && (e.floor != 1400 || e.x != 72 || e.y != 98) {
				t.Fatalf("stopped %d (%d,%d)", e.floor, e.x, e.y)
			}
		})
	}
}
