package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestCareScriptsDeclareContracts(t *testing.T) {
	for _, script := range careScripts {
		c := script.Contract
		if c == nil || c.Status != activities.ContractPending || script.Category == "" || len(script.Code) != 1 {
			t.Fatalf("%s: care scripts are standard programs with a pending contract: %+v", script.ID, script)
		}
		if careScriptFor(careScriptKind(script.ID)) != script {
			t.Errorf("%s: id does not round-trip to its kind", script.ID)
		}
	}
	if p := clinicCareScript.Contract.Produces; p.CharHPPercent != 100 || p.Pet == nil || p.Pet.HPPercent != 100 {
		t.Errorf("the clinic must declare a full recovery: %+v", p)
	}
	if p := charmCareScript.Contract.Produces; p.Charm != 5 {
		t.Errorf("one stylist visit adds 5 charm: %+v", p)
	}
	// A planner chaining care into a composite keeps the declared outputs.
	composite := activities.CombineContracts([]*activities.ScriptContract{clinicCareScript.Contract, charmCareScript.Contract})
	if composite.Produces.CharHPPercent != 100 || composite.Produces.Charm != 5 || composite.Produces.Pet == nil {
		t.Errorf("composite lost the care outputs: %+v", composite.Produces)
	}
	if careScriptKind("native-unknown") != 0 {
		t.Error("unknown ids are not care scripts")
	}
}

// runCareTask ticks the shared executor until the task ends.
func runCareTask(t *testing.T, w *World, e *entity, now *time.Time) {
	t.Helper()
	for range 600 {
		if e.assistTask == nil {
			return
		}
		*now = now.Add(time.Second)
		if residentPacesTask(e, e.assistTask) {
			w.stepResidentSharedAssist(e)
		} else {
			w.tickPlayerAssistTasks()
		}
	}
	t.Fatalf("care task did not end: state=%q detail=%q floor=%d (%d,%d)", e.assistTask.state, e.assistTask.detail, e.floor, e.x, e.y)
}

func TestPlayerRunsCareScriptsFromAssistPanel(t *testing.T) {
	w, db, _ := setup(t)
	door := fishingCircuit.enterClinic[0]
	c := newChar(t, db, "care-panel", fishingVillage, door.x-3, door.y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	now := time.Now()
	exChar(w, id, func(e *entity) {
		now = w.now()
		w.now = func() time.Time { return now }
		e.char.Level, e.char.Gold, e.char.Charm = 30, 100000, 50
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP / 3
	})
	client.take()
	w.AssistCatalog(id)
	exChar(w, id, func(e *entity) {
		maxHP, _ := w.maxHPMP(e)
		var clinic, charm proto.AssistScript
		for _, message := range client.take() {
			if catalog, ok := message.(*proto.AssistCatalog); ok {
				for _, entry := range catalog.Scripts {
					switch entry.ID {
					case clinicCareScript.ID:
						clinic = entry
					case charmCareScript.ID:
						charm = entry
					}
				}
			}
		}
		if clinic.ID == "" || charm.ID == "" || clinic.Reason != "" || charm.Reason != "" || !clinic.Native ||
			clinic.Contract != "契约"+activities.ContractPending || clinic.GoldBudget <= 0 || charm.GoldBudget <= 0 {
			t.Fatalf("panel must list both runnable care scripts: clinic=%+v charm=%+v", clinic, charm)
		}
		quote := clinic.GoldBudget
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: clinicCareScript.ID, ConfirmGold: true, GoldLimit: quote})
		if task == nil || result.State != assistTaskRunning || task.care == nil {
			t.Fatalf("clinic script did not start: %+v", result)
		}
		runCareTask(t, w, e, &now)
		if res := task.result(); res.State != assistTaskCompleted || e.floor != fishingClinic || e.char.HP >= 0 && e.char.HP < maxHP ||
			e.char.Gold != 100000-quote {
			t.Fatalf("clinic script: %+v floor=%d hp=%d/%d gold=%d quote=%d", res, e.floor, e.char.HP, maxHP, e.char.Gold, quote)
		}

		// Two treatments confirmed: the script stops when the budget is used.
		first := charmCost(&e.char)
		next := e.char
		next.Charm += 5
		limit := first + charmCost(&next)
		gold := e.char.Gold
		task, result = w.startAssistTask(e, proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: limit})
		if task == nil {
			t.Fatalf("charm script did not start: %+v", result)
		}
		runCareTask(t, w, e, &now)
		if res := task.result(); res.State != assistTaskCompleted || e.char.Charm != 60 || e.char.Gold != gold-limit ||
			!strings.Contains(res.Detail, "额度用完") {
			t.Fatalf("charm script: %+v charm=%d spent=%d limit=%d", res, e.char.Charm, gold-e.char.Gold, limit)
		}
		if _, result := w.startAssistTask(e, proto.AssistTaskControl{ID: charmCareScript.ID}); result.Reason != assistReasonBudget {
			t.Errorf("an unconfirmed fee must be refused: %+v", result)
		}
	})
}

