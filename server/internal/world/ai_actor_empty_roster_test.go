package world

import (
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/store"
)

func TestAIActorEmptyRosterReload(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "roster.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for pass := 0; pass < 3; pass++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			a := w.aiActors.profiles[aiCompanionProfiles+i]
			e := w.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
			if pass == 0 {
				if e.pets.Pets[0] == nil {
					t.Fatal("missing initial pet")
				}
				bag := parsePets("")
				if i == 0 {
					pet := e.pets.Pets[0]
					pet.FreeName = "寄存"
					bag.Pool = []*Pet{pet}
					bag.LearnRide = 65
					bag.Licence = [3]uint32{4, 32, 1}
				}
				e.pets = bag
			} else {
				if e.pets.freeCount() != PetSlots || e.pets.Battle != -1 || e.pets.Ride != -1 {
					t.Errorf("pass %d actor %d received %d unintended pet(s)", pass, i, PetSlots-e.pets.freeCount())
				}
				if i == 0 {
					if len(e.pets.Pool) != 1 || e.pets.Pool[0] == nil || e.pets.Pool[0].FreeName != "寄存" || e.pets.Pool[0].Owner != e.char.ID {
						t.Errorf("pass %d lost stored pet", pass)
					}
					if e.pets.LearnRide != 65 || e.pets.Licence != [3]uint32{4, 32, 1} {
						t.Errorf("pass %d lost ride progress", pass)
					}
				}
			}
			w.saveAIActor(e)
		}
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

// A merged resident's separate save must survive the same loading path.
func TestAIActorEmptyRosterArrival(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "arrival.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const id = 504000001
	const key = "ai-player:v1:1:arrival-roster"
	put := func(k string, v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PutKV(t.Context(), k, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	put("resident-roster:v1:1", []map[string]any{{"Key": key, "Template": aiActorTemplates[aiCompanionProfiles].key, "ID": id}})
	bag := parsePets("")
	bag.LearnRide = 43
	bag.Licence[1] = 64
	bag.Pool = []*Pet{{Name: "寄存", Owner: id, TempNo: 223, Level: 25, HP: 25}}
	put(key, aiActorSave{Character: store.Character{ID: id, Name: "旅客", Level: 35, Pets: bag.String()}, PetCareInitialized: true})
	w := New(g, db, slog.Default(), 1)
	defer close(w.saves)
	if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	a := w.aiActors.profiles[aiCompanionProfiles+1]
	if a.key != key || a.char.Pets != bag.String() {
		t.Fatal("merged resident pet bag changed")
	}
}
