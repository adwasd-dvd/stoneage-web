package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSadonApproachHelp(t *testing.T) {
	for _, change := range []string{"retry", "level", "npc", "target", "phase"} {
		t.Run(change, func(t *testing.T) {
			w, _, _ := setup(t)
			var e *entity
			var task *playerAssistTask
			var m scriptHelpModel
			var now time.Time
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.nextTick = w.now().Add(time.Hour)
				p := w.aiActors.profiles[aiCompanionProfiles]
				e = w.placeAIActor(p, 1112, 12, 15)
				prepareSharedAssistResident(w, e)
				now = w.now()
				w.now = func() time.Time { return now }
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				m = useTestScriptHelp(w, t.Context())
				a, _ := w.sadonEntry(e)
				if !w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: a.MaterialIDs}, a.Title, nil) {
					t.Error("start")
					return
				}
				task = e.assistTask
				e.stepTokens = 1
				w.advanceAssistTask(e, task)
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "private")
				if !w.stepResidentSharedAssist(e) || task.help.request == nil {
					t.Error("no request")
				}
			})
			if t.Failed() {
				return
			}
			f := nextScriptHelpFacts(t, m)
			k := f.QuestKnowledge
			if k == nil || k.Phase != "accept" || k.RequiredLevel != 16 || k.NeedFree != 4 || f.PathRecheck != sadonApproachRecheck || !f.PathReachableNow {
				t.Fatalf("facts %+v", f)
			}
			w.Do(func() {
				switch change {
				case "level":
					e.char.Level = 15
				case "npc":
					delete(w.floors[e.floor], w.sadonNPC(0).id)
				case "target":
					task.route.At[0]++
				case "phase":
					e.setEventNow(13)
				}
			})
			m.reply <- `{"goal":"retry"}`
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				for i := 0; i < 30 && task.state == "running" && !e.eventNow(13); i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
				}
				s := w.aiActors.scriptHelp.Resident
				if s.Guide.Requested != 1 {
					t.Error(s)
				}
				if change == "retry" {
					if s.Guide.scriptHelpUsage != (scriptHelpUsage{Requested: 1, RetryOffered: 1, ModelRetry: 1, Retry: 1, Executed: 1, Advanced: 1, RetryExecuted: 1, RetryAdvanced: 1}) ||
						s.Executed != 1 || !e.eventNow(13) || w.countItem(e, 2431) != 1 {
						t.Errorf("no commission %+v", s)
					}
				} else if s.Guide != (scriptGuideUsage{scriptHelpUsage: scriptHelpUsage{Requested: 1, RetryOffered: 1, ModelRetry: 1}}) || s.Executed != 0 || s.Advanced != 0 || task.state != "paused" || w.hasItem(e, 2431) {
					t.Errorf("stale advice %+v", s)
				}
			})
		})
	}
}