func TestPlayerCharmCatalogFirstFeeBoundary(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "charm-fee", fishingClinic, 10, 10)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)

	for _, balance := range []int{199, 200} {
		exChar(w, id, func(e *entity) {
			e.char.Level, e.char.Charm, e.char.Trans, e.char.Gold = 1, 60, 0, balance
			if w.careStylist(w.fishingResidentCircuit()) == nil || charmCost(&e.char) != 200 {
				t.Error("fixture must have a stylist and a native first fee of 200")
			}
		})
		if t.Failed() {
			return
		}
		client.take()
		w.AssistCatalog(id)
		exChar(w, id, func(e *entity) {
			var entry proto.AssistScript
			for _, message := range client.take() {
				if catalog, ok := message.(*proto.AssistCatalog); ok {
					for _, script := range catalog.Scripts {
						if script.ID == charmCareScript.ID {
							entry = script
						}
					}
				}
			}
			if entry.ID != charmCareScript.ID {
				t.Error("charm script missing from catalog")
				return
			}
			command := proto.AssistTaskControl{ID: entry.ID, GoldLimit: 200}
			if balance == 199 {
				const reason = "美容一次需要 200 石币，还缺 1 石币"
				if entry.Reason != reason || len(entry.Missing) != 1 || entry.Missing[0] != reason || entry.GoldBudget != 0 {
					t.Errorf("wrong catalog prerequisite at 199: %+v", entry)
				}
				command.ConfirmGold = true
				if _, result := w.startAssistTask(e, command); result.Reason != assistReasonBudget {
					t.Errorf("confirmed request above current balance must fail: %+v", result)
				}
			} else {
				if entry.Reason != "" || len(entry.Missing) != 0 || entry.GoldBudget != 200 {
					t.Errorf("wrong catalog quote at 200: %+v", entry)
				}
				if _, result := w.startAssistTask(e, command); result.Reason != assistReasonBudget {
					t.Errorf("unconfirmed request must fail: %+v", result)
				}
				if e.char.Gold != balance || e.char.Charm != 60 {
					t.Error("unconfirmed start changed balance or charm")
				}
				command.ConfirmGold = true
				task, result := w.startAssistTask(e, command)
				if task == nil || result.State != assistTaskRunning || task.goldRemaining != 200 {
					t.Errorf("confirmed native quote must start: %+v", result)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				runCareTask(t, w, e, &now)
				if task.result().State != assistTaskCompleted || e.char.Gold != 0 || e.char.Charm != 65 {
					t.Errorf("exact fee must buy one native treatment: %+v", task.result())
				}
				return
			}
			if e.char.Gold != balance || e.char.Charm != 60 {
				t.Error("rejected start changed balance or charm")
			}
		})
		if t.Failed() {
			return
		}
	}
}

func TestCareScriptRefusesAwayFromVillage(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "care-away", fishingOutskirts, 300, 300)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		if entry := w.playerCareEntry(e, careClinic); entry.Reason == "" || len(entry.Missing) != 1 {
			t.Errorf("away from a village the clinic is not runnable: %+v", entry)
		}
		if task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: clinicCareScript.ID}); task != nil || result.Reason != assistReasonUnavailable {
			t.Errorf("start must be refused: %+v", result)
		}
	})
}

func TestResidentReturnUsesClinicScript(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		door := r.circuit.enterClinic[r.doorOffset]
		e := w.placeAIActor(p, fishingVillage, door.x-2, door.y)
		e.char.Level, e.char.Gold = 20, 5000
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP / 2
		r.returning, r.clinicVisited = true, false
		sawScript := false
		for range 400 {
			if r.clinicVisited {
				break
			}
			now = now.Add(time.Second)
			p.nextStep = now
			w.stepAIResident(e)
			if e.assistTask != nil && e.assistTask.care != nil && e.assistTask.care.kind == careClinic {
				sawScript = true
			}
			w.tickPlayerAssistTasks()
		}
		if !sawScript || !r.clinicVisited || r.sharedAssist != nil || e.char.HP >= 0 && e.char.HP < maxHP || e.char.Gold >= 5000 {
			t.Fatalf("returning resident should be treated by the clinic script: script=%v visited=%v hp=%d/%d gold=%d floor=%d",
				sawScript, r.clinicVisited, e.char.HP, maxHP, e.char.Gold, e.floor)
		}
		if !slices.ContainsFunc(p.history, func(m aiActorMilestone) bool { return m.Kind == "治疗" }) {
			t.Error("the treatment should stay in the resident's history")
		}
	})
}

