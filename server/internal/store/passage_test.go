package store

import (
	"path/filepath"
	"testing"
)

func TestPassageRollback(t *testing.T) {
	for _, kind := range []string{"ring", "fare"} {
		t.Run(kind, func(t *testing.T) {
			db, err := OpenSQLite(filepath.Join(t.TempDir(), "passage.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx := t.Context()
			a, err := db.CreateAccount(ctx, "passage", "pw", "")
			if err != nil {
				t.Fatal(err)
			}
			c, err := db.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "passage", Floor: 40, X: 12, Y: 17})
			if err != nil {
				t.Fatal(err)
			}
			before, err := db.GetCharacter(ctx, a.ID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			sqlDB := db.(*sqliteStore).db
			// SQLite FAIL leaves earlier changes in place unless the transaction rolls back.
			if _, err = sqlDB.Exec("CREATE TRIGGER refuse AFTER UPDATE ON characters BEGIN SELECT RAISE(FAIL, 'refused'); END"); err != nil {
				t.Fatal(err)
			}
			save := func() error {
				if kind == "ring" {
					return db.SaveItemPassage(ctx, c.ID, "[]", 31501, 32, 2, 3)
				}
				return db.SavePaidPassage(ctx, c.ID, 4700, 31501, 32, 2, 3)
			}
			if save() == nil {
				t.Fatal("expected write failure")
			}
			row, err := db.GetCharacter(ctx, a.ID, c.ID)
			if err != nil || row.Items != before.Items || row.Gold != before.Gold || row.Floor != before.Floor || row.X != before.X || row.Y != before.Y || row.Dir != before.Dir {
				t.Fatalf("failed passage persisted floor %d, err %v", row.Floor, err)
			}
			if _, err = sqlDB.Exec("DROP TRIGGER refuse"); err != nil {
				t.Fatal(err)
			}
			if err = save(); err != nil {
				t.Fatal(err)
			}
			row, err = db.GetCharacter(ctx, a.ID, c.ID)
			if err != nil || row.Floor != 31501 || row.X != 32 || row.Y != 2 || row.Dir != 3 || kind == "ring" && row.Items != "[]" || kind == "fare" && row.Gold != 4700 {
				t.Fatalf("retry failed: %v", err)
			}
		})
	}
}

func TestPaidCrossingRollbackOnCheckpointFailure(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "toll.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	a, err := db.CreateAccount(ctx, "boat", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "boat", Floor: 40, X: 1, Y: 9, Gold: 500})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.PutKV(ctx, "route", "before"); err != nil {
		t.Fatal(err)
	}
	sqlDB := db.(*sqliteStore).db
	if _, err = sqlDB.Exec("CREATE TRIGGER refuse AFTER UPDATE ON kv BEGIN SELECT RAISE(FAIL, 'refused'); END"); err != nil {
		t.Fatal(err)
	}
	if db.SavePaidCrossing(ctx, c.ID, 200, 31401, 92, 27, 0, "route", "after") == nil {
		t.Fatal("checkpoint failure committed")
	}
	if db.FinishPaidCrossing(ctx, c.ID, 1300, 36, 57, 0, "route") == nil {
		t.Fatal("arrival committed despite checkpoint failure")
	}
	saved, err := db.GetCharacter(ctx, a.ID, c.ID)
	if err != nil || saved.Gold != 500 || saved.Floor != 40 {
		t.Fatalf("charge not rolled back %d %d %v", saved.Gold, saved.Floor, err)
	}
	if raw, err := db.GetKV(ctx, "route"); err != nil || raw != "before" {
		t.Fatal("checkpoint not rolled back")
	}
}
