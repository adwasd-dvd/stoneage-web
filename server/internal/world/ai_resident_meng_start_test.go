package world

import (
	"log/slog"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestNorth34Resident(t *testing.T)      { north34Resident(t, false, false) }
func TestNorth34SadonResident(t *testing.T) { north34Resident(t, true, false) }
func TestNorth34MailResident(t *testing.T)  { north34Resident(t, true, true) }
func north34Resident(t *testing.T, onward, mail bool) {
	north34Journey(t, onward, mail, "", 125, 2006, 7119, 7203, 7305, 7407)
}

func TestNorth34ResidentThroughFlower(t *testing.T) {
	north34Journey(t, true, true, "", 70, 2006)
}

func TestNorth34ResidentThroughAbu(t *testing.T) {
	for _, line := range []string{"C", "D"} {
		t.Run(line, func(t *testing.T) { north34Journey(t, true, true, line, 70, 2006) })
	}
}

func north34Journey(t *testing.T, onward, mail bool, line string, level int, homes ...int) {
	for _, home := range homes {
		t.Run(strconv.Itoa(home), func(t *testing.T) {
			g := testWorldGame(t)
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "north.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			var w *World
			var e *entity
			reload := func() {
				t.Helper()
				first := w == nil
				if !first {
					if e.floor != 1100 {
						w.saveAIActor(e)
					}
					if !w.Flush(8 * time.Second) {
						t.Fatal("save")
					}
				}
				next := New(g, db, slog.Default(), 1)
				t.Cleanup(func() { next.Flush(8 * time.Second); close(next.saves) })
				w = next
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				// Match saserver. Loading the roster replaces its script index.
				gemLibrary(t, w)
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				if first {
					if mail {
						p.resident.disposition.Style = "做任务"
						p.resident.disposition.Risk = 0
					}
					if home == 2006 {
						w.placeAIActor(p, 2000, 62, 58)
					} else {
						for _, h := range g.Elders {
							if h.Floor == home {
								w.placeAIActor(p, home, h.X, h.Y)
								break
							}
						}
					}
				} else {
					w.startAIResident(p)
				}
				e = p.entity
				if e == nil {
					t.Fatal("missing resident")
				}
			}
			reload()
			flower := level < 80
			supply := line != ""
			if flower {
				equipGemTravellerAt(t, w, e, level, []int{190, 890, 1090})
				if supply {
					// Line C starts with a prior dragon completion. Never change branches during the journey.
					if line == "C" {
						e.setEventDone(17)
					}
					// Reserve space for the additional incidental drop on the
					// legal mine path and eight free slots after the exchange.
					for range 3 {
						slot := residentFreightFeatherItemSlot(e, 1507)
						if slot < 0 {
							t.Fatal("missing initial medicine")
						}
						e.inv[slot] = nil
					}
				}
				e.char.SavePoints = 3
			} else {
				equipGemTraveller(t, w, e)
			}
			removeAntelopeFeather(e)
			e.char.Elder, e.char.Hometown = -1, 1
			if home != 2006 {
				for id, h := range g.Elders {
					if h.Floor == home {
						e.char.Elder = id
						break
					}
				}
			}
			if h := w.elderPos(e); h.Floor != home {
				t.Fatalf("record %d", h.Floor)
			}
			for _, id := range []int{13066, 13061, 13062, 13072, 13070} {
				e.char.Pool = poolString(append(parsePool(e.char.Pool), w.newItem(g.Items[id])))
			}
			extra := 0
			if onward {
				w.petAt(e, e.pets.Battle).VariableAI = 10000
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				ids := []int{13062, 13068}
				if home != 2006 {
					ids = append([]int{13062}, ids...)
				}
				if mail {
					ids = append(ids, 13072, 13061)
				}
				extra = len(ids)
				for _, id := range ids {
					e.char.Pool = poolString(append(parsePool(e.char.Pool), w.newItem(g.Items[id])))
				}
			}
			advance := func(quest string, done func() bool) {
				t.Helper()
				now := w.now()
				w.now = func() time.Time { return now }
				selected := false
				for range 180 {
					now = now.Add(time.Second)
					e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					selected = selected || residentSelectedBid(e.aiActor.resident.intent).Quest == quest
					if done() {
						break
					}
				}
				if !selected || !done() {
					t.Fatalf("%s selected %v at %d %d,%d pool %d goal %s bid %s", quest, selected, e.floor, e.x, e.y, len(parsePool(e.char.Pool)), e.aiActor.goal, residentSelectedBid(e.aiActor.resident.intent).Quest)
				}
				reload()
			}
			advance(mineDeparture, func() bool { return w.hasItem(e, 13061) })
			advance(mineDeparture, func() bool { return e.floor == 1000 })
			if len(parsePool(e.char.Pool)) != 4+extra || e.char.Gold != 50000 || w.hasItem(e, 13061) {
				t.Fatal("mine flight")
			}
			if !mineStart(t, w, e) {
				return
			}
			if runGemTest(t, w, e, 0) != 1 {
				t.Fatal("rock")
			}
			mineEnd(t, w, e)
			reload()
			if flower {
				if w.residentHuntEquipped(e) {
					t.Fatal("qualified for fire hunt")
				}
				reject := func() {
					t.Helper()
					if w.planMengDeparture(e).value > 0 {
						t.Fatal("unsafe Meng trip")
					}
				}
				body := e.inv[data.SlotBody]
				e.inv[data.SlotBody] = nil
				reject()
				e.inv[data.SlotBody] = body
				pet := w.petAt(e, e.pets.Battle)
				hp := pet.HP
				pet.HP = hp / 2
				reject()
				pet.HP = hp
				e.setEventNow(69)
				reject()
				e.clearEvent(69)
			}
			if w.planMengDeparture(e).value <= 0 {
				t.Fatalf("no trip at %d home %d free %d HP %d ready %v equipped %v", e.floor, w.elderPos(e).Floor, w.freeBagSlots(e), e.char.HP, w.residentIslandQuestReady(e), w.residentHuntEquipped(e))
			}
			if !onward {
				checkMengDepartureGuards(t, w, e, home)
			}
			for _, ticket := range []int{13062, 13072, 13070} {
				advance(mengDeparture, func() bool { return w.hasItem(e, ticket) })
				if w.countItem(e, ticket) != 1 || e.char.Gold != 49000 {
					t.Fatal("draw reload", ticket)
				}
				if ticket == 13062 && onward && home != 2006 {
					advance(mengDeparture, func() bool { return w.countItem(e, 13062) == 2 })
				}
			}
			if !onward && home != 2006 {
				e.char.Gold = w.residentProtectedGold(e) + 1999
				if w.stepMengDeparture(e) || e.floor != home || w.countItem(e, 13062) != 1 {
					t.Fatal("stale funding")
				}
				e.char.Gold = 49000
			}
			advance(mengDeparture, func() bool { return e.floor == 2000 })
			cost := 0
			if !onward && home != 2006 {
				cost = 2000
			}
			if a := w.mengEntry(e); a.GoldBudget != cost || a.Reason != "" {
				t.Fatalf("budget %d %s", a.GoldBudget, a.Reason)
			}
			if !mengStart(t, w, e) {
				return
			}
			if runGemTest(t, w, e, 0) != 2 {
				t.Error("guards")
			}
			reload()
			checkNorth34End(t, w, e, 49000-cost, onward, mail)
			if !onward {
				return
			}
			checkSadonDepartureGuards(t, w, e)
			if w.planSadonDeparture(e).value <= 0 {
				pet := w.petAt(e, e.pets.Battle)
				hp, _ := w.maxHPMP(e)
				t.Fatal("no Sadon plan", e.floor, e.char.HP, hp, pet.HP, w.petMaxHP(pet), w.petLoyalty(e, pet), w.freeBagSlots(e), w.residentReadyForDangerRetry(e), w.residentIslandQuestReady(e))
			}
			advance(sadonDeparture, func() bool { return w.hasItem(e, 13062) })
			advance(sadonDeparture, func() bool { return w.hasItem(e, 13068) })
			advance(sadonDeparture, func() bool { return e.floor == 1100 })
			north34Sadon(t, w, e)
			reload()
			north34EndSadon(t, w, e, 49000, mail)
			if !mail {
				return
			}
			checkMailGuards(t, w, e)
			if w.planMarjuDeparture(e, w.residentDecisionState(e)).value <= 0 {
				t.Fatal("no offer to deliver mail after Sadon")
			}
			advance(marjuApproachID, func() bool { return w.hasItem(e, 13072) })
			advance(marjuApproachID, func() bool { return !w.hasItem(e, 13062) })
			advance(marjuApproachID, func() bool { return w.hasItem(e, 13061) })
			advance(marjuApproachID, func() bool { return e.floor == 1300 })
			if e.char.Gold != 48950 {
				t.Fatal("fee", e.char.Gold)
			}
			startNorthMail(t, w, e)
			reload()
			finishNorthMail(t, w, e)
			reload()
			fare := boolInt(flower) * 2000
			checkNorthMail(t, w, e, 46950-fare, flower)
			if t.Failed() || !startNorthAxe(t, w, e) {
				return
			}
			reload()
			if !playYam(t, w, e) {
				return
			}
			reload()
			checkNorthAxe(t, w, e, 42950-fare)
			if flower {
				now := w.now()
				w.now = func() time.Time { return now }
				selected := false
				depleted, landed := false, false
				for i := 0; i < 900 && (!e.eventDone(2) || e.aiActor.resident.script != nil); i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					w.stepAIResident(e)
					selected = selected || residentSelectedBid(e.aiActor.resident.intent).Quest == flowerDeparture
					if e.floor == 1000 && e.eventDone(2) && w.countItem(e, 2415) == 1 {
						landed = true
						if !supply {
							// Preserve the original save boundary before the activity wraps up.
							reload()
							if e.floor != 1000 || !e.eventDone(2) || w.countItem(e, 2415) != 1 || w.hasItem(e, 2414) || w.hasItem(e, 13061) || e.char.Gold != 40950 || !w.hasItem(e, 2448) || w.planFlowerDeparture(e).value > 0 || !selected {
								t.Fatal("lost flower in Sa")
							}
							return
						}
					}
					// Simulate MP depletion only once, after accepting the job and flying to Sa.
					if supply && !depleted && e.floor == 1000 && e.eventNow(2) && !e.eventDone(2) {
						// This leg exercises the MP-only supply trip. Treat injuries
						// from the preceding journey with carried medicine first.
						for range data.ItemSlots {
							if !w.recoverSceneryTeam(e) {
								break
							}
						}
						if !sotBattle.ready(w, e) {
							pet := w.petAt(e, e.pets.Battle)
							hp, _ := w.maxHPMP(e)
							t.Fatal("unready for Abu", e.char.HP, hp, pet.HP, w.petMaxHP(pet), w.petLoyalty(e, pet))
						}
						depleted = true
						e.char.MP = 0
					}
				}
				if !landed || !selected || !e.eventDone(2) || e.aiActor.resident.script != nil || depleted != supply {
					t.Fatal("exchange", e.floor, e.aiActor.goal, residentScriptItemCounts(e))
				}
				reload()
				if e.floor != 2006 || !e.eventDone(2) || w.countItem(e, 2415) != 1 || w.hasItem(e, 2414) || w.hasItem(e, 13061) || e.char.Gold != 40950 || !w.hasItem(e, 2448) || w.planFlowerDeparture(e).value > 0 {
					t.Fatal("lost flower", e.floor, e.char.Gold, residentScriptItemCounts(e))
				}
				north34SpringAndTour(t, w, e, line, func() (*World, *entity) { reload(); return w, e })
				return
			}
			if w.planFlowerDeparture(e).value > 0 {
				t.Error("spent island shell")
			}
			checkNorthWell(t, w, e)
			if !t.Failed() {
				reload()
				if e.floor != 1400 || e.char.Gold != 42950 || w.hasItem(e, 11950) || !w.hasItem(e, 2448) {
					t.Error("resident changed on return")
				}
			}
		})
	}
}

