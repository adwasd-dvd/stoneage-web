package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

type learnedHandInModel chan loreRequest

func (m learnedHandInModel) Reply(_ context.Context, instructions, input string) (string, error) {
	m <- loreRequest{instructions, input}
	var observation actorObservation
	if err := json.Unmarshal([]byte(input), &observation); err != nil {
		return "", err
	}
	if observation.Stall == nil {
		return "{}", nil
	}
	return fmt.Sprintf(`{"assistId":%q}`, observation.Stall.AssistAction), nil
}

func TestResidentLearnsNativeAdultRiteHandoff(t *testing.T) {
	w, db, game := setup(t)
	var route, workflow learnedAssistRoute
	var alternateStart assistRoutePoint
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		// Both residents are placed and stepped explicitly by this test.
		w.aiActors.nextTick = w.now().Add(time.Hour)

		w.Rules.EncounterRate = 0
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 100, 509, 592)
		e.char.Level = 30
		e.inv = &inventory{}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 1800 {
			if e.eventDone(4) {
				break
			}
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "adult-rite")
		}
		if !e.eventDone(4) || w.exBagEntries(e, 2418) != 1 {
			t.Errorf("resident did not complete the native rite at %d (%d,%d)", e.floor, e.x, e.y)
			return
		}
		for _, candidate := range w.learnedJourneys {
			if action := candidate.Activity; action != nil && action.Plan == "adult-rite" && action.Phase == "submit" {
				route = candidate
			}
			if len(candidate.Workflow) != 0 && candidate.Workflow[0].Action.Plan == "adult-rite" {
				workflow = candidate
			}
		}
		if route.ID == "" {
			t.Error("real adult rite hand-in did not generate a route")
		}
		if len(workflow.Workflow) != 3 {
			t.Errorf("real adult rite completion did not generate three linked legs: %d", len(workflow.Workflow))
		}
		if len(workflow.Approach) != 4 || workflow.Approach[0].start() != (assistRoutePoint{100, 509, 592}) ||
			workflow.Approach[3].Entrance.Action != "gate" || workflow.Approach[3].Landing.Floor != 10204 {
			t.Errorf("resident did not retain the three fixed entrances and the native hall gate: %d legs", len(workflow.Approach))
		}
		if len(workflow.Approach) != 0 {
			primary := workflow.Approach[0]
			start := primary.start()
			alternateStart = learnedRouteTestNeighbor(w, start, primary.Trace)
			direction := slices.Index(MOVE[:], [2]int{start.X - alternateStart.X, start.Y - alternateStart.Y})
			if alternateStart.Floor != start.Floor || direction < 0 {
				t.Error("missing a second legal entrance route on the original map")
			} else {
				w.placeOnFloor(e, alternateStart.Floor, alternateStart.X, alternateStart.Y, direction)
				e.stepTokens = 2
				w.movePlayer(e, e.x, e.y, direction)
				if (assistRoutePoint{e.floor, e.x, e.y}) != start {
					t.Error("the alternate start cannot enter the witnessed path")
				} else {
					alternate := workflow
					alternate.Approach = slices.Clone(workflow.Approach)
					alternate.Approach[0].Trace = append([]assistRouteMove{{From: alternateStart, Through: start, To: start}}, primary.Trace...)
					first := alternate.Workflow[0]
					plan, found := first.Action.reviewedAction(first.GuardArrival != nil)
					if !found || !w.validWorkflowApproach(plan, first.Action, alternate.Approach, first.start()) {
						t.Error("the alternate workflow approach must pass the original map validation")
					} else {
						w.storeAssistJourney(e, alternate)
					}
				}
			}
		}
		w.removeAIActor(profile)
	})
	if t.Failed() {
		return
	}
	w.Do(func() {
		clock := w.now
		w.now = func() time.Time { return time.Unix(workflow.LastObserved+1, 0) }
		defer func() { w.now = clock }()
		observer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 100, 509, 592)
		defer w.removeAIActor(observer.aiActor)
		// Each slice is a different route already witnessed on the way to the
		// native ceremony. Deliberately publish more than the catalogue holds.
		walks := 0
		for _, entrance := range workflow.Approach {
			for start := 0; start+4 <= len(entrance.Trace) && walks <= learnedAssistRouteLimit; start++ {
				trace := entrance.Trace[start : start+4]
				if w.publishAssistJourney(observer, "routine walk", trace) {
					walks++
				}
			}
		}
		if walks <= learnedAssistRouteLimit || len(w.learnedJourneys) != learnedAssistRouteLimit {
			t.Errorf("did not exercise a full catalogue: %d walks, %d entries", walks, len(w.learnedJourneys))
		}
		if _, found := w.learnedJourneys[workflow.ID]; !found {
			t.Error("ordinary walks evicted the complete native rite")
		}
		if _, found := w.learnedJourneys[route.ID]; !found {
			t.Error("ordinary walks evicted the native bead hand-in")
		}
	})
	if t.Failed() {
		return
	}
	t.Logf("resident generated a coherent %d-stage adult rite with %d native entrances and %d observed moves",
		len(workflow.Workflow), len(workflow.Approach), workflow.walkSteps())
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("learned route not saved")
	}
	w.Do(func() {
		w.learnedJourneys = nil
		w.learnedRoutes = nil
		w.LoadAssistJourneys(1)
		if entry := w.learnedJourneys[route.ID]; entry.Activity == nil || *entry.Activity != *route.Activity {
			t.Error("reviewed native action did not survive reload")
		}
		if entry := w.learnedJourneys[workflow.ID]; len(entry.Workflow) != 3 || len(entry.Approach) != 4 ||
			len(entry.OtherApproaches) != 1 || entry.OtherApproaches[0][0].start() != alternateStart {
			t.Error("complete resident workflow did not survive reload")
		}
	})
	start := route.Trace[0].From
	var second *entity
	model := make(learnedHandInModel, 1)
	w.Do(func() {
		profile := w.aiActors.profiles[aiCompanionProfiles+1]
		nearby := learnedRouteTestNeighbor(w, start, route.Trace)
		if nearby.Floor == 0 {
			t.Error("the hand-in fixture needs an open square outside the witnessed trace")
			return
		}
		e := w.placeAIActor(profile, nearby.Floor, nearby.X, nearby.Y)
		if e == nil {
			t.Error("could not place the second resident")
			return
		}
		second = e
		e.char.Level = 30
		e.inv = &inventory{}
		e.setEventNow(4)
		hasRoute := func() bool {
			facts := w.residentStallFacts(e, residentStall{})
			return slices.ContainsFunc(facts.AssistChecks, func(check proto.AssistScript) bool {
				return check.ID == route.ID && check.Native && check.Reason == ""
			})
		}
		if hasRoute() {
			t.Error("recommended an exchange without the needed beads")
		}
		if w.startResidentStallAssist(e, route.ID, route.ID) {
			t.Error("an offered action still requires the native beads at execution time")
		}
		for range 15 {
			w.addItem(e.inv, w.newItem(game.Items[2417]))
		}
		if !hasRoute() {
			t.Error("did not find the applicable learned hand-in route")
		}
		if w.startResidentStallAssist(e, "other-task", route.ID) {
			t.Error("accepted a route the model was not offered")
		}
		w.UseAIDialogue(t.Context())
		w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
		w.RecordAIHistory = true
		w.noteResidentStall(e, "成人礼交付前停滞", residentStallAttempt{"查看主线阶段", "成人礼尚未完成"})
		for i := 1; i < residentStallAttempts; i++ {
			w.noteResidentStall(e, "成人礼交付前停滞",
				residentStallAttempt{fmt.Sprintf("检查备选路径%d", i), "没有相应任务进度"})
		}
		w.reviewResidentStall(e, w.now())
	})
	if t.Failed() {
		return
	}
	select {
	case request := <-model:
		var input actorObservation
		if err := json.Unmarshal([]byte(request.input), &input); err != nil || input.Stall == nil || input.Stall.AssistAction != route.ID {
			t.Fatal("the model was not offered the native learned route")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("model did not receive the stalled resident")
	}
	waitActorCondition(t, w, func() bool { return !second.aiActor.planning })
	w.Do(func() {
		e := second
		if e.assistTask == nil || e.assistTask.journey == nil || e.assistTask.journey.ID != route.ID ||
			w.aiActors.stallModelDecisions != 1 || w.aiActors.acceptedModelDecisions != 1 {
			t.Error("resident did not start the offered assistant route after diagnosis")
			return
		}
		for range assistTraceLimit + 2 {
			if e.assistTask == nil {
				break
			}
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != nil || !e.eventDone(4) || w.exBagEntries(e, 2417) != 0 || w.exBagEntries(e, 2418) != 1 {
			t.Error("second resident did not finish the native hand-in")
		}
		if _, ok := w.residentLearnedAssistCheck(e, "adult-rite"); ok {
			t.Error("learned route was still suggested after hand-in")
		}
		if !slices.ContainsFunc(e.aiActor.history, func(event aiActorMilestone) bool {
			return event.Kind == "脱困助手结果" && strings.Contains(event.Text, "原生任务步骤已完成")
		}) {
			t.Error("the finished assistant action did not record its native result")
		}
		w.removeAIActor(e.aiActor)
	})

	c := newChar(t, db, "learned-adult-handoff", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 30
		e.setEventNow(4)
	})
	entryFor := func() proto.AssistScript {
		w.AssistCatalog(id)
		catalog, ok := find[*proto.AssistCatalog](client.take())
		if ok {
			for _, entry := range catalog.Scripts {
				if entry.ID == route.ID {
					return entry
				}
			}
		}
		t.Error("learned hand-in missing from catalogue")
		return proto.AssistScript{}
	}
	if entry := entryFor(); entry.Reason == "" {
		t.Fatal("the hand-in must require the player's own beads")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.eventDone(4) {
			t.Error("the ineligible player ran the route")
		}
		for range 15 {
			w.addItem(e.inv, w.newItem(game.Items[2417]))
		}
		goal := aiWaypoint{x: route.Activity.At[0], y: route.Activity.At[1], radius: 1}
		if len(w.learnedAssistPath(e, goal)) == 0 {
			t.Error("the regular native task's movement could not reuse the stored approach")
		}
	})
	if entry := entryFor(); entry.Reason != "" || !entry.Native || !slices.Contains(entry.Steps, route.Activity.Task) {
		t.Fatalf("valid hand-in is unavailable: %+v", entry)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		e.stepTokens = 2
		w.tickPlayerAssistTasks()
		if route.playerPosition(e) != 1 {
			t.Error("player did not start the same observed route")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		for range assistTraceLimit + 2 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != nil || !e.eventDone(4) || w.exBagEntries(e, 2417) != 0 || w.exBagEntries(e, 2418) != 1 {
			t.Errorf("replay did not complete the same native hand-in at %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
	if entry := entryFor(); entry.Reason == "" {
		t.Error("the completed hand-in must not run a second time")
	}
	w.Leave(id, client)
	start = workflow.Approach[0].start()
	full := newChar(t, db, "learned-adult-workflow", start.Floor, start.X, start.Y)
	connection := &fakeClient{}
	w.Enter(full, connection)
	player := int(full.ID)
	w.AssistTaskControl(player, proto.AssistTaskControl{ID: workflow.ID, Action: "start"})
	w.Do(func() {
		e := w.players[player]
		if e.assistTask != nil || (assistRoutePoint{e.floor, e.x, e.y}) != start {
			t.Error("a character below the native adult rite level started the approach")
		}
	})
	w.Do(func() {
		e := w.players[player]
		e.char.Level = 30
		last := workflow.Approach[len(workflow.Approach)-1]
		gate, _ := w.workflowGate(last.Entrance)
		if gate == nil {
			t.Error("the original hall gate is missing")
			return
		}
		original := gate.npc
		changed := *original
		changed.Arg = strings.Replace(changed.Arg, "LV>29", "LV>99", 1)
		if changed.Arg == original.Arg {
			t.Error("the original hall gate did not provide its native level requirement")
			return
		}
		gate.npc = &changed
		defer func() { gate.npc = original }()
		w.placeOnFloor(e, last.Contact.Floor, last.Contact.X, last.Contact.Y, e.dir)
		if entry := w.playerLearnedWorkflowEntry(e, workflow); entry.Reason != "当前不满足原生免费通行条件" {
			t.Errorf("the recorded route ignored the current native gate requirement: %+v", entry)
		}
		w.placeOnFloor(e, start.Floor, start.X, start.Y, e.dir)
	})
	w.AssistCatalog(player)
	catalog, ok := find[*proto.AssistCatalog](connection.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == workflow.ID && entry.Native && entry.Reason == "" && len(entry.Steps) == 7
	}) {
		t.Fatal("the complete resident workflow is not available as one player script")
	}
	play := func(player int, untilAccepted bool) {
		w.AssistTaskControl(player, proto.AssistTaskControl{ID: workflow.ID, Action: "start"})
		w.Do(func() {
			e := w.players[player]
			now, clock := w.now(), w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			var task *playerAssistTask
			for range workflow.walkSteps() + 20 {
				if e.assistTask == nil || e.assistTask.state != "running" || untilAccepted && e.eventNow(4) {
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				task = e.assistTask
				w.tickPlayerAssistTasks()
			}
			if untilAccepted && e.eventNow(4) && w.exBagEntries(e, 2417) == 0 ||
				!untilAccepted && e.assistTask == nil && e.eventDone(4) && w.exBagEntries(e, 2417) == 0 && w.exBagEntries(e, 2418) == 1 {
				return
			}
			if task == nil {
				t.Error("could not start the full learned workflow")
			} else {
				t.Errorf("unexpected workflow outcome at (%d,%d): %s %s", e.x, e.y, task.state, task.detail)
			}
		})
	}
	play(player, true)
	w.AssistTaskControl(player, proto.AssistTaskControl{Action: "stop"})
	play(player, false)
	w.Leave(player, connection)

	alternate := newChar(t, db, "learned-adult-alternate", alternateStart.Floor, alternateStart.X, alternateStart.Y)
	alternate.Level = 30
	connection = &fakeClient{}
	w.Enter(alternate, connection)
	otherPlayer := int(alternate.ID)
	w.AssistCatalog(otherPlayer)
	entries, ok := find[*proto.AssistCatalog](connection.take())
	if !ok || !slices.ContainsFunc(entries.Scripts, func(entry proto.AssistScript) bool {
		return entry.ID == workflow.ID && entry.Reason == "" &&
			strings.Contains(entry.Title, fmt.Sprintf("(%d,%d)", alternateStart.X, alternateStart.Y))
	}) {
		t.Fatal("a second witnessed start must offer the same task ID and the actual starting position")
	}
	play(otherPlayer, false)
}

func TestResidentLearnsNativeGoayaRoundTrip(t *testing.T) {
	w, db, game := setup(t)
	start := assistRoutePoint{Floor: 4000}
	for _, offset := range MOVE {
		x, y := 101+offset[0], 96+offset[1]
		if _, warp := game.WarpAt(start.Floor, x, y); !warp && game.Tiles.Walkable(game.Floors[start.Floor], x, y) {
			start.X, start.Y = x, y
			break
		}
	}
	if start.X == 0 {
		t.Fatal("missing a walkable Goaya starting tile by the village exit")
	}
	var workflow learnedAssistRoute
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level = 12
		e := w.placeAIActor(profile, start.Floor, start.X, start.Y)
		free := e.pets.freeCount()
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 3000 {
			if e.eventDone(6) {
				break
			}
			now = now.Add(3 * time.Second)
			e.stepTokens = 2
			profile.nextStep, profile.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.pursueResidentActivity(e, "goaya")
		}
		if !e.eventDone(6) || e.pets.freeCount() != free-1 {
			t.Errorf("resident did not complete the native reward at %d (%d,%d)", e.floor, e.x, e.y)
		}
		for _, candidate := range w.learnedJourneys {
			if len(candidate.Workflow) != 0 && candidate.Workflow[0].Action.Plan == "goaya" {
				workflow = candidate
				break
			}
		}
		if len(workflow.Workflow) != 3 || len(workflow.Approach) != 2 ||
			len(workflow.Workflow[1].Travel) != 2 || len(workflow.Workflow[2].Travel) != 2 {
			var observed []string
			for _, candidate := range w.learnedJourneys {
				if candidate.Activity != nil {
					observed = append(observed, candidate.Activity.Task)
				}
			}
			var entrances []int
			for _, leg := range workflow.Workflow {
				entrances = append(entrances, len(leg.Travel))
			}
			t.Errorf("resident did not generate the three connected Goaya phases: initial entrances %d, intermediate entrances %v, observed %v",
				len(workflow.Approach), entrances, observed)
		} else {
			entrance := workflow.Workflow[1].Travel[0]
			point := entrance.start()
			probe := &entity{floor: point.Floor, x: point.X, y: point.Y}
			goal := aiWaypoint{x: entrance.Entrance.At[0], y: entrance.Entrance.At[1], exitFloor: entrance.Entrance.To}
			if len(w.learnedAssistPath(probe, goal)) == 0 {
				t.Error("the native resident pathfinder could not reuse the observed village return")
			}
		}
		w.removeAIActor(profile)
	})
	if t.Failed() {
		return
	}
	saved := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(saved) } })
	select {
	case <-saved:
	case <-time.After(5 * time.Second):
		t.Fatal("Goaya workflow not saved")
	}
	w.Do(func() {
		w.learnedJourneys = nil
		w.LoadAssistJourneys(1)
		if loaded := w.learnedJourneys[workflow.ID]; len(loaded.Workflow) != 3 || len(loaded.Workflow[1].Travel) != 2 {
			t.Error("the interstage entrances did not survive reload")
		}
	})
	t.Logf("resident generated three Goaya phases with six fixed entrances and %d observed moves", workflow.walkSteps())
	c := newChar(t, db, "learned-goaya-round-trip", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 12
		for slot := range e.pets.Pets {
			e.pets.Pets[slot] = &Pet{Name: "occupied"}
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: workflow.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.eventNow(6) {
			t.Error("a character without a free pet slot started the quest")
		}
		clear(e.pets.Pets[:])
	})
	for _, untilShell := range []bool{true, false} {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: workflow.ID, Action: "start"})
		w.Do(func() {
			e := w.players[id]
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for range workflow.walkSteps() + 30 {
				if e.assistTask == nil || e.assistTask.state != "running" || untilShell && w.exBagEntries(e, 2414) > 0 {
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.tickPlayerAssistTasks()
			}
			if untilShell && e.eventNow(6) && w.exBagEntries(e, 2414) > 0 ||
				!untilShell && e.assistTask == nil && e.eventDone(6) && e.pets.freeCount() == PetSlots-1 {
				return
			}
			detail := ""
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("Goaya playback stalled at %d (%d,%d): %s", e.floor, e.x, e.y, detail)
		})
		if t.Failed() {
			return
		}
		if untilShell {
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
		}
	}
}
