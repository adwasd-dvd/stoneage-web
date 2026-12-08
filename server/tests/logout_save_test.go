package tests

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/server"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

func TestImmediateReentryWaitsForRebirthSave(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reconnect bool
		saveDelay time.Duration
	}{
		{name: "same connection", saveDelay: 600 * time.Millisecond},
		{name: "new connection", reconnect: true, saveDelay: 600 * time.Millisecond},
		{name: "new connection waits for durable save", reconnect: true, saveDelay: 3500 * time.Millisecond},
		{name: "pending save"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkRebirthReentry(t, tc.reconnect, tc.saveDelay) })
	}
}

func checkRebirthReentry(t *testing.T, reconnect bool, saveDelay time.Duration) {
	t.Helper()
	base := os.Getenv("STONEAGE_TEST_DATA")
	if base == "" {
		t.Skip("set STONEAGE_TEST_DATA")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	password := hex.EncodeToString(random[:])
	name := "qa" + password[:4]
	account, err := db.CreateAccount(t.Context(), name, password, password)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	gated := &delayedRebirthStore{Store: db, release: make(chan struct{})}
	setup := world.New(game, gated, log, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go setup.Run(ctx)
	app := httptest.NewServer(&server.Server{Log: log, Store: gated, Lines: []*server.Line{{ID: 1, Group: "test", Name: "test", World: setup}}})
	defer app.Close()
	fixture := store.Character{AccountID: account.ID, Name: name, Sprite: 100000, Level: 80, Hometown: 1, Floor: 32021, X: 29, Y: 57, EndEvents: "39,40,42,46", Charm: 100}
	ch, err := db.CreateCharacterWithPets(t.Context(), fixture, func(owner int64) string { return setup.StarterPetBag(1373, owner) })
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.DeleteCharacter(context.Background(), account.ID, ch.ID); err != nil {
			t.Error("temporary character cleanup failed", err)
		}
	}()
	url := "ws" + strings.TrimPrefix(app.URL, "http")
	selectLine := func(c *client) {
		c.send(&proto.Login{Account: name, Password: password})
		if c.expect("AuthResult")["ok"] != true {
			t.Fatal("login failed")
		}
		c.expect("ServerList")
		c.send(&proto.SelectLine{ID: 1})
		c.expect("LineSelected")
	}
	c := dial(t, url)
	defer c.conn.CloseNow()
	c.conn.SetReadLimit(1 << 20)
	selectLine(c)
	c.send(&proto.CharEnter{ID: int(ch.ID)})
	c.expect("EnterFloor", func(m map[string]any) bool { return num(m, "floor") == 32021 })
	c.send(&proto.AssistCatalogReq{})
	const id = "native-character-rebirth"
	var consent string
	c.expect("AssistCatalog", func(m map[string]any) bool {
		entries, _ := m["scripts"].([]any)
		for _, raw := range entries {
			entry := raw.(map[string]any)
			if entry["id"] == id {
				consent, _ = entry["rebirth"].(string)
				if consent == "" {
					t.Fatalf("rebirth not available: %v", entry["reason"])
				}
				return true
			}
		}
		return false
	})
	c.send(&proto.AssistTaskControl{ID: id, Action: "start", ConfirmRebirth: consent})
	c.expect("AssistTaskStatus", func(m map[string]any) bool { return m["id"] == id && m["state"] == "running" })
	timeout := time.After(35 * time.Second)
goThrough:
	for {
		select {
		case m, open := <-c.in:
			if !open {
				t.Fatal("disconnected before rebirth")
			}
			if m["t"] == "AssistTaskStatus" && m["id"] == id {
				switch m["state"] {
				case "paused", "stopped":
					t.Fatalf("rebirth %v: %v", m["state"], m["detail"])
				case "done":
					break goThrough
				}
			}
		case <-timeout:
			t.Fatal("rebirth did not finish")
		}
	}
	reentry := c
	if reconnect {
		reentry = dial(t, url)
		defer reentry.conn.CloseNow()
		selectLine(reentry)
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gated.release) }) }
	defer release()
	if saveDelay > 0 {
		timer := time.AfterFunc(saveDelay, release)
		defer timer.Stop()
	}
	c.send(&proto.Logout{})
	if saveDelay == 0 {
		expectPendingSave(t, c)
		c.send(&proto.CharEnter{ID: int(ch.ID)})
		expectPendingSave(t, c)
		release()
	} else if !reconnect {
		c.expect("CharListResult")
	}
	reentry.send(&proto.CharEnter{ID: int(ch.ID)})
	c = reentry
	status := expectSavedReentry(t, c)
	pets := c.expect("Pets")
	floor := c.expect("EnterFloor")
	if num(status, "trans") != 1 || num(status, "level") != 1 || num(floor, "floor") == 32021 {
		t.Fatalf("immediate relogin received trans=%d level=%d floor=%d", num(status, "trans"), num(status, "level"), num(floor, "floor"))
	}
	t.Logf("immediate relogin saw trans=%d level=%d floor=%d pets=%d", num(status, "trans"), num(status, "level"), num(floor, "floor"), len(pets["pets"].([]any)))
	c.send(&proto.Logout{})
	c.expect("CharListResult")
	saved, err := db.GetCharacter(t.Context(), account.ID, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	var start, end struct{ Pets []*world.Pet }
	if json.Unmarshal([]byte(ch.Pets), &start) != nil || json.Unmarshal([]byte(saved.Pets), &end) != nil || len(start.Pets) == 0 || start.Pets[0] == nil {
		t.Fatal("missing guardian state")
	}
	for _, p := range end.Pets {
		if p != nil && p.TempNo == start.Pets[0].TempNo {
			t.Fatal("guardian still present after approved hand-in")
		}
	}
}

func expectSavedReentry(t *testing.T, c *client) map[string]any {
	t.Helper()
	// A takeover can wait up to five seconds for the old session and
	// another five seconds for its logout save. Fail on a protocol error
	// instead of discarding it while waiting for Status.
	timeout := time.NewTimer(12 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case message, open := <-c.in:
			if !open {
				t.Fatal("reentry disconnected before Status")
			}
			switch message["t"] {
			case "Error":
				t.Fatalf("reentry received %v: %v", message["code"], message["message"])
			case "Status":
				return message
			}
		case <-timeout.C:
			t.Fatal("reentry did not send Status within the save and takeover budget")
		}
	}
}

func expectPendingSave(t *testing.T, c *client) {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		select {
		case m, open := <-c.in:
			if !open || m["t"] == "Status" || m["t"] == "CharListResult" {
				t.Fatalf("expected save_pending while write was held, got %v", m["t"])
			}
			if m["t"] == "Error" {
				if m["code"] != "save_pending" {
					t.Fatalf("unexpected error code %v", m["code"])
				}
				return
			}
		case <-deadline:
			t.Fatal("no save_pending response")
		}
	}
}

type delayedRebirthStore struct {
	store.Store
	release chan struct{}
}

func (d *delayedRebirthStore) SaveProgress(ctx context.Context, c store.Character) error {
	if c.Trans > 0 {
		// Hold the worker independently of its I/O deadline.
		<-d.release
		ctx = context.WithoutCancel(ctx)
	}
	return d.Store.SaveProgress(ctx, c)
}
