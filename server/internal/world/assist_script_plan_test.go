package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestAssistScriptPlanRunsOrderedCatalogParts(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "plan-human", 5106, 16, 16)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		loadStitchedPilot(t, w)
		w.players[id].noenemy = 1 << 30
	})
	plan := w.PreviewAssistScriptPlan(id, "先达那到福村，再去55级（福村--奇努伊）", nil)
	want := []string{"s2-4eb6388c38ef", "s2-4345f718b24f"}
	if plan.Gap != "" || !slices.Equal(plan.Parts, want) || len(plan.Preview.Chain) != 2 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("missing player catalog")
	}
	var selected []string
	for _, part := range want {
		index := slices.IndexFunc(catalog.Scripts, func(s proto.AssistScript) bool { return s.ID == part })
		if index < 0 {
			t.Fatalf("missing catalog part %s", part)
		}
		selected = append(selected, catalog.Scripts[index].ID)
	}
	w.Do(func() {
		if got := w.assistGoalMatches("MM · 55级（福村--奇努伊） · 到景点"); !slices.Equal(got, want[1:]) {
			t.Errorf("MM displayed title: %v", got)
		}
	})
	plan = w.PreviewAssistScriptPlan(id, "", selected)
	if plan.Gap != "" || !slices.Equal(plan.Parts, want) || len(plan.Preview.Chain) != 2 {
		t.Fatalf("catalog preview: %+v", plan)
	}
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("preview started a task")
		}
		for _, p := range w.assistPrograms {
			if p.ID == selected[1] {
				p.Unavailable = "offline"
			}
		}
	})
	if started, detail := w.ConfirmAssistScriptPlan(id, selected); started || !strings.Contains(detail, selected[1]) {
		t.Fatalf("stale selection: started=%v detail=%q", started, detail)
	}
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("invalid second part started the first")
		}
		loadStitchedPilot(t, w)
	})
	w.Do(func() {
		if _, result := w.startAssistScriptPlan(w.players[id], plan.Parts, false, nil, 0); result.Reason != assistReasonConfirmation {
			t.Fatalf("unconfirmed plan: %+v", result)
		}
	})
	if started, detail := w.ConfirmAssistScriptPlan(id, plan.Parts); !started {
		t.Fatalf("plan did not start: %s", detail)
	}
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		seenFuku := false
		for range 3000 {
			if e.assistTask != task {
				break
			}
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			seenFuku = seenFuku || e.floor == 5000
		}
		if !seenFuku || e.floor != 6000 || task.result().State != assistTaskCompleted || !strings.Contains(task.result().Detail, "上限升至 60 级") {
			t.Fatalf("chain did not pass through both maps: floor=%d, outcome=%+v", e.floor, task.result())
		}
	})
}

func TestAssistScriptPlanRejectsAmbiguityMissingAndCycles(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "plan-gaps", 5106, 16, 16)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		loadStitchedPilot(t, w)
		e := w.players[int(c.ID)]
		first := w.aiActorsScript("s2-4eb6388c38ef")
		other := *first
		other.ID = "similar"
		w.assistPrograms = append(w.assistPrograms, &other)
		if plan := w.planAssistScripts(e, first.Title); len(plan.Candidates) != 1 || len(plan.Candidates[0]) != 2 || plan.Gap == "" || len(plan.Parts) != 0 {
			t.Fatalf("ambiguity: %+v", plan)
		}
		if plan := w.planAssistScripts(e, "先补羽毛，再去英雄岛做任务"); plan.Gap == "" || len(plan.Parts) != 0 {
			t.Fatalf("invented a chain: %+v", plan)
		}
		for _, parts := range [][]string{{first.ID, first.ID}, {first.ID, other.ID}, {first.ID, "absent"}} {
			if plan := w.previewAssistScriptParts(e, parts); plan.Gap == "" {
				t.Fatalf("accepted invalid order %v", parts)
			}
		}
		loop := other
		loop.ID, loop.Code = "loop", [][]string{{"run", "loop"}}
		w.assistPrograms = append(w.assistPrograms, &loop)
		if plan := w.previewAssistScriptParts(e, []string{loop.ID}); !strings.Contains(plan.Gap, "循环") {
			t.Fatalf("accepted recursive script: %+v", plan)
		}
	})
}

