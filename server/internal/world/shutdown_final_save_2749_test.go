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

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

var errFinalResidentSave2749 = errors.New("2749: rejected final resident write")

type finalResidentAttempt2749 struct {
	raw string
	err error
}

// Observe only this resident, after the old checkpoint has drained. Refuse the
// first attempt at most once; an unexpected second write must not be hidden.
type finalResidentStore2749 struct {
	store.Store
	key              string
	armed, reject    bool
	entered, proceed chan struct{}
	attempts         []finalResidentAttempt2749
	archived         int
}

func (s *finalResidentStore2749) PutKV(ctx context.Context, key, value string) error {
	if !s.armed || key != s.key {
		return s.Store.PutKV(ctx, key, value)
	}
	idx := len(s.attempts)
	s.attempts = append(s.attempts, finalResidentAttempt2749{raw: value})
	if idx == 0 && s.entered != nil {
		close(s.entered)
		<-s.proceed
	}
	var err error
	if s.reject && idx == 0 {
		err = errFinalResidentSave2749
	} else {
		err = s.Store.PutKV(ctx, key, value)
	}
	s.attempts[idx].err = err
	return err
}

func (s *finalResidentStore2749) PutAIProfile(ctx context.Context, key, value string) error {
	if s.armed && key == s.key {
		s.archived++ // Guard the ordinary KV fixture against an unobserved archive write.
	}
	return s.Store.PutAIProfile(ctx, key, value)
}

// Let exactly the same assertions run on the old void Run and on the proposed
// error-returning Run. A void return cannot report a durable-write failure.
func runFinalSave2749(w *World, ctx context.Context) error {
	switch run := any(w.Run).(type) {
	case func(context.Context):
		run(ctx)
		return nil
	case func(context.Context) error:
		return run(ctx)
	default:
		panic("2749: unknown World.Run signature")
	}
}

func TestShutdownFinalResidentSave2749(t *testing.T) {
	for _, test := range []struct {
		name   string
		reject bool
	}{{"one_final_write_rejected", true}, {"write_succeeds_and_resumes_once", false}} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { checkFinalResidentSave2749(t, test.reject, false) })
		})
	}
}

// A queue-path diagnostic, not a second World.Run failure or a service test.
func TestShutdownFinalResidentSplitQueue2749(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { checkFinalResidentSave2749(t, true, true) })
}

