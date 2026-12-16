package world

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Only place the player once. Every subsequent position, event and stone
// must come from native movement and the preceding NPC interaction.
func TestSOTFirstCrossing(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "sotfirst", 1000, 35, 56)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		road := w.importedAssistRoutes["s2-3bb8e4bc7e27"].program
		if road == nil {
			t.Error("missing original walk")
			return
		}
		changed := *road
		changed.Code = append([][]string{{"pause", "test"}}, road.Code...)
		if len(w.withSOTFirstWalk([]*activities.Script{&changed})) != 1 || len(w.withSOTFirstWalk(nil)) != 0 {
			t.Error("unverified source")
		}
		outdoor := w.importedAssistRoutes["s2-3bb8e4bc7e27-p570"].program
		if outdoor == nil {
			t.Error("missing C5 outdoor route")
			return
		}
		altered := *outdoor
		altered.Code = append([][]string{{"pause", "test"}}, outdoor.Code...)
		if len(w.withSOTMiddleWalks([]*activities.Script{&altered})) != 1 || len(w.withSOTMiddleWalks(nil)) != 0 {
			t.Error("unverified C5 source")
		}
		e := w.players[int(c.ID)]
		e.setEventDone(17)
		e.char.Level = 90
		gold := e.char.Gold
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		stone := 2576
		run := func(id string, items ...int) bool {
			walk := !strings.HasPrefix(id, sotPrefix)
			if walk && !strings.Contains(w.sotEntry(e).Reason, "无需羽毛") {
				t.Errorf("missing route hint %s", id)
				return false
			}
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: id, ConfirmItems: items})
			if task == nil {
				t.Errorf("start %s %+v", id, res)
				return false
			}
			for i := 0; i < 4000 && task.state == "running"; i++ {
				floor := e.floor
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
				if walk {
					if !e.eventDone(17) || countItem(e, stone) != 1 || e.char.Gold != gold {
						t.Error("lost stone, branch or cash in transit")
						return false
					}
					if floor != e.floor {
						t.Logf("%d -> %d (%d,%d) branch C, stone %d", floor, e.floor, e.x, e.y, stone)
						if floor == 1000 && (e.floor != 100 || e.x != 709 || e.y != 488) {
							t.Error("unexpected village exit")
							return false
						}
					}
				}
			}
			if task.state != "done" {
				t.Errorf("%s at %d (%d,%d) %+v", id, e.floor, e.x, e.y, task.result())
				return false
			}
			t.Logf("%s at %d (%d,%d)", id, e.floor, e.x, e.y)
			return true
		}
		if !run(sotPrefix+"C-0") || countItem(e, 2575) != 1 || !run(sotPrefix+"C-1", 2575) || countItem(e, 2576) != 1 {
			t.Error("C1 handoff")
			return
		}
		if !run(sotFirstWalk) {
			return
		}
		a := w.sotEntry(e)
		if e.floor != 1100 || e.x != 97 || e.y != 76 || a.ID != sotPrefix+"C-2" || a.Reason != "" {
			t.Errorf("C2 not ready %+v", a)
			return
		}
		if !run(a.ID, 2576) || !e.eventDone(17) || countItem(e, 2577) != 1 || countItem(e, 2576) != 0 || w.sotEntry(e).ID != sotPrefix+"C-3" || e.char.Gold != gold {
			t.Error("C2 exchange")
			return
		}
		for i, id := range []string{sotThirdWalk, sotFourthWalk, sotFifthWalk} {
			stone = 2577 + i
			if !run(id) {
				return
			}
			a = w.sotEntry(e)
			if a.ID != fmt.Sprintf("%sC-%d", sotPrefix, i+3) || a.Reason != "" {
				t.Errorf("not ready %+v", a)
				return
			}
			if !run(a.ID, stone) || !e.eventDone(17) || countItem(e, stone) != 0 || countItem(e, stone+1) != 1 || w.sotEntry(e).ID != fmt.Sprintf("%sC-%d", sotPrefix, i+4) || e.char.Gold != gold {
				t.Errorf("exchange %s", a.ID)
				return
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
