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

func TestAssistPlanSessionReconnect(t *testing.T) {
	game, err := data.Load("../../../gamedata")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	account, err := db.CreateAccount(ctx, "plan719", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(ctx, store.Character{AccountID: account.ID, Name: "plan719", Sprite: 100000, Level: 1, Floor: 5106, X: 16, Y: 16})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := world.New(game, db, log, 1)
	if _, err := w.LoadAIResidentScripts("../activities/imports/script2-pilot.json"); err != nil {
		t.Fatal(err)
	}
	go w.Run(ctx)
	srv := &Server{}
	line := &Line{ID: 1, World: w}
	enter := func() *session {
		s := &session{srv: srv, account: account, line: line, char: &c, out: make(chan []byte, 512), log: log}
		w.Enter(c, s)
		return s
	}
	s := enter()
	send := func(action, id string) proto.AssistPlanResult {
		t.Helper()
		raw, err := proto.Encode(&proto.AssistPlanReq{Parts: []string{"s2-4eb6388c38ef", "s2-4345f718b24f"}, Action: action, PlanID: id})
		if err != nil {
			t.Fatal(err)
		}
		msg, err := proto.DecodeClient(raw)
		if err != nil {
			t.Fatal(err)
		}
		s.handle(ctx, msg)
		for {
			select {
			case b := <-s.out:
				var header struct {
					Type string `json:"t"`
				}
				if err := json.Unmarshal(b, &header); err != nil {
					t.Fatal(err)
				}
				if header.Type != "AssistPlanResult" {
					continue
				}
				var result proto.AssistPlanResult
				if err := json.Unmarshal(b, &result); err != nil {
					t.Fatal(err)
				}
				return result
			case <-ctx.Done():
				t.Fatal("missing plan response", action)
			}
		}
	}
	preview := send("preview", "")
	id := preview.Preview.ID
	if id == "" || preview.Gap != "" || preview.Started || len(preview.Preview.Chain) != 2 {
		t.Fatalf("preview: %+v", preview)
	}
	select {
	case <-s.leaveWorld():
	case <-ctx.Done():
		t.Fatal("logout save timeout")
	}
	c, err = db.GetCharacter(ctx, account.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	s = enter()
	if got := send("confirm", id); got.Started || got.Gap != "连做顺序已变化，请重新预览" || got.Preview.ID != id {
		t.Fatalf("stale preview: %+v", got)
	}
	if got := send("preview", ""); got.Gap != "" || got.Started || got.Preview.ID != id {
		t.Fatalf("new preview: %+v", got)
	}
	if got := send("confirm", id); !got.Started || got.Gap != "" {
		t.Fatalf("confirm: %+v", got)
	}
}
