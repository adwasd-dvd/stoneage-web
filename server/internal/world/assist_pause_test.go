package world

import (
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func lastAssistStatus(c *fakeClient) *proto.AssistTaskStatus {
	var last *proto.AssistTaskStatus
	for _, m := range c.take() {
		if s, ok := m.(*proto.AssistTaskStatus); ok {
			last = s
		}
	}
	return last
}

// #532: a pause caused by low HP continues by itself once HP is back, and
// pauses that need a decision stay paused.
func TestAssistRecoverablePauseResumesWhenConditionHolds(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "assist-auto-resume", 1000, 40, 40)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		maxHP, _ := w.maxHPMP(e)
		e.assistTask = &playerAssistTask{plan: activities.Plan{ID: "auto-resume", Title: "测试"}, state: "running"}
		e.char.HP = maxHP / 10
		if !w.checkPlayerTrainingVitals(e, false) {
			t.Error("low HP should stop the training step")
			return
		}
		pause, paused := e.assistPauseState()
		if !paused || pause.kind != assistReasonPlayerHP || !pause.resume.auto() {
			t.Errorf("expected a recoverable HP pause, got paused=%v %+v", paused, pause)
			return
		}
		status := lastAssistStatus(client)
		if status == nil || status.PauseKind != string(assistReasonPlayerHP) || !strings.Contains(status.Resume, "人物体力") {
			t.Errorf("the panel should name the resume condition: %+v", status)
		}
		w.tickPlayerAssistTasks()
		if e.assistTask.state != "paused" {
			t.Error("the task must wait while HP is still low")
			return
		}
		e.char.HP = (maxHP*pause.resume.charHP + 99) / 100
		w.tickPlayerAssistTasks()
		if e.assistTask.state != "running" || !strings.Contains(e.assistTask.detail, "自动继续") {
			t.Errorf("the task should continue by itself: state=%q detail=%q", e.assistTask.state, e.assistTask.detail)
		}
		if _, paused := e.assistPauseState(); paused || e.assistTask.reason != "" {
			t.Error("a running task must not keep the old pause")
		}

		// Spending confirmations wait for the player even when everything else is fine.
		w.pausePlayerAssistForTicket(e, "羽毛（消耗 1 张）", "请确认使用羽毛")
		w.tickPlayerAssistTasks()
		if pause, _ := e.assistPauseState(); e.assistTask.state != "paused" || pause.kind != assistReasonConfirmation {
			t.Errorf("a confirmation pause must not auto-resume: state=%q kind=%q", e.assistTask.state, pause.kind)
		}
		// A player pause or takeover leaves a confirmation pause and its reason alone.
		w.pausePlayerAssist(e, assistPause{kind: assistReasonUser, reason: "已暂停"})
		if pause, _ := e.assistPauseState(); pause.kind != assistReasonConfirmation || e.assistTask.detail != "请确认使用羽毛" || e.assistTask.ticket == "" {
			t.Errorf("a player pause must not replace a confirmation: kind=%q detail=%q", pause.kind, e.assistTask.detail)
		}
		w.resumePlayerAssistTask(e, e.assistTask, "继续")

		// A busy pause clears when the interaction ends.
		e.window = &npcWindow{}
		w.stepPlayerAssistTask(e, e.assistTask)
		if pause, _ := e.assistPauseState(); pause.kind != assistReasonBusy {
			t.Errorf("an open window should pause as busy, got %q", pause.kind)
		}
		w.tickPlayerAssistTasks()
		if e.assistTask.state != "paused" {
			t.Error("the task must wait while the window is open")
		}
		e.window = nil
		w.tickPlayerAssistTasks()
		if e.assistTask.state != "running" {
			t.Error("the task should continue once the interaction ends")
		}
	})
	if t.Failed() {
		return
	}

	// The player's own pause never resumes by itself.
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if pause, paused := e.assistPauseState(); !paused || pause.kind != assistReasonUser || pause.resume.auto() {
			t.Errorf("a player pause must stay paused: paused=%v %+v", paused, pause)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		if e := w.players[id]; e.assistTask.state != "running" {
			t.Error("the player's resume command should still work")
		}
	})

	// A player pause or takeover during an automatic pause cancels the automatic resume.
	for _, take := range []func(){
		func() { w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"}) },
		func() {
			var x, y, dir int
			w.Do(func() { e := w.players[id]; x, y, dir = e.x, e.y, e.dir })
			w.Move(id, x, y, dir)
		},
	} {
		w.Do(func() {
			e := w.players[id]
			e.window = &npcWindow{}
			w.stepPlayerAssistTask(e, e.assistTask)
			if pause, _ := e.assistPauseState(); pause.kind != assistReasonBusy {
				t.Errorf("expected a busy pause first, got %q", pause.kind)
			}
		})
		take()
		w.Do(func() {
			e := w.players[id]
			e.window = nil
			w.tickPlayerAssistTasks()
			if pause, paused := e.assistPauseState(); !paused || pause.kind != assistReasonUser || pause.resume.auto() {
				t.Errorf("the player's pause must replace the automatic one: paused=%v %+v", paused, pause)
			}
		})
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	}
}

func TestAssistResumePercentLeavesAMargin(t *testing.T) {
	e := &entity{}
	if got := e.assistResumePercent(35); got != 70 {
		t.Errorf("default margin: got %d", got)
	}
	if got := e.assistResumePercent(90); got != 100 {
		t.Errorf("high threshold caps at full HP: got %d", got)
	}
	e.assist.fieldRecovery.setEncounterThresholds(40, 95)
	if got := e.assistResumePercent(35); got != 95 {
		t.Errorf("a configured resume level wins: got %d", got)
	}
}
