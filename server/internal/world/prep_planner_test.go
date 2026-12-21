package world

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// #683: the planner weighs time against gold. Rich, it pays for the quick
// way; short of gold, it takes the slow free way; when nothing is
// affordable it reports the cheapest way so the gold to earn is known.
func TestChoosePrepWeighsTimeAgainstGold(t *testing.T) {
	feather := residentScriptRemedy{kind: remedyBuy, gold: 7500, minutes: 1}
	walk := residentScriptRemedy{kind: remedyTransport, gold: 0, minutes: 15}
	options := []residentScriptRemedy{feather, walk}
	if best, _, ok := choosePrep(options, 1_000_000); !ok || best.kind != remedyBuy {
		t.Errorf("with gold to spare the feather saves the time: %+v", best)
	}
	if best, _, ok := choosePrep(options, 10_000); !ok || best.kind != remedyTransport {
		t.Errorf("with 10000 gold the free way is worth fourteen minutes: %+v", best)
	}
	if best, _, ok := choosePrep(options, 5000); !ok || best.kind != remedyTransport {
		t.Errorf("a feather beyond the budget is not chosen: %+v", best)
	}
	if _, cheapest, ok := choosePrep([]residentScriptRemedy{feather}, 3000); ok || cheapest.gold != 7500 {
		t.Errorf("nothing affordable: the cheapest way names the gold, ok=%v cheapest=%+v", ok, cheapest)
	}
}

func TestHeldFeatherMatchesByFunctionAndDestination(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e := &entity{}
		e.inv[data.EquipSlots] = w.newItem(game.Items[13043])
		if w.residentQuestFeatherCount(e, "feather:3000") != 1 || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
			t.Error("expected only the Jaja destination")
		}
	})
}

// #683: the shrine maiden (巫女) in the fishing village sells the party
// feather to Samugir. A resident short of it for a program buys it there,
// together with the village's own return feather, on one resupply run.
func TestResidentBuysEveryFeatherOnOneTripFromTheShrineMaiden(t *testing.T) {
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
		if c.villageFloor != fishingVillage {
			t.Skip("the companion profile does not live in the fishing village")
		}
		e := w.placeAIActor(p, c.homeFloor, c.home.x, c.home.y)
		e.inv = &inventory{}
		samugir := activities.ContractItem{Name: "feather:1000"}
		home := activities.ContractItem{Name: "feather:2000"}
		program := &activities.Script{ID: "t683-two-feathers", Title: "需要两种羽毛的程序",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{Items: []activities.ContractItem{samugir, home}}}}
		// Both feathers fit individually, but cannot share the last slot.
		for i := data.EquipSlots; i < data.ItemSlots-1; i++ {
			e.inv[i] = &Item{ID: 1}
		}
		partial, gap := w.residentScriptPreparation(e, program)
		if len(partial) != 0 || gap == nil || gap.Kind != shortfallBag || gap.Reason != assistReasonBagFull || gap.Have != 1 || gap.Need != 2 {
			t.Fatalf("expected a two-slot shortage and no partial order: remedies=%+v gap=%+v", partial, gap)
		}
		e.inv[data.ItemSlots-2] = nil
		remedies, blocked := w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 2 {
			t.Fatalf("both feathers are sold in the village: remedies=%+v blocked=%+v", remedies, blocked)
		}
		if r := remedies[0]; r.kind != remedyBuy || r.npc.name != "巫女" || r.good.price != 7500 {
			t.Fatalf("the shrine maiden sells the feather to Samugir at 7500: %s %+v", r.npc.name, r.good)
		}
		if !w.prepareResidentScriptRemedies(e, program, remedies) || p.resident.sharedAssist == nil {
			t.Fatal("the preparation must run the shared resupply script")
		}
		runResidentSupply(t, w, e)
		if w.contractItemCount(e, samugir) != 1 || w.contractItemCount(e, home) != 1 {
			t.Fatalf("one run should buy both feathers: samugir=%d home=%d", w.contractItemCount(e, samugir), w.contractItemCount(e, home))
		}
	})
}

// #683: a resident that cannot afford a missing feather and has nothing to
// sell sets the gold as a goal: the program is left, the history names the
// target, and earning gains weight in the decision layer until the target
// is held. With junk in the bag it sells the junk first.
func TestResidentShortOfGoldEarnsItInsteadOfWaiting(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold = 40, 0
		c := p.resident.circuit
		e := w.placeAIActor(p, c.villageFloor, c.counter.x, c.counter.y)
		e.inv = &inventory{}
		want := activities.ContractItem{Name: "feather:1000"}
		program := &activities.Script{ID: "t683-earn", Title: "攒钱测试",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{Items: []activities.ContractItem{want}}}}
		remedies, blocked := w.residentScriptPreparation(e, program)
		if len(remedies) != 0 || blocked == nil || blocked.Kind != shortfallGold {
			t.Errorf("no gold and nothing to sell: the gap is gold, remedies=%+v blocked=%+v", remedies, blocked)
			return
		}
		if p.resident.earnGoal != nil || historyHas(e, "攒钱目标", program.Title) {
			t.Error("pricing an unselected script committed an earning goal")
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		at := activities.Point{e.x, e.y}
		cheap := &activities.Script{ID: "cheap", Title: "免费任务", Category: "任务"}
		w.aiActors.scriptStarts = make(map[int][]residentScriptEntry)
		w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{{program: program, anchor: at, trial: true}, {program: cheap, anchor: at, trial: true}}
		if best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); best != cheap || p.resident.earnGoal != nil || historyHas(e, "攒钱目标", program.Title) {
			t.Error("an unselected program must leave the cheaper winner and earning state alone")
		}
		w.aiActors.scriptStarts[e.floor] = w.aiActors.scriptStarts[e.floor][:1]
		if best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); best != program || p.resident.earnGoal != nil {
			t.Error("an earning prerequisite should compete without committing")
		}
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
		w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID})
		goal := p.resident.earnGoal
		if goal == nil || goal.For != program.Title || goal.Target <= e.char.Gold || goal.Minutes <= 0 {
			t.Errorf("the gold to earn should be the program's goal: %+v", goal)
			return
		}
		if !historyHas(e, "攒钱目标", program.Title) {
			t.Errorf("the earn goal belongs in the history: %+v", p.history)
		}
		if f, ok := w.residentEarnFactor(e, "freight"); !ok || f.Delta <= 0 {
			t.Error("freight should gain weight while gold is earned")
		}
		if _, ok := w.residentEarnFactor(e, "quest"); ok {
			t.Error("the quest itself gains nothing")
		}

		// Junk in the bag: the resident sells it before anything else.
		var junk *data.ItemDef
		for _, id := range slices.Sorted(maps.Keys(game.Items)) {
			def := game.Items[id]
			if def == nil || def.Cost < 100 {
				continue
			}
			e.inv[data.EquipSlots] = w.newItem(def)
			if w.bagJunk(e, data.EquipSlots, nil) != nil {
				if _, value := w.junkSaleRemedy(e, nil); value > 0 {
					junk = def
					break
				}
			}
			e.inv[data.EquipSlots] = nil
		}
		if junk == nil {
			t.Error("no junk item a village shop buys in this data")
			return
		}
		remedies, blocked = w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedySell || remedies[0].earn <= 0 {
			t.Errorf("the junk sale comes first: remedies=%+v blocked=%+v", remedies, blocked)
			return
		}
		if !strings.Contains(remedies[0].describe(), "石币") {
			t.Errorf("the sale names the gold it brings: %s", remedies[0].describe())
		}

		e.char.Gold = 10000
		program.ID, program.Title = "batch", "混合补给"
		program.Contract.Requires.Items = append(program.Contract.Requires.Items, activities.ContractItem{Name: "feather:3000"})
		// Only the first ticket has to fit before the junk sale, even
		// when there is no room for all three tickets at once.
		before := *e.inv
		for slot := data.EquipSlots + 1; slot < data.ItemSlots-2; slot++ {
			e.inv[slot] = w.newItem(game.Items[1402])
		}
		program.Contract.Requires.Items = append(program.Contract.Requires.Items, activities.ContractItem{Name: "feather:3300"})
		remedies, blocked = w.residentScriptPreparation(e, program)
		if w.freeBagSlots(e) != 2 || blocked != nil || len(remedies) != 2 || remedies[0].kind != remedyBuy || remedies[1].kind != remedySell {
			t.Errorf("two free slots should allow buying one ticket then selling junk: %+v %+v", remedies, blocked)
			return
		}
		*e.inv = before
		program.Contract.Requires.Items = program.Contract.Requires.Items[:2]
		remedies, blocked = w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 2 || remedies[0].kind != remedyBuy || remedies[1].kind != remedySell || !w.prepareResidentScriptRemedies(e, program, remedies) {
			t.Errorf("expected buy then sell: %+v %+v", remedies, blocked)
			return
		}
		runResidentSupply(t, w, e)
		if w.contractItemCount(e, want) != 1 || w.freeBagSlots(e) != data.ItemSlots-data.EquipSlots-1 || historyHas(e, "脚本跳过", program.Title) || w.now().Before(p.resident.nextScriptTrial) {
			t.Errorf("purchase and sale must finish without a false shortage or lock: %+v", p.history)
		}
		program.Title = goal.For
		e.char.Gold = goal.Target
		if _, ok := w.residentEarnFactor(e, "freight"); ok || p.resident.earnGoal != nil {
			t.Error("a reached goal is closed")
		}
		if !historyHas(e, "攒钱达成", program.Title) {
			t.Error("the reached goal belongs in the history")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world recovered panic during script selection")
	}
}

