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
