package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentLearnsCompleteNativeShinku(t *testing.T) {
	for _, phoenix := range []activities.Point{{46, 45}, {18, 13}, {32, 28}, {55, 49}} {
		t.Run(fmt.Sprintf("%d-%d", phoenix[0], phoenix[1]), func(t *testing.T) {
			checkResidentLearnsCompleteNativeShinku(t, phoenix, false)
		})
	}
	t.Run("phoenix moves while player is in the corridor", func(t *testing.T) {
		checkResidentLearnsCompleteNativeShinku(t, activities.Point{46, 45}, true)
	})
}

func checkResidentLearnsCompleteNativeShinku(t *testing.T, phoenix activities.Point, relocate bool) {
	w, db, game := setup(t)
	start := assistRoutePoint{5106, 20, 16}
	plan, ok := playerAssistPlan(playerQuestPrefix + "shinku-cave")
	if !ok {
		t.Fatal("native Shinku quest is unavailable")
	}
	prepare := func(e *entity) {
		e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 100, 800, 500, 1500, 400
		e.char.HP, e.char.MP = -1, 100
		e.setEventDone(4)
		e.inv[data.EquipSlots] = w.newItem(game.Items[13071])
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[13092])
	}
	var learned learnedAssistRoute
	var npc *entity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		npc = w.residentActivityNPC(activities.Route{Floor: 20309, Action: "exchange", Mobile: true, NPC: "giiru/event/sink/sink01"})
		if npc == nil {
			t.Error("missing native Phoenix NPC")
			return
		}
		w.exMoveNpc(npc, 20309, phoenix[0], phoenix[1])
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, start.Floor, start.X, start.Y)
		defer w.removeAIActor(profile)
		prepare(e)
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 5000 {
			if e.eventDone(plan.Event) {
				break
			}
			now = now.Add(3 * time.Second)
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
				continue
			}
			e.stepTokens = 2
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, plan.ID)
		}
		if !e.eventDone(plan.Event) || w.exBagEntries(e, 2707) != 1 || w.hasItem(e, 13071) || w.hasItem(e, 13092) {
			t.Errorf("native Shinku run stopped at %d (%d,%d): %s", e.floor, e.x, e.y, profile.goal)
		}
		for _, route := range w.learnedJourneys {
			if len(route.Workflow) != 0 && route.Workflow[0].Action.Plan == plan.ID && route.Workflow[0].Action.Phase == "accept" {
				learned = route
				t.Logf("published %d actions and %d steps", len(route.Workflow), route.walkSteps())
				return
			}
		}
		t.Error("missing complete learned Shinku route")
		for _, route := range w.learnedJourneys {
			t.Logf("%s (%d actions, %d moves)", route.Title, len(route.Workflow), route.walkSteps())
		}
	})
	if t.Failed() {
		return
	}
	feathers, corridor := 0, false
	w.Do(func() {
		for _, leg := range learned.Workflow {
			// With native corner collision the corridor may require an actual
			// same-floor gate. Count only its verified approach and landing.
			if leg.GateArrival != nil && leg.Action.Floor == 20301 && w.validLearnedGateLeg(plan, leg) {
				corridor = true
			}
			for _, travel := range leg.Travel {
				if travel.Feather != 0 {
					feathers++
				}
				corridor = corridor || travel.GateApproach && travel.Entrance.Floor == 20301
			}
		}
	})
	if feathers != 2 || !corridor {
		t.Fatalf("expected two consumed feathers and the witnessed corridor approach, got %d and %t", feathers, corridor)
	}
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("the Shinku route was not saved")
	}
	c := newChar(t, db, "learned-shinku", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.learnedJourneys = nil
		w.LoadAssistJourneys(1)
		prepare(w.players[id])
		// Replay the recorded Phoenix branch, after the native exchange had
		// moved the Phoenix elsewhere.
		w.exMoveNpc(npc, 20309, phoenix[0], phoenix[1])
		reloaded, ok := w.learnedJourneys[learned.ID]
		if !ok {
			t.Error("the Shinku route was dropped on reload")
			return
		}
		entry := w.playerLearnedWorkflowEntry(w.players[id], reloaded)
		if !strings.Contains(entry.Ticket, "、") || entry.Reason != "" {
			t.Errorf("catalogue did not disclose both transports: %+v", entry)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 20 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			e.stepTokens = 2
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.assistTask == nil || e.assistTask.state != "paused" || !strings.Contains(e.assistTask.detail, "请确认使用任务羽毛") ||
			e.floor != start.Floor || !e.eventNow(plan.Event) || !w.hasItem(e, 13071) || !w.hasItem(e, 13092) {
			t.Errorf("expected a pause before consuming either feather, at %d (%d,%d) with task %+v", e.floor, e.x, e.y, e.assistTask)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		guards := make(map[int]bool)
		moved := false
		for range learned.walkSteps() + 450 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			if relocate && !moved && e.floor == 20306 {
				w.exMoveNpc(npc, 20309, 55, 49)
				moved = true
			}
			if fight := e.fight; fight != nil {
				if fight.room.npc != nil {
					guards[fight.room.npc.floor] = true
				}
				for _, foe := range fight.b.F[battle.SideOffset:] {
					if foe.Alive() {
						fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
						break
					}
				}
				w.tryResolve(fight.room)
				continue
			}
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != nil || !guards[30007] || !guards[30016] || (relocate && (!moved || !guards[20309])) ||
			!e.eventDone(plan.Event) || w.exBagEntries(e, 2707) != 1 ||
			w.hasItem(e, 13071) || w.hasItem(e, 13092) || w.hasItem(e, 2706) {
			detail := ""
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("learned Shinku replay stopped at %d (%d,%d), guards=%v, task=%q", e.floor, e.x, e.y, guards, detail)
		}
	})
}
