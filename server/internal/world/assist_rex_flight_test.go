package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestRexFromGaruna(t *testing.T)          { replayGarunaRex(t, garunaBon) }
func TestGarunaAfterAntelope(t *testing.T)    { replayGarunaRex(t, antelopeID) }
func TestAntelopeBrothersToMine(t *testing.T) { replayGarunaRex(t, "five-brothers") }
func TestGiiruFive(t *testing.T)              { replayGarunaRex(t, compassWalk) }
func replayGarunaRex(t *testing.T, firstQuest string) {
	full := firstQuest == compassWalk
	fromKui, brothers := firstQuest != garunaBon, full || firstQuest == "five-brothers"
	floor, x, y := 5000, 45, 53
	if full {
		x, y = 47, 32
	} else if brothers {
		floor, x, y = 31706, 20, 5
	}
	for _, ai := range []bool{false, true} {
		t.Run(fmt.Sprint(ai), func(t *testing.T) {
			w, db, g := setup(t)
			if full && os.Getenv("STONEAGE_SHARED_TEST_LIBRARY") == "" {
				t.Skip("requires original script library")
			}
			if fromKui && !(ai && full) {
				gemLibrary(t, w)
			}
			c := newChar(t, db, "ore-mine", floor, x, y)
			id := int(c.ID)
			var prize fiveBrothersReward
			var towerPrize int
			var actorID int64
			verify := func(world *World, e *entity) {
				if e.char.ID != actorID || countItem(e, towerPrize) != 1 {
					t.Errorf("relogin prize %d", towerPrize)
				}
				checkGiiru(t, world, e, "")
				rexEndCheck(t, world, e, 47000)
				checkOreResult(t, world, e, garunaBon)
				antelopeEndGold(t, world, e, 47000)
				checkBrothersPrize(t, world, e, prize)
			}
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			w.Do(func() {
				e := w.players[id]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					if full {
						if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")); err != nil || w.aiActors.activityScripts["five-brothers"] == nil {
							t.Errorf("five brothers missing: %v", err)
							return
						}
						w.Rules.EncounterRate = 1
					}
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
				}
				if fromKui {
					equipGemTraveller(t, w, e)
					removeAntelopeFeather(e)
					for _, ticket := range []int{13065, 13065, 13065, 13067, 13067} {
						w.addItem(e.inv, w.newItem(g.Items[ticket]))
					}
					if brothers {
						w.addItem(e.inv, w.newItem(g.Items[13067]))
						if full {
							actorID = e.char.ID
							w.addItem(e.inv, w.newItem(g.Items[13067]))
							wallClock := w.now
							defer func() { w.now = wallClock }()
							towerPrize, prize = giiruThroughBrothers(t, w, e)
						} else {
							prize = claimBeforeAntelope(t, w, e)
						}
						if t.Failed() {
							return
						}
					}
					if full {
						checkGiiru(t, w, e, antelopeID)
					}
					startHunt := antelopeStart
					if brothers && ai {
						startHunt = startAfterBrothers
					}
					if !startHunt(t, w, e) {
						return
					}
					runGemTest(t, w, e, 0)
					if t.Failed() {
						return
					}
					if e.floor != 30600 || !e.eventDone(54) || !w.hasItem(e, 2551) || w.countItem(e, 13065) != 1 || w.countItem(e, 13067) != 1 {
						t.Errorf("antelope %d items %v", e.floor, residentScriptItemCounts(e))
						return
					}
					w.Rules.EncounterRate = 0
				} else {
					if ai {
						pet := w.petAt(e, e.pets.Battle)
						for pet.Level < 90 {
							if w.petGainExp(e, pet, g.Battle.NextLevelExp(pet.Level)) != 1 {
								t.Error("pet")
								return
							}
						}
						pet.HP = w.petMaxHP(pet)
					}
					w.Rules.EncounterRate = 0
					e.char.Level, e.char.Gold = 95, 50000
					e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
					e.char.HP, e.char.MP = w.maxHPMP(e)
					rexSupplies(w, e)
					w.addItem(e.inv, w.newItem(g.Items[rexFeather]))
				}
				now, clock := w.now(), w.now
				// runGemTest restores the clock after simulating hours of battle.
				if now.Before(e.battleScreenUntil) {
					now = e.battleScreenUntil
				}
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				start := func(a proto.AssistScript) bool {
					if full {
						checkGiiru(t, w, e, a.ID)
					}
					if ai {
						w.chooseResidentIntent(e)
						b := residentSelectedBid(e.aiActor.resident.intent)
						if full {
							if err := w.EnableResidentWorkLedger("on"); err != nil {
								t.Error(err)
							}
							w.observeResidentWorkLedger(e)
							if k := w.actorObservation(e).QuestKnowledge; k == nil || k.Next == "" {
								t.Errorf("missing advice %s", a.ID)
							}
						}
						if b.Quest != a.ID || !w.runResidentScoredAction(e, b) {
							t.Errorf("expected %s got %s %s %s", a.ID, b.Goal, b.Quest, b.Reason)
							return false
						}
						if full {
							w.observeResidentWorkLedger(e)
							if k := w.actorObservation(e).QuestKnowledge; k == nil || k.Next == "" {
								t.Errorf("running advice %s", a.ID)
							}
						}
					} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: a.GoldBudget}); task == nil {
						t.Error(out)
						return false
					}
					return true
				}
				now = now.Add(4 * time.Minute)
				ore, trip := w.oreEntry(e, garunaBon)
				if trip.fromKui != fromKui || ore.Reason != "" {
					t.Error(ore.Reason)
					return
				}
				if !start(ore) {
					return
				}
				advanceOre(t, w, e, 0)
				if t.Failed() {
					return
				}
				checkOreResult(t, w, e, garunaBon)
				now = now.Add(4 * time.Minute)
				w.Rules.EncounterRate = 1
				w.rnd = rand.New(rand.NewPCG(1544, 1))
				a, p := w.rexEntry(e)
				if p != rexFlight || !sameIntSet(a.MaterialIDs, []int{13067, 2536, 2534, 2535, 2533}) {
					t.Errorf("flight at %d: %s %v", e.floor, a.Reason, a.MaterialIDs)
					return
				}
				if !start(a) {
					return
				}
				rexAdvance(t, w, e, rexAccept, 5106)
				if t.Failed() {
					return
				}
				if w.hasItem(e, rexFeather) || e.x != 20 || e.y != 36 {
					t.Error("landing")
				}
				if !ai {
					// No earlier reload may normalize the confirmation for us.
					rexAdvance(t, w, e, rexSwap, 0)
					if !w.hasItem(e, 2536) || !w.hasItem(e, 2534) || w.assistTaskCheckpoint(e, e.assistTask) == nil || !sameIntSet(a.MaterialIDs, []int{13067, 2536, 2534, 2535, 2533}) {
						t.Error("missing swap checkpoint or modified selection")
					}
					return
				}
				rexAdvance(t, w, e, 0, 0)
				rexEndCheck(t, w, e, 47000)
				checkOreResult(t, w, e, garunaBon)
				if fromKui {
					antelopeEndGold(t, w, e, 47000)
					if brothers {
						checkBrothersPrize(t, w, e, prize)
						if full {
							// Read the saved profile before the next live tick can send it home.
							w.saveAIActor(e)
							if !w.Flush(8 * time.Second) {
								t.Error("flush")
								return
							}
							next := New(g, db, slog.Default(), 1)
							defer close(next.saves)
							defer next.Flush(8 * time.Second)
							if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
								t.Error(err)
								return
							}
							a := next.aiActors.profiles[aiCompanionProfiles]
							verify(next, next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y))

						}
					}
				}
			})
			if !ai && !t.Failed() && w.Panics() == 0 {
				<-w.Leave(id, cl)
				if !w.Flush(8 * time.Second) {
					t.Fatal("flush")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				cl = &fakeClient{}
				w.Enter(saved, cl)
				cp := waitAssistCheckpointOffer(t, w, cl)
				if cp == nil || cp.ID != rexID || cp.Step != int(rexSwap) {
					t.Fatalf("swap checkpoint %+v", cp)
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
				exChar(w, id, func(e *entity) {
					if task := e.assistTask; task == nil || task.resumed == nil || task.rex != rexSwap || !sameIntSet(task.start.ConfirmItems, []int{2536, 2534, 2535, 2533}) || w.hasItem(e, rexFeather) {
						t.Error("swap resume")
						return
					}
					rexAdvance(t, w, e, 0, 0)
					rexEndCheck(t, w, e, 47000)
					checkOreResult(t, w, e, garunaBon)
					if fromKui {
						antelopeEndGold(t, w, e, 47000)
						if brothers {
							checkBrothersPrize(t, w, e, prize)
						}
					}
				})
			}
			if full && !ai && !t.Failed() && w.Panics() == 0 {
				<-w.Leave(id, cl)
				if !w.Flush(8 * time.Second) {
					t.Fatal("flush")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, &fakeClient{})
				exChar(w, id, func(e *entity) { verify(w, e) })
			}
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestRexFlightGuards(t *testing.T) {
	for _, change := range []string{"group", "cargo", "product", "progress", "reload"} {
		t.Run(change, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "danna-flight", 31205, 11, 11)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			exChar(w, id, func(e *entity) {
				e.char.Level = 95
				e.char.HP, e.char.MP = w.maxHPMP(e)
				add := func(id int) { w.addItem(e.inv, w.newItem(g.Items[id])) }
				add(2506)
				add(13047)
				if a, _ := w.rexEntry(e); a.Reason == "" {
					t.Error("group feather accepted")
				}
				add(13067)
				add(2414)
				a, _ := w.rexEntry(e)
				if a.Reason != "" || len(a.MaterialIDs) != 5 {
					t.Error(a.Reason)
					return
				}
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: []int{2536, 2534, 2535, 2533}}); task != nil {
					t.Error("missing ticket confirmation")
					return
				}
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: a.MaterialIDs})
				if task == nil {
					t.Error(out)
					return
				}
				if w.assistTaskCheckpoint(e, task) != nil {
					t.Error("saved unspent authorization")
				}
				slot, why := w.rexFlightSlot(e)
				if why != "" {
					t.Error(why)
					return
				}
				switch change {
				case "group":
					e.inv[slot] = nil
				case "cargo":
					add(2609)
				case "product":
					for i, it := range e.inv {
						if it != nil && it.ID == 2506 {
							e.inv[i] = nil
						}
					}
				case "progress":
					e.setEventNow(27)
				}
				w.stepRex(e, task)
				if change == "reload" {
					if task.rex != rexAccept || e.floor != 5106 || w.hasItem(e, 13067) || !w.hasItem(e, 13047) {
						t.Error("wrong flight")
					}
					return
				}
				if task.state != "stopped" || e.floor != 31205 || !w.hasItem(e, 13047) || !w.hasItem(e, 2414) || change != "group" && !w.hasItem(e, 13067) {
					t.Errorf("unsafe %s %s at %d", change, task.state, e.floor)
				}
			})
			if t.Failed() || change != "reload" {
				return
			}
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(saved, cl)
			cp := waitAssistCheckpointOffer(t, w, cl)
			if cp == nil || cp.ID != rexID || cp.Step != int(rexAccept) {
				t.Fatalf("checkpoint %+v", cp)
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			exChar(w, id, func(e *entity) {
				task := e.assistTask
				if task == nil || task.resumed == nil || !sameIntSet(task.start.ConfirmItems, []int{2536, 2534, 2535, 2533}) || e.floor != 5106 || !w.hasItem(e, 13047) || !w.hasItem(e, 2506) || !w.hasItem(e, 2414) {
					t.Error("flight consent leaked or lost inventory")
				}
			})
		})
	}
}

