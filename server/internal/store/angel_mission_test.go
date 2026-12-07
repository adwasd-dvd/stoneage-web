package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAngelMissionOfferAndAtomicAcceptance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "angel.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	players := make([]Character, 3)
	for i, name := range []string{"angel", "hero", "other"} {
		a, err := db.CreateAccount(ctx, name, "pw", "")
		if err != nil {
			t.Fatal(err)
		}
		players[i], err = db.CreateCharacter(ctx, Character{AccountID: a.ID, Name: name, Items: "original"})
		if err != nil {
			t.Fatal(err)
		}
	}
	angel, hero, other := players[0], players[1], players[2]
	offer, err := db.OfferAngelMission(ctx, AngelMission{AngelID: angel.ID, HeroID: hero.ID, Mission: 2, Deadline: 600}, [2]AngelMissionEvents{})
	if err != nil || offer.ID == 0 || offer.State != AngelMissionOffered {
		t.Fatalf("offer %+v, %v", offer, err)
	}
	if _, err := db.OfferAngelMission(ctx, AngelMission{AngelID: hero.ID, HeroID: other.ID, Mission: 3, Deadline: 700}, [2]AngelMissionEvents{}); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("overlapping mission was not rejected: %v", err)
	}
	checkInventory := func(want string) {
		t.Helper()
		saved, err := db.GetCharacter(ctx, angel.AccountID, angel.ID)
		if err != nil || saved.Items != want {
			t.Fatalf("angel items %q, want %q: %v", saved.Items, want, err)
		}
	}
	if err := db.AcceptAngelMission(ctx, offer.ID, hero.ID, 400, 900, "wrong owner"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("hero must not accept in the angel's place: %v", err)
	}
	if err := db.AcceptAngelMission(ctx, offer.ID, angel.ID, 600, 900, "expired offer"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("acceptance at the deadline must fail: %v", err)
	}
	checkInventory("original")
	if err := db.AcceptAngelMission(ctx, offer.ID, angel.ID, 599, 900, "both tokens"); err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(ctx, offer.ID, angel.ID, 599, 901, "duplicate tokens"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("repeat acceptance could duplicate tokens: %v", err)
	}
	if err := db.DeclineAngelMission(ctx, offer.ID, angel.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	found, err := db.FindAngelMission(ctx, hero.ID)
	if err != nil || found.ID != offer.ID || found.State != AngelMissionActive || found.Deadline != 900 {
		t.Fatalf("reloaded hero mission %+v, %v", found, err)
	}
	checkInventory("both tokens")
}
