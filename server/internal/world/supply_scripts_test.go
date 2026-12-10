package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// runResidentSupply steps the resident's shared-assist hold on its own
// clock until the resupply script hands the resident back.
func runResidentSupply(t *testing.T, w *World, e *entity) {
	t.Helper()
	now := w.now()
	w.now = func() time.Time { return now }
	r := e.aiActor.resident
	if r.sharedAssist == nil || r.sharedAssist.care != careSupply {
		t.Fatalf("no resupply script holds the resident: %+v", r.sharedAssist)
	}
	for range 900 {
		if r.sharedAssist == nil {
			return
		}
		now = now.Add(time.Second)
		w.stepResidentSharedAssist(e)
	}
	t.Fatalf("resupply script did not end: state=%q detail=%q floor=%d (%d,%d)",
		e.assistTask.state, e.assistTask.detail, e.floor, e.x, e.y)
}

func TestSupplyScriptDeclaresContract(t *testing.T) {
	s := &villageSupplyScript
	if s.Contract == nil || s.Contract.Status != activities.ContractPending || s.Category != "补给" ||
		careScriptFor(careScriptKind(s.ID)) != s || !slices.Contains(careScripts, s) {
		t.Fatalf("the resupply script is a standard care program: %+v", s)
	}
	if got := s.Contract.Produces.Supplies; !slices.Equal(got, []string{"装备", "气力药", "宠物食品", "回村羽毛"}) {
		t.Errorf("declared supply kinds: %v", got)
	}
	// One run's contract: the order's gold and bag space up front, its
	// gold spent and its items produced.
	potion := &data.ItemDef{ID: 901, Name: "气力药"}
	food := &data.ItemDef{ID: 902, Name: "宠物饲料"}
	lines := []supplyLine{
		{category: supplyEnergy, shop: &entity{name: "护士"}, good: shopGood{def: potion, price: 30}, count: 2},
		{category: supplyPetFood, shop: &entity{name: "宠物店"}, good: shopGood{def: food, price: 45}, count: 1},
	}
	c := supplyOrderContract(lines)
	if c.Requires.Gold != 105 || c.Requires.FreeBag != 3 || c.Consumes.Gold != 105 || supplyOrderTotal(lines) != 105 {
		t.Errorf("cost accounting: requires %+v consumes %+v", c.Requires, c.Consumes)
	}
	if len(c.Produces.Items) != 2 || c.Produces.Items[0] != (activities.ContractItem{ID: 901, Name: "气力药", Count: 2}) ||
		!slices.Equal(c.Produces.Supplies, []string{"气力药", "宠物食品"}) {
		t.Errorf("outputs: %+v", c.Produces)
	}
	// A planner chaining resupply before a program keeps what it yields.
	composite := activities.CombineContracts([]*activities.ScriptContract{clinicCareScript.Contract, s.Contract})
	if !slices.Equal(composite.Produces.Supplies, s.Contract.Produces.Supplies) || composite.Produces.CharHPPercent != 100 {
		t.Errorf("composite lost the supply outputs: %+v", composite.Produces)
	}
}

func TestSupplyOrderGapDetection(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "supply-gap", fishingVillage, 91, 90)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level, e.char.Gold, e.char.MP = 30, 100000, 0
		e.inv = &inventory{}
		lines := w.supplyOrder(e, &fishingCircuit, []supplyCategory{supplyEnergy}, e.char.Gold)
		if len(lines) != 1 || lines[0].shop.floor != fishingCircuit.clinicFloor || lines[0].count < 1 {
			t.Fatalf("a player out of energy should be quoted the clinic's medicine: %+v", lines)
		}
		req := supplyOrderContract(lines).Requires
		if missing := w.contractShortfalls(e, req); len(missing) != 0 {
			t.Fatalf("nothing is missing for an affordable order: %+v", missing)
		}
		e.char.Gold = req.Gold - 1
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			e.inv[slot] = &Item{ID: 1}
		}
		missing := w.contractShortfalls(e, req)
		kinds := []scriptShortfallKind{}
		for _, s := range missing {
			kinds = append(kinds, s.Kind)
		}
		if !slices.Contains(kinds, shortfallGold) || !slices.Contains(kinds, shortfallBag) {
			t.Errorf("the order's gold and bag space are its preconditions: %+v", missing)
		}
	})
}

