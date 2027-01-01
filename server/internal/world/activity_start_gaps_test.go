package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func samugirTestFeather(t *testing.T, game *data.Game) *data.ItemDef {
	t.Helper()
	for _, def := range game.Items {
		if def != nil && scriptItemMatches(def, def.Name, "feather:1000") {
			return def
		}
	}
	t.Fatal("no native feather to Samugir")
	return nil
}

func activityPlanByID(t *testing.T, id string) activities.Plan {
	t.Helper()
	for _, plan := range residentActivities {
		if plan.ID == id {
			return plan
		}
	}
	t.Fatalf("missing activity %s", id)
	return activities.Plan{}
}

// #660: in a village house the first step of 英雄岛入岛 is the street door.
// The feather to Samugir is needed on the street, so the start check follows
// the door and finds it missing. With no gold the planner cannot buy it, and
// the resident does not start; with the feather in the bag it does.
func TestResidentHeroIslandEntryChecksTheFeatherBeyondTheHouseDoor(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold = 85, 0
		e := w.placeAIActor(p, 2006, 20, 16)
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
		plan := activityPlanByID(t, "hero-island-entry")
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Blocked != "" || step.Target.Action != "walk" || step.Target.To != 2000 {
			t.Fatalf("premise: the first step should be the house door, ok=%v step=%+v", ok, step)
		}
		if w.startResidentActivityScript(e, &residentHeroIslandEntryScript, plan.ID) || p.resident.script != nil {
			t.Fatal("started without the feather the street leg needs")
		}
		if !historyHas(e, "脚本跳过", "羽毛") {
			t.Errorf("the skipped start should name the missing feather: %+v", p.history)
		}
		if !w.residentActivityRouteGap(e, plan.ID) {
			t.Error("the decision layer should see the route gap and not walk the quest")
		}
		e.inv[data.EquipSlots+1] = w.newItem(samugirTestFeather(t, game))
		if w.residentActivityRouteGap(e, plan.ID) {
			t.Fatal("with the feather carried the route has no gap")
		}
		if !w.startResidentActivityScript(e, &residentHeroIslandEntryScript, plan.ID) || p.resident.script == nil {
			t.Fatal("should start once the feather is carried")
		}
	})
}

// #660: a human's start is checked the same way. The panel names the gap and
// the shared planner lists it.
func TestPlayerHeroIslandEntryShowsTheFeatherGapBeyondTheDoor(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "entry-feather-660", 2006, 20, 16)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.Gold = 85, 0
		e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
		plan := activityPlanByID(t, "hero-island-entry")
		step, ok := w.playerActivityStep(e, plan)
		if !ok || step.Blocked != "" {
			t.Fatalf("premise: the house door is the first step, ok=%v step=%+v", ok, step)
		}
		missing, blocked := w.activityStartGaps(e, plan, step, e.char.Gold)
		if blocked != "" || len(missing) != 1 || missing[0].Kind != shortfallItem || missing[0].Item.Name != "feather:1000" {
			t.Fatalf("the street leg's feather should be the one gap: blocked=%q missing=%+v", blocked, missing)
		}
		g := w.playerEntryGaps(e, playerQuestPrefix+plan.ID)
		if len(g.missing) != 1 || g.missing[0].Item.Name != "feather:1000" {
			t.Errorf("the panel should list the same gap: %+v", g.missing)
		}
	})
}

