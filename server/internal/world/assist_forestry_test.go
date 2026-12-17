package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestHeroLetterResumeWithVillageFeather(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "village-letter", 3300, 60, 74)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	start := proto.AssistTaskControl{ID: heroCampaignID, Action: "start", ConfirmTicket: true, ConfirmPet: true, ConfirmGold: true}
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold = 80, 80000
		e.setEventDone(63)
		e.setEventNow(64)
		e.setEventNow(56)
		e.setEventDone(55)
		e.setEventDone(67)
		dio := w.petFromEnemy(game.Battle.Enemies[heroDioEnemy])
		dio.Level = 30
		w.addPet(e, dio)
		w.addItem(e.inv, w.newItem(game.Items[18554]))
		missingFlight := func() bool {
			return slices.ContainsFunc(w.playerEntryGaps(e, heroCampaignID).missing, func(s scriptShortfall) bool { return s.Item.Name == "feather:3000" })
		}
		if !missingFlight() {
			t.Error("missing later flight before collecting the axe")
		}
		w.addItem(e.inv, w.newItem(game.Items[13043]))
		entry := w.playerHeroCampaignEntry(e)
		if entry.Reason != "" || missingFlight() {
			t.Errorf("preflight after supplying feather: %+v", entry)
		}
		start.ConfirmItems, start.GoldLimit = entry.MaterialIDs, entry.GoldBudget
	})
	if t.Failed() {
		return
	}
	var now time.Time
	w.AssistTaskControl(id, start)
	w.Do(func() {
		e := w.players[id]
		slot, item := w.playerHeldFeather(e, 3000)
		if item == nil || e.assistTask == nil {
			t.Error("campaign did not start")
			return
		}
		e.inv[slot] = nil
		clock := w.now
		now = clock()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 6000 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if task := e.assistTask; task == nil || task.state != "paused" || task.gap == nil || task.gap.Item.Name != "feather:3000" || !w.hasItem(e, 2467) {
			t.Errorf("expected letter and paused flight on floor %d: %+v", e.floor, task)
			return
		}
		w.addItem(e.inv, item)
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: heroCampaignID, Action: "resume", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		clock := w.now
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
		if !w.hasItem(e, 2478) || w.hasItem(e, 2467) || w.hasItem(e, 13043) {
			t.Errorf("letter handoff failed on floor %d", e.floor)
		}
	})
}

func TestHeroCampaignOffersLetterFeatherBeforeShell(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "letter-preflight", fishingVillage, 54, 92)
	c.Hometown = 1
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var cmd proto.AssistTaskControl
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold, e.char.Charm = 80, 80000, 100
		e.setEventDone(4)
		w.addItem(e.inv, w.newItem(game.Items[13041]))
		entry := w.playerHeroCampaignEntry(e)
		w.describeEntryGaps(e, &entry)
		if entry.Reason != "" || !slices.Contains(entry.FillItems, 13043) {
			t.Errorf("expected Jaja feather in supply order: %+v", entry)
			return
		}
		cmd = proto.AssistTaskControl{ID: heroCampaignID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold,
			ConfirmItems: entry.MaterialIDs, ConfirmPet: true, ConfirmTicket: true, ConfirmGold: true, GoldLimit: entry.GoldBudget}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 500 {
			if e.assistTask == nil || e.assistTask.heroCampaign {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if !w.hasItem(e, 13043) || e.assistTask == nil || !e.assistTask.heroCampaign {
			t.Errorf("expected campaign after purchase, feather=%v floor=%d", w.hasItem(e, 13043), e.floor)
		}
	})
}

func TestForestryTicketDestinationChange(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "permit-change", 3300, 59, 74)
	c.Level = 80
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	var token string
	exChar(w, id, func(e *entity) {
		e.setEventDone(18)
		e.setEventDone(19)
		for _, item := range []int{2467, 13063, 13071} {
			w.addItem(e.inv, w.newItem(w.game.Items[item]))
		}
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:forestry-permit"})
		if task == nil {
			t.Error(out)
			return
		}
		advancePermit(t, w, e, w.now())
		token = task.ticketPrompt
		if task.state != "paused" || token == "" || task.travelTicketTo != 3000 || !w.warpForAny(e, 3406, 26, 13, false) {
			t.Errorf("setup %v at %d", task.result(), e.floor)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: token})
	exChar(w, id, func(e *entity) {
		advancePermit(t, w, e, w.now().Add(time.Minute))
		task := e.assistTask
		if e.floor != 3406 || !w.hasItem(e, 13071) || !w.hasItem(e, 13063) || task == nil || task.state != "paused" || task.ticketPrompt == "" || task.ticketPrompt == token || task.travelTicketTo != 3300 {
			t.Errorf("old consent after reroute at %d", e.floor)
		}
	})
}

func TestForestrySubplanTicket(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "permit-sub", 3406, 26, 13)
	c.Level = 80
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		w.addItem(e.inv, w.newItem(w.game.Items[13071]))
		child, _ := playerAssistPlan("quest:forestry-permit")
		parent, _ := playerAssistPlan("quest:hero-water-stone")
		step, ok := w.playerActivityStep(e, child)
		if !ok || step.Target.To != 3300 || step.PlanID != child.ID {
			t.Error("missing permit flight")
			return
		}
		task := &playerAssistTask{plan: parent, state: "running", confirmTravelTicket: true}
		e.assistTask = task
		w.stepPlayerNativeActivity(e, task, step)
		if task.state != "paused" || task.travelTicketTo != 3300 || task.ticketPrompt == "" || e.floor != 3406 || !w.hasItem(e, 13071) {
			t.Error("parent approval spent on child flight")
		}
	})
}
