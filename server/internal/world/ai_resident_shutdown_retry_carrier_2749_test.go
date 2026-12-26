package world

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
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
		t.Run("reopen_contract/"+name, func(t *testing.T) {
			before := v.aiActors.scriptResume
			got := v.resumeResidentScript(e)
			after := v.aiActors.scriptResume
			if i == 0 {
				if !got || r.scriptCheckpoint != nil || r.script == nil || r.script.pc != 0 || after.Resumed != before.Resumed+1 || after.Dropped != before.Dropped {
					t.Error("at +300s the first arm should claim PC0 once, not run it")
				}
			} else if got || r.scriptCheckpoint != cp || r.script != nil || after != before {
				t.Error("at +300s the refreshed block must still wait with its checkpoint (until +360s)")
			}
		})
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