// #660: a run that ends on the same line for the same reason again is held
// longer each time, and the history says so; a different line starts over.
func TestResidentScriptRepeatedSameLineFailureIsHeldLonger(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 93, 79)
		now := w.now()
		w.now = func() time.Time { return now }
		program := &activities.Script{ID: "t660-goto", Title: "测试脚本", Code: [][]string{{"goto", "nowhere"}}}
		run := func() {
			w.startResidentScript(e, program)
			for range 60 {
				if p.resident.script == nil {
					return
				}
				now = now.Add(10 * time.Second)
				w.stepResidentScript(e)
			}
			t.Fatal("the failing script did not end")
		}
		run()
		first := p.resident.scriptExperience[program.ID]
		if first.FailStreak != 1 || first.Until.Sub(now) > time.Hour {
			t.Fatalf("first used-up retry: streak=%d hold=%v", first.FailStreak, first.Until.Sub(now))
		}
		now = first.Until.Add(time.Minute) // the hold has passed; the resident tries again
		run()
		second := p.resident.scriptExperience[program.ID]
		if second.FailStreak != 2 || second.Until.Sub(now) < 2*time.Hour {
			t.Fatalf("second same-line failure should be held longer: streak=%d hold=%v", second.FailStreak, second.Until.Sub(now))
		}
		if !historyHas(e, "脚本搁置", "连续 2 次") {
			t.Errorf("the hold should be recorded: %+v", p.history)
		}
		if !now.Before(second.Until) || second.Useful {
			t.Error("a held program should stay off the resident's choices")
		}
		other := &activities.Script{ID: program.ID, Title: "测试脚本", Code: [][]string{{"label", "a"}, {"goto", "nowhere"}}}
		now = second.Until.Add(time.Minute)
		program = other
		run()
		if third := p.resident.scriptExperience[program.ID]; third.FailStreak != 1 {
			t.Errorf("a failure on another line starts a new streak, got %d", third.FailStreak)
		}
	})
}

// #660: like the original client, a window the character walks two tiles
// away from is closed without a reply, so an assist script no longer waits on
// it; one tile is not enough.
func TestWindowIsDroppedTwoTilesAway(t *testing.T) {
	w, db, g := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "window-walk-660", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		f := g.Floors[e.floor]
		dir := -1
		for d := range 8 {
			x1, y1 := e.x+MOVE[d][0], e.y+MOVE[d][1]
			x2, y2 := x1+MOVE[d][0], y1+MOVE[d][1]
			_, warp1 := g.WarpAt(f.ID, x1, y1)
			_, warp2 := g.WarpAt(f.ID, x2, y2)
			if g.Tiles.Walkable(f, x1, y1) && g.Tiles.Walkable(f, x2, y2) && !warp1 && !warp2 {
				dir = d
				break
			}
		}
		if dir < 0 {
			t.Skip("no straight walk from the hometown spot")
		}
		npc := &entity{id: 990660, name: "测试 NPC"}
		w.sendWindow(e, npc, "message", BtnOK, 1, "你好")
		e.stepTokens, e.lastStep = StepBurst, time.Time{}
		w.movePlayer(e, e.x, e.y, dir)
		if e.window == nil {
			t.Fatal("one tile away the window is still open")
		}
		w.movePlayer(e, e.x, e.y, dir)
		if e.window != nil {
			t.Fatal("two tiles away the window should be closed")
		}
		cl.take()
		w.sendWindow(e, npc, "yesno", BtnYesNo, 66060, "要吗？")
		w.npcWindowReply(e.id, npc.id, 66060, BtnYes, "")
		var last *proto.NpcWindow
		for _, m := range cl.take() {
			if win, ok := m.(*proto.NpcWindow); ok {
				last = win
			}
		}
		if last == nil || last.Kind != windowClosed || last.ID != npc.id || last.Seq != 66060 {
			t.Errorf("a reply made for the player should close the window on the player's screen: %+v", last)
		}
	})
}

func prepareWaterStoneCampaign(w *World, e *entity) {
	game := w.game
	e.char.Level, e.char.Gold = 115, 0
	for _, ev := range []int{4, 55, 63, 65, 66, 67} {
		e.setEventDone(ev)
	}
	e.setEventNow(64)
	e.setEventNow(56)
	// The Dio from the captain, part-trained, and the quest item.
	e.inv[data.EquipSlots] = w.newItem(game.Items[18554])
	dio := w.petFromEnemy(game.Battle.Enemies[1481])
	dio.Owner, dio.Level = e.char.ID, 12
	e.pets.Pets[e.pets.free()] = dio
}