// #683: a human's gaps come from the same planner. Short of gold, the panel
// names what to earn and how.
func TestPlayerGoldGapNamesHowToEarnIt(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "earn-683", fishingVillage, 67, 64)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Gold = 100
		s := scriptShortfall{Kind: shortfallGold, Reason: assistReasonBudget, Have: 100, Need: 2100}
		gaps, order := w.playerGaps(e, []scriptShortfall{s}, nil)
		if order != nil || len(gaps) != 1 || !strings.Contains(gaps[0].remedy, "还差 2000 石币") ||
			!strings.Contains(gaps[0].remedy, "货运") {
			t.Fatalf("the gold gap should say how to earn it: %+v", gaps)
		}
		item := itemShortfall(activities.ContractItem{Name: "feather:1000"}, 0)
		gaps, _ = w.playerGaps(e, []scriptShortfall{item}, nil)
		if len(gaps) != 1 || gaps[0].buy != nil || !strings.Contains(gaps[0].remedy, "巫女") || !strings.Contains(gaps[0].remedy, "攒钱") {
			t.Fatalf("an unaffordable feather names the shop and the gold to earn: %+v", gaps)
		}
	})
}

// #683: an item the home village does not sell is bought in another
// village. A fishing resident needs Samugir's red earring (1402, sold only
// at Samugir's item shop): it buys the fares at home (the party feather to
// Samugir and its own return feather), flies, buys with the shared
// resupply script in Samugir, and flies home with the return feather.
func TestResidentBuysInAnotherVillageAndFliesBack(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold = 40, 100000
		c := p.resident.circuit
		if c.villageFloor != fishingVillage || game.Items[1402] == nil {
			t.Skip("needs a fishing resident and the Samugir earring")
		}
		e := w.placeAIActor(p, c.villageFloor, c.counter.x, c.counter.y)
		e.inv = &inventory{}
		want := activities.ContractItem{ID: 1402, Name: game.Items[1402].Name}
		program := &activities.Script{ID: "t683-trip", Title: "跨村采购测试",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{Items: []activities.ContractItem{want}}}}
		remedies, blocked := w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedyTrip {
			t.Fatalf("the earring is sold only in Samugir: remedies=%+v blocked=%+v", remedies, blocked)
		}
		trip := remedies[0]
		if trip.trip.village.villageFloor != 1000 || len(trip.trip.feathers) != 2 || trip.gold != trip.good.price+7500+2000 {
			t.Fatalf("the trip counts both fares: gold=%d feathers=%d", trip.gold, len(trip.trip.feathers))
		}
		if !w.prepareResidentScriptRemedies(e, program, remedies) {
			t.Fatal("the fares are bought first")
		}
		runResidentSupply(t, w, e)
		if w.contractItemCount(e, activities.ContractItem{Name: "feather:1000"}) != 1 ||
			w.contractItemCount(e, activities.ContractItem{Name: "feather:2000"}) != 1 {
			t.Fatal("both fares should be held")
		}
		remedies, _ = w.residentScriptPreparation(e, program)
		if len(remedies) != 1 || remedies[0].kind != remedyTrip || len(remedies[0].trip.feathers) != 0 {
			t.Fatalf("with the fares held the trip flies: %+v", remedies)
		}
		if !w.prepareResidentScriptRemedies(e, program, remedies) || e.floor != 1000 || p.resident.prepTrip == nil {
			t.Fatalf("the resident should be in Samugir on its trip: floor=%d", e.floor)
		}
		if !w.stepResidentPrepTrip(e) {
			t.Fatal("in Samugir the resupply script buys the earring")
		}
		runResidentSupply(t, w, e)
		if w.contractItemCount(e, want) != 1 {
			t.Fatalf("the earring should be held: floor=%d", e.floor)
		}
		if !w.stepResidentPrepTrip(e) || e.floor != fishingVillage || p.resident.prepTrip != nil {
			t.Fatalf("the resident flies home with the return feather: floor=%d", e.floor)
		}
		if !historyHas(e, "跨村采购", program.Title) {
			t.Error("the trip belongs in the history")
		}
	})
}

// #683: dispatch from inside the house, where the flight is one door ahead.
// After the shared supply run, explicitly retry the same native activity.
func TestResidentHeroIslandEntryBuysAndUsesFeather(t *testing.T) {
	checkHeroEntrySupply(t, "explicit")
}

func TestResidentHeroIslandEntryAfterSupplyFirstDecision(t *testing.T) {
	for _, mode := range []string{"auto", "expired", "missing", "replaced", "capacity", "refilled", "direct"} {
		t.Run(mode, func(t *testing.T) { checkHeroEntrySupply(t, mode) })
	}
}

