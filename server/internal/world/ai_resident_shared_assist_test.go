package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// sharedAssistResidentFixture places a resident and gives the plan layer an
// imported walk-only program that the shared executor runs.
func sharedAssistResidentFixture(t *testing.T, w *World) (*aiActorProfile, *entity, *activities.Script) {
	t.Helper()
	return sharedAssistResidentRoster(t, w, 1, 0)
}

func sharedAssistResidentRoster(t *testing.T, w *World, residents, slot int) (*aiActorProfile, *entity, *activities.Script) {
	t.Helper()
	e, program := newSharedAssistWalk(t, w, residents, slot)
	w.importedAssistRoutes = map[string]residentTrainingDestination{}
	w.assistPrograms = []*activities.Script{program}
	w.loadScript2AssistRoutes(w.assistPrograms)
	if !w.residentSharedAssistProgram(program) {
		t.Fatal("walk-only program did not open to the shared executor")
	}
	w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
	w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: program, anchor: program.Anchor, trial: residentScriptTrialReady(program)}}}
	return e.aiActor, e, program
}

// Build the walk without registering it so callers can exercise the catalog loader.
func newSharedAssistWalk(t *testing.T, w *World, residents, slot int) (*entity, *activities.Script) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, residents); err != nil {
		t.Fatal(err)
	}
	w.aiActors.nextTick = w.now().Add(time.Hour)
	w.RecordAIHistory = true
	p := w.aiActors.profiles[aiCompanionProfiles+slot]
	e := w.placeAIActor(p, 10006, 25, 50)
	if e == nil {
		t.Fatal("could not place resident")
	}
	prepareSharedAssistResident(w, e)
	f := w.game.Floors[e.floor]
	var to activities.Point
	for d := 3; d <= 8 && to == (activities.Point{}); d++ {
		for _, c := range []activities.Point{{e.x + d, e.y}, {e.x - d, e.y}, {e.x, e.y + d}, {e.x, e.y - d}} {
			if _, warp := w.game.WarpAt(e.floor, c[0], c[1]); !warp && w.game.Tiles.Walkable(f, c[0], c[1]) &&
				len(w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: c[0], y: c[1]}, 20)) > 0 {
				to = c
				break
			}
		}
	}
	if to == (activities.Point{}) {
		t.Fatal("no walkable target near the resident")
	}
	from := activities.Point{e.x, e.y}
	program := &activities.Script{ID: "s2-resident-shared", Title: "居民共用辅助测试", Category: "练级", Floor: e.floor,
		Anchor: from, Entries: []activities.ScriptEntry{{Floor: e.floor, Anchor: from}},
		Code: [][]string{{"waitmap", itoa(e.floor), "3"}, {"walkpos", itoa(from[0]), itoa(from[1])},
			{"set", "自动逃跑", "1"}, {"walkpos", itoa(to[0]), itoa(to[1])}, {"end"}},
		Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{
			At: &activities.ContractPlace{Floor: e.floor, Anchor: from}},
			Produces: activities.ContractProduces{At: &activities.ContractPlace{Floor: e.floor, Anchor: to}}}}
	return e, program
}

func prepareSharedAssistResident(w *World, e *entity) {
	e.char.Level, e.char.HP = 30, -1
	maxHP, maxMP := w.maxHPMP(e)
	e.char.HP, e.char.MP = maxHP, maxMP
	e.pets.Battle, e.pets.Ride = -1, -1
	e.inv = &inventory{}
	e.noenemy = 1 << 30
}

func residentHistoryCount(p *aiActorProfile, title string) int {
	count := 0
	for _, m := range p.history {
		if strings.HasPrefix(m.Kind, "辅助") && strings.HasPrefix(m.Text, title) {
			count++
		}
	}
	return count
}