type flightDisconnect int

const (
	noFurtherDisconnect flightDisconnect = iota
	beforeFlightConfirmation
	afterFlightConfirmation
	missingAfterFlightConfirmation
	afterLanding
)

func TestHeroCampaignWaterStoneRelog(t *testing.T) {
	t.Run("disconnect after landing", func(t *testing.T) { testWaterStoneRelog(t, true, afterLanding) })
	t.Run("missing", func(t *testing.T) { testWaterStoneRelog(t, false, noFurtherDisconnect) })
	t.Run("wrong village", func(t *testing.T) { testWaterStoneRelog(t, true, noFurtherDisconnect) })
	t.Run("disconnect before flight confirmation", func(t *testing.T) { testWaterStoneRelog(t, true, beforeFlightConfirmation) })
	t.Run("disconnect after confirmation before flight", func(t *testing.T) { testWaterStoneRelog(t, true, afterFlightConfirmation) })
	t.Run("feather lost after confirmation before logout", func(t *testing.T) { testWaterStoneRelog(t, true, missingAfterFlightConfirmation) })
}

func testWaterStoneRelog(t *testing.T, wrongVillage bool, disconnect flightDisconnect) {
	t.Helper()
	const fishingVillageFeather = 13062
	w, db, game := setup(t)
	c := newChar(t, db, "water-relog", 2000, 56, 48)
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	var step int
	w.Do(func() {
		e := w.players[id]
		prepareWaterStoneCampaign(w, e)
		w.Rules.EncounterRate = 0
		// The feather is available at admission but missing at the flight.
		e.inv[data.EquipSlots+1] = w.newItem(samugirTestFeather(t, game))
		entry := w.playerHeroCampaignEntry(e)
		e.char.Gold = entry.GoldBudget
		task, result := w.startAssistTask(e, proto.AssistTaskControl{Action: "start", ID: heroCampaignID, ConfirmPet: entry.ConfirmPet, ConfirmItems: entry.MaterialIDs, ConfirmGold: true, GoldLimit: entry.GoldBudget})
		if task == nil {
			t.Errorf("start: %+v", result)
			return
		}
		e.inv[data.EquipSlots+1] = nil
		if wrongVillage {
			e.inv[data.EquipSlots+1] = w.newItem(game.Items[fishingVillageFeather])
		}
		// Direct fixture edits bypass the usual inventory and pet updates.
		e.char.Items, e.char.Pets = e.inv.String(), e.pets.String()
		w.tickPlayerAssistTasks()
		if task.state != "paused" || task.plan.ID != heroWaterStonePlan || !strings.Contains(task.detail, "羽毛") {
			t.Errorf("missing feather: %s %s %s", task.state, task.plan.ID, task.detail)
			return
		}
		step = w.assistTaskCheckpoint(e, task).Step
		t.Logf("Water Stone paused at step %d", step)
	})
	if t.Failed() {
		return
	}
	checkWrongFeather := func(e *entity) {
		if wrongVillage && w.countItem(e, fishingVillageFeather) != 1 {
			t.Error("expected the fishing village feather to remain in the bag")
		}
	}
	var task *playerAssistTask
	var replacementSlot int
	resume := proto.AssistTaskControl{Action: "resume_checkpoint"}
	for login := 1; ; login++ {
		<-w.Leave(id, client)
		w.Flush(5 * time.Second)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		client = &fakeClient{}
		w.Enter(saved, client)
		for deadline := time.Now().Add(5 * time.Second); ; {
			w.Flush(time.Second)
			w.Do(func() {})
			if slices.ContainsFunc(client.take(), func(m proto.Message) bool {
				s, ok := m.(*proto.AssistTaskStatus)
				return ok && s.ID == heroCampaignID && s.State == "checkpoint" && s.Step == step
			}) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("missing campaign offer at step %d", step)
			}
		}
		if login == 2 && disconnect == afterLanding {
			w.AssistTaskControl(id, resume)
			w.Do(func() {
				e := w.players[id]
				active := e.assistTask
				if active == nil || active.resumed == nil || active.resumed.Step != step || active.resumed.Interruptions != login {
					t.Errorf("missing resumed Water Stone checkpoint at step %d after landing", step)
					return
				}
				checkWaterStoneWalk(t, w, e, active)
				checkWrongFeather(e)
			})
			break
		}
		// A missing feather must block even a previously authorized flight.
		if login == 1 || disconnect == missingAfterFlightConfirmation {
			w.Do(func() { checkWrongFeather(w.players[id]) })
			w.AssistTaskControl(id, resume)
			w.Do(func() {
				e := w.players[id]
				if e.assistTask != nil || e.assistOffer == nil || e.assistOffer.Program != heroCampaignID || e.assistOffer.Step != step ||
					e.floor != 2000 || w.residentQuestFeatherCount(e, "feather:1000") != 0 || !strings.Contains(w.playerHeroCampaignEntry(e).Reason, "羽毛") {
					t.Errorf("checkpoint step=%d offer=%v active=%t floor=%d feathers=%d reason=%s", step, e.assistOffer != nil, e.assistTask != nil, e.floor, w.residentQuestFeatherCount(e, "feather:1000"), w.playerHeroCampaignEntry(e).Reason)
					return
				}
				checkWrongFeather(e)
				replacementSlot = w.addItem(e.inv, w.newItem(samugirTestFeather(t, game)))
				if replacementSlot < 0 {
					t.Error("no slot for replacement feather")
				}
				e.char.Items = e.inv.String()
			})
			if t.Failed() {
				return
			}
			if !slices.ContainsFunc(client.take(), func(m proto.Message) bool {
				status, ok := m.(*proto.AssistTaskStatus)
				return ok && status.ID == heroCampaignID && status.State == "stopped" && strings.Contains(status.Detail, "羽毛")
			}) {
				t.Fatal("resume did not tell the player which feather is missing")
			}
		}
		w.AssistTaskControl(id, resume)
		w.Do(func() {
			e := w.players[id]
			task = e.assistTask
			w.tickPlayerAssistTasks()
			if task == nil || task.resumed == nil || task.resumed.Step != step || task.plan.ID != heroWaterStonePlan ||
				task.state != "paused" || task.confirmTravelTicket || task.ticket == "" || task.reason != assistReasonConfirmation || e.floor != 2000 || w.residentQuestFeatherCount(e, "feather:1000") != 1 {
				t.Errorf("expected flight confirmation after resume: active=%t offered=%t reason=%s", task != nil, e.assistOffer != nil, w.playerHeroCampaignEntry(e).Reason)
				return
			}
			if got := task.resumed.Interruptions; got != login {
				t.Errorf("after login %d: got %d interruptions at step %d", login, got, step)
			}
			checkWrongFeather(e)
			task.retryAt = w.now().Add(time.Hour)
		})
		if t.Failed() {
			return
		}
		if login == 2 || disconnect == noFurtherDisconnect {
			break
		}
		if disconnect == afterLanding {
			confirmWaterStoneFlight(t, w, id, task)
			w.Do(func() {
				step = w.assistTaskCheckpoint(w.players[id], task).Step
				task.retryAt = w.now().Add(time.Hour)
			})
			continue
		}
		// A confirmation on resume belongs to this run. The checkpoint
		// stores the original start command, which did not authorize travel.
		if disconnect == afterFlightConfirmation || disconnect == missingAfterFlightConfirmation {
			authorizeWaterStoneFlight(t, w, id, task)
		}
		if disconnect == missingAfterFlightConfirmation {
			w.Do(func() {
				e := w.players[id]
				// Simulate losing the replacement before the next execution tick.
				e.inv[replacementSlot] = nil
				e.char.Items = e.inv.String()
			})
		}
	}
	if disconnect != afterLanding {
		confirmWaterStoneFlight(t, w, id, task)
		w.Do(func() { checkWrongFeather(w.players[id]) })
	}
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics during relog", n)
	}
}