func TestPlayerRunsSupplyScriptFromAssistPanel(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "supply-panel", fishingVillage, 91, 90)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	now := time.Now()
	exChar(w, id, func(e *entity) {
		now = w.now()
		w.now = func() time.Time { return now }
		e.char.Level, e.char.Gold, e.char.MP = 30, 100000, 0
		e.inv = &inventory{}
	})
	client.take()
	w.AssistCatalog(id)
	exChar(w, id, func(e *entity) {
		var entry proto.AssistScript
		for _, message := range client.take() {
			if catalog, ok := message.(*proto.AssistCatalog); ok {
				for _, s := range catalog.Scripts {
					if s.ID == villageSupplyScript.ID {
						entry = s
					}
				}
			}
		}
		if entry.ID == "" || entry.Reason != "" || len(entry.Missing) != 0 || entry.GoldBudget <= 0 || len(entry.Produces) == 0 ||
			entry.Contract != "契约"+activities.ContractPending {
			t.Fatalf("panel must list a runnable resupply order with its price: %+v", entry)
		}
		if _, result := w.startAssistTask(e, proto.AssistTaskControl{ID: villageSupplyScript.ID}); result.Reason != assistReasonBudget {
			t.Fatalf("an unconfirmed order must be refused: %+v", result)
		}
		gold := e.char.Gold
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: villageSupplyScript.ID, ConfirmGold: true, GoldLimit: entry.GoldBudget})
		if task == nil || task.care == nil || task.care.supply == nil || len(task.care.supply.lines) == 0 {
			t.Fatalf("resupply script did not start: %+v", result)
		}
		runCareTask(t, w, e, &now)
		res := task.result()
		if res.State != assistTaskCompleted || gold-e.char.Gold != task.care.supply.spent || task.care.supply.spent == 0 ||
			task.care.supply.spent > entry.GoldBudget || !strings.Contains(res.Detail, "补给完成") {
			t.Fatalf("resupply: %+v spent=%d quoted=%d", res, gold-e.char.Gold, entry.GoldBudget)
		}
		energy := false
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			energy = energy || isEnergyRecovery(w.itemDef(e.inv[slot]))
		}
		if !energy {
			t.Error("the player should hold the energy medicine the order listed")
		}
	})
}

func TestSupplyScriptRefusesAwayFromVillage(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "supply-away", fishingOutskirts, 300, 300)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		w.placeOnFloor(e, fishingOutskirts, 400, 400, 0)
		e.char.Gold, e.char.MP = 100000, 0
		if entry := w.playerSupplyEntry(e); entry.Reason == "" {
			t.Errorf("far from the village the order cannot start: %+v", entry)
		}
		if _, result := w.startAssistTask(e, proto.AssistTaskControl{ID: villageSupplyScript.ID, ConfirmGold: true, GoldLimit: 1000}); result.Reason != assistReasonUnavailable {
			t.Errorf("start away from the village: %+v", result)
		}
	})
}

// residentWithEnergySpirit is a fishing-village resident with a recovery
// spirit equipped and no energy, so its own rule wants energy medicine.
func residentWithEnergySpirit(t *testing.T, w *World) (*aiActorProfile, *entity) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.RecordAIHistory = true
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.char.Level, p.char.Gold, p.char.Vital = 32, 4000, 50
	e := w.placeAIActor(p, fishingVillage, 91, 90)
	gear := w.residentSupplyAt(e, fishingCircuit.gearShopFloor, false)
	if gear.shop == nil {
		t.Fatal("no native spirit vendor")
	}
	e.inv[data.SlotBody] = w.newItem(gear.good.def)
	w.equipResidentLoot(e)
	if !w.residentHasHealingSpirit(e) {
		t.Skip("the village's best piece carries no recovery spirit in this data set")
	}
	p.resident.nextGearSupply = w.now().Add(time.Hour)
	e.char.MP = 0
	return p, e
}

