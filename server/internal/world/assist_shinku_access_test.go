package world

import (
	"sa/server/internal/activities"
	"testing"
	"time"
)

func TestShinkuFromWesternField(t *testing.T) {
	for _, resident := range []bool{false, true} {
		name := "player"
		if resident {
			name = "resident"
		}
		t.Run(name, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "west-"+name, 200, 446, 689)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				if resident {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 200, 446, 689)
				}
				e.setEventDone(4)
				e.setEventNow(40)
				e.char.Level = 69
				w.Rules.EncounterRate = 0
				now := w.now()
				w.now = func() time.Time { return now }
				plan, ok := playerAssistPlan("quest:shinku-cave")
				if !ok {
					t.Error("missing Shinku plan")
					return
				}
				gold := e.char.Gold
				task := &playerAssistTask{plan: plan, state: "running"}
				if !resident {
					e.assistTask = task
				}
				for i := 0; i < 440 && e.floor == 200; i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					step, ok := w.nativeActivityStep(e, plan)
					if !ok || step.Blocked != "" || step.Target.To != 20301 || step.Target.At != (activities.Point{502, 647}) {
						t.Errorf("lost approach at %d,%d: %s", e.x, e.y, step.Blocked)
						return
					}
					if resident {
						w.walkResidentWorkflowEntrance(e, plan, step, w.residentActivityWaypoint(e, step))
					} else {
						w.walkPlayerAssistRoute(e, task, step.Target, activityWalkGoal(plan.ID, step.Target))
						if task.state != "running" {
							t.Errorf("paused: %s", task.detail)
							return
						}
					}
				}
				if e.floor != 20301 || e.char.Gold != gold || !e.eventNow(40) {
					t.Errorf("Shinku approach ended on %d (%d,%d), gold delta %d", e.floor, e.x, e.y, e.char.Gold-gold)
				}
			})
		})
	}
}