func TestFundedHeroEntry(t *testing.T) {
	for _, mode := range []string{"funded", "backup", "expiredGoal", "lateFunds", "shadow", "reassigned", "filler", "street", "slots", "queuedExpiry", "queuedChange", "controller", "streetShadow", "paymentExpired", "paidExpired", "fundedDetour", "streetRevoked", "streetRelog"} {
		t.Run(mode, func(t *testing.T) { checkHeroEntrySupply(t, mode) })
	}
}

func checkHeroEntrySupply(t *testing.T, mode string) {
	t.Helper()
	w, _, game := setup(t)
	plan := activityPlanByID(t, "hero-island-entry")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 2006, 20, 16)
		e.char.Level, e.char.Gold = 85, 100000
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
		e.setEventNow(2)
		start := func() bool { return w.startResidentActivityScript(e, &residentHeroIslandEntryScript, plan.ID) }
		checkSavedFare := func() {
			t.Helper()
			raw, err := json.Marshal(w.aiActorSnapshot(e, e.char))
			var save aiActorSave
			if err != nil || json.Unmarshal(raw, &save) != nil {
				t.Error("invalid saved resident")
				return
			}
			restored := &aiResident{scriptExperience: save.ScriptExperience}
			restored.restoreTravelFees(&save, w.now())
			current := p.resident
			p.resident = restored
			defer func() { p.resident = current }()
			if !w.holdHeroEntryFare(e, plan, "feather:1000") {
				t.Error("restart lost paid entry")
			}
		}
		if mode == "direct" {
			w.aiActors.activeScriptTrials = 6
			w.placeOnFloor(e, fishingVillage, 67, 64, 0)
			e.char.HP, e.char.MP = w.maxHPMP(e)
			pet := w.petAt(e, e.pets.Battle)
			pet.Level, pet.VariableAI = 85, 10000
			pet.HP = w.petMaxHP(pet)
			now := w.now()
			clock := w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for range 800 {
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: plan.ID})
				if e.char.Gold != 100000 {
					break
				}
			}
			checkSavedFare()
			if e.char.Gold != 92500 || !w.holdHeroEntryFare(e, plan, "feather:1000") {
				t.Errorf("direct purchase: gold=%d goal=%s", e.char.Gold, p.goal)
			}
			return
		}
		switch mode {
		case "funded", "backup", "expiredGoal", "lateFunds", "shadow", "reassigned", "filler", "street", "slots", "queuedExpiry", "queuedChange", "controller", "streetShadow", "paymentExpired", "paidExpired", "fundedDetour", "streetRevoked", "streetRelog":
			ledgerMode := "on"
			if mode == "shadow" || mode == "streetShadow" {
				ledgerMode = "shadow"
			}
			if err := w.EnableResidentWorkLedger(ledgerMode); err != nil {
				t.Fatal(err)
			}
			w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: &residentHeroIslandEntryScript}
			w.aiActors.scripts = map[string]*activities.Script{residentHeroIslandEntryScript.ID: &residentHeroIslandEntryScript}
			r := p.resident
			clock := w.now
			defer func() { w.now = clock }()
			now := w.now()
			w.now = func() time.Time { return now }
			if mode == "street" || mode == "streetRelog" || mode == "streetRevoked" || mode == "streetShadow" {
				w.placeOnFloor(e, fishingVillage, 67, 64, 0)
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 85, 10000
				pet.HP = w.petMaxHP(pet)
			}
			e.char.Gold = 0
			w.observeResidentWorkLedger(e)
			bid := residentBid{Goal: "quest", Quest: plan.ID, Script: residentHeroIslandEntryScript.ID}
			r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
			if mode == "backup" {
				r.intent.Goal = "train"
			}
			if mode == "slots" {
				w.aiActors.activeScriptTrials = 6
			}
			if mode == "controller" {
				w.startResidentActivityScript(e, &residentHeroIslandEntryScript, plan.ID)
			} else if acted := w.runResidentScoredAction(e, bid); (acted && mode != "street" && mode != "streetRelog" && mode != "streetRevoked" && mode != "streetShadow") || r.earnGoal == nil || r.sharedAssist != nil || r.script != nil {
				t.Fatal("expected an unfunded quest without purchase")
			}
			w.aiActors.activeScriptTrials = 0
			if b := r.workLedger.block("script:" + bid.Script); b == nil || b.NeedGold != r.earnGoal.Target {
				t.Fatal("missing pre-start feather budget")
			}
			// The same journey must not gain another 500-coin requirement
			// when the resident walks out of the house to the village shop.
			if r.earnGoal.Target != 7500+w.residentProtectedGold(e)+500 {
				t.Fatalf("incomplete fare target %d protected %d", r.earnGoal.Target, w.residentProtectedGold(e))
			}
			if mode == "street" || mode == "streetRelog" || mode == "streetRevoked" || mode == "streetShadow" {
				// Keep the selected intent through the first observation.
				w.observeResidentWorkLedger(e)
				if w.aiActors.workLedgerStats.SwitchedAfterBlock != 0 {
					t.Fatal("same quest counted as a different goal")
				}
				now = now.Add(time.Minute + time.Second)
			}
			if mode == "shadow" || mode == "streetShadow" {
				w.observeResidentWorkLedger(e)
				if w.aiActors.workLedgerStats.SwitchedAfterBlock != 0 {
					t.Fatal("shadow counted same quest as a switch")
				}
			}
			r.intent = residentIntent{}
			if mode == "reassigned" {
				delete(w.aiActors.activityScripts, plan.ID)
			}
			if mode == "filler" {
				// Let the resident choose field work. The supply fixture
				// otherwise disables all random encounters.
				w.placeOnFloor(e, fishingVillage, 91, 90, 0)
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.char.Gold = r.earnGoal.Target - 1
				w.Rules.EncounterRate = 12
				w.observeResidentWorkLedger(e)
				w.Rules.EncounterRate = 0
				b := r.workLedger.block("script:" + bid.Script)
				if b == nil || b.Filler == nil || r.workLedger.Resume != nil {
					t.Fatal("no earning action before funding")
				}
				w.placeOnFloor(e, 2006, 20, 16, 0)
			}
			if mode == "lateFunds" {
				now = now.Add(15 * time.Minute)
				w.observeResidentWorkLedger(e)
			}
			if mode == "expiredGoal" {
				now = r.earnGoal.Until
			}
			queued := mode == "queuedExpiry" || mode == "queuedChange"
			if mode == "paymentExpired" {
				now = r.earnGoal.Until.Add(-time.Second)
			}
			if queued {
				now = r.earnGoal.Until.Add(-time.Second)
				r.workLedger.Resume = &residentWorkResume{Key: "other", Deadline: now.Add(time.Minute), NextTry: now.Add(time.Minute)}
			}
			funded := 100000
			if mode == "street" || mode == "streetRelog" || mode == "streetRevoked" || mode == "streetShadow" {
				funded = r.earnGoal.Target
			}
			e.char.Gold = funded
			w.observeResidentWorkLedger(e)
			if queued {
				if len(r.workLedger.ResumeNext) != 1 {
					t.Fatal("expected the funded quest behind the pending resume")
				}
				r.workLedger.Resume = nil
				if mode == "queuedExpiry" {
					now = r.earnGoal.Until
				} else {
					delete(w.aiActors.activityScripts, plan.ID)
				}
				w.promoteResidentWorkResume(e, r.workLedger, now)
			}
			next := residentSelectedBid(r.intent)
			if mode == "streetShadow" && w.aiActors.workLedgerStats.BlockedByReason.Gold != 1 {
				t.Fatal("street shadow must count the fare gap exactly once")
			}
			if queued || mode == "streetShadow" || mode == "controller" || mode == "backup" || mode == "expiredGoal" || mode == "shadow" || mode == "reassigned" {
				if r.workLedger.Resume != nil || next.Goal == "quest" || e.char.Gold != funded {
					t.Fatal("unselected or expired quest reclaimed the resident")
				}
				return
			}
			if r.workLedger.Resume == nil || r.workLedger.Resume.Key != "quest:"+plan.ID || next.Goal != "quest" || next.Quest != plan.ID {
				t.Fatalf("no funded quest resume: bid=%+v blocks=%+v", next, r.workLedger.Blocked)
			}
			if mode == "fundedDetour" {
				l := r.workLedger
				l.current = residentWorkItem{}
				key := l.Resume.Key
				if l.find(residentTierShort, key) == nil {
					l.add(residentWorkEntry{Tier: residentTierShort, Key: key, Status: residentWorkActive}, &w.aiActors.workLedgerStats)
				}
				deadline := l.Resume.Deadline
				w.pushResidentWork(e, l, now)
				w.popResidentWork(e, l, deadline)
				if l.Resume != nil {
					t.Fatal("detour renewed a funded quest")
				}
				return
			}
			if mode == "streetRelog" {
				regular := r.intent
				r.intent = residentIntent{Goal: "explore", Until: now.Add(time.Minute)}
				if snap := w.aiActorSnapshot(e, e.char); snap.Intent == nil || snap.Intent.Goal != "explore" {
					t.Fatal("ordinary intent lost")
				}
				r.intent = regular
				data, err := json.Marshal(w.aiActorSnapshot(e, e.char))
				if err != nil {
					t.Fatal(err)
				}
				var saved aiActorSave
				if err := json.Unmarshal(data, &saved); err != nil {
					t.Fatal(err)
				}
				if saved.WorkLedger == nil || saved.WorkLedger.Resume == nil || !saved.WorkLedger.Resume.Deadline.Equal(r.workLedger.Resume.Deadline) {
					t.Fatal("lost the pending resume or its deadline")
				}
				if saved.Intent != nil {
					t.Fatal("funded order survived without its authorization")
				}
				r.workLedger = saved.WorkLedger
				r.intent = residentIntent{}

				delete(w.aiActors.activityScripts, plan.ID)
				// Actions may run before the ledger sees the restored resident.
				if w.stepResidentSelectedSkill(e) {
					t.Fatal("used stale order before first observation")
				}
				w.observeResidentWorkLedger(e) // initialize the restored ledger
				w.observeResidentWorkLedger(e) // revalidate pending work
				if r.workLedger.Resume != nil || e.char.Gold != funded || w.residentQuestFeatherCount(e, "feather:1000") != 0 || r.intent.Goal == "quest" {
					t.Fatalf("revoked after reload: intent=%q spent=%d", r.intent.Goal, funded-e.char.Gold)
				}
				return
			}
			if mode == "streetRevoked" {
				delete(w.aiActors.activityScripts, plan.ID)
				w.observeResidentWorkLedger(e)
				if r.workLedger.Resume != nil || next.fundedDispatch == nil || w.runResidentScoredAction(e, next) || e.char.Gold != funded || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
					t.Fatal("revoked dispatch still allowed street purchase")
				}
				return
			}
			if mode == "street" {
				for range 800 {
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.runResidentScoredAction(e, next)
					if e.char.Gold != funded {
						break
					}
				}
				if e.char.Gold != funded-7500 || w.residentQuestFeatherCount(e, "feather:1000") != 1 {
					t.Fatal("expected one village purchase after funding")
				}
				return
			}
			start = func() bool { return w.runResidentScoredAction(e, next) }
		}
		if mode == "refilled" {
			w.aiActors.activeScriptTrials = 5
			p.resident.nativeRouteFees = map[string]time.Time{heroSlotRecallKey: w.now().Add(time.Hour)}
		}
		if !start() || p.resident.sharedAssist == nil || p.resident.script != nil {
			t.Errorf("expected supply before entry: %+v", p.history)
			return
		}
		if mode == "refilled" {
			w.aiActors.activeScriptTrials = 6
		}
		clock := w.now
		defer func() { w.now = clock }()
		if err := stepSupplyUntilReleased(w, e); err != nil {
			t.Error(err)
			return
		}
		feathers := func() int { return w.residentQuestFeatherCount(e, "feather:1000") }
		if mode == "refilled" {
			if e.char.Gold != 100000 || feathers() != 0 || p.resident.afterSupply != nil || !p.resident.nativeRouteFees[heroEntryFareKey].IsZero() {
				t.Error("full roster repurchased during supply")
			}
			return
		}
		if mode == "paymentExpired" {
			if w.aiActors.workLedgerStats.BlockedByReason.Item != 0 || e.char.Gold != 100000 || feathers() != 0 || p.resident.afterSupply != nil {
				t.Fatal("expired native quest spent gold or resumed after checkout")
			}
			return
		}
		if e.char.Gold != 92500 || feathers() != 1 || w.exBagEntries(e, 2414) != 1 {
			t.Errorf("after supply: gold=%d feathers=%d floor=%d history=%+v", e.char.Gold, feathers(), e.floor, p.history)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		checkSavedFare()
		if p.resident.afterSupply == nil {
			t.Error("no return after purchase")
			return
		}
		if mode == "paidExpired" {
			res := p.resident.workLedger.Resume
			if res == nil || p.resident.afterSupply.freightResume != res {
				t.Fatal("missing funding on receipt")
			}
			res.Deadline = now
			w.resumeSuppliedActivity(e)
			if p.resident.script != nil || feathers() != 1 || e.char.Gold != 92500 {
				t.Fatal("expired receipt used the feather")
			}
			return
		}
		switch mode {
		case "expired", "missing", "replaced", "capacity":
			switch mode {
			case "capacity":
				w.aiActors.activeScriptTrials = 6
			case "expired":
				now = now.Add(time.Minute)
			case "missing":
				e.inv = &inventory{}
				e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
			case "replaced":
				p.resident.afterSupply.entity = &entity{}
			}
			w.stepAIResident(e)
			if p.resident.afterSupply != nil || p.resident.sharedAssist != nil || p.resident.script != nil || e.char.Gold != 92500 {
				t.Error("stale return restarted the task or paid again")
			}
			return
		case "auto", "funded", "lateFunds", "filler", "slots":
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
			if p.resident.afterSupply != nil || (e.floor != 1000 && p.resident.script == nil) {
				t.Errorf("no autonomous return: %q floor=%d", p.goal, e.floor)
				return
			}
		case "explicit":
			if !start() {
				t.Errorf("entry rejected after supply at %d: %+v", e.floor, p.history)
				return
			}
		}
		for range 500 {
			if e.floor == 1000 || p.resident.script == nil {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
		}
		if e.floor != 1000 || feathers() != 0 || e.char.Gold != 92500 || w.exBagEntries(e, 2414) != 1 {
			t.Errorf("after flight: floor=%d gold=%d feathers=%d history=%+v", e.floor, e.char.Gold, feathers(), p.history)
			return
		}
		if mode == "auto" {
			for range 500 {
				if p.resident.script == nil {
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepAIResident(e)
			}
			if p.resident.script != nil || e.floor != 500 || feathers() != 0 || e.char.Gold != 92500 || w.exBagEntries(e, 2414) != 1 {
				t.Errorf("arrival: floor=%d gold=%d history=%+v", e.floor, e.char.Gold, p.history)
			}
			out := p.resident.scriptExperience[residentHeroIslandEntryScript.ID]
			if !out.Useful || out.InputValue <= 0 || !w.nativeActivityComplete(e, plan) {
				t.Errorf("arrival not credited: %+v", out)
			}
			// Same entry from a village house would cost a second feather.
			w.placeOnFloor(e, 2006, 20, 16, 0)
			now = now.Add(30 * time.Second)
			if start() || p.resident.sharedAssist != nil || e.char.Gold != 92500 {
				t.Error("ordered the same paid flight again")
				return
			}
			p.resident.lastScript = "other"
			if start() {
				t.Fatal("another script cleared the fare hold")
			}
			old := now
			now = out.Until
			if w.holdHeroEntryFare(e, plan, "feather:1000") {
				t.Fatal("expired fare hold")
			}
			now = old
			// At the gate the entry is free. Other journeys are not blocked.
			w.placeOnFloor(e, 1000, 70, 48, 0)
			if !start() || e.floor != 500 || e.char.Gold != 92500 {
				t.Error("free entry was blocked")
			}
			for range 500 {
				if p.resident.script == nil {
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepAIResident(e)
			}
			p.resident.lastScript = "other"
			w.placeOnFloor(e, 2006, 20, 16, 0)
			if p.resident.script != nil || start() || p.resident.sharedAssist != nil || e.char.Gold != 92500 {
				t.Error("free re-entry reset paid hold")
			}
			now = out.Until.Add(-time.Second)
			checkSavedFare()
			if !w.holdHeroEntryFare(e, plan, "feather:1000") {
				t.Error("free trip shortened original paid deadline")
			}
			now = out.Until
			if w.holdHeroEntryFare(e, plan, "feather:1000") {
				t.Error("free trip extended original paid deadline")
			}

		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics", n)
	}
}

// Start the contract once. All subsequent choices, including the return
// from the foreign shop, must be made by the resident controller.
func TestResidentTripReturnsToContract(t *testing.T) {
	for _, mode := range []string{"normal", "gateHold", "threeSlots", "indoor", "price", "missingFare", "bothHeld", "replaced", "expiredAtShop"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.Rules.EncounterRate = 0
				p := w.aiActors.profiles[aiCompanionProfiles]
				r := p.resident
				c := r.circuit
				p.char.Level, p.char.Gold = 40, 100000
				origin, at := c.villageFloor, c.counter
				if mode == "indoor" {
					origin, at = c.homeFloor, c.home
				}
				e := w.placeAIActor(p, origin, at.x, at.y)
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.inv = &inventory{}
				want := activities.ContractItem{ID: 1402, Name: game.Items[1402].Name}
				if mode == "threeSlots" {
					for i := data.EquipSlots; i < data.ItemSlots-3; i++ {
						e.inv[i] = w.newItem(game.Items[2414])
					}
				}
				prog := &activities.Script{Floor: origin, ID: "test-trip-return", Title: "跨村采购接续", Category: "任务", Code: [][]string{{"delay", "5000"}, {"end"}}, Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{Items: []activities.ContractItem{want}}}}
				w.aiActors.scripts = map[string]*activities.Script{prog.ID: prog}
				w.aiActors.scriptStarts = map[int][]residentScriptEntry{origin: {{program: prog, anchor: activities.Point{e.x, e.y}, trial: true}}}
				choices, _ := w.residentScriptPreparation(e, prog)
				if len(choices) != 1 || choices[0].kind != remedyTrip || len(choices[0].trip.feathers) != 2 {
					t.Error("missing original quote")
					return
				}
				cost := choices[0].gold
				if mode == "bothHeld" {
					for _, line := range choices[0].trip.feathers {
						w.addItem(e.inv, w.newItem(line.good.def))
						cost -= line.good.price
					}
				}
				now := w.now()
				clock := w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				var funded *residentWorkResume
				if mode == "replaced" || mode == "expiredAtShop" {
					w.EnableResidentWorkLedger("on")
					bid := residentBid{Goal: "script", Script: prog.ID}
					r.intent = residentIntent{Goal: "script", Ranking: &[13]residentBid{bid}, Until: now.Add(30 * time.Minute)}
					r.lastScript, r.lastScriptUntil, r.nextScriptTrial = residentFreightScript.ID, now.Add(20*time.Minute), now.Add(4*time.Minute)
					funded = &residentWorkResume{Bid: bid, Key: "script:" + prog.ID, Deadline: r.intent.Until, gapTrial: r.nextScriptTrial, gapCooldown: r.lastScriptUntil, freightFunded: true}
					w.ensureResidentWorkLedger(e).Resume = funded
				}
				if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: prog.ID}) {
					t.Error("not started")
					return
				}
				visited, held := false, false
				for i := 0; i < 1800; i++ {
					if e.floor == 1000 && !visited {
						visited = true
						if mode == "price" {
							shop := choices[0].trip.shop
							original := shop.npc
							changed := *original
							changed.Arg = "buy_rate:10|" + original.Arg
							shop.npc = &changed
							defer func() { shop.npc = original }()
							if !slices.ContainsFunc(w.npcShopGoods(shop), func(g shopGood) bool { return g.def.ID == 1402 && g.price > choices[0].good.price }) {
								t.Error("expected higher shop price")
								return
							}
						}
					}
					if funded != nil && r.afterSupply != nil && !visited {
						if r.afterSupply.freightResume != funded {
							t.Error("lost fare authorization")
							return
						}
						if mode == "replaced" {
							other := *funded
							r.workLedger.Resume = &other
							w.stepAIResident(e)
							if e.floor != origin || e.char.Gold != 90500 || r.prepTrip != nil {
								t.Error("replaced request flew")
							}
							return
						}
						r.nextScriptTrial = now.Add(time.Second)
						funded.gapTrial = r.nextScriptTrial
						now = r.nextScriptTrial
						w.stepAIResident(e)
						if r.prepTrip == nil || r.prepTrip.freightResume != funded {
							t.Error("lost authorization after cooldown")
							return
						}
						funded.Deadline = now
						continue
					}
					if mode == "gateHold" && !visited && !held && r.afterSupply != nil {
						w.aiActors.adaptiveTraining = true
						r.training.gateBounces = 1
						r.training.gateRecheck = now.Add(2 * time.Minute)
						r.training.gateProbe = now.Add(residentGateRecheck)
						r.training.gateHoldState = residentGateStateOf(e)
						held = w.residentGateHeld(e)
						if !held {
							t.Error("expected a village hold after buying fares")
							return
						}
						now = now.Add(time.Second)
						e.stepTokens = 2
						w.stepAIResident(e)
						if r.afterSupply != nil {
							t.Error("village hold intercepted the first supply decision")
							return
						}
						continue
					}
					if mode == "missingFare" && r.afterSupply != nil && !visited {
						e.inv = &inventory{}
						w.stepAIResident(e)
						if e.floor != fishingVillage || e.char.Gold != 90500 || r.afterSupply != nil || r.sharedAssist != nil || r.script != nil {
							t.Error("missing fares were reused or purchased again")
						}
						return
					}
					if r.script != nil || (r.sharedAssist == nil && r.afterSupply == nil && r.prepTrip == nil) {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.stepAIResident(e)
				}
				if mode == "gateHold" && !held {
					t.Error("missed supply decision")
				}
				if !visited || e.floor != origin || r.prepTrip != nil || r.afterSupply != nil {
					t.Errorf("trip not settled visited=%v floor=%d gold=%d goal=%s", visited, e.floor, e.char.Gold, p.goal)
					return
				}
				if mode == "expiredAtShop" {
					if e.char.Gold != 90500 || w.contractItemCount(e, want) != 0 {
						t.Error("expired purchase")
					}
					return
				}
				if mode == "price" {
					for range 3 {
						now = now.Add(time.Second)
						w.runResidentScoredAction(e, residentBid{Goal: "script", Script: prog.ID})
					}
					if r.sharedAssist != nil || r.prepTrip != nil || e.char.Gold != 90500 || w.contractItemCount(e, want) != 0 || r.script != nil {
						t.Error("over-budget purchase or restart")
					}
					return
				}
				t.Logf("resumed floor=%d cost=%d item=%d", e.floor, 100000-e.char.Gold, w.contractItemCount(e, want))
				if r.script == nil || r.script.entryID != prog.ID || w.contractItemCount(e, want) != 1 || 100000-e.char.Gold != cost || w.residentQuestFeatherCount(e, "feather:1000")+w.residentQuestFeatherCount(e, "feather:2000") != 0 {
					t.Errorf("return not resumed, active=%v cost=%d want=%d item=%d goal=%s", r.script != nil, 100000-e.char.Gold, cost, w.contractItemCount(e, want), p.goal)
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

func TestHeroEntryLegacyPaidFare(t *testing.T) {
	now := time.Unix(15000, 0)
	until := now.Add(12 * time.Minute)
	old := aiActorSave{ScriptExperience: map[string]residentScriptExperience{residentHeroIslandEntryScript.ID: {InputValue: 7500, Until: until}}}
	r := &aiResident{}
	r.restoreTravelFees(&old, now)
	if !r.nativeRouteFees[heroEntryFareKey].Equal(until) {
		t.Error("legacy payment dropped")
	}
	r.restoreTravelFees(&old, until)
	if len(r.nativeRouteFees) != 0 {
		t.Error("revived expired fare")
	}
	old.NativeRouteFees = map[string]time.Time{heroEntryFareKey: until.Add(time.Minute)}
	r.restoreTravelFees(&old, now)
	if !r.nativeRouteFees[heroEntryFareKey].Equal(until.Add(time.Minute)) {
		t.Error("newer fee shortened")
	}
}

func TestPreparationOrderBudget(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "fare-683", fishingVillage, 91, 90)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		items := []activities.ContractItem{{Name: "feather:3300"}, {Name: "feather:30502"}, {Name: "feather:5106"}}
		req := activities.ContractRequires{Items: items}
		h := w.players[int(c.ID)]
		h.inv = &inventory{}
		h.char.Gold = 100
		gaps, order := w.playerGaps(h, w.contractShortfalls(h, req), nil)
		if len(order) != 0 || len(gaps) != 3 || !strings.Contains(gaps[0].remedy, "合计 23000 石币") || !strings.Contains(gaps[0].remedy, "还差 22900 石币") || h.char.Gold != 100 {
			t.Errorf("wrong player quote: %+v", gaps)
		}
		h.char.Gold = 22999
		gaps, order = w.playerGaps(h, w.contractShortfalls(h, req), nil)
		if len(order) != 0 || len(gaps) != 3 || !strings.Contains(gaps[2].remedy, "还差 1 石币") || h.char.Gold != 22999 {
			t.Errorf("partial budget: %+v", gaps)
		}
		h.char.Gold = 23000
		_, order = w.playerGaps(h, w.contractShortfalls(h, req), nil)
		if len(order) != 3 || h.char.Gold != 23000 {
			t.Errorf("funded preview: %d lines, gold %d", len(order), h.char.Gold)
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.inv = &inventory{}
		e.char.Gold = 0
		p.resident.credit.Principal = 200
		program := &activities.Script{ID: "t683-three", Title: "三张羽毛", Floor: fishingVillage, Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: req}}
		want := 23000 + w.residentProtectedGold(e)
		for _, gold := range []int{0, want - 1} {
			e.char.Gold = gold
			remedies, gap := w.residentScriptPreparation(e, program)
			if len(remedies) != 0 || gap == nil || gap.Kind != shortfallGold || gap.Need != want || p.resident.earnGoal != nil || e.char.Gold != gold {
				t.Errorf("gold %d: want target %d, got %+v", gold, want, gap)
			}
		}
		e.char.Gold = want
		remedies, gap := w.residentScriptPreparation(e, program)
		if gap != nil || len(remedies) != 3 {
			t.Errorf("funded order: %d remedies, gap %+v", len(remedies), gap)
			return
		}
		for _, line := range remedies {
			if line.kind != remedyBuy || line.good.def == nil {
				t.Errorf("unexpected remedy: %s", line.kind)
				return
			}
		}
		for slot := data.EquipSlots; slot < data.ItemSlots-2; slot++ {
			h.inv[slot] = w.newItem(game.Items[1402])
			e.inv[slot] = w.newItem(game.Items[1402])
		}
		h.char.Gold, e.char.Gold = 0, 0
		gaps, order = w.playerGaps(h, w.contractShortfalls(h, req), nil)
		if len(order) != 0 || len(gaps) != 3 || !strings.Contains(gaps[0].remedy, "腾出 1 格") {
			t.Errorf("bag preview: %+v", gaps)
		}
		_, gap = w.residentScriptPreparation(e, program)
		if gap == nil || gap.Kind != shortfallBag || gap.Need != 3 {
			t.Errorf("bag should come first: %+v", gap)
		}
		e.inv = &inventory{}
		stored := w.newItem(game.Items[1402])
		stored.Pile = 2
		e.char.Pool = poolString([]*Item{stored})
		withdraw := residentScriptRemedy{kind: remedyWithdraw, count: 2, shortfall: itemShortfall(activities.ContractItem{ID: 1402, Count: 2}, 0)}
		mixed := pricePrepOrder([][]residentScriptRemedy{{withdraw}, remedies[:1], remedies[1:2]}, 0)
		if !w.accountPrepWithdrawals(e, &mixed) || mixed.slots != 3 || mixed.gold != remedies[0].gold+remedies[1].gold || w.poolItemCount(e, withdraw.shortfall.Item) != 2 {
			t.Errorf("stacked withdrawal: %+v", mixed)
		}
		renamed := *stored
		renamed.Name = "改名的寄存物品"
		e.char.Pool = poolString([]*Item{&renamed, stored})
		withdraw.shortfall = itemShortfall(activities.ContractItem{Name: game.Items[1402].Name, Count: 2}, 0)
		mixed = pricePrepOrder([][]residentScriptRemedy{{withdraw}, remedies[:1]}, 0)
		free := w.freeBagSlots(e)
		if !w.accountPrepWithdrawals(e, &mixed) || mixed.slots != 3 || !w.withdrawResidentPoolItem(e, withdraw.shortfall) || free-w.freeBagSlots(e) != 2 || w.contractItemCount(e, withdraw.shortfall.Item) != 2 {
			t.Errorf("renamed stack must occupy a slot without satisfying the name: %+v", mixed)
		}
		e.inv = &inventory{}
		e.char.Pool = ""
		e.inv[data.EquipSlots] = w.newItem(remedies[1].good.def)
		e.char.Gold = 0
		_, gap = w.residentScriptPreparation(e, program)
		if gap == nil || gap.Need != want-remedies[1].gold {
			t.Errorf("carried ticket not credited: %+v", gap)
		}
	})
}

func TestPlayerCaveCampaignPreparationBudget(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "cave-fare", fishingVillage, 91, 90)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.inv = &inventory{}
		e.char.Level = 100
		for _, event := range []int{4, 42, 39} {
			e.setEventDone(event)
		}
		for _, gold := range []int{100, 23000} {
			e.char.Gold = gold
			entry := w.playerCaveCampaignEntry(e)
			w.describeEntryGaps(e, &entry)
			if len(entry.Gaps) != 3 || e.char.Gold != gold {
				t.Errorf("depth of preview: %+v", entry)
				return
			}
			if gold == 100 {
				if !strings.Contains(entry.Gaps[0].Remedy, "还差 22900 石币") || len(entry.FillItems) != 0 || entry.FillGold != 0 {
					t.Errorf("insufficient budget: %+v", entry)
				}
			} else if entry.FillGold != 23000 || len(entry.FillItems) != 3 {
				t.Errorf("funded campaign should request confirmation for three tickets: %+v", entry)
			}
		}
	})
}