func TestResidentCareScriptStopsWhenStuck(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		e := w.placeAIActor(p, fishingClinic, 11, 10)
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP / 2
		if !w.startResidentClinicScript(e) || r.sharedAssist == nil {
			t.Fatal("clinic script did not start")
		}
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "测试：路被挡住")
		if w.stepResidentSharedAssist(e) || e.assistTask != nil || r.sharedAssist != nil || !r.clinicVisited {
			t.Fatal("a paused care script waiting for a decision must end and hand back to the planner")
		}

		e.char.Charm = 10
		r.clinicVisited = false
		command := proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: e.char.Gold}
		run, _ := w.holdResidentAssist(e, command, charmCareScript.Title)
		if run == nil {
			e.char.Gold = 100000
			command.GoldLimit = e.char.Gold
			run, _ = w.holdResidentAssist(e, command, charmCareScript.Title)
		}
		if run == nil || run.care != careCharm {
			t.Fatal("charm script did not start")
		}
		// The limit is exact: one nanosecond short the script still runs,
		// at careMaxRun it ends.
		now = run.task.care.started.Add(careMaxRun - time.Nanosecond)
		run.task.retryAt = now.Add(time.Hour) // hold the executor still
		if !w.stepResidentSharedAssist(e) || r.sharedAssist != run || e.assistTask != run.task {
			t.Fatal("a charm script short of careMaxRun must keep running")
		}
		now = run.task.care.started.Add(careMaxRun)
		if w.stepResidentSharedAssist(e) || e.assistTask != nil || r.sharedAssist != nil || !r.nextCharmCare.Equal(now.Add(3*time.Minute)) {
			t.Error("a charm script at careMaxRun must end with a retry delay")
		}
		if got := run.task.result(); got.State != assistTaskFailed || !run.closed {
			t.Errorf("overlong charm script kept a live result: %+v closed=%v", got, run.closed)
		}
	})
}

func TestPlayerStartsClinicFromOutskirtsDoorWithoutFeeBudget(t *testing.T) {
	w, db, game := setup(t)
	door := fishingCircuit.returnVillage[0]
	c := newChar(t, db, "care-door", fishingOutskirts, door.x+4, door.y)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		now := w.now()
		w.now = func() time.Time { return now }
		e.char.Level, e.char.Gold = 30, 100000
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP / 3
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.HP = 1
		e.pets.Pets[0], e.pets.Battle = pet, 0
		if entry := w.playerCareEntry(e, careClinic); entry.Reason != "" || entry.GoldBudget <= 0 {
			t.Fatalf("a player within 18 tiles of the outskirts door can start the clinic: %+v", entry)
		}
		// Fees not confirmed: the pets are healed for free, the character
		// is not, and the run does not end as done.
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: clinicCareScript.ID})
		if task == nil {
			t.Fatalf("clinic script did not start from the outskirts door: %+v", result)
		}
		runCareTask(t, w, e, &now)
		res := task.result()
		if e.floor != fishingClinic || pet.HP != w.petMaxHP(pet) || e.char.HP != maxHP/3 || e.char.Gold != 100000 {
			t.Fatalf("expected a free pet heal only: floor=%d pet=%d/%d hp=%d gold=%d", e.floor, pet.HP, w.petMaxHP(pet), e.char.HP, e.char.Gold)
		}
		if res.State != assistTaskFailed || res.Reason != assistReasonBudget || !strings.Contains(res.Detail, "宠物已回复") {
			t.Errorf("an unpaid character treatment must not report the contract as done: %+v", res)
		}
	})
}

