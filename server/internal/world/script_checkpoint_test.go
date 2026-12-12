package world

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// checkpointScript is a program with a few lines the tests can stop in the
// middle of; it is registered like an imported program.
func checkpointScript(w *World) *activities.Script {
	program := &activities.Script{ID: "checkpoint-test", Title: "断点测试脚本", Category: "测试",
		Code: [][]string{{"delay", "1"}, {"delay", "1"}, {"delay", "1"}, {"delay", "1"}, {"delay", "1"}}}
	if w.aiActors.scripts == nil {
		w.aiActors.scripts = make(map[string]*activities.Script)
	}
	w.aiActors.scripts[program.ID] = program
	return program
}

func historyKinds(e *entity, kind string) []aiActorMilestone {
	var events []aiActorMilestone
	for _, event := range e.aiActor.history {
		if event.Kind == kind {
			events = append(events, event)
		}
	}
	return events
}

// pauseByRoster logs the resident off the way the roster rotation does and
// brings it back at the saved position.
func pauseByRoster(w *World, e *entity) *entity {
	p := e.aiActor
	p.suspended = true
	w.removeAIActor(p)
	p.suspended = false
	return w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
}

// #657: a resident the roster logs off keeps its place in the script and
// continues from that line when it returns, without restarting the script.
func TestResidentScriptContinuesFromCheckpointAfterRosterPause(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		w.aiActors.adaptiveTraining = true
		r := e.aiActor.resident
		program := checkpointScript(w)
		w.startResidentScript(e, program)
		run := r.script
		run.pc, run.vars["@n"] = 3, "7"
		run.walk, run.escapeEncounters = true, true
		entryAt := run.entryAt
		trials := w.aiActors.activeScriptTrials
		*now = now.Add(2 * time.Minute)

		e = pauseByRoster(w, e)
		cp := r.scriptCheckpoint
		if r.script != nil || cp == nil || cp.Resident == nil || cp.Step != program.Line(3) ||
			w.aiActors.activeScriptTrials != trials-1 || cp.Interruptions != 1 {
			t.Fatalf("the roster pause must keep a checkpoint: script=%v cp=%+v trials=%d", r.script, cp, w.aiActors.activeScriptTrials)
		}
		if paused := historyKinds(e, "脚本暂停"); len(paused) == 0 || !strings.Contains(paused[len(paused)-1].Text, "已记下断点") {
			t.Fatalf("the pause must say the checkpoint is kept: %+v", paused)
		}
		if now.Before(r.decision.unavailable["activity:script"]) {
			t.Fatal("a roster pause is not a failed script; the decision point must not hold it back")
		}

		// The checkpoint goes into the save and comes back unchanged; an
		// older save without it still decodes.
		state := w.aiActorSnapshot(e, e.char)
		raw, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		var loaded aiActorSave
		if err := json.Unmarshal(raw, &loaded); err != nil || loaded.ScriptCheckpoint == nil ||
			loaded.ScriptCheckpoint.Resident.Frames[0].PC != 3 || loaded.ScriptCheckpoint.Resident.Vars["@n"] != "7" {
			t.Fatalf("the save must carry the checkpoint: %v %+v", err, loaded.ScriptCheckpoint)
		}
		var old struct {
			Name string
		}
		if err := json.Unmarshal(raw, &old); err != nil || old.Name != e.name {
			t.Fatalf("a reader without the new key must still decode the save: %v", err)
		}
		r.scriptCheckpoint = loaded.ScriptCheckpoint

		starts := len(historyKinds(e, "脚本开始"))
		if !w.resumeResidentScript(e) || r.script == nil {
			t.Fatalf("the resident must continue from the checkpoint: %+v", historyKinds(e, "断点失效"))
		}
		run = r.script
		if run.pc != 3 || run.vars["@n"] != "7" || !run.walk || !run.escapeEncounters || !run.entryAt.Equal(entryAt) ||
			run.entryID != program.ID || r.scriptCheckpoint != nil || w.aiActors.activeScriptTrials != trials {
			t.Fatalf("the run must continue where it stopped: pc=%d vars=%v walk=%v entry=%v", run.pc, run.vars, run.walk, run.entryAt)
		}
		if len(historyKinds(e, "脚本开始")) != starts || len(historyKinds(e, "脚本续跑")) != 1 {
			t.Fatal("a resume must not be recorded as a new start")
		}
		if w.aiActors.scriptResume.Suspended != 1 || w.aiActors.scriptResume.Resumed != 1 {
			t.Fatalf("aggregate counts: %+v", w.aiActors.scriptResume)
		}
	})
}

