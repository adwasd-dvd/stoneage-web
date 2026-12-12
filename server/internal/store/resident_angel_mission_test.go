package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestResidentAngelMissionUpdatesTheRightGeneration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resident-angel.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := t.Context()
	angel := AngelMissionActor{ID: 501000001, Profile: "ai-player:v1:1:angel"}
	hero := AngelMissionActor{ID: 501000002, Profile: "ai-player:v1:1:hero"}
	replacement := AngelMissionActor{ID: 501000003, Profile: hero.Profile}
	seed := func(actor AngelMissionActor, name string) {
		t.Helper()
		raw := fmt.Sprintf(`{"ID":%d,"Name":%q,"Gold":92,"Items":"start","EndEvents":"4,224","NowEvents":"15,226","aiGoal":"train"}`, actor.ID, name)
		if err := db.PutKV(ctx, actor.Profile, raw); err != nil {
			t.Fatal(err)
		}
	}
	profile := func(actor AngelMissionActor) Character {
		t.Helper()
		raw, err := db.GetKV(ctx, actor.Profile)
		if err != nil {
			t.Fatal(err)
		}
		var c Character
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	seed(angel, "使者")
	seed(hero, "勇者")
	m := AngelMission{AngelID: angel.ID, HeroID: hero.ID, AngelProfile: angel.Profile, HeroProfile: hero.Profile,
		Mission: 1, Deadline: 4600}
	wrong := m
	wrong.HeroID = replacement.ID
	clear := [2]AngelMissionEvents{{Done: "4", Now: "15"}, {Done: "4", Now: "15"}}
	if _, err := db.OfferAngelMission(ctx, wrong, clear); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("offering to another generation must fail: %v", err)
	}
	if c := profile(angel); c.EndEvents != "4,224" {
		t.Fatalf("failed assignment partially cleared the other resident's progress: %+v", c)
	}
	m, err = db.OfferAngelMission(ctx, m, clear)
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []AngelMissionActor{angel, hero} {
		if c := profile(actor); c.ID != actor.ID || c.EndEvents != "4" || c.NowEvents != "15" || c.Gold != 92 {
			t.Fatalf("unexpected assignment profile: %+v", c)
		}
	}
	if listed, err := db.ListAngelMissions(ctx, hero.Profile); err != nil || len(listed) != 1 ||
		listed[0].HeroName != "勇者" || listed[0].AngelName != "使者" {
		t.Fatalf("resident assignment could not be listed: %+v, %v", listed, err)
	}
	if found, err := db.FindAngelMission(ctx, AngelMissionActor{ID: hero.ID}); err != nil || found.ID != 0 {
		t.Fatalf("an unqualified character lookup exposed a resident assignment: %+v, %v", found, err)
	}
	if err := db.AcceptAngelMission(ctx, m.ID, angel, 1200, 2400, "bound tokens"); err != nil {
		t.Fatal(err)
	}
	if c := profile(angel); c.Items != "bound tokens" {
		t.Fatalf("tokens were not persisted in the resident bag: %+v", c)
	}
	seed(replacement, "继任居民")
	if err := db.CommitAngelMissionHandoff(ctx, m, "angel token", "hero token"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("handoff to a replaced generation must fail: %v", err)
	}
	if profile(angel).Items != "bound tokens" || profile(replacement).Items != "start" {
		t.Fatal("failed handoff partially wrote either inventory")
	}
	seed(hero, "勇者")
	if err := db.CommitAngelMissionHandoff(ctx, m, "angel token", "hero token"); err != nil {
		t.Fatal(err)
	}
	if profile(angel).Items != "angel token" || profile(hero).Items != "hero token" {
		t.Fatal("handoff did not persist both inventories")
	}
	if err := db.CompleteAngelMission(ctx, m.ID, hero, 2000, 60, "after trophy",
		AngelMissionEvents{Done: "4,226", Now: "15"}); err != nil {
		t.Fatal(err)
	}
	if c := profile(hero); c.Items != "after trophy" || c.EndEvents != "4,226" {
		t.Fatalf("resident settlement did not commit inventory and flags: %+v", c)
	}
	seed(replacement, "继任居民")
	if err := db.ClaimAngelMissionReward(ctx, m.ID, hero, "old reward"); !errors.Is(err, ErrAngelMissionUnavailable) {
		t.Fatalf("a replaced resident profile must reject a stale claim: %v", err)
	}
	if c := profile(replacement); c.Items != "start" {
		t.Fatalf("claim overwrote the new resident's bag: %+v", c)
	}
	if found, err := db.FindAngelMission(ctx, hero); err != nil || found.HeroClaimed || found.Deadline != 3200 {
		t.Fatalf("stale claim changed the old assignment or its reward deadline: %+v, %v", found, err)
	}
	if err := db.ClaimAngelMissionReward(ctx, m.ID, angel, "angel reward"); err != nil {
		t.Fatal(err)
	}
	for actor, want := range map[AngelMissionActor]int{hero: 1, replacement: 0, angel: 0, {ID: hero.ID}: 0} {
		if count, err := db.AngelHeroCompletions(ctx, actor); err != nil || count != want {
			t.Fatalf("wrong completion count for %+v: %d, %v", actor, count, err)
		}
	}
}

func TestAngelMissionActorMigrationKeepsIDsAndHumanOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "original-angel.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	for _, statement := range append([]string{schema}, migrations...) {
		if _, err := raw.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	old := &sqliteStore{db: raw}
	ctx := t.Context()
	a, err := old.CreateAccount(ctx, "owneralpha", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	angel, err := old.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "Human Angel"})
	if err != nil {
		t.Fatal(err)
	}
	hero, err := old.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "Human Hero"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO angel_missions(id,angel_id,hero_id,mission,state,deadline,angel_claimed,limit_seconds)
		VALUES (90,?,?,1,3,900,1,400)`, angel.ID, hero.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("UPDATE sqlite_sequence SET seq=99 WHERE name='angel_missions'"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	m, err := db.FindAngelMission(ctx, AngelMissionActor{ID: hero.ID})
	if err != nil || m.ID != 90 || !m.AngelClaimed || m.HeroClaimed || m.State != AngelMissionHeroComplete {
		t.Fatalf("human assignment was not migrated faithfully: %+v, %v", m, err)
	}
	if err := db.ClearAngelMission(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	newMission, err := db.OfferAngelMission(ctx, AngelMission{AngelID: angel.ID, HeroID: hero.ID, Mission: 2}, [2]AngelMissionEvents{})
	if err != nil || newMission.ID <= 99 {
		t.Fatalf("old bound token IDs may have been recycled: %+v, %v", newMission, err)
	}
	if _, err := db.(*sqliteStore).db.ExecContext(ctx, "DELETE FROM characters WHERE id=?", hero.ID); err != nil {
		t.Fatal(err)
	}
	if found, err := db.FindAngelMission(ctx, AngelMissionActor{ID: angel.ID}); err != nil || found.ID != 0 {
		t.Fatalf("human assignment no longer follows character deletion: %+v, %v", found, err)
	}
}