func checkFinalResidentSave2749(t *testing.T, reject, split bool) {
	t.Helper()
	const parentID, childID = "2749-parent", "2749-child"
	const gold, itemID, itemPile = 417, 274901, 3
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "only-synthetic.db")
	open := func() store.Store {
		t.Helper()
		db, err := store.OpenSQLite(path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	read := func(db store.Store, key string) string {
		t.Helper()
		raw, err := db.GetKV(ctx, key)
		if err != nil || raw == "" {
			t.Fatalf("missing test row %q: %v", key, err)
		}
		return raw
	}
	decode := func(raw string) aiActorSave {
		t.Helper()
		var save aiActorSave
		if err := json.Unmarshal([]byte(raw), &save); err != nil {
			t.Fatal(err)
		}
		return save
	}
	checkCP := func(cp *scriptCheckpoint, pc int, n string) {
		t.Helper()
		if cp == nil || cp.Program != parentID || cp.Step != pc+1 || cp.Resident == nil {
			t.Fatalf("not original checkpoint at child PC=%d: %+v", pc, cp)
		}
		frames := cp.Resident.Frames
		if len(frames) != 2 || frames[0].Script != parentID || frames[0].PC != 2 ||
			frames[1].Script != childID || frames[1].PC != pc || cp.Resident.Vars["@n"] != n {
			t.Fatalf("wrong checkpoint stack/vars: frames=%+v n=%q, want child PC=%d n=%q", frames, cp.Resident.Vars["@n"], pc, n)
		}
	}
	assets := func(owner int64) (*inventory, *petBag) {
		inv := &inventory{}
		inv[data.EquipSlots] = &Item{ID: itemID, Pile: itemPile}
		bag := &petBag{Battle: 0, Ride: -1}
		bag.Pets[0] = &Pet{Name: "原宠2749", Owner: owner, Sprite: 100001, Level: 2, HP: 13, Vital: 5, TempNo: 23}
		return inv, bag
	}
	checkAssets := func(stage string, gotGold int, inv *inventory, bag *petBag, owner int64) {
		t.Helper()
		wantInv, wantPets := assets(owner)
		if gotGold != gold || inv.String() != wantInv.String() || bag.String() != wantPets.String() {
			t.Fatalf("%s changed original gold, item slots or pets (gold=%d)", stage, gotGold)
		}
	}
	game := &data.Game{
		Floors: map[int]*data.Floor{fishingVillage: {ID: fishingVillage, Name: "2749", W: 1, H: 1, Tiles: []uint16{1}, Objs: []uint16{0}}},
		Tiles:  data.TileSet{0: {Walkable: 1}, 1: {Walkable: 1}},
		Items:  map[int]*data.ItemDef{itemID: {ID: itemID, CanPile: true}},
	}
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	setup := func(db store.Store) (*World, *aiActorProfile, *activities.Script) {
		t.Helper()
		w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 2749)
		w.now = func() time.Time { return now }
		// No history archival, commissions, encounters, autonomous ticks or network.
		w.RecordAIHistory = false
		if err := w.LoadAIActors(ctx, 1, 1); err != nil {
			t.Fatal(err)
		}
		parent := &activities.Script{ID: parentID, Title: parentID, Code: [][]string{
			{"let", "@n", "=", "7"}, {"run", childID}, {"delay", "1000"},
		}}
		child := &activities.Script{ID: childID, Title: childID, Code: [][]string{
			{"delay", "1000"}, {"let", "@n", "+", "1"}, {"delay", "1000"},
			{"let", "@n", "+", "1"}, {"delay", "1000"}, {"let", "@n", "+", "1"}, {"delay", "1000"},
		}}
		w.aiActors.scripts = map[string]*activities.Script{parentID: parent, childID: child}
		return w, w.aiActors.profiles[aiCompanionProfiles], parent
	}
	first := open()
	closed := false
	defer func() {
		if !closed {
			_ = first.Close()
		}
	}()
	gate := &finalResidentStore2749{Store: first, reject: reject}
	w, p, script := setup(gate)
	defer close(w.saves)
	defer close(w.fam.saves)
	gate.key = p.key
	p.char.Gold = gold
	inv, bag := assets(p.char.ID)
	p.char.Items, p.char.Pets, p.petCareInitialized = inv.String(), bag.String(), true
	e := w.placeAIActor(p, fishingVillage, 0, 0)
	if e == nil || len(w.players) != 1 || !w.Flush(time.Second) {
		t.Fatal("want exactly one online resident with its initial placement flushed")
	}
	w.startResidentScript(e, script)
	if !w.stepResidentScript(e) {
		t.Fatal("did not reach first child wait")
	}
	checkCP(w.residentScriptCheckpoint(e, p.resident.script, false), 0, "7")
	w.save(e)
	if !w.Flush(time.Second) {
		t.Fatal("old checkpoint did not drain")
	}
	oldRaw := read(first, p.key)
	checkCP(decode(oldRaw).ScriptCheckpoint, 0, "7")
	now = now.Add(time.Second)
	if !w.stepResidentScript(e) {
		t.Fatal("did not advance to second child wait")
	}
	checkCP(w.residentScriptCheckpoint(e, p.resident.script, false), 2, "8")

	pending := func() bool {
		w.saveMu.Lock()
		defer w.saveMu.Unlock()
		_, queued := w.saveLatest[p.key]
		return queued
	}
	var result error
	var staged bool
	gate.armed = true
	if split {
		// Force the opposite order: the first job has been popped before the
		// second producer runs. A Store-side gate alone cannot coalesce those.
		gate.entered, gate.proceed = make(chan struct{}), make(chan struct{})
		allowWrite := sync.OnceFunc(func() { close(gate.proceed) })
		defer allowWrite()
		w.save(e)
		synctest.Wait()
		select {
		case <-gate.entered:
		default:
			t.Fatal("split control never entered the first popped write")
		}
		popped := !pending()
		w.saveProgress(e)
		staged = popped && pending() && len(gate.attempts) == 1
		allowWrite()
	} else {
		// Park the real worker ahead of dequeue, not inside Store.PutKV.
		// Both ordinary shutdown producers can coalesce before either hits SQLite.
		parked, release := make(chan struct{}), make(chan struct{})
		w.saves <- func() { close(parked); <-release }
		<-parked
		stop, cancel := context.WithCancel(ctx)
		cancel() // the only World.Run turn is the actual cancellation branch
		done := make(chan error, 1)
		go func() { done <- runFinalSave2749(w, stop) }()
		synctest.Wait()
		staged = pending() && len(gate.attempts) == 0 && gate.archived == 0
		close(release)
		result = <-done
	}
	if !w.Flush(time.Second) {
		t.Fatal("queue sentinel did not pass after final write")
	}
	owner := p.char.ID
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true

	freshDB := open()
	defer freshDB.Close()
	freshRaw := read(freshDB, p.key)
	var refused, written int
	var writtenRaw string
	for _, attempt := range gate.attempts {
		switch {
		case errors.Is(attempt.err, errFinalResidentSave2749):
			refused++
		case attempt.err == nil:
			written++
			writtenRaw = attempt.raw
		default:
			t.Errorf("unexpected underlying store failure: %v", attempt.err)
		}
	}
	freshPC := -1
	if cp := decode(freshRaw).ScriptCheckpoint; cp != nil && cp.Resident != nil && len(cp.Resident.Frames) == 2 {
		freshPC = cp.Resident.Frames[1].PC
	}
	t.Logf("staged=%t sentinel=passed attempts=%d refused=%d successful=%d archive=%d reopenedChildPC=%d",
		staged, len(gate.attempts), refused, written, gate.archived, freshPC)
	wantAttempts, wantRefused, wantWritten := 1, 0, 1
	wantRaw, wantPC, wantN := writtenRaw, 2, "8"
	if reject && !split {
		wantRefused, wantWritten = 1, 0
		wantRaw, wantPC, wantN = oldRaw, 0, "7"
	} else if split {
		wantAttempts, wantRefused = 2, 1
	}
	if !staged || len(gate.attempts) != wantAttempts || refused != wantRefused || written != wantWritten || gate.archived != 0 {
		t.Fatalf("wrong queue or write outcome, want staged non-archive attempts/refused/successful=%d/%d/%d",
			wantAttempts, wantRefused, wantWritten)
	}
	for _, attempt := range gate.attempts {
		state := decode(attempt.raw)
		checkCP(state.ScriptCheckpoint, 2, "8")
		if state.ID != owner {
			t.Fatal("final write did not target the original resident")
		}
		checkAssets("final payload", state.Gold, parseInventory(state.Items), parsePets(state.Pets), owner)
	}
	if freshRaw != wantRaw {
		t.Fatal("fresh SQLite handle did not read the expected durable snapshot")
	}
	fresh, restored, _ := setup(freshDB)
	defer close(fresh.saves)
	defer close(fresh.fam.saves)
	if restored.key != p.key || restored.char.ID != owner {
		t.Fatal("reopen substituted a different resident")
	}
	checkCP(restored.resident.scriptCheckpoint, wantPC, wantN)
	checkAssets("reloaded profile", restored.char.Gold, parseInventory(restored.char.Items), parsePets(restored.char.Pets), owner)
	if split {
		return // Only the two producers and queue were exercised, not World.Run.
	}
	if reject {
		if !errors.Is(result, errFinalResidentSave2749) {
			t.Fatalf("final resident write rejected once, queue drained and SQLite reopened old PC=0, but World.Run returned %v", result)
		}
		return
	}
	if result != nil {
		t.Fatalf("successful final write reported an error: %v", result)
	}
	returned := fresh.placeAIActor(restored, restored.char.Floor, restored.char.X, restored.char.Y)
	if returned == nil || !fresh.Flush(time.Second) || !fresh.resumeResidentScript(returned) || !fresh.stepResidentScript(returned) {
		t.Fatal("did not resume from the reopened program")
	}
	checkCP(fresh.residentScriptCheckpoint(returned, restored.resident.script, false), 2, "8")
	now = now.Add(time.Second)
	if !fresh.stepResidentScript(returned) || !fresh.stepResidentScript(returned) {
		t.Fatal("did not execute the original next instruction and hold its next wait")
	}
	checkCP(fresh.residentScriptCheckpoint(returned, restored.resident.script, false), 4, "9")
	checkAssets("after one resumed instruction", returned.char.Gold, returned.inv, returned.pets, owner)
}
