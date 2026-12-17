package world

import (
	"log/slog"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"sa/server/internal/store"
)

func TestNorth34Resident(t *testing.T) {
	for _, home := range []int{2006, 7119, 7203, 7305, 7407} {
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
					w.saveAIActor(e)
					if !w.Flush(8 * time.Second) {
						t.Fatal("save")
					}
				}
				next := New(g, db, slog.Default(), 1)
				t.Cleanup(func() { next.Flush(8 * time.Second); close(next.saves) })
				w = next
				gemLibrary(t, w)
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				if first {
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
			equipGemTraveller(t, w, e)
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
			if len(parsePool(e.char.Pool)) != 4 || e.char.Gold != 50000 || w.hasItem(e, 13061) {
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
			if w.planMengDeparture(e).value <= 0 {
				t.Fatalf("no trip at %d home %d free %d HP %d ready %v equipped %v", e.floor, w.elderPos(e).Floor, w.freeBagSlots(e), e.char.HP, w.residentIslandQuestReady(e), w.residentHuntEquipped(e))
			}
			checkMengDepartureGuards(t, w, e, home)
			for _, ticket := range []int{13062, 13072, 13070} {
				advance(mengDeparture, func() bool { return w.hasItem(e, ticket) })
				if w.countItem(e, ticket) != 1 || e.char.Gold != 49000 {
					t.Fatal("draw reload", ticket)
				}
			}
			if home != 2006 {
				e.char.Gold = w.residentProtectedGold(e) + 1999
				if w.stepMengDeparture(e) || e.floor != home || w.countItem(e, 13062) != 1 {
					t.Fatal("stale funding")
				}
				e.char.Gold = 49000
			}
			advance(mengDeparture, func() bool { return e.floor == 2000 })
			cost := 0
			if home != 2006 {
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
			checkNorth34End(t, w, e, 49000-cost)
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