// #660 owner report: after a disconnect a player in the middle of the Hero
// Island campaign logs in at a village record point. The campaign stays on
// the panel with its progress, and its step leads back towards the island:
// out of the house, then the native feather to Samugir.
func TestHeroCampaignRecoversFromAVillageRecordPoint(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "campaign-relog-660", 2006, 20, 17)
	var start proto.AssistTaskControl
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		prepareWaterStoneCampaign(w, e)
		entry := w.playerHeroCampaignEntry(e)
		if entry.Progress == "" {
			t.Errorf("a campaign in progress should say so: %+v", entry)
		}
		plan, ok := w.nextHeroCampaignPlan(e)
		if !ok || plan.ID != heroWaterStonePlan {
			t.Errorf("the campaign should still be on the Water Stone, got %q", plan.ID)
		}
		step := w.playerHeroCampaignStep(e, plan)
		if step.Blocked != "" || step.Target.Action != "walk" || step.Target.To != 2000 {
			t.Errorf("from the house the step should be the door: %+v", step)
		}
		w.placeOnFloor(e, 2000, 56, 48, 0)
		plan, _ = w.nextHeroCampaignPlan(e)
		step = w.playerHeroCampaignStep(e, plan)
		if step.Lack == nil || step.Lack.Name != "feather:1000" {
			t.Errorf("in the village the step should ask for the feather to Samugir: %+v", step)
		}
		entry = w.playerHeroCampaignEntry(e)
		if entry.Reason == "" || entry.Progress == "" {
			t.Errorf("a blocked campaign with progress keeps its reason and progress: %+v", entry)
		}
		// The panel shows what is needed to continue: the feather (#660 12-12).
		w.describeEntryGaps(e, &entry)
		if !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return strings.Contains(g.Name, "羽毛") }) {
			t.Errorf("the campaign entry should list the missing feather as a gap: %+v", entry.Gaps)
		}

		e.inv[data.EquipSlots+1] = w.newItem(samugirTestFeather(t, game))
		plan, ok = w.nextHeroCampaignPlan(e)
		if !ok || plan.ID != heroWaterStonePlan {
			t.Errorf("restocking changed the campaign plan to %q", plan.ID)
		}
		step = w.playerHeroCampaignStep(e, plan)
		if step.Lack != nil || step.Blocked != "" || step.Target.Action != "feather" || step.Target.To != 1000 {
			t.Errorf("expected flight to Samugir after restocking: %+v", step)
		}
		if w.residentQuestFeatherCount(e, "feather:1000") != 1 {
			t.Error("preview should leave the feather in the bag")
		}
		entry = w.playerHeroCampaignEntry(e)
		e.char.Gold = entry.GoldBudget
		start = proto.AssistTaskControl{Action: "start", ID: heroCampaignID, ConfirmPet: entry.ConfirmPet,
			ConfirmItems: entry.MaterialIDs, ConfirmGold: true, GoldLimit: entry.GoldBudget}
	})
	if t.Failed() {
		return
	}
	id := int(c.ID)
	w.AssistTaskControl(id, start)
	var task *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		task = e.assistTask
		w.tickPlayerAssistTasks()
		if task == nil || task.state != "paused" || task.reason != assistReasonConfirmation || task.ticket == "" ||
			e.floor != 2000 || w.residentQuestFeatherCount(e, "feather:1000") != 1 {
			t.Errorf("expected confirmation before flight on floor 2000, got floor %d", e.floor)
			return
		}
		// Keep the background actor tick from flying between resume and the
		// two consecutive scheduler ticks below.
		task.retryAt = w.now().Add(time.Hour)
	})
	if t.Failed() {
		return
	}
	// Declining the ticket sends resume without authorization. Let the
	// scheduler revisit the flight before the player accepts it.
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ID: heroCampaignID})
	w.Do(func() {
		e := w.players[id]
		task.retryAt = time.Time{}
		w.tickPlayerAssistTasks()
		if e.assistTask != task || task.state != "paused" || task.reason != assistReasonConfirmation ||
			task.ticket == "" || task.confirmTravelTicket || e.floor != 2000 ||
			w.residentQuestFeatherCount(e, "feather:1000") != 1 {
			t.Errorf("declining the flight should preserve the pending ticket and feather: state=%s floor=%d", task.state, e.floor)
		}
		if next, ok := w.nextHeroCampaignPlan(e); !ok || next.ID != heroWaterStonePlan {
			t.Errorf("declining the flight changed the campaign plan to %q", next.ID)
		}
		task.retryAt = w.now().Add(time.Hour)
	})
	if t.Failed() {
		return
	}
	confirmWaterStoneFlight(t, w, id, task)
}