func TestPrepOrderReservesLaterLines(t *testing.T) {
	near := residentScriptRemedy{kind: remedyBuy, gold: 160, count: 1, minutes: 0.5}
	far := residentScriptRemedy{kind: remedyBuy, gold: 100, count: 1, minutes: 4}
	options := [][]residentScriptRemedy{{near, far}, {far}, {far}}
	for _, budget := range []int{0, 300, 359, 360} {
		order := pricePrepOrder(options, budget)
		want := 300
		if budget >= 360 {
			want = 360
		}
		if order.gold != want || len(order.lines) != 3 || order.lines[0].gold != want-200 {
			t.Errorf("budget %d: %+v", budget, order)
		}
	}
	fast, slow, last := near, far, far
	fast.gold, slow.gold, last.gold = 600, 400, 7500
	if got := pricePrepOrder([][]residentScriptRemedy{{fast, slow}, {last}}, 10000); got.gold != 8100 {
		t.Errorf("reserving cash changed travel scoring: %+v", got)
	}
	middle := residentScriptRemedy{kind: remedyBuy, gold: 125, count: 1, minutes: 2.5}
	options[0] = append(options[0], middle)
	if got := pricePrepOrder(options, 330); got.gold != 325 {
		t.Errorf("best affordable shop: %+v", got)
	}
	options[0] = []residentScriptRemedy{{kind: remedyWithdraw, count: 1}}
	for _, budget := range []int{0, 200} {
		got := pricePrepOrder(options, budget)
		if got.gold != 200 || got.slots != 3 || len(got.lines) != 3 || got.lines[0].kind != remedyWithdraw {
			t.Errorf("stored item plus both purchases: %+v", got)
		}
	}
	for _, kind := range []residentScriptRemedyKind{remedyTransport, remedyTrip} {
		options[1] = []residentScriptRemedy{{kind: kind}}
		if got := pricePrepOrder(options, 0); len(got.lines) != 0 {
			t.Errorf("mixed %s incorrectly priced as village purchase", kind)
		}
	}
}