// The plan layer starts the shared executor through the script bid. With
// nothing to heal with, a low-HP pause comes back to the plan layer: the
// task stops, its history is written once, and it never resumes.
func TestResidentPlanHandsBackSharedAssistWithoutSupplies(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e, program := sharedAssistResidentFixture(t, w)
		r := p.resident
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("plan layer did not start the program")
		}
		run := r.sharedAssist
		if run == nil || r.script != nil || e.assistTask == nil || e.assistTask != run.task {
			t.Fatalf("program must run in the shared executor, not the resident script runner: run=%v script=%v", run, r.script)
		}
		w.stepAIResident(e)
		if r.sharedAssist != run || e.assistTask != run.task {
			t.Fatal("a running task must keep the resident")
		}

		maxHP, _ := w.maxHPMP(e)
		e.char.HP, e.char.MP = maxHP/5, 0
		w.tickPlayerAssistTasks()
		paused := run.task.result()
		if paused.State != assistTaskPaused || paused.Reason != assistReasonPlayerHP {
			t.Fatalf("expected a low-HP pause without supplies: %+v", paused)
		}
		if w.residentCanFieldRecover(e) {
			t.Fatal("fixture resident must have no field recovery")
		}
		w.stepAIResident(e)
		if r.sharedAssist != nil || e.assistTask != nil {
			t.Fatal("plan layer did not take the resident back")
		}
		if got := run.task.result(); got.State != assistTaskFailed || got.Reason != assistReasonStopped {
			t.Errorf("handed back task must keep a stopped terminal result: %+v", got)
		}
		if r.sharedAssistHandback.id != program.ID || r.sharedAssistHandback.reason != assistReasonPlayerHP {
			t.Errorf("plan layer did not learn the pause reason: %+v", r.sharedAssistHandback)
		}
		if n := residentHistoryCount(p, program.Title); n != 1 {
			t.Errorf("handback wrote %d history entries, want 1", n)
		}
		for _, m := range p.history {
			if strings.HasPrefix(m.Text, program.Title) && (m.Kind != "辅助交回" || !strings.Contains(m.Text, "缺少补给")) {
				t.Errorf("unexpected handback entry: %+v", m)
			}
		}

		// Recovery afterwards neither resumes the old task nor writes again.
		e.char.HP = maxHP
		for range 3 {
			w.tickPlayerAssistTasks()
			w.stepAIResident(e)
		}
		if run.task.result().Reason != assistReasonStopped || e.assistTask == run.task {
			t.Error("handed back task resumed")
		}
		if w.cancelResidentSharedAssist(e, run, "重复取消") {
			t.Error("a closed hold canceled again")
		}
		if n := residentHistoryCount(p, program.Title); n != 1 {
			t.Errorf("history written %d times after handback, want 1", n)
		}
		if r.lastScript != program.ID || !w.now().Before(r.lastScriptUntil) {
			t.Error("handback must keep the plan layer from restarting the same program at once")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("resident shared assist panicked")
	}
}

// A resident with medicine keeps the executor through the pause: it heals
// and continues by itself.
func TestResidentPlanKeepsSharedAssistWhileSuppliesLast(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		p, e, program := sharedAssistResidentFixture(t, w)
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("plan layer did not start the program")
		}
		run := p.resident.sharedAssist
		for id := range game.Items {
			if d := game.Items[id]; d != nil && d.UseFunc == "ITEM_useRecovery" {
				e.inv[data.EquipSlots] = w.newItem(d)
				if w.residentCanFieldRecover(e) {
					break
				}
				e.inv[data.EquipSlots] = nil
			}
		}
		if e.inv[data.EquipSlots] == nil {
			t.Fatal("no field recovery item usable by the default policy")
		}
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP / 5
		run.task.state, run.task.reason = "paused", assistReasonPlayerHP
		run.task.resume = assistResumeCondition{encounterHP: 80}
		if !w.stepResidentSharedAssist(e) || p.resident.sharedAssist != run || e.assistTask != run.task {
			t.Error("a recoverable pause with supplies must stay with the executor")
		}
		if !w.stepResidentSharedAssist(e) || w.aiActors.scriptHelp.Routing != (scriptHelpRouting{SharedWaits: 1}) {
			t.Errorf("repeated wait counted: %+v", w.aiActors.scriptHelp)
		}
		// The executor resumes and pauses again before the resident polls it.
		w.resumePlayerAssistTask(e, run.task, "recovered")
		w.pausePlayerAssistUntil(e, assistReasonPlayerHP, "low HP", assistResumeCondition{encounterHP: 80})
		if !w.stepResidentSharedAssist(e) || !w.stepResidentSharedAssist(e) || w.aiActors.scriptHelp.Routing != (scriptHelpRouting{SharedWaits: 2}) {
			t.Errorf("second pause was lost or counted twice: %+v", w.aiActors.scriptHelp)
		}
		if n := residentHistoryCount(p, program.Title); n != 0 {
			t.Errorf("history written while the task still runs: %d", n)
		}
	})
}

