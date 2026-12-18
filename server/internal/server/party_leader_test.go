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

func TestPartyLeaderSession(t *testing.T) {
	game, err := data.Load("../../../gamedata")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "party.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := world.New(game, db, log, 1)
	go w.Run(ctx)
	enter := func(name string, x int) *session {
		a, err := db.CreateAccount(ctx, name, "pw", "")
		if err != nil {
			t.Fatal(err)
		}
		c, err := db.CreateCharacter(ctx, store.Character{AccountID: a.ID, Name: name, Sprite: 100000, Level: 1, Floor: 5106, X: x, Y: 16})
		if err != nil {
			t.Fatal(err)
		}
		s := &session{srv: &Server{}, account: a, line: &Line{ID: 1, World: w}, char: &c, out: make(chan []byte, 512), log: log}
		w.Enter(c, s)
		return s
	}
	a, b := enter("leader2352", 16), enter("peer2352", 17)
	b.handle(ctx, &proto.Turn{Dir: 1})
	b.handle(ctx, &proto.Party{Request: 1})
	req, err := proto.DecodeClient([]byte(`{"t":"PartyLeader"}`))
	if err != nil {
		t.Fatal(err)
	}
	a.handle(ctx, req)
	var seq int
	for len(a.out) > 0 {
		var m struct {
			Type string `json:"t"`
			Seq  int    `json:"seq"`
		}
		if err := json.Unmarshal(<-a.out, &m); err != nil {
			t.Fatal(err)
		}
		if m.Type == "NpcWindow" {
			seq = m.Seq
		}
	}
	if seq == 0 {
		t.Fatal("missing leader selection")
	}
	a.handle(ctx, &proto.NpcWindowReply{Seq: seq, Data: "1"})
	for _, s := range []*session{a, b} {
		var leader int64
		var active bool
		for len(s.out) > 0 {
			var m struct {
				Type   string `json:"t"`
				Slot   int    `json:"slot"`
				ID     int64  `json:"id"`
				Active bool   `json:"active"`
			}
			if err := json.Unmarshal(<-s.out, &m); err != nil {
				t.Fatal(err)
			}
			if m.Type == "PartyMember" && m.Slot == 0 {
				leader = m.ID
			}
			if m.Type == "StayEncounterState" {
				active = m.Active
			}
		}
		if leader != b.char.ID || active != (s == b) {
			t.Fatal("handoff", leader, active)
		}
	}
}
