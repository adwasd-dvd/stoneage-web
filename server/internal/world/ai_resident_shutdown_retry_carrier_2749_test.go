package world

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

// A synthetic report through the real blocker; does not claim the native
// scheduler produced it at these times or that shutdown drained any work.
func TestResidentShutdownRetryCarrier2749(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	g, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	p := &activities.Script{ID: "resident-shutdown-2749-carrier", Title: "受阻时间载体夹具", RunMinutes: 10,
		Code: [][]string{{"delay", "0"}, {"delay", "120000"}}}
	step := activities.Step{Plan: p.Title, Task: "同一步", Blocked: "合成同因拒绝"}
	var raw [2]string
	var blocked, retry, questAt, reviewAt, savedAt, enteredAt [2]time.Time
	var remaining [2]int
	// Collect both old rows even when only the collision diagnostic is selected.
	for i, name := range []string{"once", "same_reason_again"} {
		path := filepath.Join(t.TempDir(), "resident.db")
		now := t0
		w, _, a, stop := openShutdownRetryCarrier2749(t, g, p, path, &now)
		e := w.placeAIActor(a, fishingVillage, 67, 62)
		if e == nil {
			t.Fatal("source placement failed")
		}
		w.startResidentScript(e, p)
		r, key := a.resident, a.key
		run := r.script
		w.residentActivityBlocked(e, step, step.Blocked)
		if !run.blockedAt.Equal(t0) || !r.nextPetQuest.Equal(t0.Add(time.Minute)) ||
			!r.nextActivityReview.Equal(t0.Add(6*time.Minute)) || len(a.history) == 0 {
			t.Fatal("initial block did not stamp retry and history windows")
		}
		n, h := len(a.history), a.history[len(a.history)-1]
		if h.Kind != "任务卡关" || h.At != t0.Unix() {
			t.Fatal("initial task block missing from history")
		}
		if i == 1 {
			now = t0.Add(time.Minute)
			w.residentActivityBlocked(e, step, step.Blocked)
			if !run.blockedAt.Equal(now) || !r.nextPetQuest.Equal(now.Add(time.Minute)) ||
				!r.nextActivityReview.Equal(t0.Add(6*time.Minute)) || len(a.history) != n || a.history[n-1] != h {
				t.Fatal("repeat must refresh the live block without refreshing review or history")
			}
		}
		deadline := run.blockedAt.Add(residentScriptBlockedWindow)
		blocked[i], retry[i], questAt[i], reviewAt[i] = run.blockedAt, deadline, r.nextPetQuest, r.nextActivityReview
		now = t0.Add(298 * time.Second)
		if run.pc != 0 || w.residentPauseExclusion(run) != "近期遇阻，暂缓重试" {
			t.Fatal("both arms must still be blocked at saved PC0")
		}
		w.saveAIActor(e) // exactly the same explicit save time in both arms
		stop()

		now = t0.Add(300 * time.Second)
		if now.Before(deadline) != (i == 1) {
			t.Fatal("live deadline must allow only the once-blocked arm")
		}
		v, db, a, _ := openShutdownRetryCarrier2749(t, g, p, path, &now)
		value, err := db.GetKV(t.Context(), key) // read before placement can save again
		if err != nil || value == "" {
			t.Fatalf("saved row present=%t err=%v", value != "", err)
		}
		var saved aiActorSave
		if err := json.Unmarshal([]byte(value), &saved); err != nil {
			t.Fatal(err)
		}
		if len(saved.History) != n || saved.History[n-1] != h || a.key != key {
			t.Fatal("disk must contain the initial task block and no second history entry")
		}
		e = v.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
		r = a.resident
		cp := r.scriptCheckpoint
		if e == nil || r.script != nil || cp == nil || cp.Resident == nil || cp.Program != p.ID ||
			!cp.SavedAt.Equal(t0.Add(298*time.Second)) || len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].PC != 0 {
			t.Fatal("reopen must present the same pending PC0 and save instant")
		}
		raw[i] = value
		savedAt[i], enteredAt[i], remaining[i] = cp.SavedAt, cp.Resident.EntryAt, cp.Resident.RemainingSeconds
		var claimed, keptCheckpoint, unchangedCounters, waiting, noRun bool
		var problem string
		var beforeStats, afterStats residentScriptResumeStats
		var activeFromCheckpoint, activeOriginalProgram bool
		var slotsBefore, slotsAfter, slotsDelta, activePC int
		t.Run("reopen_contract/"+name, func(t *testing.T) {
			before := v.aiActors.scriptResume
			beforeSlots := v.aiActors.activeScriptTrials
			problem, waiting = v.residentCheckpointProblem(e, cp)
			got := v.resumeResidentScript(e)
			after := v.aiActors.scriptResume
			claimed, keptCheckpoint, noRun = got, r.scriptCheckpoint == cp, r.script == nil
			unchangedCounters = before == after
			beforeStats, afterStats = before, after
			slotsBefore, slotsAfter = beforeSlots, v.aiActors.activeScriptTrials
			slotsDelta, activePC = slotsAfter-slotsBefore, -1
			if r.script != nil {
				activePC = r.script.pc
				activeFromCheckpoint, activeOriginalProgram = r.script.resumed == cp, r.script.entryID == p.ID
			}
			if i == 0 {
				if !got || r.scriptCheckpoint != nil || r.script == nil || r.script.pc != 0 || after.Resumed != before.Resumed+1 || after.Dropped != before.Dropped {
					t.Error("at +300s the first arm should claim PC0 once, not run it")
				}
			} else if got || r.scriptCheckpoint != cp || r.script != nil || after != before {
				t.Error("at +300s the refreshed block must still wait with its checkpoint (until +360s)")
			}
		})
		if i == 1 {
			t.Run("same_reason_again_facets", func(t *testing.T) {
				// Inspect the same reopen attempt; do not claim or advance again.
				t.Logf("live offsets: blocked=%v retry=%v quest=%v review=%v; cold qualification: problem=%q wait=%t",
					blocked[i].Sub(t0), retry[i].Sub(t0), questAt[i].Sub(t0), reviewAt[i].Sub(t0), problem, waiting)
				t.Logf("+300s claim: claimed=%t kept_original=%t run_published=%t PC=%d from_original=%t original_program=%t (no interpreter call)",
					claimed, keptCheckpoint, !noRun, activePC, activeFromCheckpoint, activeOriginalProgram)
				t.Logf("+300s counters(pre→post): suspended=%d→%d resumed=%d→%d dropped=%d→%d handed_back=%d→%d slots=%d→%d",
					beforeStats.Suspended, afterStats.Suspended, beforeStats.Resumed, afterStats.Resumed, beforeStats.Dropped, afterStats.Dropped,
					beforeStats.HandedBack, afterStats.HandedBack, slotsBefore, slotsAfter)
				if claimed {
					t.Error("+300s: claimed before the refreshed deadline")
				}
				if !keptCheckpoint {
					t.Error("+300s: did not retain the original pending checkpoint")
				}
				if !noRun {
					t.Errorf("+300s: active run published at PC%d (claim is not script execution)", activePC)
				}
				if !unchangedCounters || slotsDelta != 0 {
					t.Errorf("+300s: counters changed=%t, delta resumed=%d dropped=%d slots=%d", !unchangedCounters, afterStats.Resumed-beforeStats.Resumed, afterStats.Dropped-beforeStats.Dropped, slotsDelta)
				}
				// These are the eight components of the old +300s verdict,
				// decided on the same pre/post scalars on the test goroutine.
				// An active run is publication evidence, not execution.
				checks := []shutdownRetryCheck2749{
					{"claimed", !claimed}, {"kept_checkpoint", keptCheckpoint}, {"no_active", noRun},
					{"suspended", beforeStats.Suspended == afterStats.Suspended},
					{"resumed", beforeStats.Resumed == afterStats.Resumed},
					{"dropped", beforeStats.Dropped == afterStats.Dropped},
					{"handed_back", beforeStats.HandedBack == afterStats.HandedBack},
					{"slots", slotsDelta == 0},
				}
				fields := []string{"claimed", "kept_checkpoint", "no_active", "suspended", "resumed", "dropped", "handed_back", "slots"}
				var bad []string
				for _, check := range checks {
					if !check.ok {
						bad = append(bad, check.name)
					}
				}
				mask, err := shutdownRetryMask2749(fields, bad)
				if err != nil {
					t.Run("p300s/encoding_error", func(t *testing.T) { t.Error(err) })
					return
				}
				t.Run(fmt.Sprintf("p300s/m%02x", mask), func(t *testing.T) {
					if mask != 0 {
						t.Error("original +300s wait assertion component failed")
					}
				})
			})
		}
	}
	// Baseline diagnostic, not a green condition for the future carrier.
	t.Run("old_full_row_collision", func(t *testing.T) {
		var fields [2]map[string]json.RawMessage
		for i, value := range raw {
			if err := json.Unmarshal([]byte(value), &fields[i]); err != nil {
				t.Fatalf("arm %d lacks a usable save: %v", i, err)
			}
		}
		var differing []string
		for k, v := range fields[0] {
			if string(v) != string(fields[1][k]) {
				differing = append(differing, k)
			}
		}
		for k := range fields[1] {
			if _, ok := fields[0][k]; !ok {
				differing = append(differing, k)
			}
		}
		slices.Sort(differing)
		if len(differing) != 0 || raw[0] != raw[1] {
			t.Fatalf("old rows distinguishable: differing top-level fields=%q bytesEqual=%t", differing, raw[0] == raw[1])
		}
	})
	t.Run("old_row_clock_evidence", func(t *testing.T) {
		// Classify fields from the two reads above; no additional writes or
		// restores. A coincident scalar is not proof of ownership or of a reader.
		var rows [2]any
		for i, value := range raw {
			dec := json.NewDecoder(strings.NewReader(value))
			dec.UseNumber()
			if err := dec.Decode(&rows[i]); err != nil {
				t.Fatalf("arm %d: cannot read disk field structure: %v", i, err)
			}
		}
		var paths, candidates []string
		shutdownCarrierDiff2749("$", rows[0], rows[1], func(path string, a, b any) {
			paths = append(paths, path)
			for _, clock := range []struct {
				name string
				pair [2]time.Time
			}{
				{"last_block", blocked}, {"retry_deadline", retry}, {"quest_backoff", questAt},
			} {
				if shutdownCarrierClockPair2749(a, b, clock.pair, savedAt) {
					candidates = append(candidates, path+":"+clock.name)
				}
			}
		})
		slices.Sort(paths)
		slices.Sort(candidates)
		t.Logf("changed JSON paths=%q (same bytes=%t); clock-shaped pairs=%q", paths, raw[0] == raw[1], candidates)
		t.Logf("known checkpoint clocks: saved=(%v,%v) entry=(%v,%v) script remaining seconds=(%d,%d); history and PC0 guarded above",
			savedAt[0].Sub(t0), savedAt[1].Sub(t0), enteredAt[0].Sub(t0), enteredAt[1].Sub(t0), remaining[0], remaining[1])
		if len(candidates) != 0 {
			t.Log("candidate scalar pairs require checking field meaning and the native reopen reader; not accepted as retry evidence")
		} else {
			t.Log("no directly recognizable changed scalar for the three observed clocks; does not rule out unknown encodings")
		}
	})
}

