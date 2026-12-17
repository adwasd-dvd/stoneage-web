package world

import (
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func TestWarpPeriodClock(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "period")
	w.Do(func() {
		w.Rules.EncounterRate = 0
		e := w.players[id]
		counts := map[string]int{}
		for _, points := range w.game.Warps {
			for _, warp := range points {
				switch warp.Period {
				case "M", "A", "N":
					counts[warp.Period]++
				}
			}
		}
		if counts["M"] != 7 || counts["A"] != 5 || counts["N"] != 2 {
			t.Errorf("period gates %v", counts)
		}
		for _, test := range []struct {
			second int
			allow  string
		}{{0, "A"}, {1200, "A"}, {2100, "N"}, {4000, "M"}} {
			*now = time.Unix(saEra+int64(test.second), 0)
			for _, p := range []struct {
				x, y int
				tag  string
			}{{97, 119, "A"}, {97, 120, "M"}, {87, 101, "N"}} {
				warp, ok := w.game.WarpAt(400, p.x, p.y)
				if !ok || warp.Period != p.tag || (w.warpClosedReason(warp) == "") != (test.allow == p.tag) {
					t.Errorf("second %d warp %v", test.second, warp)
				}
			}
			w.placeOnFloor(e, 400, 87, 102, 0)
			e.stepTokens = StepBurst
			for dir, m := range MOVE {
				if m[0] == 0 && m[1] == -1 {
					w.movePlayer(e, 87, 102, dir)
					break
				}
			}
			if test.allow == "N" {
				if e.floor != 42 || e.x != 11 || e.y != 8 {
					t.Error("night crossing failed")
				}
			} else if e.floor != 400 || e.x != 87 || e.y != 101 {
				t.Errorf("closed portal should be ordinary ground: %d %d %d", e.floor, e.x, e.y)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestWarpPeriodPause(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "pause")
	if _, err := w.LoadAIResidentScripts("../activities/imports/dream-night.json"); err != nil {
		t.Fatal(err)
	}
	var e *entity
	w.Do(func() {
		e = w.players[id]
		*now = time.Unix(saEra+1200, 0)
		w.Rules.EncounterRate = 0
		w.placeOnFloor(e, 400, 87, 103, 0)
		e.char.Level = 100
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "s2-a92af8604141-maze874"})
	tick := func() { *now = now.Add(time.Second); e.stepTokens = StepBurst; w.tickPlayerAssistTasks() }
	w.Do(func() {
		for range 15 {
			tick()
		}
		if a := e.assistTask; a == nil || a.state != "paused" || !strings.Contains(a.detail, "夜间") || e.floor != 400 || e.x != 87 || e.y != 102 {
			t.Errorf("expected pause before closed portal at %d,%d", e.x, e.y)
		}
		*now = time.Unix(saEra+2100, 0)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		for range 15 {
			tick()
			if e.floor == 42 {
				return
			}
		}
		t.Error("did not resume at night")
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestFreightGateAcknowledgesClosedStep(t *testing.T) {
	w, client, id, _, now := gapPlayer(t, "freightGate")
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		*now = time.Unix(saEra+2100, 0)
		w.placeOnFloor(e, 2000, 103, 81, 0)
		e.stepTokens = StepBurst
		move := func(dy int) []proto.Message {
			client.take()
			for dir, delta := range MOVE {
				if delta[0] == 0 && delta[1] == dy {
					w.movePlayer(e, e.x, e.y, dir)
					break
				}
			}
			return client.take()
		}
		msgs := move(-1)
		pos, ok := find[*proto.PosCorrect](msgs)
		if !ok || pos.X != 103 || pos.Y != 80 || pos.Dir != e.dir || e.floor != 2000 || e.x != pos.X || e.y != pos.Y {
			t.Errorf("missing acknowledgement at gate, got position %+v", pos)
		}
		if msg, ok := find[*proto.ChatMsg](msgs); !ok || !strings.Contains(msg.Text, "早晨") {
			t.Error("expected opening hours")
		}
		if _, ok := find[*proto.EnterFloor](msgs); ok {
			t.Error("closed gate warped")
		}
		if msgs = move(1); e.y != 81 || e.floor != 2000 {
			t.Error("cannot walk away from the gate")
		}
		if _, ok := find[*proto.PosCorrect](msgs); ok {
			t.Error("unexpected correction on ordinary ground")
		}
		*now = time.Unix(saEra+4000, 0)
		msgs = move(-1)
		if _, ok := find[*proto.EnterFloor](msgs); !ok || e.floor != 2011 || e.x != 15 || e.y != 21 {
			t.Errorf("morning entrance failed: %d %d %d", e.floor, e.x, e.y)
		}
		if _, ok := find[*proto.PosCorrect](msgs); ok {
			t.Error("correction on open gate")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
