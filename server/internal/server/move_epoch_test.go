package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

// The client has already predicted the new step when the reply to an old
// Move arrives. On key release there is no further input to repair a rewind.
func TestMoveAcrossLanding(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		floor, x, y int
	}{
		{"ruri", 21003, 34, 7},
		{"crossFloor", 5106, 16, 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Only the trigger is synthetic. Keep the real landing terrain.
			game.Warps[21003] = map[[2]int]data.Warp{
				{34, 12}: {Floor: 21003, X: 34, Y: 12, ToFloor: tc.floor, ToX: tc.x, ToY: tc.y},
			}
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "move.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithCancel(t.Context())
			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			w := world.New(game, db, log, 1)
			w.Rules.EncounterRate = 0
			stopped := make(chan struct{})
			go func() {
				defer close(stopped)
				w.Run(ctx)
			}()
			defer func() {
				cancel()
				<-stopped
			}()
			enter := func(name string, floor, x, y int) *session {
				t.Helper()
				a, err := db.CreateAccount(ctx, name, "pw", "")
				if err != nil {
					t.Fatal(err)
				}
				c, err := db.CreateCharacter(ctx, store.Character{AccountID: a.ID, Name: name, Sprite: 100000, Level: 1, Floor: floor, X: x, Y: y})
				if err != nil {
					t.Fatal(err)
				}
				s := &session{srv: &Server{}, account: a, line: &Line{ID: 1, World: w}, char: &c, out: make(chan []byte, 512), log: log}
				w.Enter(c, s)
				return s
			}
			type event struct {
				T                          string
				ID, X, Y, Floor, MoveEpoch int
			}
			read := func(s *session, kind string) []event {
				t.Helper()
				var got []event
				for len(s.out) > 0 {
					var m event
					if err := json.Unmarshal(<-s.out, &m); err != nil {
						t.Fatal(err)
					}
					if m.T == kind {
						got = append(got, m)
					}
				}
				return got
			}
			me := enter("walker", 21003, 34, 11)
			peer := enter("witness", tc.floor, tc.x, tc.y)
			move := func(x, y, epoch int) {
				t.Helper()
				raw := fmt.Sprintf(`{"t":"Move","x":%d,"y":%d,"dir":7,"moveEpoch":%d}`, x, y, epoch)
				msg, err := proto.DecodeClient([]byte(raw))
				if err != nil {
					t.Fatal(err)
				}
				me.handle(ctx, msg)
			}
			before := read(me, "EnterFloor")
			if len(before) != 1 {
				t.Fatal("missing entry")
			}
			move(34, 11, before[0].MoveEpoch)
			after := read(me, "EnterFloor")
			if len(after) != 1 || after[0].Floor != tc.floor || after[0].X != tc.x || after[0].Y != tc.y {
				t.Fatalf("wrong landing: %+v", after)
			}
			old, current := before[0].MoveEpoch, after[0].MoveEpoch
			if old == 0 || current == 0 || old == current {
				t.Error("landing did not change the movement epoch")
			}
			read(peer, "ObjMove")
			move(34, 12, old)
			move(tc.x, tc.y, current)
			if got := read(me, "PosCorrect"); len(got) != 0 {
				t.Errorf("stale reply rewinds the owner's accepted step: %+v", got)
			}
			var steps []event
			for _, m := range read(peer, "ObjMove") {
				if m.ID == int(me.char.ID) {
					steps = append(steps, m)
				}
			}
			if len(steps) != 1 || steps[0].X != tc.x || steps[0].Y != tc.y+1 {
				t.Errorf("observer saw %+v", steps)
			}
			// Read back the authoritative tile after the observation above.
			move(tc.x, tc.y, current)
			if got := read(me, "PosCorrect"); len(got) != 1 || got[0].X != tc.x || got[0].Y != tc.y+1 {
				t.Errorf("current origin check: %+v", got)
			}
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
