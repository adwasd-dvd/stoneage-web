package world

import (
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestGenouApproachGuardsUseOriginalCoordinates(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		route := activities.Route{Floor: 100, At: activities.Point{344, 356}, Action: "battle", NPC: "100/sb_dpd.arg"}
		npc := w.residentActivityGuard(route, false)
		if npc == nil || npc.x != 344 || npc.y != 356 {
			t.Error("native route did not select the guard at the authored coordinates")
		}
		contact := assistRoutePoint{100, 343, 354}
		npc = w.residentActivityGuardAtContact(route, false, &contact)
		if npc == nil || npc.x != 344 || npc.y != 355 {
			t.Error("recorded contact did not select the approved adjacent guard")
		}
	})
}

func TestResidentWitnessesNativeGenouKeywordGate(t *testing.T) {
	plan, ok := playerAssistPlan(playerQuestPrefix + "genou-cave")
	if !ok {
		t.Fatal("missing Genou quest")
	}
	w, db, _ := setup(t)
	entrance := learnedWorkflowEntrance{Floor: 100, To: 11101, At: activities.Point{443, 127},
		Action: "gate", Keyword: "在卡坦有梦德"}
	landing := assistRoutePoint{11101, 33, 29}
	var witnessed learnedWorkflowTravel
	var contact assistRoutePoint
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		npc, goal := w.workflowGate(entrance)
		if npc == nil || goal != landing {
			t.Error("configured keyword or landing differs from the original gate")
			return
		}
		altered := entrance
		altered.Keyword = ""
		if other, _ := w.workflowGate(altered); other != nil {
			t.Error("keyword gate accepted a route with the phrase omitted")
		}
		for _, off := range MOVE {
			x, y := npc.x+off[0], npc.y+off[1]
			if w.aiWalkable(npc.floor, x, y) {
				contact = assistRoutePoint{npc.floor, x, y}
				break
			}
		}
		if contact.Floor == 0 {
			t.Error("no valid contact tile by the original gate")
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, contact.Floor, contact.X, contact.Y)
		defer w.removeAIActor(profile)
		e.char.Level = 75
		e.setEventDone(4)
		e.setEventDone(41)
		e.setEventNow(42)
		step, ok := w.residentActivityStep(e, plan)
		if !ok || workflowEntrance(step.Target) != entrance || !entrance.reviewed(plan, step.Phase) {
			t.Errorf("the native quest did not select the approved keyword gate: %+v", step)
			return
		}
		// An earlier quest action has already been witnessed. Check that the
		// actual native conversation extends its travel record.
		witness := &profile.resident.assistWorkflow
		witness.legs = []learnedActivityLeg{{Action: learnedAssistActivity{Plan: plan.ID}}}
		witness.nextTask, witness.nextPhase = step.Task, step.Phase
		if !w.executeResidentActivity(e, plan, step) || len(witness.approach) != 1 {
			t.Error("resident did not record the original conversation and landing")
			return
		}
		witnessed = witness.approach[0]
		if witnessed.Landing != landing || witnessed.Contact != contact || witnessed.Entrance != entrance {
			t.Errorf("recorded gate differs from original passage: %+v", witnessed)
		}
	})
	if t.Failed() {
		return
	}
	c := newChar(t, db, "learned-genou-phrase", contact.Floor, contact.X, contact.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 75
		e.setEventDone(4)
		e.setEventDone(41)
		e.setEventNow(42)
		step, ok := w.playerActivityStep(e, plan)
		travel, _, reason := w.playerLearnedTravel(e, step, []learnedWorkflowTravel{witnessed}, false)
		if !ok || travel == nil || reason != "" {
			t.Errorf("the player could not use the witnessed gate: %s", reason)
			return
		}
		npc, _ := w.workflowGate(travel.Entrance)
		w.answerPlayerAssistNPC(e, &playerAssistTask{plan: plan}, step, npc)
		if (assistRoutePoint{e.floor, e.x, e.y}) != landing {
			t.Errorf("player failed to reach the native landing: %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
}

func TestResidentWitnessesNativeGenouRecordPoint(t *testing.T) {
	plan, _ := playerAssistPlan(playerQuestPrefix + "genou-cave")
	w, db, game := setup(t)
	start := assistRoutePoint{11215, 10, 12}
	home := data.Hometowns[1]
	landing := assistRoutePoint{home.Floor, home.X, home.Y}
	prepare := func(e *entity, hometown int) {
		e.char.Level, e.char.Hometown, e.char.Elder = 75, hometown, -1
		e.setEventDone(4)
		e.setEventNow(41)
	}
	var witnessed learnedWorkflowTravel
	var previous learnedAssistActivity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, start.Floor, start.X, start.Y)
		defer w.removeAIActor(profile)
		profile.resident.circuit = &fishingCircuit
		prepare(e, 1)
		step, ok := w.residentActivityStep(e, plan)
		if !ok || step.Target.Action != "record" {
			t.Errorf("native quest did not choose recall: %+v", step)
			return
		}
		for _, stage := range plan.Stage {
			if stage.Target.Floor == start.Floor && stage.Phase == "accept" && stage.Target.Action == "exchange" {
				previous, _ = learnedActivityForStep(plan, activities.Step{Target: stage.Target, Task: stage.Title, Phase: stage.Phase})
				break
			}
		}
		witness := &profile.resident.assistWorkflow
		witness.legs = []learnedActivityLeg{{Action: previous}}
		witness.nextTask, witness.nextPhase = step.Task, step.Phase
		if !w.executeResidentActivity(e, plan, step) || len(witness.approach) != 1 {
			t.Error("resident did not record the native return to its actual checkpoint")
			return
		}
		witnessed = witness.approach[0]
		if witnessed.Contact != start || witnessed.Landing != landing {
			t.Errorf("unexpected original checkpoint record: %+v", witnessed)
		}
	})
	if t.Failed() {
		return
	}
	for _, tc := range []struct {
		name, reason string
		home         int
		freight      bool
	}{
		{"same-record-point", "", 1, false},
		{"different-record-point", "当前角色的记录点与这条居民路线不同", 0, false},
		{"record-point-with-freight", "无法按原生规则返回记录点", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newChar(t, db, tc.name, start.Floor, start.X, start.Y)
			client := &fakeClient{}
			w.Enter(c, client)
			w.Do(func() {
				e := w.players[int(c.ID)]
				prepare(e, tc.home)
				if tc.freight {
					id := 0
					for itemID, def := range game.Items {
						if def.Type == data.ItemWares && (id == 0 || itemID < id) {
							id = itemID
						}
					}
					if id == 0 {
						t.Error("missing native freight item")
						return
					}
					w.addItem(e.inv, w.newItem(game.Items[id]))
				}
				task := &playerAssistTask{state: "running", journey: &learnedAssistRoute{
					Workflow: []learnedActivityLeg{{Action: previous}}, Approach: []learnedWorkflowTravel{witnessed},
				}}
				e.assistTask = task
				w.stepPlayerLearnedWorkflow(e, task)
				pos := assistRoutePoint{e.floor, e.x, e.y}
				if tc.reason == "" && (pos != landing || task.state != "running") ||
					tc.reason != "" && (pos != start || task.state != "paused" || task.detail != tc.reason) {
					t.Errorf("unexpected native recall result: %+v %s %s", pos, task.state, task.detail)
				}
			})
			w.Leave(int(c.ID), client)
		})
	}
}
