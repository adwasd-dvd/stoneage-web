package world

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/store"
)

func TestMineDeparture(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "departure.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for stage := 0; stage <= 3; stage++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if stage == 0 {
			e := w.placeAIActor(p, 2000, 62, 58)
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			e.char.Pool = poolString([]*Item{w.newItem(g.Items[13061])})
			e.clearEvent(4)
			w.chooseResidentIntent(e)
			if bid := residentSelectedBid(e.aiActor.resident.intent); bid.Quest != "adult-rite" && bid.Quest != "hero-shell" {
				t.Fatalf("expected a village quest before mining, got %+v", bid)
			}
			e.setEventDone(4)
			e.aiActor.resident.intent.Until, e.aiActor.resident.nextIntent = w.now(), w.now()
			for _, event := range []int{9, 10, 11, 12, 13, 14, 15, 16} {
				e.setEventDone(event)
			}
			checkMineDepartureGuards(t, w, e)
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing actor")
		}
		if stage > 0 {
			pool := parsePool(e.char.Pool)
			if len(pool) != 1 || pool[0].ID != 13066 || w.countItem(e, 13061) != boolInt(stage == 1) {
				t.Fatalf("stage %d ticket mismatch", stage)
			}
		}
		if stage == 1 {
			bag := *e.inv
			for _, id := range []int{1528, 2609, 2704} {
				if w.addItem(e.inv, w.newItem(g.Items[id])) < 0 {
					t.Fatal("cargo setup")
				}
				if w.planMineDeparture(e).value > 0 || w.stepMineDeparture(e) || e.floor != 2009 || w.countItem(e, 13061) != 1 || !w.hasItem(e, id) {
					t.Fatalf("unsafe flight with item %d", id)
				}
				*e.inv = bag
			}
			e.char.Gold = 999
			if w.stepMineDeparture(e) || e.floor != 2009 || w.countItem(e, 13061) != 1 {
				t.Fatal("stale flight")
			}
			e.char.Gold = 50000
		}
		if stage == 3 {
			mineEnd(t, w, e)
			return
		}
		if e.char.Gold != 50000 {
			t.Fatal("early charge")
		}
		if stage < 2 {
			now := w.now()
			w.now = func() time.Time { return now }
			selected := false
			for range 170 {
				now = now.Add(time.Second)
				e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
				selected = selected || residentSelectedBid(e.aiActor.resident.intent).Quest == mineDeparture
				if stage == 0 && w.hasItem(e, 13061) || stage == 1 && e.floor == 1000 {
					break
				}
			}
			if !selected || stage == 0 && (e.floor != 2009 || !w.hasItem(e, 13061)) || stage == 1 && (e.floor != 1000 || e.x != 92 || e.y != 99) {
				t.Fatalf("stage %d selected %v floor %d %d,%d goal %s bid %+v", stage, selected, e.floor, e.x, e.y, e.aiActor.goal, residentSelectedBid(e.aiActor.resident.intent))
			}
		} else {
			if e.floor != 1000 || !mineStart(t, w, e) {
				t.Fatal("no mining after landing")
			}
			if guards := runGemTest(t, w, e, 0); guards != 1 {
				t.Fatal("rock battles", guards)
			}
			mineEnd(t, w, e)
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
	}
}

func checkMineDepartureGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	item := func(id int) *Item { return w.newItem(w.game.Items[id]) }
	reject := func(label string) {
		before, gold, floor := e.char.Pool, e.char.Gold, e.floor
		if w.planMineDeparture(e).value > 0 || w.stepMineDeparture(e) || e.char.Pool != before || e.char.Gold != gold || e.floor != floor {
			t.Fatal(label)
		}
	}
	e.char.Pool = poolString([]*Item{item(13066)})
	reject("missing")
	stack := item(13061)
	stack.Pile = 2
	e.char.Pool = poolString([]*Item{item(13066), stack, item(13061)})
	reject("first entry stacked")
	e.char.Pool = poolString([]*Item{item(13066), item(13061)})
	if w.planMineDeparture(e).value <= 0 {
		t.Fatal("missing candidate")
	}
	bag := *e.inv
	for _, id := range []int{2402, 2474, 2687, 2581, 2609, 2704, 1528} {
		if w.addItem(e.inv, item(id)) < 0 {
			t.Fatal("setup")
		}
		reject("conflict")
		*e.inv = bag
	}
	if w.addItem(e.inv, item(2697)) < 0 {
		t.Fatal("stone setup")
	}
	e.setEventDone(37)
	reject("return to Marju")
	e.setEventDone(38)
	if w.planMineDeparture(e).value <= 0 {
		t.Fatal("completed mail must not reserve the ticket")
	}
	e.clearEvent(37)
	e.clearEvent(38)
	*e.inv = bag
	for w.freeBagSlots(e) > 5 {
		if w.addItem(e.inv, item(1507)) < 0 {
			t.Fatal("fill")
		}
	}
	reject("too little room after landing")
	*e.inv = bag
	e.clearEvent(4)
	reject("rite")
	e.setEventDone(4)
	r := e.aiActor.resident
	r.downGuard.blocked = map[int]time.Time{239: w.now().Add(time.Hour)}
	reject("unsafe mine")
	r.downGuard.blocked = nil
	w.Rules.EncounterRate = 0
	reject("encounters disabled")
	for range 5 {
		if w.addItem(e.inv, item(2471)) < 0 {
			t.Fatal("ore setup")
		}
	}
	if w.planMineDeparture(e).value <= 0 {
		t.Fatal("five ores need no encounter")
	}
	*e.inv = bag
	w.Rules.EncounterRate = 1
	e.char.Gold = 999
	reject("budget")
	e.char.Gold = 50000
	counters := w.floors[2009]
	w.floors[2009] = nil
	reject("counter")
	w.floors[2009] = counters
	r.lastScript, r.lastScriptUntil = mineID, w.now().Add(time.Minute)
	reject("cooldown")
	r.lastScript, r.lastScriptUntil = "", time.Time{}
}

func TestMineDepartureStack(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "mine-stack.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for stage := 0; stage < 2; stage++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if stage == 1 {
			w.startAIResident(p)
			e := p.entity
			if e == nil || e.floor != 1000 || w.countItem(e, 13061) != 1 || w.freeBagSlots(e) != 6 || e.char.Gold != 50000 || w.mineEntry(e).Reason != "" {
				t.Fatal("landing reload")
			}
			return
		}
		e := w.placeAIActor(p, 2009, 16, 34)
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		ticket := w.newItem(g.Items[13061])
		if !g.Items[13061].CanPile || w.addItem(e.inv, ticket) < 0 {
			t.Fatal("ticket setup")
		}
		for w.freeBagSlots(e) > 6 {
			if w.addItem(e.inv, w.newItem(g.Items[1507])) < 0 {
				t.Fatal("bag setup")
			}
		}
		extra := w.addItem(e.inv, w.newItem(g.Items[1507]))
		if extra < 0 || w.freeBagSlots(e) != 5 || w.planMineDeparture(e).value <= 0 {
			t.Fatal("last ticket should free its slot")
		}
		ticket.Pile = 2
		if w.planMineDeparture(e).value > 0 || w.stepMineDeparture(e) || e.floor != 2009 || w.countItem(e, 13061) != 2 {
			t.Fatal("stack still needs a slot")
		}
		e.inv[extra] = nil
		if w.planMineDeparture(e).value <= 0 || w.countItem(e, 13061) != 2 {
			t.Fatal("preview touched stack")
		}
		if !w.stepMineDeparture(e) || e.floor != 1000 || w.countItem(e, 13061) != 1 || w.freeBagSlots(e) != 6 {
			t.Fatal("flight")
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
	}
}
