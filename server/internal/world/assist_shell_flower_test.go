package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestShellFlower(t *testing.T) {
	for _, role := range []string{"player", "resident"} {
		t.Run(role, func(t *testing.T) {
			w, db := setupQuestChains(t)
			c := newChar(t, db, "flower", 2000, 54, 92)
			c.Level, c.Hometown, c.SavePoints = 30, 1, 0
			id := int(c.ID)
			ai := role == "resident"
			cl := &fakeClient{}
			key := playerQuestPrefix + shellFlowerPlan
			if !ai {
				w.Enter(c, cl)
				w.AssistCatalog(id)
				catalog, ok := findLast[*proto.AssistCatalog](cl.take())
				if !ok || !slices.ContainsFunc(catalog.Scripts, func(s proto.AssistScript) bool {
					return s.ID == key && s.Native && slices.Equal(s.MaterialIDs, []int{2414}) && s.Folder == "版本任务 › 1.82"
				}) {
					t.Fatal("catalog")
				}
			}
			var e *entity
			var task *playerAssistTask
			var prompt string
			now := w.now()
			w.Do(func() {
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				e = w.players[id]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2000, 54, 92)
					w.aiActors.nextTick = now.Add(time.Hour)
				}
				e.char.Level, e.char.Hometown, e.char.SavePoints = 30, 1, 0
				e.char.HP, e.char.MP = w.maxHPMP(e)
				w.addItem(e.inv, w.newItem(w.game.Items[13061]))
				w.itemsChanged(e)
				if ai {
					pet := w.petAt(e, e.pets.Battle)
					pet.Level, pet.VariableAI = 30, 10000
					e.setEventDone(4)
					pet.HP = w.petMaxHP(pet)
					ranking := w.rankResidentActions(e, w.residentDecisionState(e))
					bid := ranking[0]
					if bid.Quest != shellFlowerPlan || !w.runResidentScoredAction(e, bid) {
						t.Errorf("unexpected choice %s %s %s", bid.Goal, bid.Quest, bid.Reason)
						return
					}
				} else {
					cmd := proto.AssistTaskControl{ID: key}
					if run, _ := w.startAssistTask(e, cmd); run != nil {
						t.Error("no consent")
						return
					}
					cmd.ConfirmItems = []int{2414}
					task, _ = w.startAssistTask(e, cmd)
					if task == nil {
						t.Error("failed to start")
						return
					}
				}
			})
			if t.Failed() {
				return
			}
			advance := func() {
				for i := 0; i < 500; i++ {
					now = now.Add(time.Second)
					e.stepTokens = 2
					if ai {
						if e.aiActor.resident.script == nil {
							break
						}
						w.stepResidentScript(e)
					} else {
						if task.state != "running" {
							prompt = task.ticketPrompt
							break
						}
						w.advanceAssistTask(e, task)
					}
				}
			}
			w.Do(advance)
			if !ai {
				if prompt == "" {
					t.Fatal("no ticket prompt", task.result().Detail)
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: "old"})
				w.Do(func() {
					if task.state != "paused" || !w.hasItem(e, 13061) || !e.eventNow(2) || !w.hasItem(e, 2414) {
						t.Error("stale ticket consent")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: prompt})
				w.Do(advance)
			}
			w.Do(func() {
				if !e.eventDone(2) || w.hasItem(e, 2414) || w.hasItem(e, 13061) || w.countItem(e, 2415) != 1 {
					t.Error("exchange failed", e.floor, e.x, e.y, e.eventNow(2), e.eventDone(2), w.countItem(e, 2414), w.countItem(e, 2415))
					if !ai {
						t.Log(task.result().Detail)
					} else {
						t.Log(e.aiActor.goal)
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}

func TestShellFlowerHandoffs(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "handoff", 1000, 56, 124)
	c.Level, c.Hometown = 1, 1
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	p := activityPlanByID(t, shellFlowerPlan)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Hometown, e.char.SavePoints = 1, 1, 0
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.placeOnFloor(e, 2000, 54, 92, 0)
		check := func(block bool) {
			t.Helper()
			s, ok := w.playerActivityStep(e, p)
			if !ok || (s.Blocked != "") != block {
				t.Error("offer", e.char.Hometown, block, ok, s.Blocked, s.Task)
			}
		}
		for i := 0; i < 4; i++ {
			e.char.Hometown = i
			check(i == 0 || i == 3)
		}
		e.char.SavePoints = 2
		check(false)
		e.char.Hometown, e.char.SavePoints = 1, 0
		w.placeOnFloor(e, 1000, 56, 124, 0)
		add := func(item int) int { return w.addItem(e.inv, w.newItem(w.game.Items[item])) }
		e.setEventNow(2)
		check(true)
		e.clearEvent(2)
		add(2414)
		check(true)
		e.setEventNow(2)
		check(false)
		for _, item := range []int{2414, 2415, 2552, 2564} {
			slot := add(item)
			check(true)
			e.inv[slot] = nil
		}
		target := w.residentActivityNPC(p.Stage[0].Target)
		if target == nil {
			t.Error("missing recipient")
			return
		}
		old := target.npc
		clone := *old
		clone.Arg += "|DelItem:13061"
		target.npc = &clone
		check(true)
		target.npc = old
		check(false)
		if line, next := jotProgress(e); line != 0 || next != 0 {
			t.Error("premature branch")
		}
		// Native DelItem frees the shell slot before the flower is added.
		for w.addItem(e.inv, w.newItem(w.game.Items[13062])) >= 0 {
		}
		if w.freeBagSlots(e) != 0 {
			t.Error("expected a full bag")
		}
		check(false)
		w.itemsChanged(e)
	})
	reload := func() {
		t.Helper()
		if t.Failed() || w.Panics() != 0 {
			t.Fatal("precheck")
		}
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	reload()
	w.Do(func() {
		e := w.players[id]
		if !e.eventNow(2) || w.countItem(e, 2414) != 1 {
			t.Error("missing shell after login")
			return
		}
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + shellFlowerPlan, ConfirmItems: []int{2414}})
		if task == nil {
			t.Error(res)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 120 && task.state == "running"; i++ {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.advanceAssistTask(e, task)
		}
		if task.state != "done" {
			t.Error(task.result().Detail)
		}
	})
	reload()
	w.Do(func() {
		e := w.players[id]
		if line, next := jotProgress(e); line != 1 || next != 0 || !e.eventDone(2) || w.hasItem(e, 2414) || w.countItem(e, 2415) != 1 {
			t.Error("after login", e.floor, e.x, e.y, line, next)
		}
		if _, ok := w.nativeActivityStep(e, p); ok {
			t.Error("repeat offer")
		}
	})
}

func TestShellFlowerResidentReload(t *testing.T) {
	w, db := setupQuestChains(t)
	plan := activityPlanByID(t, shellFlowerPlan)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 56, 124)
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e.char.Level, e.char.Hometown = 80, 1
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventNow(2)
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		check := func(allowed bool) {
			t.Helper()
			step, ok := w.residentActivityStep(e, plan)
			if (ok && step.Blocked == "") != allowed {
				t.Error("resident offer", ok, step.Blocked, allowed)
			}
		}
		check(false)
		e.setEventDone(63)
		check(true)
		for _, event := range []int{6, 7, 23, 24, 25, 26, 140} {
			e.setEventNow(event)
			check(false)
			e.clearEvent(event)
		}
		for _, item := range []int{19715, 2503, 2504, 2552} {
			slot := w.addItem(e.inv, w.newItem(w.game.Items[item]))
			if slot < 0 {
				t.Error("bag")
				return
			}
			check(false)
			e.inv[slot] = nil
		}
		check(true)
		w.saveAIActor(e)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("setup")
	}
	load := func(prev *World) (*World, *entity) {
		t.Helper()
		if !prev.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		next := New(w.game, db, w.log, 1)
		t.Cleanup(func() { next.Flush(8 * time.Second); close(next.saves) })
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		next.EnableAIResidentExpeditions()
		p := next.aiActors.profiles[aiCompanionProfiles]
		e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if _, err := next.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Fatal(err)
		}
		return next, e
	}
	world, e := load(w)
	if !world.startResidentActivityScript(e, &residentShellFlowerScript, shellFlowerPlan) {
		t.Fatal("no resume", e.floor, e.x, e.y, e.eventNow(2), world.countItem(e, 2414))
	}
	now := world.now()
	world.now = func() time.Time { return now }
	for i := 0; i < 200 && e.aiActor.resident.script != nil; i++ {
		now = now.Add(time.Second)
		e.stepTokens = 2
		world.stepResidentScript(e)
	}
	next, e := load(world)
	if !e.eventDone(2) || next.countItem(e, 2415) != 1 || next.hasItem(e, 2414) || next.startResidentActivityScript(e, &residentShellFlowerScript, shellFlowerPlan) {
		t.Error("unexpected repeat or lost reward")
	}
}