func checkMengDepartureGuards(t *testing.T, w *World, e *entity, home int) {
	t.Helper()
	reject := func(reason string) {
		before, gold := e.char.Pool, e.char.Gold
		if w.planMengDeparture(e).value > 0 || w.stepMengDeparture(e) || e.floor != 10605 || e.char.Pool != before || e.char.Gold != gold {
			t.Fatal(reason)
		}
	}
	orig := e.char.Pool
	pool := parsePool(orig)
	e.char.Pool = poolString(pool[:3])
	reject("missing last ticket")
	pool[1].Pile = 2
	e.char.Pool = poolString(append(pool, w.newItem(w.game.Items[13062])))
	reject("first entry stacked")
	e.char.Pool = orig
	if home != 2006 {
		e.char.Gold = 1999
		reject("flight consumes return ticket")
		e.char.Gold = 49000
	}
	bag := *e.inv
	for _, id := range []int{1528, 2609, 2704, 2581, 2687} {
		if w.addItem(e.inv, w.newItem(w.game.Items[id])) < 0 {
			t.Fatal("setup")
		}
		reject("flight hazard")
		*e.inv = bag
	}
	for w.freeBagSlots(e) > 4 {
		if w.addItem(e.inv, w.newItem(w.game.Items[1507])) < 0 {
			t.Fatal("fill")
		}
	}
	reject("insufficient space for tickets and stones")
	*e.inv = bag
}