// #657: a checkpoint that no longer matches the character is dropped and the
// decision layer chooses again; a native quest continues from the quest flags.
func TestResidentScriptCheckpointIsValidatedBeforeResuming(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		w.aiActors.adaptiveTraining = true
		r := e.aiActor.resident
		program := checkpointScript(w)
		suspendAt := func(pc int) {
			w.startResidentScript(e, program)
			r.script.pc = pc
			e = pauseByRoster(w, e)
		}

		suspendAt(2)
		e.char.EndEvents += ",999"
		if w.resumeResidentScript(e) || r.script != nil || r.scriptCheckpoint != nil {
			t.Fatal("a changed quest state must drop the checkpoint")
		}
		if dropped := historyKinds(e, "断点失效"); len(dropped) != 1 || !strings.Contains(dropped[0].Text, "任务进度已变化") {
			t.Fatalf("the drop must name the reason: %+v", dropped)
		}

		suspendAt(2)
		e.x += 30
		if w.resumeResidentScript(e) || r.scriptCheckpoint != nil {
			t.Fatal("a resident far from its checkpoint must not continue the script")
		}

		suspendAt(2)
		program.Code = append(program.Code, []string{"delay", "1"})
		if w.resumeResidentScript(e) || r.scriptCheckpoint != nil {
			t.Fatal("an edited program must not be resumed mid-way")
		}
		program.Code = program.Code[:5]

		suspendAt(2)
		*now = now.Add(3 * time.Hour)
		if w.resumeResidentScript(e) || r.scriptCheckpoint != nil {
			t.Fatal("an old checkpoint must start over")
		}

		// A busy resident keeps the checkpoint for a later step.
		suspendAt(2)
		e.party = &party{}
		if w.resumeResidentScript(e) || r.scriptCheckpoint == nil {
			t.Fatal("a temporary obstacle must keep the checkpoint")
		}
		e.party = nil
		if !w.resumeResidentScript(e) {
			t.Fatal("the checkpoint must continue once the obstacle is gone")
		}
		w.finishResidentScript(e, "测试结束", false)

		// A native quest that is already complete is not resumed.
		quest := &activities.Script{ID: "checkpoint-quest", Title: "断点任务", Category: "任务", Code: [][]string{{"activity", "hero-water-stone"}}}
		w.aiActors.scripts[quest.ID] = quest
		w.startResidentScript(e, quest)
		e = pauseByRoster(w, e)
		if r.scriptCheckpoint == nil || r.scriptCheckpoint.Resident.ActivityID != "hero-water-stone" {
			t.Fatalf("the quest run must keep a checkpoint: %+v", r.scriptCheckpoint)
		}
		e.char.EndEvents += ",56"
		if w.resumeResidentScript(e) || r.scriptCheckpoint != nil {
			t.Fatal("a completed quest must not be resumed")
		}
		if dropped := historyKinds(e, "断点失效"); !strings.Contains(dropped[len(dropped)-1].Text, "原生任务已完成") {
			t.Fatalf("the drop must say the quest is complete: %+v", dropped[len(dropped)-1])
		}
	})
}

// #657: a script interrupted again and again without progress goes back to
// the decision layer; progress in between starts the count again.
func TestResidentScriptRepeatedInterruptionsHandBack(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		w.aiActors.adaptiveTraining = true
		r := e.aiActor.resident
		program := checkpointScript(w)
		w.startResidentScript(e, program)
		r.script.pc = 1
		pauseAndCount := func(want int) {
			t.Helper()
			e = pauseByRoster(w, e)
			if got := r.scriptCheckpoint.Interruptions; got != want {
				t.Fatalf("interruption counted as %d, want %d", got, want)
			}
		}
		resume := func() {
			t.Helper()
			if !w.resumeResidentScript(e) {
				t.Fatalf("resume failed: %+v", historyKinds(e, "断点失效"))
			}
		}
		pauseAndCount(1)
		resume()
		pauseAndCount(2)
		resume()
		e.char.Exp += 10 // native progress between two interruptions restarts the count
		pauseAndCount(1)
		resume()
		pauseAndCount(2)
		resume()
		pauseAndCount(3)
		if !r.scriptCheckpoint.stalled() {
			t.Fatalf("the count must reach the handback: %d", r.scriptCheckpoint.Interruptions)
		}
		if w.resumeResidentScript(e) || r.script != nil || r.scriptCheckpoint != nil {
			t.Fatal("a stalled script must go back to the decision layer")
		}
		if !now.Before(r.decision.unavailable["activity:script"]) || len(historyKinds(e, "脚本交回决策")) != 1 {
			t.Fatalf("the handback must hold the script back for the decision point: %+v", r.decision.unavailable)
		}
		if outcome, ok := r.scriptExperience[program.ID]; !ok || outcome.Useful {
			t.Fatalf("the handback must remember the script as not useful for now: %+v", outcome)
		}
	})
}

