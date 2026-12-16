package world

import (
	"log/slog"
	"path/filepath"
	"sa/server/internal/store"
	"testing"
	"time"
)

// Reproduce the last island's supply handback independently of how
// many encounters led to it. The original control supplies medicine
// directly. The hospital case runs the scheduler and pays at the counter.
func TestGemSupplyRecovery(t *testing.T)     { gemSupplyReplay(t, false, false) }
func TestGemHospital(t *testing.T)           { gemSupplyReplay(t, true, false) }
func TestGemHospitalContinuous(t *testing.T) { gemSupplyReplay(t, true, true) }
func gemSupplyReplay(t *testing.T, buy, continuous bool) {
	paid := 0
	feather := 13065
	if continuous {
		feather = 13064
	}
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "supply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 3; i++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if i == 0 {
			e := w.placeAIActor(p, 100, 629, 373)
			equipGemTraveller(t, w, e)
			e.setEventNow(45)
			if continuous {
				n := w.gemScholarNow()
				w.exWarpNpc(n, n.npc.Arg)
				if n.floor != 4000 {
					t.Fatal("unexpected first scholar move", n.floor)
				}
			}
			for slot, it := range e.inv {
				if it != nil && ((it.ID == 13064 || it.ID == 13062 || it.ID == 13065) && (it.ID != feather || w.countItem(e, feather) > 1)) {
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
			if !continuous {
				w.saveAIActor(e)
				if !w.Flush(8 * time.Second) {
					t.Fatal("flush")
				}
				continue
			}
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil || (!buy || i == 1) && e.floor != 100 || !e.eventNow(45) || w.countItem(e, 1507) != 0 || w.hasItem(e, 2760) {
			t.Fatal("wrong saved progress")
		}
		for _, id := range []int{feather, 2761, 2762, 2763, 2764} {
			if w.countItem(e, id) != 1 {
				t.Fatalf("lost item %d", id)
			}
		}
		if _, v := w.residentGems(e); i != 2 && v != 0 {
			t.Fatal("restarted without supplies")
		}
		if buy {
			now := w.now()
			w.now = func() time.Time { return now }
			if i == 2 && (e.char.Gold != paid || e.floor != 1305 || w.countItem(e, 1501) < 2 || e.aiActor.resident.gemRestock == nil) {
				t.Fatalf("lost purchase %d %d", e.floor, w.countItem(e, 1501))
			}
			last := -1
			for j := 0; j < 1400; j++ {
				if tr := e.aiActor.resident.gemRestock; tr != nil && tr.Step != last {
					last = tr.Step
					t.Log("leg", last, j, e.floor, e.x, e.y, e.char.HP, e.char.Gold, p.resident.returning)
				}
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
				if e.fight != nil {
					rexBattle(w, e)
				}
				if e.assistTask != nil {
					break
				}
				trip := e.aiActor.resident.gemRestock
				if trip == nil || trip.Step < 0 {
					if len(p.history) > 0 {
						t.Log(p.history[len(p.history)-1].Text)
					}
					t.Log("cause", p.resident.review, p.resident.returning, p.resident.lastScript, e.char.HP, trip)
					t.Fatalf("failed %d tick%d floor%d (%d,%d) %s hp%d gold%d", i, j, e.floor, e.x, e.y, p.goal, w.petAt(e, e.pets.Battle).HP, e.char.Gold)
				}
				if trip.Step == 7 && paid == 0 {
					if e.char.Gold != 50000-65*w.countItem(e, 1501) || e.char.Gold >= 50000 || w.petsHurt(e) || w.freeBagSlots(e) < 1 {
						t.Fatal("purchase or pet healing")
					}
					paid = e.char.Gold
					if !continuous {
						break
					}
				}
			}
			t.Log(i, e.floor, e.x, e.y, e.char.Gold, w.countItem(e, 1501), p.goal)
			if i == 1 {
				if paid == 0 {
					t.Fatal("never purchased")
				}
				w.saveAIActor(e)
				if !w.Flush(8 * time.Second) {
					t.Fatal("flush")
				}
				continue
			}
			if e.assistTask == nil || e.assistTask.start.ID != gemsID {
				t.Fatal("not resumed")
			}
			if paid == 0 || e.char.Gold != paid {
				t.Fatal("wrong debit on return")
			}
			runGemTest(t, w, e, 0)
			if !e.eventDone(45) || w.countItem(e, 2765) != 1 || e.char.Gold != paid {
				t.Fatal("failed final delivery")
			}
			return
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
		return
	}
}

func TestGemHospitalGuards(t *testing.T) {
	w, _, g := setup(t)
	gemLibrary(t, w)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 629, 373)
		equipGemTraveller(t, w, e)
		e.setEventNow(45)
		for i, it := range e.inv {
			if it != nil && it.ID == 1507 {
				e.inv[i] = nil
			}
		}
		for _, id := range []int{2761, 2762, 2763, 2764} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		r := p.resident
		e.char.Gold = 0
		if w.stepGemRestock(e) || r.gemRestock != nil {
			t.Error("started with no money")
		}
		e.char.Gold = 50000
		for w.freeBagSlots(e) > 1 {
			if w.addItem(e.inv, w.newItem(g.Items[2468])) < 0 {
				t.Error("fixture")
				return
			}
		}
		if w.stepGemRestock(e) || r.gemRestock != nil {
			t.Error("used the last stone slot")
		}
		for i, it := range e.inv {
			if it != nil && it.ID == 2468 {
				e.inv[i] = nil
			}
		}
		if !w.stepGemRestock(e) || r.gemRestock == nil {
			t.Error("healthy traveller did not prepare")
			return
		}
		// Force the next route check to start in the wrong region.
		w.placeOnFloor(e, 100, 471, 291, 0)
		r.gemRestock.Step = 3
		if w.stepGemRestock(e) || r.gemRestock == nil || r.gemRestock.Step >= 0 {
			t.Error("unreachable exit did not stop")
		}
		w.placeOnFloor(e, 100, 629, 373, 0)
		if w.stepGemRestock(e) {
			t.Error("retry loop")
		}
		w.placeOnFloor(e, 1305, 15, 16, 0)
		e.char.Gold = 0
		r.gemRestock = &residentGemRestock{Step: 6, Until: w.now().Add(time.Minute)}
		if !w.stepGemRestock(e) || !r.gemRestock.ExitOnly || e.char.Gold != 0 || w.hasItem(e, 1501) {
			t.Error("purchased after funds changed")
			return
		}
		for range 35 {
			e.stepTokens = StepBurst
			if !w.stepGemRestock(e) {
				break
			}
		}
		if e.floor != 1300 || r.gemRestock == nil || r.gemRestock.Step >= 0 || e.char.Gold != 0 || w.hasItem(e, 1501) {
			t.Errorf("failed hospital exit %d %d %d %+v", e.floor, e.x, e.y, r.gemRestock)
		}
		for _, id := range []int{2761, 2762, 2763, 2764, 13065} {
			if !w.hasItem(e, id) {
				t.Error("lost required item", id)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestGemHospitalScholar(t *testing.T) {
	w, _, g := setup(t)
	gemLibrary(t, w)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 629, 373)
		equipGemTraveller(t, w, e)
		e.setEventNow(45)
		for i, it := range e.inv {
			if it != nil && (it.ID == 1507 || it.ID == 13064 || it.ID == 13062 || it.ID == 13065) {
				e.inv[i] = nil
			}
		}
		for _, id := range []int{2761, 2762, 2763, 2764, 13065} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		n := w.gemScholarNow()
		for range 50 {
			if n.floor == 4000 || n.floor == 2000 {
				break
			}
			w.exWarpNpc(n, n.npc.Arg)
		}
		if n.floor != 4000 && n.floor != 2000 {
			t.Error("scholar fixture")
			return
		}
		if w.stepGemRestock(e) {
			t.Error("wrong feather")
			return
		}
		for i, it := range e.inv {
			if it != nil && it.ID == 13065 {
				e.inv[i] = nil
			}
		}
		dest := n.floor
		id := map[int]int{4000: 13064, 2000: 13062}[dest]
		w.addItem(e.inv, w.newItem(g.Items[id]))
		if !w.stepGemRestock(e) {
			t.Error("valid feather refused", id)
			return
		}
		for range 50 {
			if n.floor != dest {
				break
			}
			w.exWarpNpc(n, n.npc.Arg)
		}
		w.placeOnFloor(e, 1305, 15, 16, 0)
		p.resident.gemRestock.Step = 6
		if !w.stepGemRestock(e) || !p.resident.gemRestock.ExitOnly || e.char.Gold != 50000 || w.hasItem(e, 1501) || !w.hasItem(e, id) {
			t.Error("spent after scholar moved")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
