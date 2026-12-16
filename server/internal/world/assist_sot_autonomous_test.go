package world

import (
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sa/server/internal/store"
	"slices"
	"testing"
	"time"
)

func TestSOTDAutonomous(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, mode := range []string{"bridge", "Sa", "flight", "wild", "shop"} {
		t.Run(mode, func(t *testing.T) {
			// Step the clock explicitly. A concurrent World.Run can deliver its
			// 300ms ticker between the final handoff and reading the save.
			g := testWorldGame(t)
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "sot.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
			defer close(w.saves)
			defer w.Flush(8 * time.Second)
			w.updateFeatureNPCs()
			func() {
				e := arrivalHunter(t, w, arrivalTarget{floor: 1000, x: 33, y: 57})
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				if mode == "flight" {
					e.setEventDone(4)
				}
				if mode == "flight" || mode == "shop" {
					e.char.Gold = 50000
				}
				e.char.Level = 90
				e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				items := []int{2575, 13050, 13052, 13041}
				switch mode {
				case "bridge", "wild":
					items = append(items, 13070)
				case "shop":
					items = append(items, 13072, 13042)
				case "Sa":
					items = append(items, 13072, 13061)
				case "flight":
					items = append(items, 13072, 13070, 13070, 13061, 13062, 13042)
				}
				for _, id := range items {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				w.itemsChanged(e)
				r := e.aiActor.resident
				now := w.now()
				w.now = func() time.Time { return now }
				w.rnd = rand.New(rand.NewPCG(1479, 1))
				w.Rules.EncounterRate = 0
				wild := 0
				if mode == "wild" {
					w.Rules.EncounterRate = 1
				}
				var legs []string
				var stones []int
				bridge := false
				for tick := 0; tick < 5200; tick++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					if e.fight != nil && e.fight.room.npc == nil {
						wild++
						resolveSOTFight(w, e, true)
						if e.fight != nil {
							t.Error("wild fight stalled")
							return
						}
					} else if e.fight != nil {
						if !sotBridgeWin(t, w, e, true) {
							return
						}
						bridge = true
					}
					if task := e.assistTask; task != nil {
						w.advanceAssistTask(e, task)
					}
					w.stepAIResident(e)
					id := ""
					if r.script != nil {
						id = r.script.entryID
					} else if e.assistTask != nil {
						id = e.assistTask.start.ID
					}
					if id != "" && (len(legs) == 0 || legs[len(legs)-1] != id) {
						legs = append(legs, id)
					}
					b, n := sotProgress(e)
					if b != 1 || n < 1 || n > 6 {
						t.Errorf("progress %d/%d %v", b, n, legs)
						return
					}
					if len(stones) == 0 || stones[len(stones)-1] != n {
						stones = append(stones, n)
					}
					if n == 6 {
						break
					}
				}
				t.Logf("legs=%v encounters=%d", legs, wild)
				if mode == "wild" && wild == 0 {
					t.Error("no incidental encounters")
				}
				want := []string{sotDFirst, sotPrefix + "D-1"}
				if mode == "bridge" || mode == "wild" {
					want = append(want, sotDSecond)
				}
				want = append(want, sotPrefix+"D-2", sotDThird, sotPrefix+"D-3", sotPrefix+"D-4")
				if mode == "shop" {
					want = append([]string{sotStartPurchase}, want...)
					want = append(want, sotBridgePurchase)
				}
				if mode == "Sa" || mode == "shop" {
					want = append(want, sotDFourth, sotPrefix+"D-4")
				}
				if mode == "flight" {
					want = append(want, sotPrefix+"D-5")
				} else {
					want = append(want, sotDOut)
				}
				want = append(want, sotDFifth, sotPrefix+"D-5")
				if !slices.Equal(stones, []int{1, 2, 3, 4, 5, 6}) || !slices.Equal(legs, want) || bridge != (mode != "flight") || !nearSOT(e, sotStops[1][5], 1) {
					t.Errorf("at %d (%d,%d) stones=%v legs=%v bridge=%t goal=%s bid=%s last=%s", e.floor, e.x, e.y, stones, legs, bridge, r.intent.Goal, residentSelectedBid(r.intent).Quest, r.lastScript)
					return
				}
				for _, n := range []int{13050, 13052, 13041, 2580} {
					if countItem(e, n) != 1 {
						t.Errorf("missing %d", n)
					}
				}
				for _, n := range []int{13070, 13072, 13061} {
					if countItem(e, n) != boolInt((mode == "flight" || mode == "shop") && n == 13061) {
						t.Errorf("unspent %d", n)
					}
				}
				// Rely on the native handoff save, with no extra save from the test.
			}()
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("journey")
			}
			if !w.Flush(8 * time.Second) {
				t.Fatal("D5 flush")
			}
			next := New(g, db, w.log, 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			next.EnableAIResidentExpeditions()
			a := next.aiActors.profiles[aiCompanionProfiles]
			e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
			if !nearSOT(e, sotStops[1][5], 1) || next.sotEntry(e).ID != sotPrefix+"D-6" || countItem(e, 2580) != 1 || countItem(e, 13050) != 1 || countItem(e, 13052) != 1 || countItem(e, 13041) != 1 {
				t.Fatalf("D5 reload at %d (%d,%d) step=%s stone=%d group=%d,%d,%d", e.floor, e.x, e.y, next.sotEntry(e).ID, countItem(e, 2580), countItem(e, 13050), countItem(e, 13052), countItem(e, 13041))
			}
			if mode == "flight" || mode == "shop" {
				continueSOTSixth(t, next, e, path)
				if !next.Flush(8 * time.Second) {
					t.Fatal("D6 flush")
				}
				last := New(g, db, w.log, 1)
				defer close(last.saves)
				defer last.Flush(8 * time.Second)
				if err := last.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				last.EnableAIResidentExpeditions()
				a := last.aiActors.profiles[aiCompanionProfiles]
				restored := last.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
				if !nearSOT(restored, sotStops[1][6], 1) || countItem(restored, 2581) != 1 || countItem(restored, 13041) != 1 || countItem(restored, 13061) != 1 || restored.char.Gold != e.char.Gold || last.sotEntry(restored).ID != sotPrefix+"D-7" {
					t.Fatalf("D7 reload single=%d gold=%d", countItem(restored, 13061), restored.char.Gold)
				}
				continueSOTSeventh(t, last, restored, path)
				if !last.Flush(8 * time.Second) {
					t.Fatal("D7 flush")
				}
				after := New(g, db, w.log, 1)
				defer close(after.saves)
				defer after.Flush(8 * time.Second)
				if err := after.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				after.EnableAIResidentExpeditions()
				saved := after.aiActors.profiles[aiCompanionProfiles]
				end := after.placeAIActor(saved, saved.char.Floor, saved.char.X, saved.char.Y)
				if !nearSOT(end, sotStops[1][7], 1) || countItem(end, 2582) != 1 || countItem(end, 13041) != 1 || countItem(end, 13061) != 1 || after.sotEntry(end).ID != sotPrefix+"D-8" {
					t.Fatal("D8 reload")
				}
				continueSOTCaves(t, after, end, path)
			} else if next.sotFlightSlot(e, 1, 6) >= 0 {
				t.Fatal("group feather selected")
			}
		})
	}
}