// #657: the roster pauses idle residents first and lets a running script
// segment finish for a while; memory pressure still pauses it at once.
func TestRosterLetsARunningScriptSegmentFinish(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Fatal(err)
		}
		w.EnableResidentPacing()
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = now.Add(24 * time.Hour)
		program := checkpointScript(w)
		profiles := w.aiActors.profiles[aiCompanionProfiles : aiCompanionProfiles+3]
		for i, p := range profiles {
			e := w.placeAIActor(p, fishingVillage, 91+3*i, 90)
			if i < 2 {
				w.startResidentScript(e, program)
			}
		}
		a, b, idle := profiles[0], profiles[1], profiles[2]
		pace := w.residentPace
		pace.admissionLimit, pace.hostLimit = 2, 1
		w.adjustResidentAdmission()
		if a.suspended || b.suspended || !idle.suspended {
			t.Fatalf("the idle resident must yield first: %v %v %v", a.suspended, b.suspended, idle.suspended)
		}
		// Only script runners are left above the limit: they are held.
		pace.admissionLimit = 1
		w.adjustResidentAdmission()
		if a.suspended || b.suspended {
			t.Fatal("a running script must get time to finish its segment")
		}
		now = now.Add(residentScriptPauseGrace + time.Second)
		pace.admissionLimit = 1
		w.adjustResidentAdmission()
		paused := a
		if !a.suspended {
			paused = b
		}
		if a.suspended == b.suspended || paused.resident.scriptCheckpoint == nil {
			t.Fatalf("after the grace one runner is paused with its checkpoint: %v %v", a.suspended, b.suspended)
		}
		if w.aiActors.scriptResume.Deferred == 0 {
			t.Fatal("the deferral must be counted")
		}

		// Memory pressure does not wait.
		paused.suspended = false
		back := w.placeAIActor(paused, paused.char.Floor, paused.char.X, paused.char.Y)
		w.resumeResidentScript(back)
		if paused.resident.script == nil {
			t.Fatalf("setup: the runner must be back in its script: %+v", historyKinds(back, "断点失效"))
		}
		pace.memoryPressure, pace.admissionLimit = true, 1
		w.adjustResidentAdmission()
		if !a.suspended && !b.suspended {
			t.Fatal("memory pressure must pause a script runner at once")
		}
	})
}

// #657 replay: a resident whose script is blocked is not held in its slot,
// yields before an idle resident, and is ended rather than checkpointed, so
// it neither sits out the segment nor comes back to the same block.
func TestRosterDoesNotHoldABlockedScript(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Fatal(err)
		}
		w.EnableResidentPacing()
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = now.Add(24 * time.Hour)
		program := checkpointScript(w)
		profiles := w.aiActors.profiles[aiCompanionProfiles : aiCompanionProfiles+3]
		for i, p := range profiles {
			e := w.placeAIActor(p, fishingVillage, 91+3*i, 90)
			if i < 2 {
				w.startResidentScript(e, program)
			}
		}
		running, blocked, idle := profiles[0], profiles[1], profiles[2]
		w.residentActivityBlocked(blocked.entity, activities.Step{Plan: "断点测试", Task: "卡住"}, "测试阻塞")
		if w.residentRunsScript(blocked) != 0 || w.residentRunsScript(running) != 1 {
			t.Fatal("a blocked run must not count as a script worth protecting")
		}
		pace := w.residentPace
		pace.admissionLimit, pace.hostLimit = 1, 1
		w.adjustResidentAdmission()
		if running.suspended || !blocked.suspended || !idle.suspended {
			t.Fatalf("the blocked and idle residents yield, the running one is held: %v %v %v",
				running.suspended, blocked.suspended, idle.suspended)
		}
		if blocked.resident.script != nil || blocked.resident.scriptCheckpoint != nil {
			t.Fatal("a blocked run is ended at the pause, not kept as a checkpoint")
		}
		if w.aiActors.scriptResume.Suspended != 0 {
			t.Fatalf("aggregate counts: %+v", w.aiActors.scriptResume)
		}
		// The block ages out: the run counts as progressing again.
		now = now.Add(residentScriptBlockedWindow + time.Second)
		run := &residentScriptRun{residentScriptFrame: residentScriptFrame{script: program}, entryID: program.ID, blockedAt: now.Add(-residentScriptBlockedWindow - time.Second)}
		if !w.residentScriptProgressing(run) {
			t.Fatal("an old block must not keep a run unprotected")
		}
	})
}