// Visit only differences, reporting paths, not save contents.
func shutdownCarrierDiff2749(path string, a, b any, changed func(string, any, any)) {
	if reflect.DeepEqual(a, b) {
		return
	}
	switch left := a.(type) {
	case map[string]any:
		if right, ok := b.(map[string]any); ok {
			for k, old := range left {
				if newValue, exists := right[k]; exists {
					shutdownCarrierDiff2749(path+"."+k, old, newValue, changed)
				} else {
					changed(path+"."+k, old, nil)
				}
			}
			for k, newValue := range right {
				if _, exists := left[k]; !exists {
					changed(path+"."+k, nil, newValue)
				}
			}
			return
		}
	case []any:
		if right, ok := b.([]any); ok && len(left) == len(right) {
			for i := range left {
				shutdownCarrierDiff2749(fmt.Sprintf("%s[%d]", path, i), left[i], right[i], changed)
			}
			return
		}
	}
	changed(path, a, b)
}

func shutdownCarrierClockPair2749(a, b any, clock, saved [2]time.Time) bool {
	if left, ok := a.(string); ok {
		right, ok := b.(string)
		t0, err0 := time.Parse(time.RFC3339Nano, left)
		t1, err1 := time.Parse(time.RFC3339Nano, right)
		return ok && err0 == nil && err1 == nil && t0.Equal(clock[0]) && t1.Equal(clock[1])
	}
	left, ok0 := a.(json.Number)
	right, ok1 := b.(json.Number)
	if !ok0 || !ok1 {
		return false
	}
	x, err0 := left.Int64()
	y, err1 := right.Int64()
	if err0 != nil || err1 != nil {
		return false
	}
	return x == clock[0].Unix() && y == clock[1].Unix() ||
		x == clock[0].UnixMilli() && y == clock[1].UnixMilli() ||
		x == int64(clock[0].Sub(saved[0])/time.Second) && y == int64(clock[1].Sub(saved[1])/time.Second)
}

