package world

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestShutdownResidentSaveResult2749(t *testing.T) {
	for _, tc := range []struct {
		name              string
		older, splitFinal bool
	}{
		{name: "current_rejection_is_traceable"},
		{name: "older_rejection_does_not_pollute", older: true},
		{name: "current_rejection_survives_same_key_success", splitFinal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var result error
			var attempts, durable int
			// Run the fixture once. Register both children outside the bubble;
			// a failed fixture must not be reported as a Run return failure.
			if !t.Run("staging_writes_and_durable", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					result, attempts, durable = checkShutdownResidentSaveResult2749(t, tc.older, tc.splitFinal)
				})
			}) {
				return // run_return was not evaluated; this case already failed.
			}
			if attempts == 0 { // T.Run also returns true when filtered out.
				t.Fatal("run_return requires staging_writes_and_durable in the same execution")
			}
			t.Run("run_return", func(t *testing.T) {
				if tc.older {
					if result != nil {
						t.Fatalf("ordinary rejection polluted a successful shutdown: %v", result)
					}
				} else if !errors.Is(result, errFinalResidentSave2749) || errors.Is(result, context.Canceled) {
					t.Fatalf("World.Run lost the final write rejection (attempts=%d, durable marker=%d): %v", attempts, durable, result)
				}
			})
		})
	}
}

func checkShutdownResidentSaveResult2749(t *testing.T, older, splitFinal bool) (error, int, int) {
	t.Helper()
	ctx := context.Background()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "result.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gate := &finalResidentStore2749{Store: db, reject: true, entered: make(chan struct{}), proceed: make(chan struct{})}
	game := &data.Game{
		Floors: map[int]*data.Floor{fishingVillage: {ID: fishingVillage, W: 1, H: 1, Tiles: []uint16{1}, Objs: []uint16{0}}},
		Tiles:  data.TileSet{0: {Walkable: 1}, 1: {Walkable: 1}},
	}
	w := New(game, gate, slog.New(slog.NewTextHandler(io.Discard, nil)), 2749)
	defer close(w.saves)
	defer close(w.fam.saves)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	w.RecordAIHistory = false
	if err := w.LoadAIActors(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	p := w.aiActors.profiles[aiCompanionProfiles]
	const durable, ordinary, final = 417, 418, 419 // Synthetic markers, not economy operations.
	p.char.Gold = durable
	e := w.placeAIActor(p, fishingVillage, 0, 0)
	if e == nil || len(w.players) != 1 || !w.Flush(time.Second) {
		t.Fatal("want one resident and a completed initial save")
	}
	pending := func() bool {
		w.saveMu.Lock()
		defer w.saveMu.Unlock()
		_, ok := w.saveLatest[p.key]
		return ok
	}
	gate.key, gate.armed = p.key, true
	atHead, releaseHead := make(chan struct{}), make(chan struct{})
	allowHead := sync.OnceFunc(func() { close(releaseHead) })
	allowStore := sync.OnceFunc(func() { close(gate.proceed) })
	abortStage := make(chan struct{})
	abort := sync.OnceFunc(func() { close(abortStage) })
	var done chan struct{}
	defer func() {
		abort()
		allowHead()
		allowStore()
		if done != nil {
			<-done
		}
		if !w.Flush(time.Second) {
			t.Error("cleanup did not drain the save queue")
		}
	}()
	if older {
		e.char.Gold = ordinary
		w.save(e)
		synctest.Wait()
		select {
		case <-gate.entered: // The ordinary job was popped before Run entered shutdown.
		default:
			t.Fatal("ordinary job did not hit the write gate")
		}
		if pending() {
			t.Fatal("ordinary job did not leave the coalescing map")
		}
	}
	w.saves <- func() { close(atHead); <-releaseHead }
	if !older {
		<-atHead // Park the worker before the first final job can be popped.
	}

	var interposed bool
	if older || splitFinal {
		// In this fixture saveAIActor reads the World clock while building each
		// snapshot, before enqueue. The first clock read with this key pending
		// is in the second producer, not a guessed call count or a sleep.
		w.now = func() time.Time {
			if !interposed && pending() {
				if older {
					// Let the ordinary rejection finish while Run is staging
					// its final writes. Keep the worker parked before those.
					allowStore()
					<-atHead
					interposed = pending()
				} else {
					allowHead()
					select {
					case <-gate.entered:
						interposed = !pending() // First final job popped; second has not enqueued.
					case <-abortStage:
					}
				}
			}
			return now
		}
	}
	e.char.Gold = final
	stop, cancel := context.WithCancel(ctx)
	cancel()
	done = make(chan struct{})
	var result error
	go func() { defer close(done); result = runFinalSave2749(w, stop) }()
	synctest.Wait()
	staged := pending() && len(gate.attempts) == 0
	if older || splitFinal {
		staged = interposed && pending() && len(gate.attempts) == 1
	}
	abort()
	allowHead()
	allowStore()
	<-done
	if !w.Flush(time.Second) || !staged || gate.archived != 0 {
		t.Fatalf("invalid diagnosis: staged=%t interposed=%t archive=%d", staged, interposed, gate.archived)
	}

	wantGold := []int{final}
	wantDurable := durable
	if older || splitFinal {
		wantGold = append(wantGold, final)
		wantDurable = final
	}
	if older {
		wantGold[0] = ordinary
	}
	if len(gate.attempts) != len(wantGold) {
		t.Fatalf("got %d attempts, want %d", len(gate.attempts), len(wantGold))
	}
	checkPayload := func(raw string, gold int) {
		t.Helper()
		var save aiActorSave
		if err := json.Unmarshal([]byte(raw), &save); err != nil {
			t.Fatal(err)
		}
		if save.ID != e.char.ID || save.Gold != gold {
			t.Fatalf("wrong snapshot: id=%d gold=%d, want id=%d gold=%d", save.ID, save.Gold, e.char.ID, gold)
		}
	}
	for i, attempt := range gate.attempts {
		checkPayload(attempt.raw, wantGold[i])
		if i == 0 && !errors.Is(attempt.err, errFinalResidentSave2749) || i > 0 && attempt.err != nil {
			t.Fatalf("wrong store result at attempt %d: %v", i+1, attempt.err)
		}
	}
	raw, err := db.GetKV(ctx, p.key)
	if err != nil {
		t.Fatal(err)
	}
	checkPayload(raw, wantDurable)
	return result, len(gate.attempts), wantDurable
}
