package world

import (
	"testing"
	"time"
)

func TestActivityReviewProgress(t *testing.T) {
	for _, mode := range []string{"advance", "diagnosis", "expired", "different run", "new episode", "already cleared", "no diagnosis", "expired after acceptance", "switched after acceptance", "script review", "cooldown switch", "rebirth", "lost item"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			var m scriptHelpModel
			var e *entity
			var now time.Time
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				now = w.now()
				w.now = func() time.Time { return now }
				w.EnableAIResidentExpeditions()
				w.EnableResidentPacing()
				w.aiActors.nextTick = now.Add(time.Hour)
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
				r.script = w.newResidentScriptRun(e, &residentHeroWaterStoneScript, time.Hour)
				w.executeResidentScriptLine(e, r.script, "activity", []string{heroWaterStonePlan})
				if mode == "script review" {
					r.review = "任务排查｜另一条脚本 [example]"
				}
				if r.review == "" || !w.planAIActor(e, r.review) {
					t.Error("expected native request")
					return
				}
				switch mode {
				case "different run":
					r.script = w.newResidentScriptRun(e, &residentHeroWaterStoneScript, time.Hour)
				case "new episode":
					r.nextActivityReview = time.Time{}
					plan, _ := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
					step, _ := w.residentActivityStep(e, plan)
					w.residentActivityBlocked(e, step, step.Blocked)
				case "cooldown switch":
					plan, _ := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
					step, _ := w.residentActivityStep(e, plan)
					step.PlanID = "another"
					w.residentActivityBlocked(e, step, "unrelated")
				case "rebirth":
					e.char.Trans++
				case "expired":
					now = now.Add(activityReviewWindow)
				case "already cleared":
					w.exTake(e, 2474, 1, false, exDelSay(false, false))
				}
			})
			if t.Failed() {
				return
			}
			select {
			case <-m.input:
			case <-time.After(3 * time.Second):
				t.Fatal("missing model input")
			}
			switch mode {
			case "diagnosis":
				m.reply <- `{"diagnosis":"请寄存多余鉴定书"}`
			case "no diagnosis":
				m.reply <- `{}`
			default:
				m.reply <- `{"diagnosis":"请寄存多余鉴定书","goal":"explore"}`
			}
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				want := ActivityReviewStats{Requested: 1, Diagnosed: 1}
				if mode == "no diagnosis" {
					want.Diagnosed = 0
				}
				if mode == "script review" {
					want = ActivityReviewStats{}
				}
				if mode == "advance" || mode == "lost item" || mode == "expired after acceptance" || mode == "switched after acceptance" {
					want.Accepted = 1
				}
				if got := w.aiActors.activityReviews; got != want {
					t.Errorf("before action %+v want %+v", got, want)
					return
				}
				if mode == "expired after acceptance" {
					now = now.Add(activityReviewWindow)
				}
				if mode == "switched after acceptance" {
					e.aiActor.resident.script = w.newResidentScriptRun(e, &residentHeroWaterStoneScript, time.Hour)
				}
				if w.countItem(e, 2474) == 2 {
					w.exTake(e, 2474, 1, false, exDelSay(false, false))
				}
				plan, _ := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
				step, ok := w.residentActivityStep(e, plan)
				if !ok || step.Blocked != "" || step.Target.NPC != "poru/team01" {
					t.Errorf("invalid fixture %+v", step)
					return
				}
				if mode == "lost item" {
					finish := w.watchActivityReview(e, plan, step)
					if finish == nil {
						t.Error("missing watcher")
						return
					}
					w.exTake(e, 2474, 1, false, exDelSay(false, false))
					finish()
					if w.aiActors.activityReviews != want {
						t.Error("lost prerequisite counted as progress")
					}
					return
				}
				if !w.executeResidentActivity(e, plan, step) || !e.eventDone(55) {
					t.Errorf("Titan exchange did not finish: %s", e.aiActor.goal)
					return
				}
				if mode == "advance" {
					want.Advanced = 1
				}
				if got := w.aiActors.activityReviews; got != want {
					t.Errorf("after action %+v want %+v", got, want)
				}
				if w.watchActivityReview(e, plan, step) != nil {
					t.Error("same transition counted twice")
				}
			})
			if mode == "advance" {
				status := w.ResidentStatus(1)
				if status.ActivityReviews != (ActivityReviewStats{Requested: 1, Diagnosed: 1, Accepted: 1, Advanced: 1}) || status.ScriptHelp.Resident.Requested != 0 {
					t.Errorf("status %+v", status.ActivityReviews)
				}
			}
		})
	}
}