func TestResidentVillageCheckout(t *testing.T) {
	for _, mode := range []string{"success", "lost", "expired", "replaced"} {
		t.Run(mode, func(t *testing.T) { testResidentVillageCheckout(t, mode) })
	}
}
func testResidentVillageCheckout(t *testing.T, mode string) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, prog := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.char.Gold = 100000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		e.noenemy = 1 << 30
		r.nextGearSupply = now.Add(time.Hour)
		offer := w.energySupplyOffer(e, fishingCircuit.clinicFloor, 10000, 10, 0)
		if offer.shop == nil {
			t.Error("missing clinic offer")
			return
		}
		items := []activities.ContractItem{{Name: "feather:1000"}, {ID: offer.good.def.ID, Count: 2}}
		prog.Floor, prog.Category = fishingVillage, "任务"
		prog.Code = [][]string{{"walkpos", "89", "90"}, {"delay", "5000"}, {"end"}}
		prog.Contract = &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{Items: items}}
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{fishingVillage: {{program: prog, anchor: activities.Point{91, 90}, trial: true}}}
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: prog.ID}) || r.sharedAssist == nil || r.sharedAssist.care != careSupply {
			t.Error("supply did not start")
			return
		}
		clinic, handoff := false, false
		for range 900 {
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
			clinic = clinic || e.floor == fishingCircuit.clinicFloor
			if !handoff && r.afterSupply != nil {
				handoff = true
				if r.afterSupply.program != prog || e.floor != fishingCircuit.clinicFloor || r.afterSupply.villageShop != e.floor {
					t.Error("missing shop or wrong original script")
					return
				}
				switch mode {
				case "replaced":
					replacement := *prog
					w.aiActors.scripts[prog.ID] = &replacement
				case "lost":
					slot, item := w.residentScriptNamedItem(e, items[0].Name)
					if item == nil {
						t.Error("no feather before simulated loss")
						return
					}
					e.inv[slot] = nil
				case "expired":
					*now = r.afterSupply.until
				}
			}
			if r.script != nil && r.script.entryID == prog.ID && r.script.pc > 0 && e.floor == fishingVillage && e.x == 89 && e.y == 90 {
				break
			}
			if r.sharedAssist == nil && r.afterSupply == nil && r.script == nil {
				break
			}
		}
		wantFeather := 1
		if mode == "lost" {
			wantFeather = 0
		}
		if !clinic || !handoff || e.char.Gold != 100000-7500-2*offer.good.price || w.contractItemCount(e, items[0]) != wantFeather || w.contractItemCount(e, items[1]) != 2 {
			t.Errorf("order: clinic=%v gold=%d", clinic, e.char.Gold)
		}
		if mode != "success" {
			if r.afterSupply != nil || r.sharedAssist != nil || r.script != nil || e.assistTask != nil {
				t.Error("stale order started another action")
			}
			return
		}
		if r.script == nil || r.script.entryID != prog.ID || r.script.pc == 0 || e.floor != fishingVillage || e.x != 89 || e.y != 90 {
			t.Errorf("original route not resumed: map %d (%d,%d) task=%s active=%t pending=%t", e.floor, e.x, e.y, e.aiActor.goal, r.script != nil, r.afterSupply != nil)
		}
	})
}

