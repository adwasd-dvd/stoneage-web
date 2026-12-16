package world

import (
	"fmt"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSOTStages(t *testing.T) {
	for b := range 2 {
		t.Run(fmt.Sprint(b), func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "sot", 1000, 35, 56)
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				if b == 0 {
					e.setEventDone(17)
				}
				e.char.Level = 90
				before := e.pets.freeCount()
				now := w.now()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				var previous proto.AssistTaskControl
				for next, s := range sotStops[b] {
					if next > 0 {
						if task, _ := w.startAssistTask(e, previous); task != nil {
							t.Error("stale entry accepted")
							return
						}
						w.warpTo(e, s.floor, s.x+1, s.y)
					}
					a := w.sotEntry(e)
					if a.Reason != "" {
						t.Errorf("%s %s", s.key, a.Reason)
						return
					}
					cmd := proto.AssistTaskControl{ID: a.ID}
					if next != 0 {
						if task, _ := w.startAssistTask(e, cmd); task != nil {
							t.Error("missing stone confirmation")
							return
						}
						cmd.ConfirmItems = []int{2574 + next}
					}
					previous = cmd
					task, res := w.startAssistTask(e, cmd)
					if task == nil {
						t.Errorf("%s %+v", s.key, res)
						return
					}
					for i := 0; i < 500 && task.state == "running"; i++ {
						now = now.Add(200 * time.Millisecond)
						e.stepTokens = 2
						w.advanceAssistTask(e, task)
					}
					branch, after := sotProgress(e)
					if task.state != "done" || branch != b || after != (next+1)%14 {
						t.Errorf("%s %d %d %+v", s.key, branch, after, task.result())
						return
					}
				}
				if e.pets.freeCount() != before-1 {
					t.Error("no pet reward")
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}
