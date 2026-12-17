package world

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/store"
)

func TestKatanFishStart(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	g := testWorldGame(t)
	synctest.Test(t, func(t *testing.T) {
		db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "start.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		w := New(g, db, slog.Default(), 1)
		defer close(w.fam.saves)
		defer close(w.saves)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := w.LoadAIResidentScripts(lib); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()

		w.Rules.EncounterRate = 1
		w.rnd = rand.New(rand.NewPCG(88, 224))
		a := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(a, 3400, 63, 48)
		if e == nil {
			t.Fatal("missing resident")
		}
		prepareSharedAssistResident(w, e)
		e.noenemy = 0 // Allow native encounters throughout the walk.
		e.char.Level, e.char.Charm, e.char.Gold = 80, 90, 100000
		e.char.Str, e.char.Vital, e.char.Dex, e.char.Tgh = 25, 70, 90, 60
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets.Pets[0] = nil
		e.pets.Pets[1] = nil
		// Otherwise the higher-ranked Jan errand also buys this feather.
		for _, bit := range []int{20, 21, 22} {
			e.setEventDone(bit)
		}
		e.setEventNow(35)
		if w.countItem(e, 13066) != 0 {
			t.Fatal("unexpected feather")
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		var hunt *residentScriptRun
		purchased, finished := false, false
		for range 4000 {
			time.Sleep(300 * time.Millisecond)
			w.Do(func() {
				if run := a.resident.script; hunt == nil && run != nil && run.entryID == airlineFishPrepared {
					hunt = run
					if e.floor == 3400 && e.char.Gold == 98000 && w.countItem(e, 13066) == 1 {
						purchased = true
					}
				}
				finished = hunt != nil && e.fight == nil && (hunt.huntCaught || a.resident.script != hunt)
			})
			if finished {
				break
			}
		}
		cancel()
		<-done
		if hunt != nil {
			t.Logf("travel battles=%d target battles=%d sightings=%d attempts=%d caught=%t", hunt.huntTravelBattles, hunt.huntBattles, hunt.huntSightings, hunt.huntAttempts, hunt.huntCaught)
		}
		if w.Panics() != 0 || !purchased || !finished || !hunt.huntCaught || hunt.huntAttempts < 1 {
			t.Fatalf("floor=%d goal=%s intent=%s gold=%d purchased=%v hunt=%v finished=%v panics=%d", e.floor, a.goal, a.resident.intent.Goal, e.char.Gold, purchased, hunt != nil, finished, w.Panics())
		}
		next := New(g, db, slog.Default(), 1)
		defer close(next.fam.saves)
		defer close(next.saves)
		defer next.Flush(8 * time.Second)
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		p := next.aiActors.profiles[aiCompanionProfiles]
		e = next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if e == nil || !e.eventNow(35) || next.hasItem(e, 2607) || e.pets.freeCount() != PetSlots-1 {
			t.Fatal("invalid stage after reload")
		}
		for _, fish := range e.pets.Pets {
			if fish != nil && fish.TempNo == 224 && fish.KatanCatch && fish.Owner == e.char.ID {
				return
			}
		}
		t.Fatal("missing marked 邦恩吉 after reload")
	})
}
