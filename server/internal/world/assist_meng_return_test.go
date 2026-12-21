package world

import (
	"log/slog"
	"path/filepath"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"testing"
	"time"
)

func TestMengReturnRoad(t *testing.T) {
	for _, who := range []string{"player", "resident"} {
		t.Run(who, func(t *testing.T) {
			w, db, g := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "mengwalk", 1400, 71, 77)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				if who == "resident" {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1400, 71, 77)
				}
				equipGemTraveller(t, w, e)
				removeAntelopeFeather(e)
				for _, i := range []int{9, 10, 11} {
					e.setEventNow(i)
				}
				for _, id := range []int{2419, 2420} {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				a := w.mengEntry(e)
				if a.GoldBudget != 0 || len(a.MaterialIDs) != 2 || a.Progress == "" || a.Reason != "" {
					t.Error(a.Reason, a.GoldBudget, a.MaterialIDs, a.Progress)
					return
				}
				if !mengStart(t, w, e) {
					return
				}
				runGemTest(t, w, e, 0)
				mengEndGold(t, w, e, 50000)
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

// Reopen the original checkpoint on each side of both exchanges. The
// road on map 100 is used twice, with different destinations.
func TestMengWalkCheckpoint(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "returner", 1400, 71, 77)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		for _, i := range []int{9, 10, 11} {
			e.setEventNow(i)
		}
		for _, i := range []int{2419, 2420} {
			w.addItem(e.inv, w.newItem(g.Items[i]))
		}
		mengStart(t, w, e)
	})
	for i, f := range []int{100, 1300, 100, 10101, 1200, 0} {
		if t.Failed() {
			return
		}
		exChar(w, id, func(e *entity) {
			if e.assistTask == nil {
				t.Error("lost trip", i, e.floor, w.mengEntry(e).Reason)
				return
			}
			runGemTest(t, w, e, f)
			if f == 0 {
				mengEndGold(t, w, e, 50000)
				return
			}
			if e.floor != f || w.countItem(e, 1052) != 1 || w.countItem(e, 2421) != boolInt(i >= 2) {
				t.Error("reward", i, e.floor)
			}
		})
		if t.Failed() || w.Panics() != 0 {
			t.Fatal("stop", i)
		}
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		cl = &fakeClient{}
		w.Enter(saved, cl)
		if f == 0 {
			exChar(w, id, func(e *entity) { mengEndGold(t, w, e, 50000) })
			return
		}
		if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.State != "checkpoint" || cp.ID != mengID {
			t.Fatalf("step %d offer %+v", i, cp)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	}
}

func TestMengWalkResidentReload(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "return.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, f := range []int{100, 1300, 100, 10101, 1200, 0, -1} {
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
			e := w.placeAIActor(p, 1400, 71, 77)
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			for _, n := range []int{9, 10, 11} {
				e.setEventNow(n)
			}
			for _, n := range []int{2419, 2420} {
				w.addItem(e.inv, w.newItem(g.Items[n]))
			}
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("resident")
		}
		if f == -1 {
			mengEndGold(t, w, e, 50000)
			return
		}
		if !mengStart(t, w, e) {
			return
		}
		runGemTest(t, w, e, f)
		if t.Failed() {
			return
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}