func TestResidentResupplyRunsSharedScript(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := residentWithEnergySpirit(t, w)
		offer := w.residentSupplyAt(e, fishingCircuit.clinicFloor, true)
		if offer.shop == nil {
			t.Fatal("the resident's own rule should want energy medicine")
		}
		gold := e.char.Gold
		if !w.startResidentSupplyScript(e) || p.goal != "去医院补气力药" {
			t.Fatalf("resident did not choose the resupply script: goal=%q", p.goal)
		}
		run := p.resident.sharedAssist
		if run.care != careSupply || e.assistTask != run.task || run.task.care.supply.lines[0].category != supplyEnergy {
			t.Fatalf("the trip must run in the shared executor: %+v", run)
		}
		runResidentSupply(t, w, e)
		if run.lastResult.State != assistTaskCompleted || e.floor != fishingCircuit.clinicFloor ||
			gold-e.char.Gold != offer.good.price*offer.count {
			t.Fatalf("resupply: %+v floor=%d spent=%d want %d", run.lastResult, e.floor, gold-e.char.Gold, offer.good.price*offer.count)
		}
		if !w.now().Before(p.resident.nextEnergySupply) || w.startResidentSupplyScript(e) {
			t.Error("energy medicine keeps its five-minute spacing")
		}
		found := false
		for _, h := range p.history {
			found = found || h.Kind == "补给" && strings.Contains(h.Text, offer.good.def.Name)
		}
		if !found {
			t.Error("the purchase belongs in the resident's history")
		}
	})
}

func TestResidentResupplyFailureWaits(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := residentWithEnergySpirit(t, w)
		if !w.startResidentSupplyScript(e) {
			t.Fatal("resident did not start the resupply script")
		}
		// Carried off the village circuit on the way: the script pauses on
		// a path it cannot walk and hands the resident back.
		x, y := e.x, e.y
		w.placeOnFloor(e, 300, 50, 50, 0)
		runResidentSupply(t, w, e)
		if p.resident.sharedAssist != nil || e.assistTask != nil {
			t.Fatal("the hold must end")
		}
		w.placeOnFloor(e, fishingVillage, x, y, 0)
		r := p.resident
		if r.sharedAssist != nil || !w.now().Before(r.nextSupplyRetry) || !w.now().Before(r.nextEnergySupply) {
			t.Fatalf("a failed trip hands the resident back and waits: retry=%v energy=%v", r.nextSupplyRetry, r.nextEnergySupply)
		}
		if w.startResidentSupplyScript(e) {
			t.Error("the resident must not retry at once")
		}
	})
}

// The contract gap-fill path: a program that needs the village's own return
// feather is prepared by the resupply script from the elder's house.
func TestResidentGapFillBuysFeatherThroughSupplyScript(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold = 40, 100000
		c := p.resident.circuit
		e := w.placeAIActor(p, c.homeFloor, c.home.x, c.home.y)
		e.inv = &inventory{}
		want := activities.ContractItem{Name: fmt.Sprintf("feather:%d", c.villageFloor)}
		program := &activities.Script{ID: "test-needs-feather", Title: "需要回村羽毛的程序",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{Items: []activities.ContractItem{want}}}}
		remedies, blocked := w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedyBuy || remedies[0].npc.floor != c.villageFloor {
			t.Fatalf("the home village sells its own feather: remedies=%+v blocked=%+v", remedies, blocked)
		}
		if !w.prepareResidentScript(e, program, remedies[0]) || p.resident.sharedAssist == nil ||
			p.resident.sharedAssist.care != careSupply {
			t.Fatal("the remedy must run the shared resupply script")
		}
		runResidentSupply(t, w, e)
		if w.contractItemCount(e, want) != 1 || len(w.scriptShortfalls(e, program)) != 0 {
			t.Fatalf("the feather should now be held: floor=%d gold=%d", e.floor, e.char.Gold)
		}
		found := false
		for _, h := range p.history {
			found = found || h.Kind == "脚本准备" && strings.Contains(h.Text, program.Title)
		}
		if !found {
			t.Error("the preparation belongs in the resident's history")
		}
	})
}
