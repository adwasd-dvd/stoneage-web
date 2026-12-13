package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestForestryPermitUsesTheOriginalAxeQuest(t *testing.T) {
	t.Run("player", func(t *testing.T) { replayForestryPermit(t, false) })
	t.Run("resident", func(t *testing.T) { replayForestryPermit(t, true) })
}

func replayForestryPermit(t *testing.T, resident bool) {
	t.Helper()
	w, db, game := setup(t)
	character := newChar(t, db, "forestry-permit", 3300, 60, 74)
	character.Level = 80
	client := &fakeClient{}
	w.Enter(character, client)
	id := int(character.ID)
	plan, ok := playerAssistPlan("quest:forestry-permit")
	if !ok {
		t.Fatal("missing forestry permit plan")
	}
	var e *entity
	var learned learnedAssistRoute
	w.Do(func() {
		e = w.players[id]
		w.Rules.EncounterRate = 0
		if resident {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			// This replay starts and steps the resident script explicitly.
			// Keep the world scheduler from starting the quest before that.
			w.aiActors.nextTick = w.now().Add(time.Hour)
			w.RecordAIHistory = true
			e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3300, 60, 74)
			e.char.Level = 80
		}
		for _, d := range game.Items {
			if playerFeatherFits(e, d, 3000) {
				w.addItem(e.inv, w.newItem(d))
				break
			}
		}
	})
	if t.Failed() {
		return
	}
	if !resident {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "quest:forestry-permit", ConfirmTicket: true})
	}
	w.Do(func() {
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		if resident && !w.startResidentActivityScript(e, &residentForestryPermitScript, plan.ID) {
			t.Error("resident could not start the permit")
			return
		}
		var transitions []string
		previous := ""
		for range 6000 {
			now = now.Add(time.Second)
			if resident {
				if e.aiActor.resident.script == nil {
					break
				}
				if !now.Before(e.aiActor.nextStep) {
					step, _ := w.nativeActivityStep(e, plan)
					witness := e.aiActor.resident.assistWorkflow
					stage := fmt.Sprintf("%s · %s · %d · 已记录动作 %d 和入口 %d", step.Phase, step.Task, e.floor, len(witness.legs), len(witness.approach))
					if stage != previous {
						transitions = append(transitions, stage)
						previous = stage
					}
					w.stepResidentScript(e)
				}
			} else {
				if e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				w.tickPlayerAssistTasks()
			}
		}
		if !w.hasItem(e, 2478) || !e.eventDone(18) || !e.eventDone(19) || w.hasItem(e, 2467) || e.floor != 3000 {
			var detail string
			if resident {
				history := e.aiActor.history
				if len(history) > 0 {
					detail = history[len(history)-1].Text
				}
			} else if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			step, _ := w.nativeActivityStep(e, plan)
			t.Errorf("ended map %d (%d,%d) flags %q %q step %q: %s", e.floor, e.x, e.y, e.char.NowEvents, e.char.EndEvents, step.Task, detail)
		}
		if resident {
			for _, route := range w.learnedJourneys {
				if len(route.Workflow) != 0 && route.Workflow[0].Action.Plan == plan.ID {
					learned = route
					break
				}
			}
			if learned.ID == "" {
				for _, transition := range transitions {
					t.Log(transition)
				}
				for _, route := range w.learnedJourneys {
					t.Logf("%s (%d actions, %d moves)", route.Title, len(route.Workflow), route.walkSteps())
				}
				t.Error("the resident did not learn the entire permit route")
			}
		}
	})
	if resident && !t.Failed() {
		checkPlayerLearnedForestryPermit(t, w, db, learned)
	}
}

