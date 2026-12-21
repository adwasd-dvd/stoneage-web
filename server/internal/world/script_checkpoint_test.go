package world

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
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

func TestResidentCheckpointExclusions(t *testing.T) {
	for _, p := range []*activities.Script{&residentFreightScript, &residentJiajiaFreightScript, &residentCaptureScript} {
		run := &residentScriptRun{residentScriptFrame: residentScriptFrame{script: p}, entryID: p.ID}
		if residentCheckpointExclusion(run) == "" {
			t.Errorf("missing exclusion for %s", p.ID)
		}
	}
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
		original := program.Code[2]
		program.Code[2] = []string{"delay", "999"}
		if w.resumeResidentScript(e) || r.script != nil || r.scriptCheckpoint != nil {
			t.Fatal("same ID and line count must not allow changed instructions to resume")
		}
		program.Code[2] = original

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

// #657: the roster picks whom to pause exactly as before, so a running
// script gets no extra slot time; a progressing run keeps its checkpoint,
// while a blocked one is ended at the pause rather than coming back to the
// same block.
func TestRosterPauseKeepsOnlyAProgressingScript(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Fatal(err)
		}
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = now.Add(24 * time.Hour)
		program := checkpointScript(w)
		profiles := w.aiActors.profiles[aiCompanionProfiles : aiCompanionProfiles+3]
		for i, p := range profiles {
			w.startResidentScript(w.placeAIActor(p, fishingVillage, 91+3*i, 90), program)
		}
		running, blocked, expired := profiles[0], profiles[1], profiles[2]
		for _, p := range []*aiActorProfile{blocked, expired} {
			w.residentActivityBlocked(p.entity, activities.Step{Plan: "断点测试", Task: "卡住"}, "测试阻塞")
		}
		if w.residentPauseExclusion(running.resident.script) != "" || w.residentPauseExclusion(blocked.resident.script) == "" {
			t.Fatal("a fresh task block must mark the run as stuck")
		}
		// Pause the two blocked runs one nanosecond apart across the retry cutoff.
		now = now.Add(residentScriptBlockedWindow - time.Nanosecond)
		for _, p := range profiles {
			if p == expired {
				now = now.Add(time.Nanosecond)
			}
			p.suspended = true
			w.removeAIActor(p)
		}
		for _, p := range []*aiActorProfile{running, expired} {
			if p.resident.scriptCheckpoint == nil || p.resident.script != nil {
				t.Errorf("a progressing run must keep its checkpoint (at retry cutoff: %t)", p == expired)
			}
		}
		if blocked.resident.script != nil || blocked.resident.scriptCheckpoint != nil {
			t.Fatal("a blocked run is ended at the pause, not kept as a checkpoint")
		}
		for p, want := range map[*aiActorProfile]string{running: "已记下断点", expired: "已记下断点", blocked: "居民下线，未保存断点（近期遇阻，暂缓重试）"} {
			if !slices.ContainsFunc(p.history, func(m aiActorMilestone) bool {
				return m.Kind == "脚本暂停" && strings.Contains(m.Text, want)
			}) {
				t.Errorf("missing roster history %q", want)
			}
		}
		if w.aiActors.scriptResume.Suspended != 2 {
			t.Fatalf("aggregate counts: %+v", w.aiActors.scriptResume)
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics during roster pause", n)
	}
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

	again := &fakeClient{}
	w.Enter(c, again)
	status := waitAssistCheckpointOffer(t, w, again)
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
	if status := waitAssistCheckpointOffer(t, w, third); status == nil || status.State != "checkpoint" {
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
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "checkpoint", ID: "", Step: 3, RouteHash: "4:0badf00d"})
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
	if status == nil || status.State != "checkpoint" || !status.Route || status.Step != 3 || status.Title != "地图选点路线" ||
		status.RouteHash != "4:0badf00d" {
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

// #659 (from the #660/#678 check): pressing 继续 while the campaign cannot
// start yet, here for a missing feather, keeps the checkpoint; once the
// feather is in the bag 继续 starts the campaign from the saved step.
func TestPlayerCheckpointSurvivesARefusedResume(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-checkpoint-refused", 2000, 91, 90)
	c.Hometown, c.Elder = 1, -1
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var cp *scriptCheckpoint
	w.Do(func() {
		e := w.players[id]
		cp = w.newScriptCheckpoint(e, caveCampaignID, caveCampaignTitle, 3)
		cp.Assist = &assistTaskResume{TrainingStep: -1,
			Command: proto.AssistTaskControl{Action: "start", ID: caveCampaignID, ConfirmTicket: true}}
		w.storeAssistCheckpoint(id, cp)
	})
	if t.Failed() {
		return
	}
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
	again := &fakeClient{}
	w.Enter(c, again)
	offered := func() *proto.AssistTaskStatus {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			w.Flush(time.Second)
			w.Do(func() {})
			for _, message := range again.take() {
				if status, ok := message.(*proto.AssistTaskStatus); ok && status.State == "checkpoint" {
					return status
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		return nil
	}
	if status := offered(); status == nil || status.ID != caveCampaignID || status.Step != 3 {
		t.Fatalf("the login must offer the checkpoint: %+v", status)
	}
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.char.Level = 100
		e.setEventDone(4)
		if entry := w.playerCaveCampaignEntry(e); entry.Reason == "" || !strings.Contains(entry.Reason, "羽毛") {
			t.Errorf("setup: the campaign must wait for a feather: %+v", entry)
		}
	})
	if t.Failed() {
		return
	}

	// No feather: the start is refused and the checkpoint stays.
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask != nil || e.assistOffer == nil || e.assistOffer.Program != caveCampaignID || !e.assistCheckpointStored {
			t.Fatalf("a refused resume must keep the offer: task=%v offer=%+v", e.assistTask, e.assistOffer)
		}
	})
	messages := again.take()
	if !slices.ContainsFunc(messages, func(message proto.Message) bool {
		status, ok := message.(*proto.AssistTaskStatus)
		return ok && status.State == "stopped" && strings.Contains(status.Detail, "羽毛")
	}) || !slices.ContainsFunc(messages, func(message proto.Message) bool {
		status, ok := message.(*proto.AssistTaskStatus)
		return ok && status.State == "checkpoint" && status.Step == 3
	}) {
		for _, message := range messages {
			t.Logf("%T %+v", message, message)
		}
		t.Fatal("the panel must name the feather and offer 继续 again")
	}
	if raw := stored(); !strings.Contains(raw, caveCampaignID) {
		t.Fatalf("a refused resume must keep the stored checkpoint: %q", raw)
	}

	// With the feathers bought, 继续 starts the campaign from the checkpoint.
	w.Do(func() {
		e := w.players[id]
		for _, floor := range []int{1400, 1400} {
			for _, def := range game.Items {
				if playerFeatherFits(e, def, floor) {
					w.addItem(e.inv, w.newItem(def))
					break
				}
			}
		}
		if entry := w.playerCaveCampaignEntry(e); entry.Reason != "" {
			t.Errorf("setup: the feathers must clear the campaign entry: %q", entry.Reason)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || e.assistTask.resumed.Step != 3 || e.assistOffer != nil {
			t.Fatalf("the checkpoint must resume once the feather is there: %+v", e.assistTask)
		}
		if got, _ := e.assistTask.identity(); got != caveCampaignID {
			t.Fatalf("the resumed task: %q", got)
		}
	})
	if raw := stored(); raw != "" {
		t.Fatalf("the resumed checkpoint must be cleared: %q", raw)
	}
}