// A resident that leaves stops its task and writes history once. A cancel
// still holding the old task afterwards is dropped: it is not retried and it
// leaves the new task alone.
func TestResidentPlanDropsStaleSharedAssistCancel(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e, program := sharedAssistResidentFixture(t, w)
		r := p.resident
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("plan layer did not start the program")
		}
		old := r.sharedAssist
		w.removeAIActor(p)
		if r.sharedAssist != nil || old.task.result().Reason != assistReasonStopped {
			t.Fatalf("leaving must stop the task: %+v", old.task.result())
		}
		if n := residentHistoryCount(p, program.Title); n != 1 {
			t.Fatalf("leaving wrote %d history entries, want 1", n)
		}

		next := w.placeAIActor(p, 10006, 25, 50)
		if next == nil || next == e {
			t.Fatal("could not place the resident again")
		}
		prepareSharedAssistResident(w, next)
		r.lastScript, r.lastScriptUntil, r.nextScriptTrial = "", time.Time{}, time.Time{}
		if !w.runResidentScoredAction(next, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("plan layer did not start a new task")
		}
		current := r.sharedAssist
		if current == nil || current == old || next.assistTask != current.task {
			t.Fatal("new task did not start")
		}
		for _, holder := range []*entity{e, next} {
			if w.cancelResidentSharedAssist(holder, old, "旧的取消请求") {
				t.Error("a stale cancel stopped something")
			}
		}
		if r.sharedAssist != current || next.assistTask != current.task || current.task.result().State != assistTaskRunning {
			t.Errorf("stale cancel disturbed the new task: %+v", current.task.result())
		}
		if n := residentHistoryCount(p, program.Title); n != 1 {
			t.Errorf("stale cancel wrote history: %d entries", n)
		}
		if !w.stepResidentSharedAssist(next) {
			t.Error("new task lost the resident")
		}
		// The new task still runs to its end through the regular ticks.
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 60 {
			if r.sharedAssist == nil {
				break
			}
			now = now.Add(500 * time.Millisecond)
			next.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			w.stepResidentSharedAssist(next)
		}
		if r.sharedAssist != nil || current.task.result().State != assistTaskCompleted {
			t.Errorf("new task did not complete: %+v", current.task.result())
		}
		if n := residentHistoryCount(p, program.Title); n != 2 || p.history[len(p.history)-1].Kind != "辅助完成" {
			t.Errorf("completion must add one entry: %d", n)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("resident shared assist panicked")
	}
}