func TestGarunaKuiFlight(t *testing.T) {
	for _, change := range []string{"group", "cargo", "progress", "reload"} {
		t.Run(change, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "kui-flight", 30600, 15, 11)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			exChar(w, id, func(e *entity) {
				e.char.Level, e.char.Gold = 95, 50000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				add := func(id int) { w.addItem(e.inv, w.newItem(g.Items[id])) }
				add(13045)
				if change != "group" {
					add(13065)
					if a, _ := w.oreEntry(e, garunaParu); a.Reason == "" {
						t.Error("missing mirror reward")
					}
				}
				e.setEventDone(54)
				if change == "group" {
					if a, _ := w.oreEntry(e, garunaParu); a.Reason == "" {
						t.Error("accepted group feather")
					}
					add(13065)
				}
				a, r := w.oreEntry(e, garunaParu)
				if a.Reason != "" || !r.fromKui || a.GoldBudget != 3000 || !sameIntSet(a.MaterialIDs, []int{13065, 2499, 2502, 2503, 2504}) {
					t.Errorf("%s %v %d", a.Reason, a.MaterialIDs, a.GoldBudget)
					return
				}
				cmd := proto.AssistTaskControl{ID: a.ID, ConfirmItems: []int{2499, 2502, 2503, 2504}, ConfirmGold: true, GoldLimit: a.GoldBudget}
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Error("missing consent")
					return
				}
				cmd.ConfirmItems = a.MaterialIDs
				task, out := w.startAssistTask(e, cmd)
				if task == nil {
					t.Error(out)
					return
				}
				if w.assistTaskCheckpoint(e, task) != nil {
					t.Error("persisted pending flight")
				}
				slot, why := w.garunaFlightSlot(e)
				if why != "" {
					t.Error(why)
					return
				}
				switch change {
				case "group":
					e.inv[slot] = nil
				case "cargo":
					add(2609)
				case "progress":
					e.setEventNow(24)
				}
				w.stepOre(e, task)
				if !w.hasItem(e, 13045) || e.char.Gold != 50000 {
					t.Error("spent group ticket or gold")
				}
				if change == "reload" {
					if e.floor != 5000 || e.x != 45 || e.y != 53 || w.hasItem(e, 13065) || w.assistTaskCheckpoint(e, task) == nil || len(a.MaterialIDs) != 5 {
						t.Error("landing or checkpoint")
					}
					return
				}
				if task.state != "stopped" || e.floor != 30600 || change != "group" && !w.hasItem(e, 13065) {
					t.Error("unexpected flight")
				}
			})
			if change == "reload" && !t.Failed() && w.Panics() == 0 {
				<-w.Leave(id, cl)
				if !w.Flush(8 * time.Second) {
					t.Fatal("flush")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				cl = &fakeClient{}
				w.Enter(saved, cl)
				if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != garunaParu {
					t.Fatalf("checkpoint %+v", cp)
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
				exChar(w, id, func(e *entity) {
					if task := e.assistTask; task == nil || task.resumed == nil || task.ore == nil || task.ore.fromKui || !sameIntSet(task.start.ConfirmItems, []int{2499, 2502, 2503, 2504}) || !w.hasItem(e, 13045) || w.hasItem(e, 13065) {
						t.Error("flight consent on resume")
					}
				})
			}
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