// #659 (from the #660/#678 check): a resident whose quest step is short of a
// feather keeps its checkpoint and waits; with the feather it continues.
func TestResidentCheckpointWaitsForAFeather(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		w.aiActors.adaptiveTraining = true
		r := e.aiActor.resident
		e.char.Level = 110
		for _, event := range []int{4, 63} {
			e.setEventDone(event)
		}
		quest := &activities.Script{ID: "checkpoint-water-stone", Title: "断点涛之圣石", Category: "任务",
			Code: [][]string{{"activity", heroWaterStonePlan}}}
		w.aiActors.scripts[quest.ID] = quest
		w.startResidentScript(e, quest)
		e = pauseByRoster(w, e)
		if r.scriptCheckpoint == nil {
			t.Fatal("setup: the quest run must keep a checkpoint")
		}
		e.floor = 3000 // back at a village without the feather to map 1000
		var plan activities.Plan
		for _, p := range residentActivities {
			if p.ID == heroWaterStonePlan {
				plan = p
			}
		}
		if step, ok := w.residentActivityStep(e, plan); !ok || step.Lack == nil {
			t.Fatalf("setup: the step must be short of a feather: %+v", step)
		}
		if w.resumeResidentScript(e) || r.script != nil || r.scriptCheckpoint == nil {
			t.Fatal("a step short of a feather must keep the checkpoint and wait")
		}
		if len(historyKinds(e, "断点失效")) != 0 {
			t.Fatal("waiting for a feather is not a dropped checkpoint")
		}
		for _, def := range game.Items {
			if playerFeatherFits(e, def, 1000) {
				w.addItem(e.inv, w.newItem(def))
				break
			}
		}
		w.aiActors.activeScriptTrials = 6
		if w.resumeResidentScript(e) || r.scriptCheckpoint == nil {
			t.Fatal("even with the feather the quest must wait for a free slot")
		}
		w.aiActors.activeScriptTrials = 5
		if !w.resumeResidentScript(e) || r.script == nil || r.scriptCheckpoint != nil {
			t.Fatalf("with the feather the quest must continue: %+v", historyKinds(e, "断点失效"))
		}
	})
}

