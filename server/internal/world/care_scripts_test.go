package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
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
			w.superviseResidentCare(e)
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
		if !sawScript || !r.clinicVisited || r.careTask != nil || e.char.HP >= 0 && e.char.HP < maxHP || e.char.Gold >= 5000 {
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
		if !w.startResidentClinicScript(e) || r.careTask == nil {
			t.Fatal("clinic script did not start")
		}
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "测试：路被挡住")
		if w.superviseResidentCare(e) || e.assistTask != nil || r.careTask != nil || !r.clinicVisited {
			t.Fatal("a paused care script waiting for a decision must end and hand back to the planner")
		}

		e.char.Charm = 10
		r.clinicVisited = false
		task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: e.char.Gold})
		if task == nil {
			e.char.Gold = 100000
			task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: charmCareScript.ID, ConfirmGold: true, GoldLimit: e.char.Gold})
		}
		if task == nil {
			t.Fatal("charm script did not start")
		}
		r.careTask = task
		now = now.Add(careMaxRun + time.Second)
		if w.superviseResidentCare(e) || e.assistTask != nil || !r.nextCharmCare.After(now) {
			t.Error("an overlong charm script must end with a retry delay")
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
		if !w.startResidentClinicScript(e) || r.careTask == nil {
			t.Fatal("clinic script did not start")
		}
		// A despawn and respawn leaves a new entity without the task.
		e.assistTask = nil
		history := len(p.history)
		if w.superviseResidentCare(e) || r.careTask != nil || r.clinicVisited || len(p.history) != history {
			t.Fatalf("a run cut off by a respawn must be retried, not counted as a visit: visited=%v history=%d->%d",
				r.clinicVisited, history, len(p.history))
		}
		if !w.startResidentClinicScript(e) || e.assistTask == nil {
			t.Error("the planner should start the clinic visit again")
		}
	})
}