// A single flight consumes one unit in the bag. A withdrawal, by
// contrast, moves a complete deposit row.
func TestNorth34MarinaReturnFare(t *testing.T) {
	for _, stack := range []bool{true, false} {
		t.Run(strconv.FormatBool(stack), func(t *testing.T) {
			g := testWorldGame(t)
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "fare.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			w := New(g, db, slog.Default(), 1)
			defer close(w.saves)
			defer w.Flush(8 * time.Second)
			gemLibrary(t, w)
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			w.EnableAIResidentExpeditions()
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 7119, 15, 8)
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			for _, id := range []int{2474, 13070, 13072} {
				if w.addItem(e.inv, w.newItem(g.Items[id])) < 0 {
					t.Fatal("setup")
				}
			}
			e.char.Gold = w.residentProtectedGold(e)
			gold := e.char.Gold
			ticket := func() *Item { return w.newItem(g.Items[13062]) }
			if stack {
				it := ticket()
				it.Pile = 2
				if !g.Items[13062].CanPile || w.addItem(e.inv, it) < 0 {
					t.Fatal("stack setup")
				}
			} else {
				e.char.Pool = poolString([]*Item{ticket(), ticket()})
				for i := 1; i <= 2; i++ {
					if !w.stepMengDeparture(e) || e.floor != 7119 || w.countItem(e, 13062) != i || len(parsePool(e.char.Pool)) != 2-i {
						t.Fatalf("draw %d", i)
					}
				}
			}
			if w.planMengDeparture(e).value <= 0 || w.countItem(e, 13062) != 2 {
				t.Fatal("preview changed tickets")
			}
			if !w.stepMengDeparture(e) || e.floor != 2000 || w.countItem(e, 13062) != 1 || e.char.Gold != gold {
				t.Fatal("flight")
			}
			if a, v := w.residentMeng(e); v <= 0 || a.GoldBudget != 0 {
				t.Fatalf("unnecessary purchase %d %s", a.GoldBudget, a.Reason)
			}
		})
	}
}

func checkSadonDepartureGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	reject := func(reason string) {
		t.Helper()
		floor, pool, gold := e.floor, e.char.Pool, e.char.Gold
		if w.stepSadonDeparture(e) || floor != e.floor || pool != e.char.Pool || gold != e.char.Gold {
			t.Fatal("unsafe Sadon trip", reason)
		}
	}
	original := e.char.Pool
	pool := parsePool(original)
	e.char.Pool = poolString(pool[:2])
	reject("missing Kao ticket")
	e.char.Pool = poolString([]*Item{pool[0], pool[2]})
	reject("missing Marina ticket")
	e.char.Pool = original
	e.clearEvent(11)
	reject("missing reward")
	e.setEventDone(11)
	e.setEventDone(13)
	reject("already delivered")
	e.clearEvent(13)
	bag := *e.inv
	for w.freeBagSlots(e) > 4 {
		if w.addItem(e.inv, w.newItem(w.game.Items[2414])) < 0 {
			t.Fatal("fill")
		}
	}
	reject("four free before withdrawing both tickets")
	*e.inv = bag
}

// A legacy arrival can still carry the two outbound tickets. Respect
// protected cash and put away only those tickets, at the native counter.
func TestNorth34SpareTickets(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "kaospare", 2009, 16, 34)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(_ *entity) {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		gemLibrary(t, w)
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2009, 16, 34)
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		for _, id := range []int{4, 9, 10, 11, 12} {
			e.setEventDone(id)
		}
		for _, id := range []int{2474, 13072, 13070, 13041} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13062]), w.newItem(g.Items[13068])})
		before := e.char.Pool
		e.char.Gold = w.residentProtectedGold(e) + 99
		if w.stepSadonDeparture(e) || e.char.Pool != before {
			t.Error("spent protected gold")
		}
		e.char.Gold = 50000
		slot := residentFreightFeatherItemSlot(e, 13070)
		e.inv[slot].Name = "private"
		if w.stepSadonDeparture(e) || e.char.Pool != before {
			t.Error("renamed ticket")
		}
		e.inv[slot].Name = ""
		for i, gold := range []int{50000, 49950, 49950, 49900, 49900} {
			if !w.stepSadonDeparture(e) || e.char.Gold != gold {
				t.Error("step", i, e.floor, e.char.Gold)
				return
			}
		}
		pool := parsePool(e.char.Pool)
		if e.floor != 1100 || len(pool) != 2 || pool[0].ID != 13072 || pool[1].ID != 13070 || !w.hasItem(e, 13041) || !w.hasItem(e, 13062) || w.hasItem(e, 13068) {
			t.Error("exchange")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