func TestAssistScriptPlanResidentAuthorizationAndFailure(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e, first := sharedAssistResidentFixture(t, w)
		second := *first
		second.ID = "plan-return"
		c := *first.Contract
		c.Requires.At, c.Produces.At = first.Contract.Produces.At, first.Contract.Requires.At
		second.Contract = &c
		second.Floor, second.Anchor = e.floor, c.Requires.At.Anchor
		second.Entries = []activities.ScriptEntry{{Floor: e.floor, Anchor: second.Anchor}}
		second.Code = [][]string{first.Code[0], first.Code[3], first.Code[1], {"end"}}
		w.assistPrograms = append(w.assistPrograms, &second)
		parts := []string{first.ID, second.ID}
		if _, result := w.startAssistScriptPlan(e, parts, false, func(id string) bool { return id == first.ID }, 0); result.Reason != assistReasonUnavailable {
			t.Fatalf("missing authorization: %+v", result)
		}
		task, result := w.startAssistScriptPlan(e, parts, false, func(string) bool { return true }, 0)
		if task == nil || e.aiActor.resident.sharedAssist == nil {
			t.Fatalf("resident could not start: %+v", result)
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 60 {
			if receipt, _ := task.planReceipt(); receipt.Completed == 1 {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		receipt, ok := e.activeScriptPlanProgress()
		if !ok || receipt.Total != 2 || receipt.RouteStep != task.training.step-task.training.chain[0].endStep || receipt.Completed != 1 || receipt.ScriptID != second.ID {
			t.Fatalf("first segment receipt: %+v", receipt)
		}
		cursor, originalFloor := task.training.step, e.floor
		e.floor = -1
		w.stepPlayerAssistTraining(e, task)
		if task.result().Reason != assistReasonPath || task.training.step != cursor {
			t.Fatalf("blocked route advanced: %+v", task.result())
		}
		if blocked, ok := e.activeScriptPlanProgress(); !ok || blocked.Reason != string(assistReasonPath) ||
			blocked.ScriptID != second.ID || blocked.Completed != 1 || blocked.RouteStep != receipt.RouteStep {
			t.Fatalf("blocked chain progress: %+v", blocked)
		}
		if w.stepResidentSharedAssist(e) || e.aiActor.resident.sharedAssist != nil {
			t.Fatal("blocked chain failed to return control to resident planning")
		}
		if active, ok := e.activeScriptPlanProgress(); ok {
			t.Fatalf("returned chain still active: %+v", active)
		}
		want := scriptPlanHandback{ScriptID: second.ID, Completed: 1, Total: 2,
			RouteStep: receipt.RouteStep, Reason: assistReasonPath, At: now}
		if last, ok := e.lastScriptPlanHandback(); !ok || last != want {
			t.Fatalf("handback = %+v, want %+v", last, want)
		}
		other := &entity{aiActor: e.aiActor}
		if _, ok := other.lastScriptPlanHandback(); ok {
			t.Fatal("another entity inherited the interruption")
		}
		allow := func(string) bool { return true }
		if w.resumeResidentAssistScriptPlan(e, task, allow) {
			t.Fatal("resumed from the wrong floor")
		}
		e.floor = originalFloor
		if w.resumeResidentAssistScriptPlan(e, task, func(id string) bool { return id == first.ID }) {
			t.Fatal("resumed after ledger authorization was withdrawn")
		}
		if !w.resumeResidentAssistScriptPlan(e, task, allow) || e.assistTask != task || task.training.step != cursor {
			t.Fatal("resident did not resume the original execution cursor")
		}
		if _, ok := e.lastScriptPlanHandback(); ok {
			t.Fatal("resume left a stale handback")
		}
		visited := false
		for range 100 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			visited = visited || (activities.Point{e.x, e.y}) == first.Contract.Produces.At.Anchor
			if e.assistTask == nil {
				break
			}
		}
		receipt, ok = task.planReceipt()
		if !visited || !ok || receipt.Completed != 2 || task.result().State != assistTaskCompleted {
			t.Fatalf("resident did not finish both parts: visited=%v, outcome=%+v", visited, task.result())
		}
	})
}

func TestAssistPlanResourceActions(t *testing.T) {
	steps := []activities.NativeRouteStep{{Action: activities.RouteWalk}, {Action: activities.RouteWarp}}
	if assistPlanResourceAction(steps) {
		t.Fatal("ordinary route rejected")
	}
	for _, action := range []string{activities.RouteBuy, activities.RouteUseTicket, activities.RouteUseFeather, activities.RouteGate} {
		steps[1].Action = action
		if !assistPlanResourceAction(steps) {
			t.Errorf("missed %s after walk", action)
		}
	}
}

func TestAssistScriptPlanOffCourseAfterLastStep(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "plan-offcourse", 5106, 16, 16)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		loadStitchedPilot(t, w)
		e := w.players[int(c.ID)]
		task, result := w.startAssistScriptPlan(e, []string{"s2-4eb6388c38ef", "s2-4345f718b24f"}, true, nil, 0)
		if task == nil {
			t.Fatalf("start: %+v", result)
		}
		// Simulate displacement back to the start after the final route step.
		end := len(task.training.destination.script.Steps)
		task.training.step = end
		w.stepPlayerAssistTraining(e, task)
		receipt, ok := task.planReceipt()
		if !ok || receipt.Completed != 1 || task.training.step != end || receipt.Reason != string(assistReasonPath) {
			t.Fatalf("lost progress after displacement: %+v step=%d/%d", receipt, task.training.step, end)
		}
	})
}