func authorizeWaterStoneFlight(t *testing.T, w *World, id int, task *playerAssistTask) {
	t.Helper()
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ID: heroCampaignID, ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != task || task.state != "running" || !task.confirmTravelTicket ||
			e.floor != 2000 || w.residentQuestFeatherCount(e, "feather:1000") != 1 {
			t.Error("resume should authorize the same campaign before spending the feather")
		}
	})
	if t.Failed() {
		t.FailNow()
	}
}

func confirmWaterStoneFlight(t *testing.T, w *World, id int, task *playerAssistTask) {
	t.Helper()
	authorizeWaterStoneFlight(t, w, id, task)
	w.Do(func() {
		e := w.players[id]
		task.retryAt = time.Time{}
		w.tickPlayerAssistTasks()
		if task.hasRoute || e.floor != 1000 || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
			t.Errorf("confirmed flight should reach Samugir and consume the feather: floor=%d state=%s", e.floor, task.state)
		}
		if next, ok := w.nextHeroCampaignPlan(e); !ok || next.ID != heroWaterStonePlan || e.assistTask != task || task.state != "running" {
			t.Errorf("flight interrupted the Water Stone campaign: plan=%q state=%s", next.ID, task.state)
		}
		checkWaterStoneWalk(t, w, e, task)
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics during Water Stone campaign", n)
	}

}