// #659 (from the #660/#678 check): a relog with the hero campaign at step 3
// and no feather to map 1000. 继续 is refused for the feather and the
// checkpoint survives; with the feather bought, 继续 resumes it.
func TestPlayerHeroCampaignCheckpointSurvivesAMissingFeather(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "hero-checkpoint-feather", 2000, 54, 92)
	c.Hometown = 1
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		cp := w.newScriptCheckpoint(e, heroCampaignID, heroCampaignTitle, 3)
		cp.Assist = &assistTaskResume{TrainingStep: -1, Command: proto.AssistTaskControl{Action: "start", ID: heroCampaignID,
			ConfirmTicket: true, ConfirmPet: true, ConfirmGold: true, GoldLimit: 50000}}
		w.storeAssistCheckpoint(id, cp)
	})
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
	again := &fakeClient{}
	w.Enter(c, again)
	deadline := time.Now().Add(5 * time.Second)
	for offered := false; !offered; {
		if time.Now().After(deadline) {
			t.Fatal("the login must offer the checkpoint")
		}
		w.Flush(time.Second)
		w.Do(func() {})
		offered = slices.ContainsFunc(again.take(), func(m proto.Message) bool {
			s, ok := m.(*proto.AssistTaskStatus)
			return ok && s.State == "checkpoint" && s.Step == 3
		})
	}
	var confirm proto.AssistTaskControl
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold, e.char.Hometown, e.char.Charm = 80, 80000, 1, 100
		for _, event := range []int{4, 63} {
			e.setEventDone(event)
		}
		w.addItem(e.inv, w.newItem(game.Items[2414]))
		entry := w.playerHeroCampaignEntry(e)
		if !strings.Contains(entry.Reason, "羽毛") {
			t.Errorf("setup: the campaign must wait for the feather to map 1000: %+v", entry)
		}
		confirm = proto.AssistTaskControl{Action: "start", ID: heroCampaignID, ConfirmItems: entry.MaterialIDs,
			ConfirmTicket: true, ConfirmPet: true, ConfirmGold: true, GoldLimit: entry.GoldBudget}
		e.assistOffer.Assist.Command = confirm // the confirmations the player gave before the logout
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask != nil || e.assistOffer == nil || e.assistOffer.Program != heroCampaignID {
			t.Fatalf("the refused resume must keep the checkpoint: task=%v offer=%v", e.assistTask, e.assistOffer)
		}
	})
	if raw := stored(); !strings.Contains(raw, heroCampaignID) {
		t.Fatalf("the stored checkpoint must survive: %q", raw)
	}
	w.Do(func() {
		e := w.players[id]
		for _, def := range game.Items {
			if playerFeatherFits(e, def, 1000) {
				w.addItem(e.inv, w.newItem(def))
				break
			}
		}
		if entry := w.playerHeroCampaignEntry(e); entry.Reason != "" {
			t.Errorf("setup: the feather must clear the entry: %q", entry.Reason)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || !e.assistTask.heroCampaign || e.assistTask.resumed == nil || e.assistTask.resumed.Step != 3 {
			t.Fatalf("with the feather the campaign must resume: %+v", e.assistTask)
		}
	})
	if raw := stored(); raw != "" {
		t.Fatalf("the resumed checkpoint must be cleared: %q", raw)
	}
}

// A deadline immediately after the flight must not replay a paid leg.
func TestResidentTransportDeadlineKeepsConsumedFeather(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.inv = &inventory{}
		def := game.Items[13043] // Ordinary Jaja feather, independent of the shopping budget.
		if def == nil {
			t.Fatal("missing ordinary village feather")
		}
		w.addItem(e.inv, w.newItem(def))
		w.addItem(e.inv, w.newItem(def))
		program.Category = "交通"
		program.Code = [][]string{{"useitem", "feather:3000"}, {"waitmap", "3000"}, {"end"}}
		w.startResidentScript(e, program)
		if !w.stepResidentScript(e) || r.script == nil || r.script.pc != 1 || e.floor != 3000 || w.countItem(e, def.ID) != 1 {
			t.Fatal("fixture must consume the first feather and reach Jaja")
		}
		*now = r.script.expires
		if !w.stepResidentScript(e) || r.script != nil || r.scriptCheckpoint == nil || !w.resumeResidentScript(e) || r.script.pc != 1 {
			t.Fatal("flight deadline must yield and restore the map wait")
		}
		for range 5 {
			if r.script == nil {
				break
			}
			*now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		if r.script != nil || w.countItem(e, def.ID) != 1 || len(historyKinds(e, "脚本结束")) != 1 {
			t.Fatal("resume should finish without spending a second feather")
		}
	})
}

