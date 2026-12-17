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
	testKatanFishStart(t, false)
}

func TestKatanSamAfterFirstCatch(t *testing.T) { testKatanFishStart(t, true) }

func testKatanFishStart(t *testing.T, pair bool) {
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
				finished = hunt != nil && e.fight == nil && (hunt.huntCaught && !pair || a.resident.script != hunt)
			})
			if finished {
				break
			}
		}
		var sam *residentScriptRun
		if pair && finished {
			w.Do(func() {
				// Isolate the second walk from transfer, cooldown and bid selection.
				if !hunt.huntCaught {
					return
				}
				w.warpTo(e, 1000, 92, 99)
				a.resident.nextScriptTrial = time.Time{}
				a.resident.returning = false
				if a.resident.script != nil || !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: airlineFishSam}) {
					t.Errorf("cannot start Sam: active=%v", a.resident.script != nil)
					return
				}
				sam = a.resident.script
			})
			for i := 0; sam != nil && i < 4000; i++ {
				time.Sleep(300 * time.Millisecond)
				stop := false
				w.Do(func() { stop = e.fight == nil && (sam.huntCaught || a.resident.script != sam) })
				if stop {
					break
				}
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
		if pair {
			if sam == nil || sam.entryID != airlineFishSam {
				t.Fatal("missing Sam run")
			}
			t.Logf("Sam elapsed=%v floor=%d travel=%d battles=%d sightings=%d attempts=%d caught=%t", w.now().Sub(sam.entryAt), e.floor, sam.huntTravelBattles, sam.huntBattles, sam.huntSightings, sam.huntAttempts, sam.huntCaught)
			if !sam.huntCaught || sam.huntAttempts < 1 || sam.huntBattles < 1 || e.fight != nil || e.floor != 10201 {
				t.Logf("pos=%d,%d pc=%d duration=%v elapsed=%v active=%t", e.x, e.y, sam.pc, sam.expires.Sub(sam.entryAt), w.now().Sub(sam.entryAt), a.resident.script == sam)
				t.Fatal("second catch incomplete")
			}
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
		want := []int{224}
		if pair {
			want = append(want, 223)
		}
		if e == nil || !e.eventNow(35) || next.hasItem(e, 2607) || e.pets.freeCount() != PetSlots-len(want) {
			t.Fatal("invalid stage after reload")
		}
		for _, temp := range want {
			found := false
			for _, fish := range e.pets.Pets {
				if fish != nil && fish.TempNo == temp && fish.KatanCatch && fish.Owner == e.char.ID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("missing marked fish %d after reload", temp)
			}
		}
		if pair {
			first, second := next.petAt(e, 0), next.petAt(e, 1)
			if first == nil || second == nil || first.TempNo != 224 || second.TempNo != 223 || e.pets.Battle != 0 {
				t.Fatal("expected first catch active and second catch in reserve")
			}
			// Move to Abu and supply medicine as in the single-catch cases.
			// Keep the actual roster, health, loyalty and earned experience.
			level, xp := second.Level, second.Exp
			checkKatanPractice(t, next, e, first, lib, next.now())
			if next.petAt(e, 1) != second || second.Level != level || second.Exp != xp || !second.KatanCatch || second.Owner != e.char.ID {
				t.Fatal("reserve fish changed during first practice")
			}
			t.Logf("reserve level=%d hp=%d/%d loyalty=%d", level, second.HP, next.petMaxHP(second), next.petLoyalty(e, second))
			if next.katanRelaySlot(e) != 1 {
				t.Fatal("missing second trainee")
			}
			if slot, _ := next.katanRelay(e); slot != -1 {
				t.Fatal("injured reserve was ready for practice")
			}
			// Restore only HP. Leave loyalty at the wild catch value.
			loyalty := next.petLoyalty(e, second)
			second.HP = next.petMaxHP(second)
			if slot, _ := next.katanRelay(e); slot != 1 || next.petLoyalty(e, second) != loyalty {
				t.Fatal("HP recovery alone did not enable the relay")
			}
			if !next.stepKatanReturn(e) || e.pets.Battle != 1 || p.goal != residentAbuPetPracticeGoal {
				t.Fatalf("relay after care: slot=%d goal=%q", e.pets.Battle, p.goal)
			}
			checkKatanPractice(t, next, e, second, lib, next.now())
			if next.petAt(e, 0) != first || first.Level != 25 || !first.KatanCatch || first.Owner != e.char.ID ||
				next.petAt(e, 1) != second || second.Owner != e.char.ID || !second.KatanCatch || !e.eventNow(35) {
				t.Fatal("lost a marked fish or quest stage during second practice")
			}
		}
	})
}
