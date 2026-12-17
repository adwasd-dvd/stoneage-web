package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestResidentLearnsNativeRuriGuard(t *testing.T) {
	w, db, game := setup(t)
	start := assistRoutePoint{21014, 22, 23}
	var learned, workflow learnedAssistRoute
	prepare := func(e *entity) {
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
		e.char.HP, e.char.MP = -1, 100
		e.setEventDone(4)
		e.setEventNow(39)
		w.addItem(e.inv, w.newItem(game.Items[2698]))
		w.addItem(e.inv, w.newItem(game.Items[2699]))
	}
	advance := func(e *entity, defend bool) {
		fight := e.fight
		if defend {
			fight.cmd = &battle.Command{Kind: battle.Guard}
		} else {
			for _, foe := range fight.b.F[battle.SideOffset:] {
				if foe.Alive() {
					fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
					break
				}
			}
		}
		fight.petCmd = &battle.Command{Kind: battle.Guard}
		w.tryResolve(fight.room)
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(61, 13))
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, start.Floor, start.X, start.Y)
		prepare(e)
		// Seed one accepted review at the exact stage. The native win and
		// landing below must advance it once, before the separate hand-in.
		plan, _ := playerAssistPlan(playerQuestPrefix + "ruri-cave")
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Target.Action != "battle" {
			t.Errorf("expected guard step: %+v", step)
			return
		}
		p.resident.activityReview = &activityReviewTicket{planID: step.PlanID, task: step.Task, phase: step.Phase, life: e.char.ID, trans: e.char.Trans, sent: true, accepted: true, deadline: w.now().Add(activityReviewWindow)}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 100 {
			if e.fight != nil {
				break
			}
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "ruri-cave")
		}
		if w.aiActors.activityReviews.Advanced != 0 {
			t.Error("counted battle start")
		}
		if e.fight == nil || len(w.learnedJourneys) != 0 {
			t.Errorf("expected an unresolved native guard battle without a publication, at %d (%d,%d): %s", e.floor, e.x, e.y, p.goal)
			return
		}
		for range 64 {
			if e.fight == nil {
				break
			}
			now = now.Add(time.Second)
			advance(e, false)
		}
		if e.fight != nil || e.floor != 21015 || e.eventDone(39) || w.exBagEntries(e, 2701) != 0 {
			t.Errorf("expected the guard's verified landing before the cave hand-in, at %d (%d,%d)", e.floor, e.x, e.y)
			return
		}
		if w.aiActors.activityReviews.Advanced != 1 || p.resident.activityReview != nil {
			t.Error("missing verified guard advance")
		}
		for _, route := range w.learnedJourneys {
			if route.Guard {
				learned = route
			}
		}
		if learned.ID == "" || learned.Trace[0].From != start || learned.Activity.Plan != "ruri-cave" {
			t.Error("resident victory did not publish its reviewed guard approach")
		}
		for range 90 {
			if e.eventDone(39) {
				break
			}
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "ruri-cave")
		}
		for _, route := range w.learnedJourneys {
			if len(route.Workflow) == 2 && route.Workflow[0].Action.Plan == "ruri-cave" {
				workflow = route
			}
		}
		if !e.eventDone(39) || w.exBagEntries(e, 2701) != 1 || workflow.ID == "" ||
			workflow.Workflow[0].GuardArrival == nil || *workflow.Workflow[0].GuardArrival != workflow.Workflow[1].Trace[0].From {
			t.Errorf("native Ruri guard and hand-in did not link at the victory landing, done=%v reward=%d", e.eventDone(39), w.exBagEntries(e, 2701))
		}
		w.removeAIActor(p)
	})
	if t.Failed() {
		return
	}
	t.Logf("resident victory generated a native guard route with %d observed moves", len(learned.Trace))
	t.Logf("resident linked the guard's original landing to the final hand-in in %d observed moves", workflow.walkSteps())
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("resident guard route was not saved")
	}
	w.Do(func() {
		w.learnedJourneys = nil
		w.LoadAssistJourneys(1)
		if !w.learnedJourneys[learned.ID].Guard {
			t.Error("learned guard did not survive reload")
		}
		if loaded := w.learnedJourneys[workflow.ID]; len(loaded.Workflow) != 2 || loaded.Workflow[0].GuardArrival == nil {
			t.Error("learned guard and hand-in workflow did not survive reload")
		}
	})
	for _, win := range []bool{false, true} {
		name := "learned-ruri-win"
		if !win {
			name = "learned-ruri-loss"
		}
		c := newChar(t, db, name, start.Floor, start.X, start.Y)
		client := &fakeClient{}
		w.Enter(c, client)
		id := int(c.ID)
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
		w.Do(func() {
			e := w.players[id]
			if e.assistTask != nil || e.fight != nil {
				t.Error("a character without the original quest prerequisites started a guard run")
			}
			prepare(e)
			if !win {
				e.char.HP = 1
			}
		})
		w.AssistCatalog(id)
		catalog, ok := find[*proto.AssistCatalog](client.take())
		if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
			return entry.ID == learned.ID && entry.Native && entry.Reason == "" && slices.Contains(entry.Steps, learned.Activity.Task)
		}) {
			t.Fatal("the guard route was missing from the eligible player's catalogue")
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
		w.Do(func() {
			e := w.players[id]
			started := false
			tick, restore := assistReplayClock(w, e)
			defer restore()
			for range assistTraceLimit + 70 {
				if e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				if e.fight != nil {
					started = true
					advance(e, !win)
					continue
				}
				e.stepTokens = 2
				tick()
			}
			if !started || e.fight != nil || e.eventDone(39) || w.exBagEntries(e, 2701) != 0 {
				t.Error("guard playback did not preserve the original battle and cave reward boundary")
			}
			if win && (e.assistTask != nil || e.floor != 21015) {
				t.Errorf("guard stage did not finish on the native landing: %d (%d,%d)", e.floor, e.x, e.y)
			}
			if !win && (e.assistTask == nil || e.assistTask.state != "paused" || e.floor == 21015) {
				t.Error("a lost battle should pause without progressing past the guard")
			}
		})
		w.Leave(id, client)
	}

	c := newChar(t, db, "learned-ruri-guard-workflow", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() { prepare(w.players[id]) })
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == workflow.ID && entry.Native && entry.Reason == "" && len(entry.Steps) == 2
	}) {
		t.Fatal("the resident's combined route was missing from the eligible catalogue")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: workflow.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		tick, restore := assistReplayClock(w, e)
		defer restore()
		for range assistTraceLimit {
			if e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			e.stepTokens = 2
			tick()
		}
		if e.fight == nil {
			t.Error("combined workflow did not reach the native guard")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
	w.Do(func() {
		e := w.players[id]
		for range 64 {
			if e.fight == nil {
				break
			}
			advance(e, false)
		}
		if e.fight != nil || e.assistTask == nil || e.assistTask.state != "paused" ||
			(assistRoutePoint{e.floor, e.x, e.y}) != *workflow.Workflow[0].GuardArrival || e.eventDone(39) {
			t.Error("pausing during the fight did not preserve the original victory and pending hand-in")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: workflow.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range assistTraceLimit {
			if e.assistTask == nil || e.assistTask.state != "running" || e.fight != nil {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if e.fight != nil || e.assistTask != nil || !e.eventDone(39) ||
			w.exBagEntries(e, 2698) != 0 || w.exBagEntries(e, 2699) != 0 || w.exBagEntries(e, 2701) != 1 {
			t.Error("the resumed workflow did not complete the actual cave hand-in exactly once")
		}
	})
}
