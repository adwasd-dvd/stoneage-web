package world

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// migrationBattleData is runtime data that already has the #581 skills.
func migrationBattleData() *data.BattleData {
	bd := &data.BattleData{Temps: map[int]*data.EnemyTemp{}, Skills: map[int]*data.Skill{}}
	for id, skills := range petTemplateSkillsAdded {
		t := &data.EnemyTemp{TempNo: id, Skills: [7]int{-1, -1, -1, -1, -1, -1, -1}}
		copy(t.Skills[:], skills)
		bd.Temps[id] = t
		for _, s := range skills {
			bd.Skills[s] = &data.Skill{ID: s, Name: fmt.Sprintf("skill%d", s), Func: "PETSKILL_None"}
		}
	}
	for id, def := range petTemplateSkillDefs {
		bd.Skills[id] = &data.Skill{ID: id, Name: def.name, Func: def.fn}
	}
	return bd
}

func migrationPet(temp, slot int, skills ...int) *Pet {
	p := &Pet{TempNo: temp, Name: "test", Slot: slot, Level: 1}
	for i := range p.Skills {
		p.Skills[i] = -1
	}
	copy(p.Skills[:], skills)
	return p
}

// #581: only the skills the template newly gained go into empty fields below
// the pet's slot count; existing skills are neither overwritten nor moved.
func TestAddTemplateSkillsFillsEmptyFieldsOnly(t *testing.T) {
	for _, tc := range []struct {
		name          string
		pet           *Pet
		want          [7]int
		added, noRoom int
	}{
		// 乌力 (template 1) gained guard; a learned skill in field 1 stays put.
		{"keeps order", migrationPet(1, 7, 1, 20), [7]int{1, 20, 2, -1, -1, -1, -1}, 1, 0},
		// Filling stops at the slot count even with empty fields beyond it.
		{"slot limit", migrationPet(1190, 3, -1, 41, -1), [7]int{1, 41, 2, -1, -1, -1, -1}, 2, 3},
		// A full pet keeps every skill.
		{"no overwrite", migrationPet(985, 2, 1, 2), [7]int{1, 2, -1, -1, -1, -1, -1}, 0, 1},
		// Already learned (for example at the special trainer): nothing to add.
		{"already has", migrationPet(1047, 7, 602, 1, 2), [7]int{602, 1, 2, -1, -1, -1, -1}, 0, 0},
		// Templates #581 did not touch stay as they are.
		{"untouched template", migrationPet(5, 7, 1), [7]int{1, -1, -1, -1, -1, -1, -1}, 0, 0},
	} {
		added, noRoom := addTemplateSkills(tc.pet)
		if tc.pet.Skills != tc.want || added != tc.added || noRoom != tc.noRoom {
			t.Errorf("%s: skills %v added %d noRoom %d, want %v %d %d", tc.name, tc.pet.Skills, added, noRoom, tc.want, tc.added, tc.noRoom)
		}
	}
}

