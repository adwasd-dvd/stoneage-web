package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestPrepareTargetWalkingTransfer(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db := setupQuestChains(t)
	c := newChar(t, db, "transfer", 7012, 8, 11)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	const goal = "s2-f16529725b7c"
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.char.Level = 120
		e.noenemy = 1 << 30
	})
	if t.Failed() {
		return
	}
	entry := gapEntry(t, w, cl, id, goal)
	if !slices.ContainsFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == "start" }) {
		t.Fatalf("missing start gap: %+v", entry)
	}
	send := func(action string, parts []string, plan string) *proto.AssistPlanResult {
		t.Helper()
		w.AssistPlan(id, proto.AssistPlanReq{Action: action, Parts: parts, PlanID: plan})
		r, ok := find[*proto.AssistPlanResult](cl.take())
		if !ok {
			t.Fatal("no reply")
		}
		return r
	}
	prep := func() *proto.AssistPlanResult {
		t.Helper()
		r := send("prepare", []string{goal}, "")
		if len(r.Parts) != 3 || r.Parts[2] != goal || r.Started || r.Gap != "" || r.Preview.GoldBudget != 0 || r.Preview.ID == "" {
			t.Fatalf("unexpected transfer %+v", r)
		}
		return r
	}
	r := prep()
	w.Do(func() {
		e := w.players[id]
		plan := w.previewAssistScriptParts(e, r.Parts)
		for _, i := range []int{0, plan.segments[0].endStep, plan.segments[1].endStep} {
			step := &plan.destination.script.Steps[i]
			saved := *step
			step.Action = activities.RouteWalk
			step.At = activities.Point{-1, -1}
			if w.transferEntriesReachable(e, plan) {
				t.Errorf("accepted unreachable first waypoint at %d", i)
			}
			*step = saved
		}
	})
	t.Log(r.Parts)
	if bad := send("confirm", []string{r.Parts[1], r.Parts[0], goal}, r.Preview.ID); bad.Started || bad.Gap == "" {
		t.Fatal("accepted swapped parts")
	}
	r = prep()
	var before *activities.NativeRoute
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("preview started")
		}
		d := w.importedAssistRoutes[r.Parts[1]]
		before = d.script
		changed := *before
		changed.TravelBudget = 300
		d.script = &changed
		w.importedAssistRoutes[r.Parts[1]] = d
	})
	if bad := send("confirm", r.Parts, r.Preview.ID); bad.Started || bad.Gap == "" {
		t.Fatal("accepted changed budget")
	}
	w.Do(func() {
		d := w.importedAssistRoutes[r.Parts[1]]
		d.script = before
		w.importedAssistRoutes[r.Parts[1]] = d
	})
	r = prep()
	if result := send("confirm", r.Parts, r.Preview.ID); !result.Started {
		t.Fatal(result.Gap)
	}
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil {
			t.Error("missing task")
			return
		}
		gold := e.char.Gold
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		seen := false
		for range 10000 {
			if e.assistTask != task || task.state == "paused" {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			seen = seen || e.floor == 7112
		}
		t.Logf("floor=%d at=%d,%d via=%t state=%+v", e.floor, e.x, e.y, seen, task.result())
		if !seen || e.floor != 7400 || e.char.Gold != gold || task.result().State != assistTaskCompleted {
			t.Error("transfer incomplete")
		}
	})
}
