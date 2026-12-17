package world

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func startNorthAxe(t *testing.T, w *World, e *entity) bool {
	a := w.yamTripEntry(e)
	if a.Reason != "" || a.Progress == "" || a.GoldBudget != 4000 || len(a.MaterialIDs) != 0 {
		t.Error("Yam quote", a.Reason, a.GoldBudget, w.freeBagSlots(e))
		return false
	}
	if !isResident(e) {
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: yamTripID, ConfirmGold: true, GoldLimit: 3999}); task != nil {
			t.Error("insufficient approval")
			return false
		}
	}
	return north37Continue(t, w, e, 11)
}

func checkNorthAxe(t *testing.T, w *World, e *entity, gold int) {
	pool := parsePool(e.char.Pool)
	if e.floor != 1400 || !e.eventDone(3) || !e.eventDone(5) || w.hasItem(e, 2416) || w.hasItem(e, 2423) || w.hasItem(e, 13070) || w.hasItem(e, 13072) || e.char.Gold != gold || len(pool) != 3 || pool[0].ID != 13066 || pool[1].ID != 13061 || pool[2].ID != 13062 || w.countItem(e, 2688)+w.countItem(e, 2689)+w.countItem(e, 2690) != 1 {
		t.Error("Yam result", e.floor, e.char.Gold, residentScriptItemCounts(e))
	}
	for _, id := range []int{2474, 2477, 1052, 1357, 2421, 2450, 2697, 2448} {
		if w.countItem(e, id) != 1 {
			t.Error("reward", id)
		}
	}
}

func TestNorth34YamCounter(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "axe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var e *entity
	var w *World
	reload := func() {
		if w != nil {
			w.saveAIActor(e)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
		}
		next := New(g, db, slog.Default(), 1)
		t.Cleanup(func() { next.Flush(8 * time.Second); close(next.saves) })
		w = next
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		gemLibrary(t, w)
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if e == nil {
			e = w.placeAIActor(p, 1300, 69, 51)
		} else {
			w.startAIResident(p)
			e = p.entity
			if e == nil {
				t.Fatal("missing resident")
			}
		}
	}
	reload()
	e.char.Elder, e.char.Hometown = -1, 1
	e.setEventNow(37)
	equipGemTraveller(t, w, e)
	removeAntelopeFeather(e)
	for _, id := range []int{4, 9, 10, 11, 12, 13, 37, 38} {
		e.setEventDone(id)
	}
	for _, id := range []int{2474, 2697, 13061} {
		w.addItem(e.inv, w.newItem(g.Items[id]))
	}
	e.char.Pool = poolString([]*Item{w.newItem(g.Items[13072]), w.newItem(g.Items[13070])})
	e.char.Gold = w.residentProtectedGold(e) + 2049
	if w.planYamDeparture(e).value > 0 {
		t.Error("missing deposit cost")
	}
	e.char.Gold = 50000
	advance := func(done func() bool) {
		now := w.now()
		w.now = func() time.Time { return now }
		for range 180 {
			now = now.Add(time.Second)
			e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			if done() {
				reload()
				return
			}
		}
		t.Fatal("no transfer", e.floor, e.x, e.y, residentSelectedBid(e.aiActor.resident.intent).Quest, e.aiActor.goal)
	}
	advance(func() bool { return e.floor == 2009 })
	if a := w.yamTripEntry(e); a.Progress == "" || a.Reason == "" || a.GoldBudget != 0 {
		t.Fatal("counter hint")
	}
	advance(func() bool { return w.hasItem(e, 13072) })
	advance(func() bool { return !w.hasItem(e, 13061) })
	advance(func() bool { return w.hasItem(e, 13070) })
	advance(func() bool { return e.floor == 1400 })
	pool := parsePool(e.char.Pool)
	if e.floor != 1400 || e.char.Gold != 49950 || len(pool) != 1 || pool[0].ID != 13061 || !w.hasItem(e, 13072) || w.hasItem(e, 13070) || w.yamTripEntry(e).GoldBudget != 2000 {
		t.Error("arrival", e.floor, e.char.Gold, len(pool))
		return
	}
	if !north37Continue(t, w, e, 11) || !playYam(t, w, e) || e.char.Gold != 47950 {
		t.Error("delivery", e.floor, e.char.Gold)
	}
	reload()
	if w.countItem(e, 2448) != 1 || e.char.Gold != 47950 {
		t.Fatal("reward")
	}
}
