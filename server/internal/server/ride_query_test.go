package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

func TestRideQuerySession(t *testing.T) {
	game, err := data.Load("../../../gamedata")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ride.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, err := db.CreateAccount(ctx, "ride2353", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(ctx, store.Character{AccountID: a.ID, Name: "ride2353", Sprite: 100000, Level: 1, Floor: 5106, X: 16, Y: 16})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := world.New(game, db, log, 1)
	go w.Run(ctx)
	s := &session{srv: &Server{}, account: a, line: &Line{ID: 1, World: w}, char: &c, out: make(chan []byte, 512), log: log}
	w.Enter(c, s)
	msg, err := proto.DecodeClient([]byte(`{"t":"RideQuery"}`))
	if err != nil {
		t.Fatal(err)
	}
	s.handle(ctx, msg)
	for {
		select {
		case raw := <-s.out:
			var win struct {
				Type string `json:"t"`
				proto.NpcWindow
			}
			if err := json.Unmarshal(raw, &win); err != nil {
				t.Fatal(err)
			}
			if win.Type != "NpcWindow" {
				continue
			}
			if win.Kind != "widemessage" || win.Seq == 0 || win.Buttons&world.BtnNext == 0 {
				t.Fatal("expected paged reply")
			}
			return
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