func TestMigratePetTemplateSkillsOnceWithBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.OpenSQLite(filepath.Join(dir, "migrate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	acct, err := db.CreateAccount(ctx, "migrator", "0123456789abcdef0123456789abcdef", "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	bag := parsePets("")
	bag.Pets[0] = migrationPet(1, 7, 1)           // party pet: gains guard
	bag.Pets[1] = migrationPet(985, 2, 1, 2)      // full: keeps its skills
	bag.Pool = []*Pet{migrationPet(918, 6, 1, 2)} // stored pet: gains 506
	c, err := db.CreateCharacterWithPets(ctx, store.Character{AccountID: acct.ID, Name: "迁移", Sprite: 100000},
		func(int64) string { return bag.String() })
	if err != nil {
		t.Fatal(err)
	}
	resident := parsePets("")
	resident.Pets[2] = migrationPet(3, 7, 1, 20)
	residentJSON, _ := json.Marshal(map[string]any{"ID": 7, "Pets": resident.String(), "Goal": "练级"})
	retired := parsePets("")
	retired.Pets[0] = migrationPet(1198, 7)
	retiredJSON, _ := json.Marshal(map[string]any{"Pets": retired.String()})
	depotJSON, _ := json.Marshal([]*Pet{migrationPet(35, 7, 1, 2)})
	for k, v := range map[string]string{
		"ai-player:v1:1:test":        string(residentJSON),
		"retired-resident:v1:test:0": string(retiredJSON),
		"pet-depot:1":                string(depotJSON),
		"resident-roster:v1:1":       "[]", // not a pet holder
	} {
		if err := db.PutKV(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}

	backup := filepath.Join(dir, "migrate.db.pre-581.bak")
	m, err := MigratePetTemplateSkills(ctx, db, migrationBattleData(), backup, log)
	if err != nil {
		t.Fatal(err)
	}
	if m.Players != 1 || m.Residents != 1 || m.Retired != 1 || m.Depots != 1 || m.Pets != 6 ||
		m.Changed != 5 || m.Skills != 6 || m.NoRoom != 1 || m.Skipped != 0 {
		t.Fatalf("migration counts = %+v", m)
	}
	if v, _ := db.GetKV(ctx, PetTemplateSkillsMarker); v != "1" {
		t.Fatalf("marker = %q", v)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("no backup: %v", err)
	}

	saved, err := db.GetCharacter(ctx, acct.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := parsePets(saved.Pets)
	if got.Pets[0].Skills != [7]int{1, 2, -1, -1, -1, -1, -1} || got.Pets[1].Skills != [7]int{1, 2, -1, -1, -1, -1, -1} ||
		len(got.Pool) != 1 || got.Pool[0].Skills != [7]int{1, 2, 506, -1, -1, -1, -1} {
		t.Fatalf("character pets = %v %v %v", got.Pets[0].Skills, got.Pets[1].Skills, got.Pool)
	}
	raw, _ := db.GetKV(ctx, "ai-player:v1:1:test")
	var prof struct {
		ID   int
		Pets string
		Goal string
	}
	if json.Unmarshal([]byte(raw), &prof) != nil || prof.ID != 7 || prof.Goal != "练级" ||
		parsePets(prof.Pets).Pets[2].Skills != [7]int{1, 20, 2, -1, -1, -1, -1} {
		t.Fatalf("resident profile = %s", raw)
	}
	raw, _ = db.GetKV(ctx, "retired-resident:v1:test:0")
	if json.Unmarshal([]byte(raw), &prof) != nil || parsePets(prof.Pets).Pets[0].Skills != [7]int{1, 2, -1, -1, -1, -1, -1} {
		t.Fatalf("retired profile = %s", raw)
	}
	raw, _ = db.GetKV(ctx, "pet-depot:1")
	var depot []*Pet
	if json.Unmarshal([]byte(raw), &depot) != nil || len(depot) != 1 || depot[0].Skills != [7]int{1, 2, 828, -1, -1, -1, -1} {
		t.Fatalf("depot = %s", raw)
	}
	if raw, _ := db.GetKV(ctx, "resident-roster:v1:1"); raw != "[]" {
		t.Fatalf("unrelated kv changed: %s", raw)
	}

	// The backup holds the data from before the migration.
	old, err := store.OpenSQLite(backup)
	if err != nil {
		t.Fatal(err)
	}
	before, err := old.GetCharacter(ctx, acct.ID, c.ID)
	old.Close()
	if err != nil || parsePets(before.Pets).Pets[0].Skills != [7]int{1, -1, -1, -1, -1, -1, -1} {
		t.Fatalf("backup pets = %v, %v", before.Pets, err)
	}

	// Second run: the marker stops it, even after a player forgets the new skill.
	got.Pets[0].Skills[1] = -1
	if err := db.SaveExpPets(ctx, c.ID, saved.Exp, got.String()); err != nil {
		t.Fatal(err)
	}
	again, err := MigratePetTemplateSkills(ctx, db, migrationBattleData(), filepath.Join(dir, "second.bak"), log)
	if err != nil {
		t.Fatal(err)
	}
	if again != (PetSkillMigration{}) {
		t.Fatalf("second run did work: %+v", again)
	}
	if _, err := os.Stat(filepath.Join(dir, "second.bak")); !os.IsNotExist(err) {
		t.Fatalf("second run made a backup: %v", err)
	}
	if after, _ := db.GetCharacter(ctx, acct.ID, c.ID); parsePets(after.Pets).Pets[0].Skills[1] != -1 {
		t.Fatal("second run changed pets")
	}
}

// Nothing to change: no backup, but the marker is still written.
func TestMigratePetTemplateSkillsWithoutChangesSetsMarker(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.OpenSQLite(filepath.Join(dir, "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	backup := filepath.Join(dir, "empty.bak")
	if _, err := MigratePetTemplateSkills(ctx, db, migrationBattleData(), backup, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if v, _ := db.GetKV(ctx, PetTemplateSkillsMarker); v != "1" {
		t.Fatalf("marker = %q", v)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup without changes: %v", err)
	}
}

// Compare against original v0.2.3 even when the rest of the suite runs
// with release data. The migration covers only skills introduced by #581.
func TestPetTemplateSkillsAddedMatchesData(t *testing.T) {
	repo := filepath.Join("..", "..", "..", "gamedata", "battle", "enemybase1.txt")
	orig := os.Getenv("STONEAGE_TEST_ORIGINAL_DATA")
	explicit := orig != ""
	if !explicit {
		orig = os.Getenv("STONEAGE_TEST_DATA")
		if _, err := os.Stat(repo); err != nil || orig == "" {
			t.Skip("needs repository gamedata/battle and original v0.2.3 data")
		}
	}
	load := func(path string) map[int][7]int {
		temps, err := data.LoadEnemyTemps(path)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int][7]int{}
		for _, tp := range temps {
			out[tp.TempNo] = tp.Skills
		}
		return out
	}
	now, before := load(repo), load(filepath.Join(orig, "battle", "enemybase1.txt"))
	if now[985] == before[985] {
		if explicit {
			t.Fatal("expected original v0.2.3 data, not matching #581 skills")
		}
		t.Skip("STONEAGE_TEST_DATA already has the #581 skills")
	}
	diff := map[int][]int{}
	for id, skills := range now {
		old := before[id]
		for _, s := range skills {
			if s >= 0 && !slices.Contains(old[:], s) {
				diff[id] = append(diff[id], s)
			}
		}
	}
	// #1271 replaces one enemy-only skill. Verify the entire row on both
	// sides and keep the replacement out of the #581 pet backfill.
	if before[19] != [7]int{1, 2, 507, 61, 545, 51, -1} ||
		now[19] != [7]int{1, 2, 507, 828, 545, 51, -1} ||
		!slices.Equal(diff[19], []int{828}) || len(petTemplateSkillsAdded[19]) != 0 {
		t.Fatalf("unexpected guard skill change: %v -> %v, additions %v", before[19], now[19], diff[19])
	}
	delete(diff, 19)
	// #1685 filled Bangqi's empty slots for new pets only. Validate that
	// separate change before comparing the historical migration table.
	if !slices.Equal(diff[690], []int{1, 2}) {
		t.Errorf("template 690: expected #1685 additions [1 2], got %v", diff[690])
	}
	delete(diff, 690)
	if len(diff) != len(petTemplateSkillsAdded) {
		t.Errorf("data adds skills to %d templates, table lists %d", len(diff), len(petTemplateSkillsAdded))
	}
	for id, want := range diff {
		if !slices.Equal(petTemplateSkillsAdded[id], want) {
			t.Errorf("template %d: data adds %v, table has %v", id, want, petTemplateSkillsAdded[id])
		}
	}
	// The startup check accepts the repository data and refuses the original.
	runtime := func(dir string) *data.BattleData {
		temps, err := data.LoadEnemyTemps(filepath.Join(dir, "enemybase1.txt"))
		if err != nil {
			t.Fatal(err)
		}
		skills, err := data.LoadSkills(filepath.Join(dir, "petskill2.txt"))
		if err != nil {
			t.Fatal(err)
		}
		bd := &data.BattleData{Temps: map[int]*data.EnemyTemp{}, Skills: skills}
		for _, tp := range temps {
			bd.Temps[tp.TempNo] = tp
		}
		return bd
	}
	if err := CheckPetTemplateSkillData(runtime(filepath.Dir(repo))); err != nil {
		t.Errorf("repository data refused: %v", err)
	}
	if err := CheckPetTemplateSkillData(runtime(filepath.Join(orig, "battle"))); !errors.Is(err, ErrPetSkillDataMismatch) {
		t.Errorf("original data accepted: %v", err)
	}
}

// Old data (templates without the new skills, or 829 still 强化) is refused
// before any backup or write and leaves no marker; the right data then runs.
func TestMigratePetTemplateSkillsRefusesOldData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.OpenSQLite(filepath.Join(dir, "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	acct, err := db.CreateAccount(ctx, "olddata", "0123456789abcdef0123456789abcdef", "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	bag := parsePets("")
	bag.Pets[0] = migrationPet(35, 7, 1, 2)
	c, err := db.CreateCharacterWithPets(ctx, store.Character{AccountID: acct.ID, Name: "旧数据", Sprite: 100000},
		func(int64) string { return bag.String() })
	if err != nil {
		t.Fatal(err)
	}

	missing := migrationBattleData()
	missing.Temps[35].Skills = [7]int{1, 2, -1, -1, -1, -1, -1} // the v0.2.3 template
	renamed := migrationBattleData()
	renamed.Skills[829] = &data.Skill{ID: 829, Name: "强化", Func: "PETSKILL_Intensify"}
	undefined := migrationBattleData()
	delete(undefined.Skills, 828)
	for name, bd := range map[string]*data.BattleData{"missing": missing, "renamed": renamed, "undefined": undefined, "nil": nil} {
		backup := filepath.Join(dir, name+".bak")
		m, err := MigratePetTemplateSkills(ctx, db, bd, backup, log)
		if !errors.Is(err, ErrPetSkillDataMismatch) || m != (PetSkillMigration{}) {
			t.Fatalf("%s data: err %v, counts %+v; want a refusal", name, err, m)
		}
		if v, _ := db.GetKV(ctx, PetTemplateSkillsMarker); v != "" {
			t.Fatalf("%s data left the marker %q", name, v)
		}
		if _, err := os.Stat(backup); !os.IsNotExist(err) {
			t.Fatalf("%s data made a backup: %v", name, err)
		}
		if saved, _ := db.GetCharacter(ctx, acct.ID, c.ID); parsePets(saved.Pets).Pets[0].Skills != [7]int{1, 2, -1, -1, -1, -1, -1} {
			t.Fatalf("%s data changed pets", name)
		}
	}

	backup := filepath.Join(dir, "good.bak")
	m, err := MigratePetTemplateSkills(ctx, db, migrationBattleData(), backup, log)
	if err != nil || m.Changed != 1 {
		t.Fatalf("retry with the right data: %+v, %v", m, err)
	}
	if v, _ := db.GetKV(ctx, PetTemplateSkillsMarker); v != "1" {
		t.Fatalf("marker = %q", v)
	}
	if saved, _ := db.GetCharacter(ctx, acct.ID, c.ID); parsePets(saved.Pets).Pets[0].Skills != [7]int{1, 2, 828, -1, -1, -1, -1} {
		t.Fatalf("pets after retry = %s", saved.Pets)
	}
}