// The feather bought for a fresh order can also unblock an older quest.
func TestResidentVillageCheckoutCheckpoint(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, prog := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.char.Level, e.char.Gold = 110, 100000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[2414])
		e.setEventNow(2)
		e.setEventDone(4) // Leave the unrelated adult rite out of the scheduling decision.
		r.nextGearSupply = now.Add(time.Hour)
		quest := &residentHeroIslandEntryScript
		w.aiActors.scripts[quest.ID] = quest
		run := w.newResidentScriptRun(e, quest, time.Minute)
		run.activityID = "hero-island-entry"
		cp := w.residentScriptCheckpoint(e, run, false)
		if cp == nil {
			t.Error("missing checkpoint")
			return
		}
		r.scriptCheckpoint = cp
		if reason, wait := w.residentCheckpointProblem(e, cp); !wait || reason != "" {
			t.Errorf("checkpoint should be waiting for a feather: %q", reason)
			return
		}
		prog.Floor, prog.Category = fishingVillage, "任务"
		prog.Code = [][]string{{"delay", "5000"}, {"end"}}
		prog.Contract = &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{Items: []activities.ContractItem{{Name: "feather:1000"}}}}
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{fishingVillage: {{program: prog, anchor: activities.Point{91, 90}, trial: true}}}
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: prog.ID}) || r.sharedAssist == nil {
			t.Error("missing supply")
			return
		}
		for i := 0; i < 900 && r.sharedAssist != nil; i++ {
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
		}
		if e.char.Gold != 92500 || r.scriptCheckpoint != cp || r.afterSupply == nil {
			t.Error("missing paid order or saved quest")
			return
		}
		if reason, wait := w.residentCheckpointProblem(e, cp); wait || reason != "" {
			t.Errorf("checkpoint did not become ready: %q", reason)
			return
		}
		w.aiActors.adaptiveTraining = true
		*now = now.Add(time.Second)
		w.stepAIResident(e)
		if r.afterSupply != nil || r.script == nil || r.script.entryID != quest.ID || r.scriptCheckpoint != nil {
			t.Errorf("wrong handoff: %s pending=%t saved=%t", e.aiActor.goal, r.afterSupply != nil, r.scriptCheckpoint != nil)
		}
	})
}