func checkWaterStoneWalk(t *testing.T, w *World, e *entity, task *playerAssistTask) {
	t.Helper()
	w.tickPlayerAssistTasks()
	if e.floor != 1000 || e.assistTask != task || !task.heroCampaign || task.plan.ID != heroWaterStonePlan || task.state != "running" ||
		!task.hasRoute || task.route.Action != "walk" || task.route.Floor != 1000 || task.route.To != 1005 ||
		w.residentQuestFeatherCount(e, "feather:1000") != 0 {
		t.Errorf("expected the same campaign to walk to the beautician after landing: state=%s route=%+v", task.state, task.route)
	}
}

// Codex review of #678: an assist script finishing with a shop closes the
// shop on the player's screen, matched by the shop's own id and seq.
func TestAssistClosesTheShopWindowOnThePlayersScreen(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "window-shop-660", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		npc := &entity{id: 990661, name: "测试商店"}
		w.sendShop(e, npc, &proto.ShopWindow{Seq: seqShopStart, Mode: "menu", Title: npc.name})
		if e.window == nil || e.window.kind != "shop" || e.window.seq != seqShopStart || e.window.wireSeq == 0 {
			t.Fatalf("the shop should be the open window: %+v", e.window)
		}
		shown, _ := find[*proto.ShopWindow](cl.take())
		if shown == nil || shown.Seq != e.window.wireSeq || !shown.CancelOnClose {
			t.Error("shop wire identity mismatch")
			return
		}
		w.dismissWindow(e)
		var closed *proto.NpcWindow
		for _, m := range cl.take() {
			if win, ok := m.(*proto.NpcWindow); ok {
				closed = win
			}
		}
		if e.window != nil || closed == nil || closed.Kind != windowClosed || closed.ID != npc.id || closed.Seq != shown.Seq {
			t.Errorf("dismissing the shop should close it on screen with its id and seq: %+v", closed)
		}
		// Nothing is open now: a second dismiss sends no stray close that
		// could close a window opened later.
		w.dismissWindow(e)
		for _, m := range cl.take() {
			if _, ok := m.(*proto.NpcWindow); ok {
				t.Errorf("no window is open, so no close should be sent: %+v", m)
			}
		}
	})
}

