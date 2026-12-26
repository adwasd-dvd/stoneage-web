package world

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

var errFinalResidentSave2749 = errors.New("2749: rejected final resident write")

// Pass through to SQLite except for the selected resident's final snapshot.
// arm is set only after Flush and before the cancellation path is entered.
type finalResidentStore2749 struct {
	store.Store
	key, attempted string
	armed, reject  bool
	attempts       int
}

func (s *finalResidentStore2749) PutKV(ctx context.Context, key, value string) error {
	if s.armed && key == s.key {
		s.attempts++
		s.attempted = value
		if s.reject {
			return errFinalResidentSave2749
		}
	}
	return s.Store.PutKV(ctx, key, value)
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
			synctest.Test(t, func(t *testing.T) { checkFinalResidentSave2749(t, test.reject) })
		})
	}
}

func checkFinalResidentSave2749(t *testing.T, reject bool) {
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

	// Park the real worker until both shutdown save calls have enqueued. This
	// freezes their normal same-key coalescing before either can hit the DB.
	parked, release := make(chan struct{}), make(chan struct{})
	w.saves <- func() { close(parked); <-release }
	<-parked
	gate.armed = true
	stop, cancel := context.WithCancel(ctx)
	cancel() // the only World.Run turn is the actual cancellation branch
	done := make(chan error, 1)
	go func() { done <- runFinalSave2749(w, stop) }()
	synctest.Wait()
	close(release)
	result := <-done
	if !w.Flush(time.Second) {
		t.Fatal("queue sentinel did not pass after final write")
	}
	if gate.attempts != 1 {
		t.Fatalf("final write gate hit %d times, want one", gate.attempts)
	}
	state := decode(gate.attempted)
	checkCP(state.ScriptCheckpoint, 2, "8")
	owner := p.char.ID
	if state.ID != owner {
		t.Fatal("final write did not target the original resident")
	}
	checkAssets("final payload", state.Gold, parseInventory(state.Items), parsePets(state.Pets), owner)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true

	freshDB := open()
	defer freshDB.Close()
	freshRaw := read(freshDB, p.key)
	wantRaw, wantPC, wantN := gate.attempted, 2, "8"
	if reject {
		wantRaw, wantPC, wantN = oldRaw, 0, "7"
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
