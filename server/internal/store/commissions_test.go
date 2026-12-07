package store

import (
	"path/filepath"
	"testing"
)

func TestCommissionRestartAndRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commissions.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	account, err := db.CreateAccount(ctx, "commission", "password", "password")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := db.CreateCharacter(ctx, Character{AccountID: account.ID, Name: "visitor"})
	if err != nil {
		t.Fatal(err)
	}
	terms := Commission{Player: ch.ID, Resident: "line1:fisher", Kind: "capture", Target: 101, Gold: 250}
	id, err := db.AcceptCommission(ctx, terms)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.AcceptCommission(ctx, terms); err == nil {
		t.Fatal("duplicate acceptance")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.ActiveCommission(ctx, terms.Resident)
	terms.ID, terms.State = id, "accepted"
	if err != nil || got != terms {
		t.Fatalf("after restart: %+v %v", got, err)
	}
	const notice = `{"from":123,"name":"渔夫","text":"宠物已经备好。"}`
	for _, want := range []bool{true, false} {
		ok, err := db.ReadyCommission(ctx, id, notice)
		if err != nil || ok != want {
			t.Fatalf("ready: %v %v", ok, err)
		}
	}
	mails, err := db.TakeMails(ctx, ch.ID)
	if err != nil || len(mails) != 1 || mails[0] != notice {
		t.Fatalf("notice: %v %v", mails, err)
	}
	if err := db.CommitCommissionTrade(ctx, id, ch.ID, 70, "[]", "[]", "wrong-profile", "{}"); err == nil {
		t.Fatal("wrong seller settled")
	}
	if err := db.CommitCommissionTrade(ctx, id, ch.ID, 70, "[]", "[]", terms.Resident, "{}"); err != nil {
		t.Fatal(err)
	}
	if err := db.CommitCommissionTrade(ctx, id, ch.ID, 0, "[]", "[]", terms.Resident, "{}"); err == nil {
		t.Fatal("duplicate settlement")
	}
	saved, err := db.GetCharacter(ctx, account.ID, ch.ID)
	if err != nil || saved.Gold != 70 {
		t.Fatalf("wrong settlement after duplicate: %d %v", saved.Gold, err)
	}
}