// No World.Run ticker: only real save worker, SQLite and resident load. The
// caller exclusively drives time and resident actions, without patching reload.
func openShutdownRetryCarrier2749(t *testing.T, g *data.Game, p *activities.Script, path string, now *time.Time) (*World, store.Store, *aiActorProfile, func()) {
	t.Helper()
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 2749)
	w.now = func() time.Time { return *now }
	w.RecordAIHistory = true
	closed := false
	stop := func() {
		if closed {
			return
		}
		closed = true
		if !w.Flush(5 * time.Second) {
			t.Fatal("save worker did not pass its barrier")
		}
		familyDone := make(chan struct{})
		select {
		case w.fam.saves <- func() { close(familyDone) }:
		case <-time.After(5 * time.Second):
			t.Fatal("family worker did not accept cleanup barrier")
		}
		select {
		case <-familyDone:
		case <-time.After(5 * time.Second):
			t.Fatal("family worker did not pass cleanup barrier")
		}
		close(w.saves)
		close(w.fam.saves)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(stop)
	if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if w.aiActors.scripts == nil {
		w.aiActors.scripts = make(map[string]*activities.Script)
	}
	w.aiActors.scripts[p.ID] = p
	return w, db, w.aiActors.profiles[aiCompanionProfiles], stop
}