func TestPlayerClinicWithOnlyMPMissingAndNoBudgetIsNotDone(t *testing.T) {
	w, db, _ := setup(t)
	nurse := fishingCircuit.nurse
	c := newChar(t, db, "care-mp", fishingClinic, nurse.x, nurse.y)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		now := w.now()
		w.now = func() time.Time { return now }
		e.char.Level, e.char.Gold = 30, 100000
		e.char.HP = -1
		_, maxMP := w.maxHPMP(e)
		if maxMP == 0 {
			t.Skip("test character has no MP")
		}
		e.char.MP = 0
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: clinicCareScript.ID})
		if task == nil {
			t.Fatalf("clinic script did not start: %+v", result)
		}
		runCareTask(t, w, e, &now)
		res := task.result()
		if e.char.MP != 0 || e.char.Gold != 100000 {
			t.Fatalf("no fee was confirmed: mp=%d gold=%d", e.char.MP, e.char.Gold)
		}
		if res.State != assistTaskFailed || res.Reason != assistReasonBudget || !strings.Contains(res.Detail, "气力") {
			t.Errorf("unpaid MP must end with the budget reason, not done: %+v", res)
		}
	})
}

func TestResidentCareScriptCutOffByRespawnIsRetried(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		door := r.circuit.enterClinic[r.doorOffset]
		e := w.placeAIActor(p, fishingVillage, door.x-2, door.y)
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP / 2
		r.returning, r.clinicVisited = true, false
		if !w.startResidentClinicScript(e) || r.sharedAssist == nil {
			t.Fatal("clinic script did not start")
		}
		// A despawn and respawn leaves a new entity without the task.
		e.assistTask = nil
		history := len(p.history)
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || r.clinicVisited || len(p.history) != history {
			t.Fatalf("a run cut off by a respawn must be retried, not counted as a visit: visited=%v history=%d->%d",
				r.clinicVisited, history, len(p.history))
		}
		if !w.startResidentClinicScript(e) || e.assistTask == nil {
			t.Error("the planner should start the clinic visit again")
		}
	})
}

// #530 + #594: the planner script and the care scripts share one hold. A
// resident training in the shared executor that comes to need the clinic
// does not get a second task; the clinic starts only after the plan layer
// has taken the resident back, and the old hold can no longer stop anything.
func TestResidentClinicWaitsForPlannerAssistHold(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e, program := sharedAssistResidentFixture(t, w)
		r := p.resident
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) {
			t.Fatal("plan layer did not start the program")
		}
		plan := r.sharedAssist
		if plan == nil || plan.care != 0 || residentPacesTask(e, plan.task) {
			t.Fatalf("a planner script is not a care run: %+v", plan)
		}
		maxHP, _ := w.maxHPMP(e)
		e.char.HP, e.char.MP = maxHP/5, 0
		if !w.residentNeedsClinic(e) {
			t.Fatal("fixture resident must need the clinic")
		}
		r.returning, r.clinicVisited = true, false
		history, charmAt := len(p.history), r.nextCharmCare
		e.char.Charm = 10
		if w.startResidentClinicScript(e) || w.startResidentCharmScript(e) {
			t.Fatal("a care script must not start while the planner script holds the resident")
		}
		if r.sharedAssist != plan || e.assistTask != plan.task || r.clinicVisited || len(p.history) != history || !r.nextCharmCare.Equal(charmAt) {
			t.Fatalf("a refused care start must leave no trace: visited=%v history=%d->%d", r.clinicVisited, history, len(p.history))
		}
		if _, result := w.holdResidentAssist(e, proto.AssistTaskControl{ID: clinicCareScript.ID}, clinicCareScript.Title); result.Reason != assistReasonTaskActive {
			t.Errorf("second hold must be refused as task active: %+v", result)
		}

		// The low-HP pause without supplies goes back to the plan layer.
		w.tickPlayerAssistTasks()
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || e.assistTask != nil || !plan.closed {
			t.Fatal("plan layer did not take the resident back")
		}
		if got := plan.task.result(); got.Reason != assistReasonStopped {
			t.Fatalf("handed back planner task must be stopped: %+v", got)
		}
		trial := r.nextScriptTrial

		// Now the clinic can take the hold.
		door := r.circuit.enterClinic[r.doorOffset]
		if !w.warpForAny(e, fishingVillage, door.x-2, door.y, false) {
			t.Fatal("could not move the resident to its village")
		}
		if !w.startResidentClinicScript(e) {
			t.Fatal("clinic script did not start after the handback")
		}
		care := r.sharedAssist
		if care == nil || care == plan || care.care != careClinic || e.assistTask != care.task || !residentPacesTask(e, care.task) {
			t.Fatalf("clinic must hold the resident alone: %+v", care)
		}
		// A late cancel of the old hold stops nothing.
		if w.cancelResidentSharedAssist(e, plan, "迟到的取消") || r.sharedAssist != care || e.assistTask != care.task || care.task.result().State != assistTaskRunning {
			t.Fatal("stale planner hold touched the clinic task")
		}
		// The planner cannot start a script under the clinic either.
		if w.startResidentSharedAssist(e, program.ID, program.Title) || r.sharedAssist != care || e.assistTask != care.task {
			t.Fatal("planner script started under a care run")
		}
		assistEntries := residentHistoryCount(p, program.Title)
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 600 {
			if r.sharedAssist == nil {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks() // must not drive a resident-paced task
			w.stepResidentSharedAssist(e)
		}
		if r.sharedAssist != nil || e.assistTask != nil || !care.closed || !r.clinicVisited {
			t.Fatalf("clinic run did not settle: hold=%v task=%v visited=%v", r.sharedAssist, e.assistTask, r.clinicVisited)
		}
		// Care settles by its own rules: no script-trial delay, no assist
		// history entry, no handback record of its own.
		if !r.nextScriptTrial.Equal(trial) || residentHistoryCount(p, program.Title) != assistEntries ||
			residentHistoryCount(p, clinicCareScript.Title) != 0 || r.sharedAssistHandback.id != program.ID {
			t.Errorf("care run leaked into the planner script accounting: trial %v->%v handback=%+v", trial, r.nextScriptTrial, r.sharedAssistHandback)
		}
	})
}

