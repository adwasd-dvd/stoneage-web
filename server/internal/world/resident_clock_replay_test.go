//go:build resident_replay

package world

import (
	"context"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// TestResidentClockReplay runs the actual world loop, not a selected subset
// of its timers. Use -tags resident_replay with the isolated release data.
// This is a short autonomous canary, not proof of quest or campaign completion.
func TestResidentClockReplay(t *testing.T) {
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		db, err := store.OpenSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
		start := time.Now()
		epoch := time.Unix(1800000000, 0).UTC()
		w.now = func() time.Time { return epoch.Add(time.Since(start)) }
		w.started = epoch
		w.rnd = rand.New(rand.NewPCG(2519, 2520))
		w.Rules.ExpRate, w.Rules.BattleGold, w.Rules.BattleSpeed = 3, 2, 3
		w.Rules.DropRate, w.Rules.EncounterRate = 1, 1
		w.UseAIDialogue(t.Context())
		w.RecordAIHistory = true
		const residents = 4
		if err := w.LoadUnifiedAIActors(t.Context(), 1, residents); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentScoreV2()
		w.EnableResidentGoalSegments()
		w.EnableResidentPetSwap()
		w.EnableResidentDecisionPoint()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		w.EnableResidentPacing()
		if n, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil || n == 0 {
			t.Fatalf("script library: %d, %v", n, err)
		}
		w.EnableExperienceScripts()
		type baseline struct{ level, gold, seq int }
		actors := map[*aiActorProfile]*baseline{}
		for _, p := range w.aiActors.profiles {
			if p.resident != nil {
				actors[p] = &baseline{level: p.char.Level, gold: p.char.Gold}
			}
		}
		if len(actors) != residents {
			t.Fatalf("roster %d", len(actors))
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done; close(w.saves); close(w.fam.saves) }()
		kinds := map[string]int{}
		feather, awards, peak := 0, 0, 0
		const horizon = 2 * time.Hour
		const interval = 10 * time.Second
		for elapsed := interval; elapsed <= horizon; elapsed += interval {
			time.Sleep(interval)
			synctest.Wait()
			if time.Since(start) != elapsed || w.now().Sub(epoch) != elapsed {
				t.Fatal("world clock drift")
			}
			active, holders, levels, gold := 0, 0, 0, 0
			w.Do(func() {
				for p, b := range actors {
					if p.resident.script != nil {
						holders++
					}
					c := p.char
					if e := p.entity; e != nil {
						active++
						c = e.char
					}
					levels += c.Level - b.level
					gold += c.Gold - b.gold
					for _, event := range p.history {
						if event.Seq <= b.seq {
							continue
						}
						b.seq = event.Seq
						kinds[event.Kind]++
						if event.Kind == "石币流水" {
							if event.Text == "战斗奖励" {
								awards += event.GoldDelta
							}
							if event.GoldDelta < 0 && strings.Contains(event.Text, "羽毛") {
								feather -= event.GoldDelta
							}
						}
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
			if slots := w.aiActors.activeScriptTrials; slots != holders {
				t.Fatalf("elapsed=%s script slots=%d holders=%d", elapsed, slots, holders)
			}
			peak = max(peak, holders)
			if elapsed%(30*time.Minute) == 0 {
				t.Logf("elapsed=%s active=%d levels=%+d cash=%+d awards=%d feathers=%d battles=%d moves=%d starts=%d pauses=%d ends=%d peakSlots=%d", elapsed, active, levels, gold, awards, feather, w.battleSeq, w.residentPace.moves, kinds["脚本开始"], kinds["脚本暂停"], kinds["脚本结束"], peak)
			}
			if elapsed == horizon && (active == 0 || levels <= 0 || w.battleSeq == 0 || w.residentPace.moves == 0 || awards <= 0) {
				t.Fatal("missing autonomous progression")
			}
		}
	})
}