func TestResidentTransportDeadlineNoRenewalWithoutProgress(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		w.aiActors.adaptiveTraining = true
		program := checkpointScript(w)
		program.Category = "交通"
		program.Code[2] = []string{"walkpos", "10", "20"}
		w.startResidentScript(e, program)
		r := e.aiActor.resident
		run := r.script
		run.pc = 2
		if w.suspendExpiredTransport(e, run) {
			t.Fatal("cursor change alone must not renew the slot")
		}
		run.assistEntry.X++
		run.blockedAt = *now
		if w.suspendExpiredTransport(e, run) {
			t.Fatal("recent blockage must not renew the slot")
		}
		run.blockedAt = time.Time{}
		*now = run.expires
		if !w.stepResidentScript(e) || !w.resumeResidentScript(e) {
			t.Fatal("expected one progressing checkpoint")
		}
		r.script.assistEntry.X++
		*now = r.script.expires
		w.stepResidentScript(e)
		if r.script != nil || r.scriptCheckpoint != nil || w.resumeResidentScript(e) || w.aiActors.activeScriptTrials != 0 {
			t.Fatal("motion at the same cursor must not buy another slot")
		}
	})
}

// A route's destination category does not decide whether it can resume a walk.
func TestResidentRouteDeadlineUsesCompiledWalk(t *testing.T) {
	for _, category := range []string{"抓宠", "素材"} {
		t.Run(category, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := decisionResident(t, w, "")
				w.aiActors.adaptiveTraining = true
				p := contractProgram(e, activities.ContractRequires{})
				p.Category = category
				p.Code = [][]string{{"waitmap", strconv.Itoa(e.floor)}, {"walkpos", strconv.Itoa(e.x), strconv.Itoa(e.y)}, {"end"}}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				w.startResidentScript(e, p)
				r := e.aiActor.resident
				run := r.script
				run.pc = 1
				run.assistEntry.X++
				*now = run.expires
				if w.suspendExpiredTransport(e, run) {
					t.Fatal("an arbitrary hunt or gathering program must not renew")
				}
				w.importedAssistRoutes = make(map[string]residentTrainingDestination)
				w.loadScript2AssistRoutes([]*activities.Script{p})
				if !w.stepResidentScript(e) || r.script != nil || r.scriptCheckpoint == nil || w.aiActors.activeScriptTrials != 0 {
					t.Fatal("a verified walk must yield its trial slot and save a checkpoint")
				}
				if !w.resumeResidentScript(e) || r.script.pc != 1 {
					t.Fatal("did not resume at the original walk")
				}
				for range 4 {
					if r.script == nil {
						break
					}
					*now = now.Add(time.Second)
					w.stepResidentScript(e)
				}
				if r.script != nil || r.scriptCheckpoint != nil || len(historyKinds(e, "脚本结束")) != 1 || w.aiActors.activeScriptTrials != 0 {
					t.Fatal("route did not finish exactly once")
				}
			})
		})
	}
}

func waitAssistCheckpointOffer(t *testing.T, w *World, client *fakeClient) *proto.AssistTaskStatus {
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

func TestResidentScriptCheckpointPatrolScope(t *testing.T) {
	for _, mode := range []string{"legacy", "other map", "stopped", "fast", "protect"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, _, _ := decisionResident(t, w, "")
				w.aiActors.adaptiveTraining = true
				r := e.aiActor.resident
				w.startResidentScript(e, checkpointScript(w))
				run := r.script
				point := activities.Point{e.x + 1, e.y}
				run.pc, run.patrolFloor, run.patrolPoint = 2, e.floor, point
				switch mode {
				case "legacy":
					run.walk, run.patrolFloor = true, 0
				case "other map":
					run.walk = true
					run.patrolFloor++
				case "fast":
					run.fast = true
				case "protect":
					run.protect = true
				}
				e = pauseByRoster(w, e)
				cp := r.scriptCheckpoint
				want := mode == "fast" || mode == "protect"
				if cp == nil || cp.Resident == nil || (cp.Resident.PatrolPoint != nil) != want {
					t.Fatalf("unexpected saved patrol for %s", mode)
				}
				if !w.resumeResidentScript(e) {
					t.Fatal("resume failed")
				}
				if want {
					if r.script.patrolFloor != e.floor || r.script.patrolPoint != point {
						t.Fatal("lost patrol anchor")
					}
				} else if r.script.patrolFloor != 0 || r.script.patrolPoint != (activities.Point{}) {
					t.Fatal("invented a patrol anchor")
				}
			})
		})
	}
}