// A resident that leaves mid-clinic ends the task with it. The trip is not
// counted, and the old hold cannot stop the visit the next entity starts.
func TestResidentCareHoldReleasedOnLeave(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		door := r.circuit.enterClinic[r.doorOffset]
		e := w.placeAIActor(p, fishingVillage, door.x-2, door.y)
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP / 2
		r.returning, r.clinicVisited = true, false
		if !w.startResidentClinicScript(e) {
			t.Fatal("clinic script did not start")
		}
		old, history := r.sharedAssist, len(p.history)
		w.removeAIActor(p)
		if r.sharedAssist != nil || !old.closed || e.assistTask != nil || old.task.result().Reason != assistReasonStopped {
			t.Fatalf("leaving must end the care task: hold=%v result=%+v", r.sharedAssist, old.task.result())
		}
		if r.clinicVisited || len(p.history) != history {
			t.Fatalf("a visit cut off by leaving is not a visit: visited=%v history=%d->%d", r.clinicVisited, history, len(p.history))
		}
		next := w.placeAIActor(p, fishingVillage, door.x-2, door.y)
		next.char.HP = maxHP / 2
		if !w.startResidentClinicScript(next) {
			t.Fatal("the next entity should start the clinic visit again")
		}
		current := r.sharedAssist
		if w.cancelResidentSharedAssist(e, old, "迟到的取消") || w.cancelResidentSharedAssist(next, old, "迟到的取消") ||
			r.sharedAssist != current || next.assistTask != current.task || current.task.result().State != assistTaskRunning {
			t.Fatal("stale care hold touched the new visit")
		}
	})
}

// clinicResidentAtNurse places a resident at its village nurse and starts
// the clinic through the resident's real hold entry after prepare has set
// its condition. It returns the task once the hold has settled.
func clinicResidentAtNurse(t *testing.T, w *World, adaptive bool, prepare func(e, nurse *entity)) (*aiActorProfile, *entity, *playerAssistTask) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if adaptive {
		w.EnableAIResidentExpeditions()
	}
	w.RecordAIHistory = true
	now := w.now()
	w.now = func() time.Time { return now }
	p := w.aiActors.profiles[aiCompanionProfiles]
	r := p.resident
	e := w.placeAIActor(p, r.circuit.clinicFloor, r.circuit.nurse.x, r.circuit.nurse.y)
	if e == nil {
		t.Fatal("could not place resident")
	}
	nurse := w.careNurse(r.circuit)
	if nurse == nil {
		t.Fatal("village clinic has no nurse")
	}
	e.char.Level, e.char.HP = 30, -1
	_, maxMP := w.maxHPMP(e)
	e.char.MP = maxMP
	for i := range e.pets.Pets {
		e.pets.Pets[i] = nil
	}
	prepare(e, nurse)
	r.returning, r.clinicVisited = true, false
	if !w.startResidentClinicScript(e) {
		t.Fatal("clinic script did not start through the resident hold")
	}
	task := r.sharedAssist.task
	for range 120 {
		if r.sharedAssist == nil {
			break
		}
		now = now.Add(time.Second)
		w.stepResidentSharedAssist(e)
	}
	if r.sharedAssist != nil || e.assistTask != nil || !r.clinicVisited {
		t.Fatalf("clinic hold did not settle: hold=%v visited=%v", r.sharedAssist, r.clinicVisited)
	}
	return p, e, task
}

