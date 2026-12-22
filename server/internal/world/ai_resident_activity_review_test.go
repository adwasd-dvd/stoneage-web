package world

import (
	"encoding/json"
	"strings"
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
				// The task recruit from poru/mary04 carries its recipient and event.
				pet.Level, pet.Owner, pet.HeroRecruit = 30, e.char.ID, 55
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

func TestActivityReviewNativeObjectives(t *testing.T) {
	for _, id := range []string{"adult-rite", "ruri-cave"} {
		t.Run(id, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.Rules.EncounterRate = 0
				p := w.aiActors.profiles[aiCompanionProfiles]
				floor, x, y := 10204, 14, 7
				if id == "ruri-cave" {
					floor, x, y = 21009, 42, 48
				}
				e := w.placeAIActor(p, floor, x, y)
				e.char.Level = 100
				e.char.HP = -1
				e.inv = &inventory{}
				if id == "ruri-cave" {
					e.setEventDone(4)
					e.setEventNow(39)
					for _, i := range []int{2698, 2699} {
						w.addItem(e.inv, w.newItem(game.Items[i]))
					}
				}
				plan, _ := playerAssistPlan(playerQuestPrefix + id)
				step, ok := w.residentActivityStep(e, plan)
				if !ok || step.Blocked != "" || step.Target.Floor != floor {
					t.Errorf("step %+v", step)
					return
				}
				p.resident.activityReview = &activityReviewTicket{planID: step.PlanID, task: step.Task, phase: step.Phase, life: e.char.ID, trans: e.char.Trans, sent: true, accepted: true, deadline: w.now().Add(activityReviewWindow)}
				w.executeResidentActivity(e, plan, step)
				if id == "ruri-cave" {
					if e.fight == nil || w.aiActors.activityReviews.Advanced != 0 {
						t.Errorf("not at guard %s", p.goal)
						return
					}
					// Inject the battle result; let the native victory callback resolve the landing.
					w.endBattle(e.fight.room, 0)
					if e.floor != 21009 || e.x != 45 || e.y != 48 || e.eventDone(39) {
						t.Errorf("wrong landing %d (%d,%d)", e.floor, e.x, e.y)
					}
				} else if !e.eventNow(4) || e.eventDone(4) {
					t.Error("rite not accepted")
				}
				if w.aiActors.activityReviews.Advanced != 1 {
					t.Errorf("progress: %+v", w.aiActors.activityReviews)
				}
			})
		})
	}
}

func TestActivityReviewBeforeDispatch(t *testing.T) {
	for _, mode := range []string{"expired", "cleared", "changed run", "busy retry", "no script", "newer pending"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			var m scriptHelpModel
			var e *entity
			send := mode == "busy retry" || mode == "no script"
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.EnableAIResidentExpeditions()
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
				b := w.aiActors.brain
				r := p.resident
				plan, _ := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
				step, ok := w.residentActivityStep(e, plan)
				if !ok || step.Blocked == "" {
					t.Error("expected duplicate certificate block")
					return
				}
				w.residentActivityBlocked(e, step, step.Blocked)
				a := r.activityReview
				initial, shared := p.modelCalls, b.planningCalls
				switch mode {
				case "expired":
					now = now.Add(activityReviewWindow)
				case "cleared":
					w.exTake(e, 2474, 1, false, exDelSay(false, false))
				case "changed run":
					r.script = w.newResidentScriptRun(e, &residentHeroWaterStoneScript, time.Hour)
				case "newer pending":
					r.review = "other"
					now = now.Add(activityReviewWindow)
				case "busy retry":
					b.decisions <- struct{}{}
					if w.planAIActor(e, a.label) || a.sent || r.review != a.label || r.activityReview != a || p.modelCalls != initial || b.planningCalls != shared {
						t.Error("busy request consumed")
					}
					<-b.decisions
				}
				if w.planAIActor(e, a.label) != send {
					t.Error("unexpected dispatch")
					return
				}
				if !send {
					if p.modelCalls != initial || b.planningCalls != shared || p.planning || !p.nextPlan.IsZero() || w.aiActors.activityReviews.Requested != 0 || a.sent || r.activityReview != nil || r.review == a.label || mode == "newer pending" && r.review != "other" {
						t.Errorf("stale request affected state: %q %v", r.review, p.nextPlan)
					}
				}
			})
			if !send || t.Failed() {
				return
			}
			select {
			case raw := <-m.input:
				var o actorObservation
				if err := json.Unmarshal([]byte(raw), &o); err != nil || o.QuestKnowledge == nil || !strings.Contains(o.QuestKnowledge.Next, "只携带一份采石鉴定书") {
					t.Errorf("wrong guide: %v %+v", err, o.QuestKnowledge)
				}
				m.reply <- `{"diagnosis":"先寄存多余鉴定书"}`
			case <-time.After(3 * time.Second):
				t.Fatal("missing input")
			}
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				p := e.aiActor
				p.nextPlan = time.Time{}
				a := p.resident.activityReview
				before := p.modelCalls
				if a == nil || w.planAIActor(e, a.label) || p.modelCalls != before || p.resident.activityReview != a || w.aiActors.activityReviews.Requested != 1 {
					t.Error("duplicate request or lost receipt")
				}
			})
		})
	}
}

func TestActivityReviewShopBudgetChanged(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 412, 338)
		e.char.Level = 80
		e.char.Gold = 0
		e.setEventNow(55)
		e.setEventNow(64)
		e.setEventDone(63)
		e.setEventDone(65)
		e.setEventDone(66)
		w.addItem(e.inv, w.newItem(game.Items[18553]))
		pet := w.petFromEnemy(game.Battle.Enemies[1483])
		w.addPet(e, pet)
		useTestScriptHelp(w, t.Context())
		plan, _ := playerAssistPlan(playerQuestPrefix + heroWaterStonePlan)
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Target.Action != "buy" || step.Blocked != "" {
			t.Errorf("expected mine shop, got %+v", step)
			return
		}
		w.residentActivityBlocked(e, step, "找不到权利书柜台或可支配石币不足")
		a := p.resident.activityReview
		if !w.reviewStillCurrent(e, a) {
			t.Error("queued purchase changed prematurely")
		}
		e.char.Gold = 100000
		if w.planAIActor(e, a.label) || p.resident.review != "" || p.resident.activityReview != nil || w.aiActors.activityReviews.Requested != 0 || e.char.Gold != 100000 || w.hasItem(e, 2477) {
			t.Error("stale purchase review dispatched or modified inventory")
		}
	})
}
