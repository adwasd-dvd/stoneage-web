package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestProfessionMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_, err = db.Exec(`
		INSERT INTO accounts(id, name, pass_hash, pass_salt, created_at) VALUES(1, 'old', X'', X'', 0);
		INSERT INTO characters(id, account_id, name, sprite, hometown, floor, x, y, created_at)
			VALUES(1, 1, 'old player', 100000, 0, 1000, 1, 2, 0);
	`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.GetCharacter(t.Context(), 1, 1)
	if err != nil || c.Name != "old player" || c.Profession != 0 || c.ProfessionLevel != 0 ||
		c.ProfessionPoints != 0 || c.ProfessionResist != [3]int{} {
		t.Fatalf("legacy character did not migrate as unclassed: %+v, %v", c, err)
	}
}

func TestAIProfileHistoryOutlivesRollingSnapshot(t *testing.T) {
	ctx := t.Context()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "resident.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const key = "ai-player:v1:1:reef"
	first := `{"aiHistory":[{"seq":1,"kind":"创建"},{"seq":2,"at":123,"kind":"补给"}]}`
	second := `{"aiHistory":[{"seq":2,"at":123,"kind":"补给"},{"seq":3,"at":123,"kind":"补给"}]}`
	for _, snapshot := range []string{first, second, second} {
		if err := s.PutAIProfile(ctx, key, snapshot); err != nil {
			t.Fatal(err)
		}
	}
	var count, earliest, latest int
	err = s.(*sqliteStore).db.QueryRowContext(ctx, "SELECT COUNT(*), MIN(seq), MAX(seq) FROM ai_resident_history WHERE profile=?", key).
		Scan(&count, &earliest, &latest)
	if err != nil || count != 3 || earliest != 1 || latest != 3 {
		t.Fatalf("expected three archived events despite coalescing and retry: count=%d, seq=%d–%d, err=%v", count, earliest, latest, err)
	}
	if raw, err := s.GetKV(ctx, key); err != nil || raw != second {
		t.Fatalf("expected the latest rolling snapshot, got %q, %v", raw, err)
	}
}

func TestBattleWalletsRollBackAcrossCharacterAndResident(t *testing.T) {
	ctx := t.Context()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "battle-wallets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.CreateAccount(ctx, "wallet", "secret", "code")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "Wallet", Sprite: 100000, Gold: 50})
	if err != nil {
		t.Fatal(err)
	}
	const profileKey = "resident:wallet"
	const before, after = `{"character":{"Gold":30}}`, `{"character":{"Gold":42}}`
	if err := s.PutAIProfile(ctx, profileKey, before); err != nil {
		t.Fatal(err)
	}
	profile := BattleWallet{Key: profileKey, Profile: after}
	character := BattleWallet{CharID: c.ID, Gold: c.Gold - 12, Pets: "-1"}
	missing := BattleWallet{CharID: c.ID + 1}
	if err := s.CommitBattleWallets(ctx, []BattleWallet{profile, character, missing}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing player should fail the whole transaction, got %v", err)
	}
	check := func(wantGold int, wantProfile string) Character {
		t.Helper()
		current, err := s.GetCharacter(ctx, a.ID, c.ID)
		if err != nil || current.Gold != wantGold {
			t.Fatalf("balance=%d, want %d: %v", current.Gold, wantGold, err)
		}
		if raw, err := s.GetKV(ctx, profileKey); err != nil || raw != wantProfile {
			t.Fatalf("profile=%q, want %q: %v", raw, wantProfile, err)
		}
		return current
	}
	if current := check(c.Gold, before); current.Pets != c.Pets {
		t.Fatalf("default pet was changed by a failed transaction: %q", current.Pets)
	}
	if err := s.CommitBattleWallets(ctx, []BattleWallet{profile, character}); err != nil {
		t.Fatal(err)
	}
	if current := check(character.Gold, after); current.Pets != character.Pets {
		t.Fatalf("default pet was not committed with payment: %q", current.Pets)
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.CreateAccount(ctx, "Alice", "secret", "code")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAccount(ctx, "alice", "x", "code"); !errors.Is(err, ErrExists) {
		t.Fatalf("账号名应不区分大小写唯一，得到 %v", err)
	}
	if _, err := s.Authenticate(ctx, "alice", "wrong"); !errors.Is(err, ErrBadLogin) {
		t.Fatal("错误密码应失败")
	}
	if _, err := s.Authenticate(ctx, "nobody", "x"); !errors.Is(err, ErrBadLogin) {
		t.Fatal("不存在的账号应失败")
	}
	if got, err := s.Authenticate(ctx, "ALICE", "secret"); err != nil || got.ID != a.ID {
		t.Fatalf("登录失败：%v", err)
	}

	c, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "石器勇者", Sprite: 100000, Level: 1, Floor: 1006, X: 15, Y: 22})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "石器勇者", Sprite: 100005}); !errors.Is(err, ErrExists) {
		t.Fatal("角色名应唯一")
	}
	if err := s.SavePosition(ctx, c.ID, 1000, 5, 6, 3); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetCharacter(ctx, a.ID, c.ID)
	if got.Floor != 1000 || got.X != 5 || got.Y != 6 || got.Dir != 3 {
		t.Fatalf("存档位置不对：%+v", got)
	}
	if _, err := s.GetCharacter(ctx, a.ID+1, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("不能读到别人账号下的角色")
	}
	if err := s.DeleteCharacter(ctx, a.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListCharacters(ctx, a.ID); len(list) != 0 {
		t.Fatal("删除后列表应为空")
	}
	if _, err := s.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "石器勇者", Sprite: 100000}); err != nil {
		t.Fatalf("删除后名字应可重用：%v", err)
	}
}
