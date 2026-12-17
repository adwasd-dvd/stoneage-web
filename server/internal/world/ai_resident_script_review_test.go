package world

import (
	"encoding/json"
	"sa/server/internal/activities"
	"strings"
	"testing"
	"time"
)

func TestResidentScriptReviewExit(t *testing.T) {
	for _, mode := range []string{"old guide", "before rebirth", "after rebirth", "unknown instruction"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			var m scriptHelpModel
			var e *entity
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.RecordAIHistory = true
				w.aiActors.nextTick = w.now().Add(time.Hour)
				p := w.aiActors.profiles[aiCompanionProfiles]
				e = w.placeAIActor(p, 5532, 31, 14)
				e.char.Level = 80
				e.setEventNow(55)
				e.setEventNow(64)
				e.setEventDone(63)
				pet := w.petFromEnemy(game.Battle.Enemies[1483])
				pet.Level = 30
				w.addPet(e, pet)
				for range 2 {
					w.addItem(e.inv, w.newItem(game.Items[2474]))
				}
				m = useTestScriptHelp(w, t.Context())
				r := p.resident
				op := "talk"
				if mode == "unknown instruction" {
					op = "private-op"
				}
				script := &activities.Script{ID: "private-id", Title: "private-title", Code: [][]string{{op, "private-operand"}}}
				w.startResidentScript(e, script)
				run := r.script
				run.retryFrame = run.residentScriptFrame
				if mode != "unknown instruction" {
					run.activityID = heroWaterStonePlan
				}
				w.blockResidentScript(e, run, "private-dialogue")
				if r.script != nil || r.review == "" || strings.Contains(r.review, "private") {
					t.Error("unsafe pending event")
					return
				}
				w.exTake(e, 2474, 1, false, exDelSay(false, false))
				r.script = w.newResidentScriptRun(e, &residentHeroWaterStoneScript, time.Hour)
				r.script.activityID = "adult-rite"
				p.goal = "private-new-goal"
				if mode == "before rebirth" {
					e.char.Trans++
					if w.planAIActor(e, r.review) || r.review != "" || r.scriptReview != nil || p.planning {
						t.Error("resurrected old review")
					}
					return
				}
				b := w.aiActors.brain
				b.decisions <- struct{}{}
				if w.planAIActor(e, r.review) || r.scriptReview == nil {
					t.Error("lost pending review")
				}
				<-b.decisions
				if !w.planAIActor(e, r.review) || r.scriptReview != nil {
					t.Error("review did not dispatch")
				}
				if mode == "after rebirth" {
					e.char.Trans++
				}
			})
			if t.Failed() || mode == "before rebirth" {
				return
			}
			select {
			case raw := <-m.input:
				var got residentScriptReview
				if err := json.Unmarshal([]byte(raw), &got); err != nil || !strings.Contains(got.Event, "第 1 行") || strings.Contains(raw, "private") || strings.Contains(raw, "activeScript") || strings.Contains(raw, "options") {
					t.Error("unexpected historical input")
				}
				if mode == "unknown instruction" {
					if got.Guide != nil || !strings.Contains(got.Event, "脚本指令") {
						t.Error("unrelated guide")
					}
				} else if got.Guide == nil || !strings.Contains(got.Guide.Next, "只携带一份采石鉴定书") {
					t.Error("missing snapshot")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("no model call")
			}
			m.reply <- `{"diagnosis":"合成诊断","goal":"explore","reason":"改动新任务"}`
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				p := e.aiActor
				if p.goal != "private-new-goal" || p.resident.intent.Goal == "explore" || w.aiActors.activityReviews != (ActivityReviewStats{}) || w.aiActors.acceptedModelDecisions != 0 {
					t.Error("historic diagnosis affected current planning")
				}
				var reply string
				for _, h := range p.history {
					if h.Kind == "任务排查" {
						reply = h.Text
					}
				}
				switch mode {
				case "after rebirth":
					if reply != "" {
						t.Error("stale reply")
					}
				case "unknown instruction":
					if !strings.Contains(reply, "合成诊断") {
						t.Error("diagnosis lost")
					}
				default:
					if !strings.Contains(reply, "交付保护") || strings.Contains(reply, "合成诊断") {
						t.Error("untrusted hand-in advice")
					}
				}
			})
		})
	}
}