// A plain (non-adaptive) resident wants its MP back. When the fee is out of
// reach nothing is paid or restored, and the run does not report done.
func TestPlainResidentClinicUnpaidMPIsNotDone(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		var gold int
		p, e, task := clinicResidentAtNurse(t, w, false, func(e, nurse *entity) {
			e.char.MP = 0
			cost := healerCost(e, nurse, false, true)
			if cost < 2 {
				t.Fatalf("fixture needs a paid MP treatment, cost=%d", cost)
			}
			gold = cost - 1 // one stone short: the exact boundary
			e.char.Gold = gold
		})
		res := task.result()
		if e.char.Gold != gold || e.char.MP != 0 {
			t.Fatalf("nothing may be paid or restored: gold=%d (was %d) mp=%d", e.char.Gold, gold, e.char.MP)
		}
		if res.State != assistTaskFailed || res.Reason != assistReasonBudget || !strings.Contains(res.Detail, "气力") || strings.Contains(res.Detail, "宠物") {
			t.Errorf("unpaid MP must end with the budget reason and name MP only: %+v", res)
		}
		if !slices.ContainsFunc(p.history, func(m aiActorMilestone) bool {
			return m.Kind == "脚本未完成" && strings.Contains(m.Text, clinicCareScript.Title)
		}) {
			t.Error("the unfinished visit should be in the resident's history")
		}
	})
}

// With exactly the fee in hand the same resident is treated and done.
func TestPlainResidentClinicPaysMPAtExactFee(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e, task := clinicResidentAtNurse(t, w, false, func(e, nurse *entity) {
			e.char.MP = 0
			e.char.Gold = healerCost(e, nurse, false, true)
		})
		_, maxMP := w.maxHPMP(e)
		res := task.result()
		if e.char.Gold != 0 || e.char.MP != maxMP || res.State != assistTaskCompleted || !strings.Contains(res.Detail, "气力") {
			t.Fatalf("exact fee must buy the MP: gold=%d mp=%d/%d %+v", e.char.Gold, e.char.MP, maxMP, res)
		}
	})
}

// A plain resident whose only problem is a hurt pet gets the nurse's free
// pet recovery: no fee, pet at full HP, and the end state says so.
func TestPlainResidentClinicHealsOnlyPetForFree(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		var pet *Pet
		p, e, task := clinicResidentAtNurse(t, w, false, func(e, nurse *entity) {
			pet = w.petFromEnemy(game.Battle.Enemies[1481])
			pet.HP = 1
			e.pets.Pets[0], e.pets.Battle = pet, 0
			e.char.Gold = 0
		})
		_, maxMP := w.maxHPMP(e)
		res := task.result()
		if pet.HP != w.petMaxHP(pet) || e.char.Gold != 0 || e.char.MP != maxMP || e.char.HP != -1 {
			t.Fatalf("expected a free pet heal only: pet=%d/%d gold=%d mp=%d hp=%d", pet.HP, w.petMaxHP(pet), e.char.Gold, e.char.MP, e.char.HP)
		}
		if res.State != assistTaskCompleted || !strings.Contains(res.Detail, "宠物") || strings.Contains(res.Detail, "耐久") || strings.Contains(res.Detail, "实付") {
			t.Errorf("end state must report the pet recovery and nothing else: %+v", res)
		}
		if slices.ContainsFunc(p.history, func(m aiActorMilestone) bool { return m.Kind == "脚本未完成" }) {
			t.Error("a completed free pet recovery is not an unfinished script")
		}
	})
}

// A pet hurt and MP out of reach: the pet is still healed for free, the
// run is not done, and the end state names both facts.
func TestPlainResidentClinicHealsPetButNotUnpaidMP(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		var pet *Pet
		_, e, task := clinicResidentAtNurse(t, w, false, func(e, nurse *entity) {
			pet = w.petFromEnemy(game.Battle.Enemies[1481])
			pet.HP = 1
			e.pets.Pets[0], e.pets.Battle = pet, 0
			e.char.MP, e.char.Gold = 0, 0
		})
		res := task.result()
		if pet.HP != w.petMaxHP(pet) || e.char.Gold != 0 || e.char.MP != 0 {
			t.Fatalf("pet healed for free, MP untouched: pet=%d/%d gold=%d mp=%d", pet.HP, w.petMaxHP(pet), e.char.Gold, e.char.MP)
		}
		if res.State != assistTaskFailed || res.Reason != assistReasonBudget || !strings.Contains(res.Detail, "宠物已回复") || !strings.Contains(res.Detail, "气力") {
			t.Errorf("end state must name the healed pet and the unpaid MP: %+v", res)
		}
	})
}