// #659: a human's task interrupted by going offline is offered again at
// login; on confirmation it continues, and the stored copy is cleared.
func TestPlayerAssistTaskOffersCheckpointAfterReconnect(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "assist-checkpoint", 1000, 40, 40)
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	var started bool
	var detail string
	w.Do(func() {
		e := w.players[id]
		for _, plan := range residentActivities {
			if w.nativeActivityComplete(e, plan) || playerAssistNeedsPetConfirmation(e, plan) || len(w.playerAssistSpendItems(e, plan)) > 0 {
				continue
			}
			task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + plan.ID, Action: "start", ConfirmGold: true, GoldLimit: 500, ConfirmTicket: true})
			if task != nil {
				started = true
				break
			}
			detail = result.Detail
		}
	})
	if !started {
		t.Fatalf("no native quest could start for the test character: %s", detail)
	}
	var program string
	exChar(w, id, func(e *entity) { program, _ = e.assistTask.identity() })
	<-w.Leave(id, client)

	key := assistCheckpointKey(id)
	stored := func() string {
		w.Flush(5 * time.Second)
		raw, err := db.GetKV(context.Background(), key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if raw := stored(); !strings.Contains(raw, program) {
		t.Fatalf("the logout must store the task's checkpoint: %q", raw)
	}

	offer := func(client *fakeClient) *proto.AssistTaskStatus {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			w.Flush(time.Second)
			w.Do(func() {})
			for _, message := range client.take() {
				if status, ok := message.(*proto.AssistTaskStatus); ok && (status.State == "checkpoint" || status.State == "stopped") {
					return status
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		return nil
	}
	again := &fakeClient{}
	w.Enter(c, again)
	status := offer(again)
	if status == nil || status.State != "checkpoint" || status.ID != program || status.Step < 1 || status.Route ||
		!strings.Contains(status.Detail, "停在第") || !strings.Contains(status.Detail, "是否继续") {
		t.Fatalf("the login must offer the checkpoint: %+v", status)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || e.assistOffer != nil {
			t.Fatalf("the confirmed checkpoint must start the task again: %+v", e.assistTask)
		}
		if got, _ := e.assistTask.identity(); got != program || !e.assistTask.start.ConfirmTicket {
			t.Fatalf("the resumed task must be the same with the same confirmations: %q %+v", got, e.assistTask.start)
		}
	})
	if !slices.ContainsFunc(again.take(), func(message proto.Message) bool {
		status, ok := message.(*proto.AssistTaskStatus)
		return ok && status.State == "running" && strings.Contains(status.Detail, "继续")
	}) {
		t.Fatal("the panel must be told the task continues")
	}
	if raw := stored(); raw != "" {
		t.Fatalf("the answered checkpoint must be cleared: %q", raw)
	}

	// Declining clears it too.
	<-w.Leave(id, again)
	third := &fakeClient{}
	w.Enter(c, third)
	if status := offer(third); status == nil || status.State != "checkpoint" {
		t.Fatalf("the second logout must offer again: %+v", status)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "discard_checkpoint"})
	if raw := stored(); raw != "" {
		t.Fatalf("a declined checkpoint must be cleared: %q", raw)
	}
	<-w.Leave(id, third)
	if raw := stored(); raw != "" {
		t.Fatalf("a logout without a task must leave nothing: %q", raw)
	}
}

// #659: a panel route keeps its line on the server; an old checkpoint is
// not offered.
func TestPlayerRouteCheckpointAndStaleOffer(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "assist-route-checkpoint", 1000, 40, 40)
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "checkpoint", ID: "", Step: 3})
	<-w.Leave(id, client)
	w.Flush(5 * time.Second)
	waitStatus := func(client *fakeClient) *proto.AssistTaskStatus {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			w.Flush(time.Second)
			w.Do(func() {})
			if status, ok := find[*proto.AssistTaskStatus](client.take()); ok {
				return status
			}
			time.Sleep(20 * time.Millisecond)
		}
		return nil
	}
	again := &fakeClient{}
	w.Enter(c, again)
	status := waitStatus(again)
	if status == nil || status.State != "checkpoint" || !status.Route || status.Step != 3 || status.Title != "地图选点路线" {
		t.Fatalf("the route must be offered at its line: %+v", status)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "checkpoint", ID: "", Step: 3})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistOffer != nil || e.assistRouteResumed == nil || e.assistRoute == nil {
			t.Fatal("the route resume is answered on the panel; the server keeps following its line")
		}
	})
	<-w.Leave(id, again)
	w.Flush(5 * time.Second)

	// Make the stored checkpoint two days old.
	raw, _ := db.GetKV(context.Background(), assistCheckpointKey(id))
	var cp scriptCheckpoint
	if err := json.Unmarshal([]byte(raw), &cp); err != nil {
		t.Fatal(err)
	}
	cp.SavedAt = cp.SavedAt.Add(-48 * time.Hour)
	old, _ := json.Marshal(cp)
	if err := db.PutKV(context.Background(), assistCheckpointKey(id), string(old)); err != nil {
		t.Fatal(err)
	}
	third := &fakeClient{}
	w.Enter(c, third)
	if status := waitStatus(third); status == nil || status.State != "stopped" || !strings.Contains(status.Detail, "超过一天") {
		t.Fatalf("an old checkpoint must not be offered: %+v", status)
	}
}