func checkPlayerLearnedForestryPermit(t *testing.T, residentWorld *World, residentDB store.Store, route learnedAssistRoute) {
	t.Helper()
	if len(route.Workflow) != 6 || route.Workflow[0].Contact == nil {
		t.Fatal("the learned permit must have six original interactions, starting next to the woodcutter")
	}
	last := route.Workflow[len(route.Workflow)-1]
	index := slices.IndexFunc(last.Travel, func(leg learnedWorkflowTravel) bool { return leg.Feather != 0 })
	if index < 0 {
		t.Fatal("the learned permit did not record the original feather to Jaja")
	}
	feather := last.Travel[index].Feather
	t.Logf("resident learned %d actions and %d walking steps", len(route.Workflow), route.walkSteps())
	ready := make(chan struct{})
	residentWorld.Do(func() { residentWorld.saves <- func() { close(ready) } })
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("the learned permit was not saved")
	}
	book, err := residentDB.GetKV(t.Context(), learnedJourneyKey(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Run("learned-standalone", func(t *testing.T) {
		replayPlayerLearnedForestryPermit(t, route, book, feather, false)
	})
	t.Run("learned-inside-water-stone", func(t *testing.T) {
		replayPlayerLearnedForestryPermit(t, route, book, feather, true)
	})
}

func replayPlayerLearnedForestryPermit(t *testing.T, route learnedAssistRoute, book string, feather int, insideHero bool) {
	t.Helper()
	w, db, game := setup(t)
	if err := db.PutKV(t.Context(), learnedJourneyKey(1), book); err != nil {
		t.Fatal(err)
	}
	start := route.Workflow[0].start()
	c := newChar(t, db, "learned-forestry-permit", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		w.LoadAssistJourneys(1)
		e := w.players[id]
		e.char.Level = 80
		w.addItem(e.inv, w.newItem(game.Items[feather]))
		if insideHero {
			e.setEventNow(64)
			e.setEventNow(56)
			e.setEventDone(55)
			// The original mary06 exchange completes event 67 when it grants Dio.
			e.setEventDone(67)
			w.addItem(e.inv, w.newItem(game.Items[18554]))
			dio := w.petFromEnemy(game.Battle.Enemies[heroDioEnemy])
			dio.Level = 30
			w.addPet(e, dio)
		}
	})
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == route.ID && entry.Reason == "" && entry.Ticket != ""
	}) {
		t.Fatal("the persisted permit route must be available and disclose its feather")
	}
	idToRun := route.ID
	if insideHero {
		idToRun = playerQuestPrefix + heroWaterStonePlan
	}
	var materials []int
	if insideHero {
		materials = []int{2474}
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: idToRun, Action: "start", ConfirmItems: materials, ConfirmTicket: insideHero, ConfirmPet: insideHero})
	if !insideHero {
		w.Do(func() {
			e := w.players[id]
			clock, now := w.now, w.now()
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for range route.walkSteps() + 400 {
				if e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.tickPlayerAssistTasks()
			}
			if e.assistTask == nil || e.assistTask.state != "paused" || !strings.Contains(e.assistTask.detail, "请确认使用任务羽毛") ||
				!w.hasItem(e, feather) || !w.hasItem(e, 2467) {
				t.Error("the route should pause at the feather and preserve both the feather and the letter")
			}
		})
		if t.Failed() {
			return
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: idToRun, Action: "start", ConfirmTicket: true})
	}
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		reusedWalk := false
		for range route.walkSteps() + 400 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
			if insideHero && e.assistTask != nil {
				reusedWalk = reusedWalk || strings.HasPrefix(e.assistTask.detail, "沿居民路线")
				if w.hasItem(e, 2478) {
					break
				}
			}
		}
		if insideHero && (!reusedWalk || e.assistTask == nil || e.assistTask.plan.ID != heroWaterStonePlan ||
			e.assistTask.state != "running" || !e.eventNow(56) || !hasSingleDioToHandIn(e)) {
			t.Error("the hero task should reuse the permit route and retain its own active task and pet")
		}
		if !insideHero && e.assistTask != nil || w.exBagEntries(e, 2478) != 1 || w.hasItem(e, 2467) ||
			w.hasItem(e, feather) || !e.eventDone(18) || !e.eventDone(19) {
			detail := ""
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("learned player permit stalled at %d (%d,%d): %s", e.floor, e.x, e.y, detail)
		}
	})
}

func TestForestryPermitRestartsThroughTheNativeRumor(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "forestry-rumor", 3300, 46, 56)
	c.Level = 80
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.setEventDone(18)
		e.setEventDone(19)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "quest:forestry-permit"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.eventDone(18) || !e.eventDone(19) {
			t.Errorf("the rumor must clear only the native woodcutter flag, got %q", e.char.EndEvents)
		}
	})
}

func TestHeroLetterResumeWithMemoryFeather(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "memory-letter", 3300, 60, 74)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	memory := w.newItem(game.Items[1347])
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.char.Level = 80
		e.setEventDone(63)
		e.setEventNow(64)
		e.setEventNow(56)
		e.setEventDone(55)
		e.setEventDone(67)
		e.setEventDone(18)
		dio := w.petFromEnemy(game.Battle.Enemies[heroDioEnemy])
		dio.Level = 30
		w.addPet(e, dio)
		for _, n := range []int{18554, 2467} {
			w.addItem(e.inv, w.newItem(game.Items[n]))
		}
		e.assistTask = &playerAssistTask{heroCampaign: true, state: "running"}
		w.stepPlayerAssistTask(e, e.assistTask)
		if task := e.assistTask; task == nil || task.state != "paused" || task.gap == nil || task.gap.Item.Name != "feather:3000" {
			t.Error("expected missing feather for 3000")
			return
		}
		w.addItem(e.inv, memory)
	})
	if t.Failed() {
		return
	}
	resume := proto.AssistTaskControl{ID: heroCampaignID, Action: "resume", ConfirmTicket: true}
	w.AssistTaskControl(id, resume)
	w.Do(func() {
		e := w.players[id]
		w.stepPlayerAssistTask(e, e.assistTask)
		if e.assistTask.state != "paused" || !w.hasItem(e, 2467) || memory.Arg != "" || !strings.Contains(e.assistTask.detail, "回程点") {
			t.Error("3300 must preserve letter and new feather")
		}
		if !w.warpForAny(e, 200, 509, 765, false) {
			t.Error("cannot move to field")
		}
		if w.residentQuestFeatherCount(e, "feather:3000") != 1 || w.contractItemCount(e, activities.ContractItem{Name: "feather:3000"}) != 1 {
			t.Error("resident would buy a duplicate")
		}
	})
	w.AssistTaskControl(id, resume)
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 400 {
			if e.assistTask == nil || e.assistTask.state != "running" || w.hasItem(e, 2478) {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if !w.hasItem(e, 2478) || w.hasItem(e, 2467) || memory.Uses != 1 || memory.Arg != "0 200 509 765" {
			t.Errorf("floor=%d letter=%v memory=%q/%d", e.floor, w.hasItem(e, 2467), memory.Arg, memory.Uses)
			return
		}
		if _, item := w.playerHeldFeather(e, 3000); item != nil || w.residentQuestFeatherCount(e, "feather:3000") != 0 {
			t.Error("return cannot fly to 3000")
		}
		if _, item := w.playerHeldFeather(e, 200); item != memory {
			t.Error("missing return flight")
		}
	})
}
