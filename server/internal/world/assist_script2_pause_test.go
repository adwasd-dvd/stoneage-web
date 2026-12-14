package world

import (
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestScript2ManualPause(t *testing.T) {
	w, _, id, p, _ := gapPlayer(t, "route-pause")
	w.Do(func() {
		e := w.players[id]
		// Even at the destination, execute the earlier pause and the final one.
		p.Code = [][]string{{"pause", "先检查背包"}, {"walkpos", itoa(e.x), itoa(e.y)}, {"pause"}}
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
		if w.residentSharedAssistProgram(p) {
			t.Error("manual route offered to resident executor")
		}
		task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
		if task == nil {
			t.Fatal("manual route rejected")
		}
		for range 3 {
			w.tickPlayerAssistTasks()
		}
		if task.state != "paused" || task.reason != assistReasonUser || task.training.step != 1 || task.resume.auto() || !strings.Contains(task.detail, "先检查背包") {
			t.Fatalf("manual stop skipped: %s %s", task.state, task.detail)
		}
		cp := w.assistTaskCheckpoint(e, task)
		if cp == nil || cp.Assist.RouteHash == "" {
			t.Fatal("manual route lost its checkpoint")
		}
		e.assistTask = nil
		e.assistOffer = cp
		w.resumeAssistCheckpoint(e)
		task = e.assistTask
		if task == nil || task.training.step != 1 || !task.training.strictOrder {
			t.Fatal("manual route cursor not restored")
		}
		for range 3 {
			w.tickPlayerAssistTasks()
		}
		if task.state != "paused" || task.training.step != 3 || !strings.Contains(task.detail, "继续") {
			t.Fatalf("terminal pause missed: %s %s", task.state, task.detail)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		w.tickPlayerAssistTasks()
		if task == nil || task.state != "done" {
			t.Error("resume did not finish route")
		}
	})
}

func TestScript2FinalPauseIsNotTraining(t *testing.T) {
	w, _, _, p, _ := gapPlayer(t, "route-stop")
	w.Do(func() {
		p.Contract.Requires.At = &activities.ContractPlace{Floor: 10006, Anchor: activities.Point{25, 50}}
		p.Code = [][]string{{"walkpos", "25", "50"}}
		route, err := w.compileScript2Route(p, nil)
		if err != nil || route.Destination.Encounter == 0 {
			t.Fatalf("fixture is not a training spot: %v", err)
		}
		p.Code = append(p.Code, []string{"pause", strings.Repeat("甲", 121)}, []string{"delay", "100"})
		route, err = w.compileScript2Route(p, nil)
		if err != nil || route.Destination.Encounter != 0 || len(route.Steps) != 2 || strings.Count(route.Steps[1].Note, "甲") != 120 {
			t.Fatalf("terminal pause: %+v %v", route, err)
		}
	})
}

func TestScript2ManualPauseTrial(t *testing.T) {
	part := &activities.Script{ID: "part", Code: [][]string{{"pause", "准备"}}}
	parent := &activities.Script{ID: "full", Code: [][]string{{"run", "part"}}, Segments: []string{"part"}}
	index := map[string]*activities.Script{"part": part}
	if residentScriptTrialReady(part) || !hasManualSegment(parent, index) {
		t.Fatal("manual step offered to unattended resident")
	}
	part.Code = [][]string{{"end"}}
	if !residentScriptTrialReady(part) || hasManualSegment(parent, index) {
		t.Fatal("automatic route excluded")
	}
}