// An adaptive resident leaves MP alone when its rule does not need it, and
// that is a completed visit which says the MP was left by choice.
func TestAdaptiveResidentClinicLeavesUnneededMP(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		var mp int
		_, e, task := clinicResidentAtNurse(t, w, true, func(e, nurse *entity) {
			maxHP, maxMP := w.maxHPMP(e)
			e.char.HP, e.char.Gold = maxHP/2, 100000
			mp = maxMP / 2 // above the 40% line: not worth buying
			e.char.MP = mp
		})
		res := task.result()
		if e.char.HP != -1 || e.char.MP != mp || e.char.Gold >= 100000 {
			t.Fatalf("HP bought, MP left: hp=%d mp=%d gold=%d", e.char.HP, e.char.MP, e.char.Gold)
		}
		if res.State != assistTaskCompleted || !strings.Contains(res.Detail, "耐久") || !strings.Contains(res.Detail, "气力未满") {
			t.Errorf("end state must say HP was restored and MP left by rule: %+v", res)
		}
	})
}

// An adaptive resident with a healing spirit and MP under 40% buys the MP;
// when it needs the MP but cannot spare the fee, the visit is not done.
func TestAdaptiveResidentClinicBuysNeededMP(t *testing.T) {
	equipSpirit := func(w *World, g *data.Game, e *entity) {
		for _, def := range g.Items {
			if m := g.Battle.Magics[def.MagicID]; recoverySpirit(m) && data.EquipSlot(def.Type) >= 0 {
				e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
				return
			}
		}
		t.Fatal("no native healing spirit")
	}
	w, _, game := setup(t)
	w.Do(func() {
		_, e, task := clinicResidentAtNurse(t, w, true, func(e, nurse *entity) {
			equipSpirit(w, game, e)
			e.char.MP, e.char.Gold = 0, 100000
			if !w.residentHasHealingSpirit(e) {
				t.Fatal("fixture resident must hold a healing spirit")
			}
		})
		_, maxMP := w.maxHPMP(e)
		res := task.result()
		if e.char.MP != maxMP || e.char.Gold >= 100000 || res.State != assistTaskCompleted || !strings.Contains(res.Detail, "气力") || strings.Contains(res.Detail, "气力未满") {
			t.Fatalf("needed MP must be bought: mp=%d/%d gold=%d %+v", e.char.MP, maxMP, e.char.Gold, res)
		}
	})
	w, _, game = setup(t)
	w.Do(func() {
		_, e, task := clinicResidentAtNurse(t, w, true, func(e, nurse *entity) {
			equipSpirit(w, game, e)
			e.char.MP, e.char.Gold = 0, 0
		})
		res := task.result()
		if e.char.MP != 0 || e.char.Gold != 0 || res.State != assistTaskFailed || res.Reason != assistReasonBudget || !strings.Contains(res.Detail, "气力") {
			t.Fatalf("needed but unpaid MP must not be done: mp=%d gold=%d %+v", e.char.MP, e.char.Gold, res)
		}
	})
}