func TestAssistPlanProtocol(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "plan-wire", 5106, 16, 16)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() { loadStitchedPilot(t, w) })
	catalogReq, err := proto.DecodeClient([]byte(`{"t":"AssistCatalogReq","checkSeq":18}`))
	if err != nil {
		t.Fatal(err)
	}
	w.AssistCatalogRequest(id, catalogReq.(*proto.AssistCatalogReq).CheckSeq)
	if catalog, ok := findLast[*proto.AssistCatalog](client.take()); !ok || catalog.CheckSeq != 18 {
		t.Fatal("missing catalog sequence")
	}
	msg, err := proto.DecodeClient([]byte(`{"t":"AssistPlanReq","checkSeq":19,"parts":["s2-4eb6388c38ef","s2-4345f718b24f"],"action":"preview"}`))
	if err != nil {
		t.Fatal(err)
	}
	req := msg.(*proto.AssistPlanReq)
	send := func() *proto.AssistPlanResult {
		t.Helper()
		w.AssistPlan(id, *req)
		got, ok := find[*proto.AssistPlanResult](client.take())
		if !ok {
			t.Fatal("missing plan result")
		}
		return got
	}
	preview := send()
	if preview.CheckSeq != 19 || preview.Started || preview.Gap != "" || preview.Preview.ID == "" || len(preview.Preview.Chain) != 2 || !slices.Equal(preview.Parts, req.Parts) {
		t.Fatalf("preview: %+v", preview)
	}
	for _, action := range []string{"start", "confirm"} {
		req.Action, req.PlanID = action, "wrong-order"
		if got := send(); got.Started || got.Gap == "" {
			t.Fatalf("%s: %+v", action, got)
		}
	}
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("started without confirmation")
		}
	})
	req.PlanID = preview.Preview.ID
	if got := send(); got.Started || got.Gap == "" {
		t.Fatal("accepted predictable ID without pending preview")
	}
	req.Action = "preview"
	if got := send(); got.Gap != "" {
		t.Fatal(got.Gap)
	}
	req.Action = "confirm"
	if got := send(); !got.Started || got.Gap != "" {
		t.Fatalf("confirm: %+v", got)
	}
}

func TestAssistScriptPlanReconnectDuringSecondLeg(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "chain-resume", 5106, 16, 16)
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	parts := []string{"s2-4eb6388c38ef", "s2-4345f718b24f"}
	var cursor int
	w.Do(func() {
		loadStitchedPilot(t, w)
		e := w.players[id]
		e.noenemy = 1 << 30
		task, result := w.startAssistScriptPlan(e, parts, true, nil, 0)
		if task == nil {
			t.Fatalf("start: %+v", result)
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 3000 {
			if task.training.step > task.training.chain[0].endStep && e.floor != 5106 {
				cursor = task.training.step
				break
			}
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if cursor == 0 {
			t.Fatal("never reached second leg")
		}
	})
	<-w.Leave(id, client)
	w.Flush(5 * time.Second)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	again := &fakeClient{}
	w.Enter(saved, again)
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		w.Flush(time.Second)
		w.Do(func() {})
		if s, ok := find[*proto.AssistTaskStatus](again.take()); ok && s.State == "checkpoint" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.Do(func() {
		e := w.players[id]
		cp := e.assistOffer
		if cp == nil || cp.Step != cursor+1 || !slices.Equal(cp.Assist.Parts, parts) {
			t.Fatal("missing stored chain")
		}
		hash, floor, gold := cp.Assist.RouteHash, e.floor, e.char.Gold
		for _, change := range []func(){
			func() { cp.Assist.RouteHash = "changed" },
			func() { e.floor = 5106 },
			func() { cp.Assist.TrainingStep = -1 },
			func() { slices.Reverse(cp.Assist.Parts) },
		} {
			change()
			w.resumeAssistCheckpoint(e)
			if e.assistTask != nil || e.assistOffer != cp || e.char.Gold != gold {
				t.Fatal("invalid plan started, spent gold or lost checkpoint")
			}
			cp.Assist.RouteHash, e.floor, cp.Assist.TrainingStep, cp.Assist.Parts = hash, floor, cursor, slices.Clone(parts)
		}
	})
	if progress, ok := w.AssistScriptPlanProgress(id); ok {
		t.Fatalf("checkpoint reported as active: %+v", progress)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil || task.resumed == nil || !task.training.strictOrder || len(task.training.chain) != 2 || task.training.step != cursor || e.assistOffer != nil {
			t.Fatalf("did not restore cursor %d: %+v", cursor, again.take())
		}
		progress, ok := e.activeScriptPlanProgress()
		if !ok || progress.ScriptID != parts[1] || progress.Total != 2 || progress.Completed != 1 ||
			progress.RouteStep != cursor-task.training.chain[0].endStep {
			t.Fatalf("restored chain progress: %+v", progress)
		}
		e.noenemy = 1 << 30
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 3000 {
			if e.assistTask != task || task.state != "running" {
				break
			}
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.floor != 6000 || task.state != "done" || e.assistTask != nil {
			t.Fatalf("resume ended on %d step %d of %d: %s %s", e.floor, task.training.step, len(task.training.destination.script.Steps), task.state, task.detail)
		}
		t.Logf("resumed at cursor %d, finished %d steps on floor %d", cursor, task.training.step, e.floor)

	})
}
