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
	if err := db.AcceptAngelMission(ctx, offer.ID, AngelMissionActor{ID: hero.ID}, 400, 900, "wrong owner"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("hero must not accept in the angel's place: %v", err)
	}
	checkInventory("original")
	if err := db.AcceptAngelMission(ctx, offer.ID, AngelMissionActor{ID: angel.ID}, 599, 900, "both tokens"); err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(ctx, offer.ID, AngelMissionActor{ID: angel.ID}, 599, 901, "duplicate tokens"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("repeat acceptance could duplicate tokens: %v", err)
	}
	if err := db.DeclineAngelMission(ctx, offer.ID, AngelMissionActor{ID: angel.ID}); err != nil {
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
	found, err := db.FindAngelMission(ctx, AngelMissionActor{ID: hero.ID})
	if err != nil || found.ID != offer.ID || found.State != AngelMissionActive || found.Deadline != 900 {
		t.Fatalf("reloaded hero mission %+v, %v", found, err)
	}
	checkInventory("both tokens")
}

func TestAngelMissionAccountServerTiming(t *testing.T) {
	path := filepath.Join(t.TempDir(), "angel-clock.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := t.Context()
	const start int64 = 10000
	offer := func(angel, hero string) AngelMission {
		t.Helper()
		var chars [2]Character
		for i, name := range []string{angel, hero} {
			account, err := db.CreateAccount(ctx, name, "pw", "")
			if err != nil {
				t.Fatal(err)
			}
			chars[i], err = db.CreateCharacter(ctx, Character{AccountID: account.ID, Name: name})
			if err != nil {
				t.Fatal(err)
			}
		}
		m, err := db.OfferAngelMission(ctx, AngelMission{
			AngelID: chars[0].ID, HeroID: chars[1].ID, Mission: 1, Deadline: start + 3600,
		}, [2]AngelMissionEvents{})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	waiting := offer("invite-angel", "invite-hero")
	active := offer("active-angel", "active-hero")
	completed := offer("finish-angel", "finish-hero")
	for _, m := range []AngelMission{active, completed} {
		if err := db.AcceptAngelMission(ctx, m.ID, AngelMissionActor{ID: m.AngelID}, start, start+7200, "tokens"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.CompleteAngelMission(ctx, completed.ID, AngelMissionActor{ID: completed.HeroID}, start+7000, 1,
		"hero inventory", AngelMissionEvents{Done: "226"}); err != nil {
		t.Fatal(err)
	}
	check := func(m AngelMission, state AngelMissionState, deadline int64) {
		t.Helper()
		got, err := db.FindAngelMission(ctx, AngelMissionActor{ID: m.HeroID})
		if err != nil || got.State != state || got.Deadline != deadline {
			t.Fatalf("mission %d is %+v (%v), want state %d deadline %d", m.ID, got, err, state, deadline)
		}
	}
	sweep := func(elapsed int64) {
		t.Helper()
		if err := db.SweepAngelMissions(ctx, start+elapsed); err != nil {
			t.Fatal(err)
		}
	}
	check(completed, AngelMissionHeroComplete, start+14200)
	sweep(3600)
	check(waiting, AngelMissionOffered, start+3600)
	sweep(3601)
	check(waiting, AngelMissionOffered, start+3600)
	sweep(3900)
	check(waiting, 0, 0)
	if err := db.AcceptAngelMission(ctx, waiting.ID, AngelMissionActor{ID: waiting.AngelID}, start+3900, start+11100, "tokens"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("a removed offer must reject stale replies: %v", err)
	}
	sweep(7500)
	check(active, AngelMissionExpired, start+7500+86400)
	check(completed, AngelMissionHeroComplete, start+14200)
	if err := db.ClaimAngelMissionReward(ctx, completed.ID, AngelMissionActor{ID: completed.HeroID}, "reward"); err != nil {
		t.Fatalf("the new reward period must remain open after the original task deadline: %v", err)
	}
	sweep(14400)
	check(completed, AngelMissionExpired, start+14400+86400)
	if err := db.ClaimAngelMissionReward(ctx, completed.ID, AngelMissionActor{ID: completed.AngelID}, "late reward"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("expired mission must reject rewards: %v", err)
	}
	sweep(7500 + 86400)
	check(active, AngelMissionExpired, start+7500+86400)
	sweep(7501 + 86400)
	check(active, AngelMissionExpired, start+7500+86400)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	sweep(7501 + 86400)
	check(active, 0, 0)
	check(completed, AngelMissionExpired, start+14400+86400)
	sweep(14700 + 86400)
	check(completed, 0, 0)
	if count, err := db.AngelHeroCompletions(ctx, AngelMissionActor{ID: completed.HeroID}); err != nil || count != 1 {
		t.Fatalf("cleaning up an expired mission removed its completion count: %d, %v", count, err)
	}
}