// Handback depends on what the pause waits for, not on supplies alone: a
// busy pause without medicine waits for the interaction and continues, and
// only hands back past its own limit; a pet condition goes back to the plan
// layer at once even with medicine in the bag.
func TestResidentPlanHandbackFollowsPauseKind(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		p, e, program := sharedAssistResidentFixture(t, w)
		r := p.resident
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("plan layer did not start the program")
		}
		run := r.sharedAssist
		if w.residentCanFieldRecover(e) {
			t.Fatal("fixture resident must have no field recovery")
		}
		w.pausePlayerAssistUntil(e, assistReasonBusy, "等待交互结束", assistResumeCondition{free: true})
		if !w.stepResidentSharedAssist(e) || r.sharedAssist != run {
			t.Fatal("a busy pause without medicine must stay with the executor")
		}
		w.tickPlayerAssistTasks()
		if got := run.task.result(); got.State != assistTaskRunning {
			t.Fatalf("busy pause did not continue once free: %+v", got)
		}
		if !w.stepResidentSharedAssist(e) || residentHistoryCount(p, program.Title) != 0 {
			t.Fatal("a resumed task must keep the resident without history")
		}

		// A busy pause that never clears goes back after its limit.
		w.pausePlayerAssistUntil(e, assistReasonBusy, "等待交互结束", assistResumeCondition{free: true})
		w.stepResidentSharedAssist(e)
		now = now.Add(residentSharedAssistBusyPatience)
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || r.sharedAssistHandback.reason != assistReasonBusy {
			t.Fatalf("a stuck busy pause must hand back: %+v", r.sharedAssistHandback)
		}
		if n := residentHistoryCount(p, program.Title); n != 1 {
			t.Errorf("busy handback wrote %d entries, want 1", n)
		}

		// With medicine, a pet condition still goes back to the plan layer.
		r.lastScript, r.lastScriptUntil, r.nextScriptTrial = "", time.Time{}, time.Time{}
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("plan layer did not start the program again")
		}
		// The task's default policy uses medicine.
		for id := range game.Items {
			if d := game.Items[id]; d != nil && d.UseFunc == "ITEM_useRecovery" {
				e.inv[data.EquipSlots] = w.newItem(d)
				if w.residentCanFieldRecover(e) {
					break
				}
				e.inv[data.EquipSlots] = nil
			}
		}
		if e.inv[data.EquipSlots] == nil {
			t.Fatal("no field recovery item usable by the default policy")
		}
		next := r.sharedAssist
		w.pausePlayerAssistUntil(e, assistReasonPetRequired, "出战宠物不符合路线条件",
			assistResumeCondition{petRoute: &activities.NativeRoute{ID: program.ID}})
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || e.assistTask != nil {
			t.Fatal("a pet condition must hand back even with medicine")
		}
		if r.sharedAssistHandback.reason != assistReasonPetRequired || next.task.result().Reason != assistReasonStopped {
			t.Errorf("pet handback lost its reason: %+v %+v", r.sharedAssistHandback, next.task.result())
		}
		last := p.history[len(p.history)-1]
		if last.Kind != "辅助交回" || !strings.Contains(last.Text, "出战宠物") || residentHistoryCount(p, program.Title) != 2 {
			t.Errorf("pet handback entry: %+v", last)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("resident shared assist panicked")
	}
}

func TestScriptHelpPreflightRouting(t *testing.T) {
	for _, gate := range []bool{false, true} {
		w, _, _ := setup(t)
		w.Do(func() {
			p, e, program := sharedAssistResidentFixture(t, w)
			if !w.startResidentSharedAssist(e, program.ID, program.Title) {
				t.Error("start failed")
				return
			}
			task := p.resident.sharedAssist.task
			task.state, task.reason = "paused", assistReasonUser
			want := scriptHelpRouting{SharedUnclassified: 1}
			if gate {
				task.reason = assistReasonWarpTime
				want = scriptHelpRouting{SharedGatePauses: 1}
			}
			if w.stepResidentSharedAssist(e) || w.aiActors.scriptHelp != (ScriptHelpStatus{Routing: want}) {
				t.Errorf("unexpected preflight %+v", w.aiActors.scriptHelp)
			}
		})
		if w.Panics() != 0 {
			t.Fatal("recovered panic")
		}
	}
}