func TestSOTDOpeningGuards(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 100, x: 726, y: 500})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		reject := func(reason string) {
			if a, v := w.residentSOT(e); v > 0 {
				t.Errorf("%s: %s", reason, a.ID)
			}
		}
		reject("no enrollment")
		w.addItem(e.inv, w.newItem(g.Items[2576]))
		w.itemsChanged(e)
		if a, v := w.residentSOT(e); v == 0 || a.ID != sotSecondQuest {
			t.Errorf("no bridge %s", a.ID)
			return
		}
		if !w.residentContinuingSOT(e) {
			t.Error("no actual continuation")
		}
		e.setEventNow(4)
		if w.residentContinuingSOT(e) {
			t.Error("diverted an active adult rite")
		}
		e.clearEvent(4)
		r := e.aiActor.resident
		r.lastScript, r.lastScriptUntil = sotDSecond, w.now().Add(20*time.Minute)
		reject("failed walk on cooldown")
		r.lastScript = ""
		e.party = &party{}
		reject("party")
		e.party = nil
		hp := e.char.HP
		e.char.HP = hp * 3 / 4
		reject("unready")
		e.char.HP = hp
		w.aiActors.activeScriptTrials = 6
		reject("slots")
		w.Rules.EncounterRate = 0
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 20 && nearSOT(e, sotStops[1][1], 4); i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.walkAIResident(e, aiWaypoint{x: 721, y: 498})
		}
		if nearSOT(e, sotStops[1][1], 4) {
			t.Errorf("waited without moving (%d,%d)", e.x, e.y)
		}
		w.aiActors.activeScriptTrials = 0
		if a, v := w.residentSOT(e); v == 0 || a.ID != sotSecondQuest {
			t.Error("no walk after a free slot")
		}
		for _, n := range []int{samugirFreight.cargo, 2575} {
			w.addItem(e.inv, w.newItem(g.Items[n]))
			w.itemsChanged(e)
			reject("cargo or multiple stones")
			for i, it := range e.inv {
				if it != nil && it.ID == n {
					e.inv[i] = nil
				}
			}
			w.itemsChanged(e)
		}
		e.setEventDone(17)
		reject("wrong line")
		if w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: sotSecondQuest}) || e.aiActor.resident.script != nil {
			t.Error("stale choice")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
