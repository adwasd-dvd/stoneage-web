package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestDreamLight(t *testing.T) {
	const job = "quest:dream-light"
	plan, found := playerAssistPlan(job)
	if !found {
		t.Fatal("missing plan")
	}
	for _, mode := range []string{"player", "resident"} {
		for _, tc := range []struct {
			name, events string
			want         int
			full, owned  bool
		}{
			{"first", "4", 32, false, false}, {"second", "4,32", 33, false, false}, {"third", "4,32,33", 34, false, false},
			{"unready", "", 0, false, false}, {"already", "4,32,33,34", 0, false, true}, {"finished", "4,32,33,34", 0, false, false}, {"full", "4", 0, true, false},
		} {
			t.Run(mode+"-"+tc.name, func(t *testing.T) {
				w, _, id, _, now := gapPlayer(t, "dream")
				var e *entity
				w.Do(func() {
					e = w.players[id]
					if mode == "resident" {
						e = contractTestResident(t, w, 6000, 73, 55)
					} else {
						w.placeOnFloor(e, 6000, 73, 55, 0)
					}
					e.char.Level = 100
					e.char.EndEvents = tc.events
					e.inv = &inventory{}
					if tc.full {
						for i := range e.inv {
							e.inv[i] = w.newItem(w.game.Items[2469])
						}
					}
					if tc.owned {
						w.giveDrops(e, []int{2603}, nil)
					}
				})
				if mode == "player" {
					entry := proto.AssistScript{ID: job, Native: true}
					w.Do(func() { w.describeAssistQuestStep(e, plan, &entry); w.describeEntryGaps(e, &entry) })
					if tc.want == 0 && !tc.owned && (!entry.StartAnyway || entry.Reason == "") {
						t.Errorf("missing panel override: %+v", entry)
					}
					w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start", StartAnyway: entry.StartAnyway})
				}
				w.Do(func() {
					if mode == "resident" && tc.want != 0 {
						if w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: plan.ID}) {
							t.Error("replayed quest bid started pickup")
							return
						}
						step, ok := w.residentActivityStep(e, plan)
						if !ok || w.residentQuestOpportunity(e, plan, step, w.residentDecisionState(e)).value > 0 {
							t.Error("unassigned pickup competed for the next quest")
						}
					}
					for range 20 {
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						if mode == "player" {
							w.tickPlayerAssistTasks()
						} else {
							w.pursueResidentActivity(e, plan.ID)
						}
					}
					n := 0
					if tc.want != 0 || tc.owned {
						n = 1
					}
					paused := mode == "player" && n == 0
					if paused {
						expected := map[string]string{"unready": "成人礼", "finished": "前三次", "full": "格"}[tc.name]
						if task := e.assistTask; task == nil || task.state != "paused" || !strings.Contains(task.detail, expected) {
							t.Error("missing pause", expected)
							if task != nil {
								t.Log(task.detail)
							}
						}
					}
					if w.countItem(e, 2603) != n || tc.want != 0 && !e.eventNow(tc.want) || e.char.EndEvents != tc.events || e.window != nil || (e.assistTask != nil) != paused {
						t.Errorf("count=%d now=%s end=%s win=%v active=%v", w.countItem(e, 2603), e.char.NowEvents, e.char.EndEvents, e.window != nil, e.assistTask != nil)
					}
				})
				if mode == "player" && tc.full {
					w.Do(func() { e.inv[len(e.inv)-1] = nil })
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
					w.Do(func() {
						for range 20 {
							*now = now.Add(time.Second)
							e.stepTokens = StepBurst
							w.tickPlayerAssistTasks()
						}
						if !e.eventNow(32) || w.countItem(e, 2603) != 1 || e.assistTask != nil {
							t.Error("failed to continue after making room")
						}
					})
				}
				if w.Panics() != 0 {
					t.Fatal("panic")
				}
			})
		}
	}
}