func TestResidentClinicRemainingFee(t *testing.T) {
	for _, tc := range []struct {
		name  string
		short int
		want  string
	}{
		{"spentHPOnly", 1, "还差 1 石币"},
		{"protectedMP", 0, "保留补给金"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			def, _ := magicItem(t, game, "MAGIC_OtherRecovery")
			w.Do(func() {
				var fee int
				p, e, task := clinicResidentAtNurse(t, w, true, func(e, nurse *entity) {
					armor := w.newItem(game.Items[1011])
					armor.Magic = &[2]int{def.MagicID, def.MagicMP}
					e.inv[data.SlotBody] = armor
					e.char.HP, e.char.MP = 1, 0
					fee = healerCost(e, nurse, false, true)
					e.char.Gold = healerCost(e, nurse, true, true) - tc.short
				})
				res := task.result()
				if e.char.HP != -1 || e.char.MP != 0 || e.char.Gold != fee-tc.short || res.State != assistTaskFailed || res.Reason != assistReasonBudget {
					t.Errorf("unexpected settlement hp=%d mp=%d gold=%d remaining fee=%d %+v", e.char.HP, e.char.MP, e.char.Gold, fee, res)
				}
				if !strings.Contains(res.Detail, "耐久已回复") || !strings.Contains(res.Detail, tc.want) || !slices.ContainsFunc(p.history, func(m aiActorMilestone) bool { return m.Kind == "脚本未完成" && strings.Contains(m.Text, tc.want) }) {
					t.Errorf("missing remaining fee explanation: %s", res.Detail)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestResidentReturnSkipsUnaffordableMPTrip(t *testing.T) {
	for _, scenario := range []string{"short", "reserved", "funded", "pet", "hp"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, game := setup(t)
			checked := false
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				now := w.now()
				w.now = func() time.Time { return now }
				p := w.aiActors.profiles[aiCompanionProfiles]
				r := p.resident
				door := r.circuit.enterClinic[r.doorOffset]
				e := w.placeAIActor(p, fishingVillage, door.x-2, door.y)
				e.char.Level = 30
				for i := range e.pets.Pets {
					e.pets.Pets[i] = nil
				}
				selectedSlot := -1
				for _, def := range game.Items {
					if m := game.Battle.Magics[def.MagicID]; recoverySpirit(m) && data.EquipSlot(def.Type) >= 0 {
						selectedSlot = data.EquipSlot(def.Type)
						e.inv[selectedSlot] = w.newItem(def)
						break
					}
				}
				e.char.HP, e.char.MP = -1, 0
				fee := healerCost(e, w.careNurse(r.circuit), false, true)
				if !w.residentHasHealingSpirit(e) || fee <= 0 {
					t.Fatal("need paid healing spirit recovery")
				}
				e.char.Gold = fee - 1
				var pet *Pet
				switch scenario {
				case "reserved":
					e.char.Gold = w.residentProtectedGold(e) + 2*fee - 1
				case "funded":
					e.char.Gold = w.residentProtectedGold(e) + 2*fee
				case "pet":
					pet = w.petFromEnemy(game.Battle.Enemies[1481])
					pet.HP = 1
					e.pets.Pets[0], e.pets.Battle = pet, 0
				case "hp":
					hp, _ := w.maxHPMP(e)
					e.char.HP = hp / 2
					e.char.Gold = healerCost(e, w.careNurse(r.circuit), true, false)
				}
				gold := e.char.Gold
				r.returning, r.clinicVisited = true, false
				visited := false
				var petTrace residentMPTripTrace2709
				if pet != nil {
					if m, price := w.equipMagic(e, selectedSlot); m != nil {
						gear := e.inv[selectedSlot]
						t.Logf("legacy map pick: item=%d slot=%d spell=%d actual-cost=%d field=%d target=%d rolled-mods=%v rolled-resist=%v",
							gear.ID, selectedSlot, m.ID, price, m.Field, m.Target, gear.Mods, gear.Resist)
					}
					petTrace.read(w, e, pet, 0, "before-first-step")
				}
				for frame := range 400 {
					now = now.Add(time.Second)
					p.nextStep = now
					w.stepAIResident(e)
					if pet != nil {
						petTrace.read(w, e, pet, frame+1, "resident-step")
					}
					visited = visited || e.floor == r.circuit.clinicFloor || r.sharedAssist != nil && r.sharedAssist.id == clinicCareScript.ID
					w.tickPlayerAssistTasks()
					if pet != nil {
						petTrace.read(w, e, pet, frame+1, "assist-tick")
					}
					if !r.returning || r.clinicVisited {
						break
					}
				}
				if pet != nil {
					petTrace.log(t)
				}
				hp, mp := w.maxHPMP(e)
				t.Logf("visit=%v returning=%v floor=%d fee=%d paid=%d mp=%d/%d", visited, r.returning, e.floor, fee, gold-e.char.Gold, e.char.MP, mp)
				switch scenario {
				case "short", "reserved":
					if visited || r.returning || e.floor != r.circuit.homeFloor || e.char.Gold != gold || e.char.MP != 0 {
						t.Error("must return home without an unpaid visit")
					}
				case "funded":
					if !visited || e.char.MP != mp || gold-e.char.Gold != fee {
						t.Error("pay for MP when the reserve permits")
					}
				case "pet":
					if !visited || pet.HP != w.petMaxHP(pet) || gold != e.char.Gold {
						t.Error("retain free pet treatment")
					}
				case "hp":
					if !visited || e.char.HP >= 0 && e.char.HP < hp || e.char.Gold != 0 {
						t.Error("retain HP treatment")
					}
				}
				checked = true
			})
			if !checked {
				t.Fatal("resident did not finish test")
			}
		})
	}
}