func TestPlayerCaveCampaignShinkuFeatherList(t *testing.T) {
	w, db, _ := setup(t)
	for _, start := range []struct{ floor, x, y int }{{fishingVillage, 91, 90}, {5106, 26, 16}} {
		c := newChar(t, db, fmt.Sprintf("fare%d", start.floor), start.floor, start.x, start.y)
		cl := &fakeClient{}
		w.Enter(c, cl)
		floors := []int{3300, 30502, 5106}
		if start.floor == 5106 {
			floors = floors[:2]
		}
		for mask := 0; mask < 1<<len(floors); mask++ {
			missing := 0
			w.Do(func() {
				e := w.players[int(c.ID)]
				e.inv = &inventory{}
				e.char.Level, e.char.Gold = 100, 23000
				for _, event := range []int{4, 42, 39} {
					e.setEventDone(event)
				}
				for i, floor := range floors {
					if mask&(1<<i) == 0 {
						missing++
						continue
					}
					offer := w.residentFeatherOffer(e, fishingVillage, fmt.Sprintf("feather:%d", floor), 23000)
					if offer.good.def == nil {
						t.Errorf("no ticket for %d", floor)
						return
					}
					e.inv[data.EquipSlots+i] = w.newItem(offer.good.def)
				}
			})
			for _, id := range []string{caveCampaignID, playerQuestPrefix + "shinku-cave"} {
				entry := gapEntry(t, w, cl, int(c.ID), id)
				if len(entry.Gaps) != missing || (start.floor == fishingVillage && len(entry.FillItems) != missing) {
					t.Fatalf("id=%s start=%d mask=%d gaps=%v order=%v reason=%s", id, start.floor, mask, entry.Gaps, entry.FillItems, entry.Reason)
				}
				for i, floor := range []int{3300, 30502, 5106} {
					label := fmt.Sprintf("地图 %d）", floor)
					held := mask&(1<<i) != 0
					if strings.Contains(entry.Progress, label) != held || strings.Contains(entry.Reason, label) != (!held && i < len(floors)) {
						t.Errorf("id=%s start=%d mask=%d floor=%d progress=%s reason=%s", id, start.floor, mask, floor, entry.Progress, entry.Reason)
					}
				}
			}
		}
	}
}

