package world

import (
	"log/slog"
	"path/filepath"
	"sa/server/internal/store"
	"testing"
	"time"
)

// Reproduce the last island's supply handback independently of how
// many random encounters it took to get there. Provisioning after the
// reload is explicit, not a claim that the resident shopped on its own.
func TestGemSupplyRecovery(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "supply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 2; i++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if i == 0 {
			e := w.placeAIActor(p, 100, 629, 373)
			equipGemTraveller(t, w, e)
			e.setEventNow(45)
			for slot, it := range e.inv {
				if it != nil && (it.ID == 13064 || it.ID == 13062 || it.ID == 13065 && w.countItem(e, 13065) > 1) {
					e.inv[slot] = nil
				}
			}
			for _, id := range []int{2761, 2762, 2763, 2764} {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
			if !startGemTest(t, w, e) {
				return
			}
			for slot, it := range e.inv {
				if it != nil && it.ID == 1507 {
					e.inv[slot] = nil
				}
			}
			w.petAt(e, e.pets.Battle).HP = 1
			task := e.assistTask
			now := w.now()
			w.now = func() time.Time { return now }
			for range 120 {
				now = now.Add(11 * time.Second)
				w.advanceAssistTask(e, task)
				if !w.stepResidentSharedAssist(e) {
					break
				}
			}
			if e.assistTask != nil || e.aiActor.resident.sharedAssistHandback.reason != assistReasonPetHP || w.hasItem(e, 2765) {
				t.Fatalf("handback %+v %v", task.result(), e.aiActor.resident.sharedAssistHandback.reason)
			}
			w.saveAIActor(e)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			continue
		}
		w.startAIResident(p)
		e := p.entity
		if e == nil || e.floor != 100 || !e.eventNow(45) || w.countItem(e, 1507) != 0 || w.hasItem(e, 2760) {
			t.Fatal("wrong saved progress")
		}
		for _, id := range []int{13065, 2761, 2762, 2763, 2764} {
			if w.countItem(e, id) != 1 {
				t.Fatalf("lost item %d", id)
			}
		}
		if _, v := w.residentGems(e); v != 0 {
			t.Fatal("restarted without supplies")
		}
		for range 28 {
			w.addItem(e.inv, w.newItem(g.Items[1507]))
		}
		if !w.recoverResidentFieldPet(e) || w.countItem(e, 1507) != 27 {
			t.Fatal("resident did not use a ration on the battle pet")
		}
		if !startGemTest(t, w, e) {
			return
		}
		runGemTest(t, w, e, 0)
		gemEnd(t, w, e)
	}
}