// #122: keep the same resident and native quest state across the supply gap.
func TestResidentEarnsShellAndEntersHeroIslandAfterResupply(t *testing.T) {
	t.Run("save for water stone then choose rescue", func(t *testing.T) { checkResidentIslandArrival(t, false, 0, 1000) })
	// This healthy resident keeps 80 gold in reserve.
	t.Run("one short after reserve", func(t *testing.T) { checkResidentIslandArrival(t, false, 1079, 1080) })
	t.Run("exact fare after reserve", func(t *testing.T) { checkResidentIslandArrival(t, false, 1080, 0) })
	t.Run("water stone routes to rescue", func(t *testing.T) { checkResidentIslandArrival(t, false, 3692, 0) })
	t.Run("explicit rescue", func(t *testing.T) { checkResidentIslandArrival(t, true, 0, 0) })
}

// Hold the route and character fixed while varying initial cash. The 3692 gold
// case uses the balance from the freight fixture, not a second cash grant.
func checkResidentIslandArrival(t *testing.T, explicitRescue bool, gold, wantTarget int) {
	t.Helper()
	rescue := activityPlanByID(t, heroIslandRescuePlan)
	water := activityPlanByID(t, "hero-water-stone")
	w, _, game := setup(t)
	feather := samugirTestFeather(t, game)
	plan := activityPlanByID(t, "hero-island-entry")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 2000, 54, 92)
		e.char.Level, e.char.Hometown, e.char.HP, e.char.Gold = 80, 1, -1, gold
		e.inv = &inventory{}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		advance := func(stop func() bool) {
			for range 500 {
				if p.resident.script == nil || (stop != nil && stop()) {
					return
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepResidentScript(e)
			}
		}
		if !w.startResidentActivityScript(e, &residentHeroShellScript, "hero-shell") {
			t.Error("shell quest did not start")
			return
		}
		advance(nil)
		if p.resident.script != nil || !e.eventNow(2) || w.exBagEntries(e, 2414) != 1 {
			t.Errorf("shell failed at %d (%d,%d) history=%v", e.floor, e.x, e.y, p.history)
			return
		}
		// Wait for the NPC cooldown so it cannot mask the missing feather.
		now = now.Add(3 * time.Second)
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Target.Action != "feather" || step.Target.To != 1000 || !strings.Contains(step.Blocked, "羽毛") {
			t.Errorf("expected a missing Samugir feather, got %+v", step)
			return
		}
		if w.startResidentActivityScript(e, &residentHeroIslandEntryScript, plan.ID) || p.resident.script != nil {
			t.Error("entry started without the feather")
			return
		}
		w.addItem(e.inv, w.newItem(feather))
		if !w.hasItem(e, feather.ID) {
			t.Error("failed to supply feather")
			return
		}
		if !w.startResidentActivityScript(e, &residentHeroIslandEntryScript, plan.ID) {
			t.Error("entry did not start after resupply")
			return
		}
		advance(nil)
		if p.resident.script != nil || e.floor != 500 || w.exBagEntries(e, 2414) != 1 || w.hasItem(e, feather.ID) {
			t.Errorf("entry failed at %d (%d,%d) history=%v", e.floor, e.x, e.y, p.history)
			return
		}
		if e.eventNow(63) || e.eventDone(63) {
			t.Error("entry alone advanced the rescue")
			return
		}
		now = now.Add(3 * time.Second)
		if !explicitRescue {
			w.aiActors.activityScripts = map[string]*activities.Script{water.ID: &residentHeroWaterStoneScript, rescue.ID: &residentHeroIslandRescueScript}
			w.aiActors.scripts = map[string]*activities.Script{residentHeroWaterStoneScript.ID: &residentHeroWaterStoneScript, residentHeroIslandRescueScript.ID: &residentHeroIslandRescueScript}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Goal != "quest" || bid.Quest != water.ID || e.eventNow(63) || e.eventDone(63) || w.exBagEntries(e, 2414) != 1 {
				t.Errorf("first choice %s/%s: active=%t done=%t shells=%d", bid.Goal, bid.Quest, e.eventNow(63), e.eventDone(63), w.exBagEntries(e, 2414))
				return
			}
			if (gold == 1079 || gold == 1080) && w.residentDiscretionaryGold(e) != gold-80 {
				t.Errorf("unexpected spendable balance %d for %d gold", w.residentDiscretionaryGold(e), gold)
				return
			}
			if wantTarget == 0 {
				// The water stone plan has rescue as a subplan before event 63.
				if !w.runResidentScoredAction(e, bid) || p.resident.script == nil || p.resident.script.entryID != residentHeroWaterStoneScript.ID {
					t.Error("funded water stone did not start")
					return
				}
			} else {
				// Ranking keeps one quest. Saving for the water stone can
				// outrank a rescue that is already possible on this floor.
				state := w.residentDecisionState(e)
				opportunity := func(plan activities.Plan, needsGold bool) float64 {
					step, ok := w.residentActivityStep(e, plan)
					if !ok || step.Blocked != "" {
						t.Errorf("%s unavailable: %+v", plan.ID, step)
						return 0
					}
					_, gap := w.residentActivityStartCheck(e, plan, step)
					if needsGold && (gap == nil || gap.Kind != shortfallGold || gap.Need != wantTarget || !w.canBidToEarn(e)) || !needsGold && gap != nil {
						t.Errorf("%s unexpected start check: %+v", plan.ID, gap)
					}
					return w.residentQuestOpportunity(e, plan, step, state).value
				}
				if a, b := opportunity(rescue, false), opportunity(water, true); a <= 0 || a >= b {
					t.Errorf("quest values: rescue %f, water stone %f", a, b)
				}
				if w.runResidentScoredAction(e, bid) || p.resident.script != nil || e.char.Gold != gold || e.eventNow(63) || e.eventDone(63) {
					t.Error("unfunded water stone started or changed rescue state")
					return
				}
				goal := p.resident.earnGoal
				if goal == nil || goal.For != water.Title || goal.Target != wantTarget || w.canBidToEarn(e) {
					t.Error("missing water stone savings goal")
					return
				}
				// Let the normal decision interval expire, without supplying money or a new bid.
				now = now.Add(31 * time.Second)
				w.chooseResidentIntent(e)
				next := residentSelectedBid(p.resident.intent)
				if next.Goal != "quest" || next.Quest != rescue.ID || !w.runResidentScoredAction(e, next) || p.resident.script == nil {
					t.Errorf("next choice %s/%s did not start rescue", next.Goal, next.Quest)
					return
				}
			}
		} else if !w.startResidentActivityScript(e, &residentHeroIslandRescueScript, heroIslandRescuePlan) {
			t.Errorf("rescue did not start at %d (%d,%d)", e.floor, e.x, e.y)
			return
		}
		advance(func() bool { return e.eventNow(63) || e.eventDone(63) })
		if e.char.Gold != gold || e.eventNow(64) || e.eventDone(64) {
			t.Errorf("unexpected charge or premature four-stone event: gold=%d", e.char.Gold)
		}
		if e.floor != 5500 || !e.eventNow(63) || e.eventDone(63) || w.exBagEntries(e, 2414) != 1 {
			t.Errorf("rescue at %d (%d,%d): active=%t done=%t shells=%d history=%v", e.floor, e.x, e.y, e.eventNow(63), e.eventDone(63), w.exBagEntries(e, 2414), p.history)
		}
	})
	// World.Do recovers panics, which would skip the assertions inside it.
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics during shell quest, entry and rescue", n)
	}
}