func TestPlayerCaveCampaignShinkuSpaceAdvice(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "fare-space", fishingVillage, 91, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	for _, tc := range []struct {
		tickets, flightStack, free, short int
	}{
		{0, 0, 3, 1}, {0, 0, 4, 0},
		{2, 0, 1, 1}, {2, 0, 2, 0},
		{3, 1, 1, 0}, {3, 2, 1, 1}, {3, 2, 2, 0},
	} {
		w.Do(func() {
			e := w.players[int(c.ID)]
			e.inv = &inventory{}
			e.char.Level, e.char.Gold = 100, 23000
			for _, event := range []int{4, 42, 39} {
				e.setEventDone(event)
			}
			for i, floor := range []int{3300, 30502, 5106}[:tc.tickets] {
				offer := w.residentFeatherOffer(e, fishingVillage, fmt.Sprintf("feather:%d", floor), 23000)
				if offer.good.def == nil {
					t.Errorf("no ticket for %d", floor)
					return
				}
				item := w.newItem(offer.good.def)
				if floor == 5106 {
					item.Pile = tc.flightStack
				}
				e.inv[data.EquipSlots+i] = item
			}
			for i := data.EquipSlots + tc.tickets; i < data.ItemSlots-tc.free; i++ {
				e.inv[i] = w.newItem(g.Items[1568])
			}
		})
		for _, id := range []string{caveCampaignID, playerQuestPrefix + "shinku-cave"} {
			entry := gapEntry(t, w, cl, int(c.ID), id)
			if strings.Contains(entry.Progress, "建议出发前再腾") != (tc.short > 0) ||
				tc.short > 0 && !strings.Contains(entry.Progress, fmt.Sprintf("再腾 %d 格", tc.short)) ||
				len(entry.FillItems) != 3-tc.tickets || tc.tickets == 3 && entry.Reason != "" {
				t.Errorf("%s %+v progress=%s reason=%s order=%v", id, tc, entry.Progress, entry.Reason, entry.FillItems)
			}
		}
	}
}
