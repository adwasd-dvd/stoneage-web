package world

import (
	"maps"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Real bound resident practice and a native counter, on the loaded fishing
// overlay. The field leg explicitly invokes the native transporter and return
// to isolate the fare decision; the original 120s arm drives the scheduler.
func TestResidentPracticeLocalReturnFare615(t *testing.T) {
	for _, scenario := range []string{"free_local_recall", "protected_carry_needs_spare", "recall_blocked_before_departure", "recall_blocked_after_landing"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := trainingCampaignTestWorld(t)
			completed := false
			w.Do(func() { completed = practiceLocalReturnFare615(t, w, scenario) })
			if panics := w.Panics(); !completed || panics != 0 {
				t.Fatalf("return control did not reach its success boundary: completed=%t World panics=%d", completed, panics)
			}
		})
	}
}

// Keep the four original arms independently runnable. These are additional
// controls, with the same native kit, transport and return APIs.
func TestResidentPracticeReturnRecordAndHandback615(t *testing.T) {
	for _, scenario := range []string{"native_registered_fishing_record", "foreign_record_single_spare", "late_block_native_handback", "foreign_birth_single_spare", "foreign_record_late_warp_block", "foreign_birth_fare_over_budget"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := trainingCampaignTestWorld(t)
			completed := false
			w.Do(func() { completed = practiceLocalReturnFare615(t, w, scenario) })
			if panics := w.Panics(); !completed || panics != 0 {
				t.Fatalf("record/handback control did not reach its success boundary: completed=%t World panics=%d", completed, panics)
			}
		})
	}
}

// Native gate, field and counter steps are real; the credited income and
// post-triage recovery are fixtures, not battle payout or travel telemetry.
func TestResidentPracticeEarnsNativeReturnFare615(t *testing.T) {
	for _, scenario := range []string{"funded_once", "narrowed_during_funding", "revoked_during_funding",
		"cash_only_after_return", "low_hp_return_without_funding", "village_cash_without_gate",
		"new_gate_trip_after_clinic", "funded_gate_then_native_clinic", "clinic_fee_leaves_fare_short",
		"equal_explicit_cap_after_clinic", "replacement_cannot_use_clinic_fare"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, _ := trainingCampaignTestWorld(t)
			completed := false
			w.Do(func() { completed = practiceLocalReturnFare615(t, w, scenario) })
			if panics := w.Panics(); !completed || panics != 0 {
				t.Fatalf("fare control did not reach its success boundary: completed=%t World panics=%d", completed, panics)
			}
		})
	}
}

func practiceLocalReturnFare615(t *testing.T, w *World, scenario string) bool {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
		t.Error(err)
		return false
	}
	w.aiActors.nextTick = w.now().Add(time.Hour)
	for _, p := range w.aiActors.profiles {
		p.suspended = true
	}
	w.EnableAIResidentExpeditions()
	w.EnableFixedResidentLevelingCampaign()
	w.EnableMMTrainingCampaign()
	w.rnd = rand.New(rand.NewPCG(615, 2))
	if !w.aiWalkable(fishingVillage, 65, 64) || len(w.aiActors.profiles) <= aiCompanionProfiles+1 ||
		w.game.Battle == nil || w.game.Battle.Enemies[1479] == nil || w.game.Battle.Temps[w.game.Battle.Enemies[1479].TempNo] == nil {
		t.Error("fixture: actual counter tile, ordinary resident and starter definition required")
		return false
	}
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingVillage, 65, 64)
	if e == nil || e.x != 65 || e.y != 64 || residentCampaignProfile(e) {
		t.Error("fixture: no ordinary resident at the real counter tile")
		return false
	}
	prepareSharedAssistResident(w, e)
	e.char.Level, e.char.Trans, e.char.Gold, e.char.Charm = 9, 0, 50000, 100
	e.char.Hometown, e.char.Elder = 1, -1
	funding := false
	switch scenario {
	case "funded_once", "narrowed_during_funding", "revoked_during_funding",
		"cash_only_after_return", "low_hp_return_without_funding", "village_cash_without_gate":
		funding = true
	}
	clinicFunding := false
	switch scenario {
	case "new_gate_trip_after_clinic", "funded_gate_then_native_clinic", "clinic_fee_leaves_fare_short",
		"equal_explicit_cap_after_clinic", "replacement_cannot_use_clinic_fare":
		clinicFunding, funding = true, true
		nurse := w.careNurse(w.fishingResidentCircuit())
		if nurse == nil {
			t.Error("fixture: native fishing nurse absent")
			return false
		}
		chargeFrom, _, _ := healerRates(nurse)
		e.char.Level, e.char.Exp = max(e.char.Level, chargeFrom), 0
		if e.char.Level >= MaxLevel {
			t.Error("fixture: no chargeable non-max-level clinic control")
			return false
		}
	}
	registered := scenario == "native_registered_fishing_record" || scenario == "foreign_record_single_spare" || scenario == "foreign_record_late_warp_block"
	foreign := funding || scenario == "foreign_record_single_spare" || scenario == "foreign_birth_single_spare" ||
		scenario == "foreign_record_late_warp_block" || scenario == "foreign_birth_fare_over_budget"
	wantLanding := data.Hometown{Floor: fishingElderHouse, X: 20, Y: 16}
	if foreign {
		e.char.Hometown = 0
		wantLanding = data.Hometown{Floor: 1006, X: 15, Y: 22}
	}
	e.char.SavePoints = 1 << e.char.Hometown
	if registered {
		id := 5
		wantLanding = data.Hometown{Floor: fishingVillage, X: 65, Y: 58}
		if foreign {
			id = 4
			wantLanding = data.Hometown{Floor: 1000, X: 92, Y: 99}
		}
		if !registerPracticeReturn615(t, w, e, id, wantLanding) {
			return false
		}
		// The record control isolates the same kit counter after registration,
		// not the journey between villages.
		w.placeOnFloor(e, fishingVillage, 65, 64, e.dir)
	}
	wantRecord, wantBirth, wantElder, wantFlags := w.elderPos(e), e.char.Hometown, e.char.Elder, e.char.SavePoints
	if wantRecord != wantLanding || !registered && wantElder != -1 {
		t.Errorf("fixture: resolved record %+v, want %+v (registered=%t Elder=%d)", wantRecord, wantLanding, registered, wantElder)
		return false
	}
	pet := w.residentLevelOnePet(w.game.Battle.Enemies[1479], e.char.ID)
	if pet == nil {
		t.Error("fixture: no ordinary home-raised prospect")
		return false
	}
	e.pets.Battle, e.pets.Pets[1] = 1, pet
	e.char.HP, e.char.MP = w.maxHPMP(e)
	if funding {
		offer := w.trainingReturnOffer(e)
		if offer.shop == nil || offer.good.price <= 1 || !residentCounter(offer.shop).reached(e.x, e.y) {
			t.Error("fixture: real 13062 quote and counter required for funding control")
			return false
		}
		e.char.Gold = w.residentProtectedGold(e) + offer.good.price - 1
	}
	pets, cmd := w.residentPracticeGoals(e)
	if registered {
		// The identical targets without the planner's internal mode still
		// face the old public campaign rule; the wire command cannot opt in.
		g, why := w.bindTrainingGoals(e, cmd)
		if why != "" {
			t.Error("fixture: invalid goals for the unmarked control", why)
			return false
		}
		if _, why := w.trainingCampaignPlan(e, residentTrainingDestination{campaign: true, goals: g}); why == "" {
			t.Error("a true village record bypassed the unmarked campaign gate")
			return false
		}
	}
	if scenario == "equal_explicit_cap_after_clinic" {
		if pets[1] != pet || explicitPracticeCap615(w, e, cmd, w.residentDiscretionaryGold(e)) == nil {
			t.Error("fixture: equal explicit practice cap did not bind")
			return false
		}
	} else if pets[1] != pet || !w.runResidentScoredAction(e, residentBid{Goal: "pet", Script: trainingCampaignID, practiceGoals: pets}) {
		t.Error("fixture: native practice bid did not bind")
		return false
	}
	task := e.assistTask
	run := e.aiActor.resident.sharedAssist
	if task == nil || task.training == nil || run == nil || run.task != task || !task.training.pairPractice ||
		task.training.destination.goals == nil || task.training.destination.goals.target[0] <= e.char.Level {
		t.Error("fixture: missing original training, shared hold or own-level target")
		return false
	}
	train, goals := task.training, task.training.destination.goals
	train.gearLevel = e.char.Level // same completed gear check in all arms
	same := func(state string) bool {
		return e.assistTask == task && e.aiActor.resident.sharedAssist == run && task.state == state && task.training == train &&
			train.destination.goals == goals && goals.pets[1] == pet && train.wins == 0 && train.session.fees == 0
	}
	if clinicFunding {
		return observePracticeFareAfterClinic615(t, w, e, run, cmd, scenario)
	}
	if funding {
		return observePracticeFareFunding615(t, w, e, task, scenario, same)
	}
	stop, why := w.trainingCampaignPlan(e, train.destination)
	offer := w.trainingReturnOffer(e)
	gold := e.char.Gold
	if why != "" || stop.floor == 0 || stop.floor == fishingVillage || noWarpFloors[stop.floor] ||
		offer.shop == nil || offer.good.price <= 0 || offer.good.price > w.residentDiscretionaryGold(e) ||
		!residentCounter(offer.shop).reached(e.x, e.y) || w.hasItem(e, 13062) || w.trainingHasFreeLocalReturn(e, task) == foreign {
		t.Error("fixture: nonlocal training landing, expected local-recall eligibility and affordable 13062 required", why)
		return false
	}
	if scenario == "foreign_birth_fare_over_budget" {
		// Leave enough current cash but narrow this task's authorized cap.
		task.start.GoldLimit = offer.good.price - 1
		bag := e.inv.String()
		if !w.stepTrainingKit(e, task) || !same("paused") || e.floor != fishingVillage || e.char.Gold != gold ||
			e.inv.String() != bag || w.elderPos(e) != wantRecord || e.char.Hometown != wantBirth || e.char.Elder != wantElder || e.char.SavePoints != wantFlags {
			t.Error("unaffordable authorized fare should pause without purchase, departure or record change")
			return false
		}
		return true
	}
	var protected *Item
	var protectedSlot int
	blockRecall := func() bool {
		// Fixture introduces one real recall-blocking item which ordinary
		// solo feather use preserves. Exclude freight and microphones.
		var def *data.ItemDef
		for _, d := range w.game.Items {
			if d != nil && d.ID > 0 && d.DropAtLogout && d.Type != data.ItemWares && d.ID != 13062 &&
				d.ID != 2609 && d.ID != 2704 && (def == nil || d.ID < def.ID) {
				def = d
			}
		}
		if def == nil {
			return false
		}
		protected = w.newItem(def)
		protectedSlot = w.addItem(e.inv, protected)
		_, block := w.checkReturnHome(e)
		return protectedSlot >= data.EquipSlots && block == returnHomeProtectedItem && !w.automaticWarpBlocked(e)
	}
	needSpare := scenario == "protected_carry_needs_spare" || scenario == "recall_blocked_before_departure" || foreign
	if scenario != "protected_carry_needs_spare" && !foreign {
		bag := e.inv.String()
		if w.stepTrainingKit(e, task) || e.char.Gold != gold || e.inv.String() != bag || !same("running") {
			t.Error("safe local practice must pass the real kit gate without a purchase or counter walk")
			return false
		}
	}
	wantGold := gold
	var spare *Item
	if needSpare {
		if (!foreign && !blockRecall()) || w.trainingHasFreeLocalReturn(e, task) || !w.stepTrainingKit(e, task) || !same("running") {
			t.Error("necessary native spare purchase did not run")
			return false
		}
		wantGold -= offer.good.price
		slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58")
		if slot < data.EquipSlots || e.inv[slot].count() != 1 || e.char.Gold != wantGold {
			t.Error("necessary spare did not buy exactly one at the real price")
			return false
		}
		spare = e.inv[slot]
		bag := e.inv.String()
		if w.stepTrainingKit(e, task) || e.char.Gold != wantGold || e.inv.String() != bag || !same("running") {
			t.Error("the same kit task turned the already-held spare into a repeat purchase")
			return false
		}
	}

	// Reposition only within the starting village for this focused second
	// leg, then use the actual landing and the real return implementation.
	npc := w.fishingTrainingTransport()
	if npc == nil {
		t.Error("fixture: no native transporter")
		return false
	}
	near := false
	for _, d := range [][2]int{{-2, 0}, {2, 0}, {0, -2}, {0, 2}, {-1, 0}, {1, 0}} {
		x, y := npc.x+d[0], npc.y+d[1]
		if w.aiWalkable(fishingVillage, x, y) {
			w.placeOnFloor(e, fishingVillage, x, y, e.dir)
			near = trainingTransportNearby(e, npc)
			break
		}
	}
	if !near || !w.takeTrainingTransport(e, npc, stop) || !w.trainingCampaignAtStop(e) ||
		e.floor != stop.floor || e.char.Gold != wantGold || !same("running") {
		t.Error("native free transport did not land the same resident and practice")
		return false
	}
	if scenario == "late_block_native_handback" {
		if !blockRecall() {
			t.Error("fixture: failed to introduce native recall blocker after the landing")
			return false
		}
		return observePracticeReturnHandback615(t, w, e, task, run, protected)
	}
	late := scenario == "recall_blocked_after_landing"
	if late && !blockRecall() {
		t.Error("fixture: could not introduce the native recall block at the field stop")
		return false
	}
	if scenario == "foreign_record_late_warp_block" {
		def := w.game.Items[2609]
		if def == nil {
			t.Error("fixture: missing native microphone")
			return false
		}
		mic := w.newItem(def)
		slot := w.addItem(e.inv, mic)
		if slot < data.EquipSlots || !w.automaticWarpBlocked(e) {
			t.Error("fixture: live flight was not blocked")
			return false
		}
		pos := [3]int{e.floor, e.x, e.y}
		bag := e.inv.String()
		spareSlot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58")
		w.returnFromTraining(e)
		if [3]int{e.floor, e.x, e.y} != pos || spareSlot < data.EquipSlots || e.inv[spareSlot] != spare ||
			e.inv[slot] != mic || e.inv.String() != bag || e.char.Gold != wantGold || !same("paused") ||
			w.elderPos(e) != wantRecord || e.char.Hometown != wantBirth || e.char.Elder != wantElder || e.char.SavePoints != wantFlags {
			t.Error("blocked solo return moved the resident, lost goods or the original ticket, changed record, or failed to pause")
			return false
		}
		return true
	}
	bagAtReturn := e.inv.String()
	w.returnFromTraining(e)
	wantFloor, wantState := wantRecord.Floor, "running"
	if needSpare {
		wantFloor = fishingVillage
	} else if late {
		wantFloor, wantState = stop.floor, "paused"
	}
	if e.floor != wantFloor || e.char.Gold != wantGold || !same(wantState) || w.hasItem(e, 13062) ||
		protected != nil && e.inv[protectedSlot] != protected || !needSpare && e.inv.String() != bagAtReturn {
		t.Errorf("wrong native return: floor %d/%d state %q/%q gold %d/%d", e.floor, wantFloor, task.state, wantState, e.char.Gold, wantGold)
		return false
	}
	if late && (task.reason != assistReasonAction || !strings.Contains(task.detail, returnHomeProtectedItem.message())) {
		t.Error("late recall block did not preserve the native protected-item reason")
		return false
	}
	if needSpare && (e.x != 65 || e.y != 58) {
		t.Error("the single paid spare did not land at its original public destination")
		return false
	}
	if foreign || registered {
		if w.elderPos(e) != wantRecord || e.char.Hometown != wantBirth || e.char.Elder != wantElder || e.char.SavePoints != wantFlags {
			t.Error("return changed the resident's birth village or real NPC record")
			return false
		}
		if foreign {
			for _, item := range e.inv {
				if item == spare {
					t.Error("the purchased spare instance survived the one-ticket return")
					return false
				}
			}
		}
	}
	if !needSpare && !late {
		home := w.elderPos(e)
		if e.x != home.X || e.y != home.Y {
			t.Error("free return did not land on the original fishing-village record")
			return false
		}
	}
	return true
}

// Use the original SavePoint talk/confirmation, not a synthetic record.
func observePracticeFareFunding615(t *testing.T, w *World, e *entity, task *playerAssistTask, scenario string, same func(string) bool) bool {
	t.Helper()
	train := task.training
	offer := w.trainingReturnOffer(e)
	price := offer.good.price
	cap := task.start.GoldLimit
	initialGold, initialBag := e.char.Gold, e.inv.String()
	home, birth, elder, flags := w.elderPos(e), e.char.Hometown, e.char.Elder, e.char.SavePoints
	unspent := func(gold int) bool {
		return e.char.Gold == gold && e.inv.String() == initialBag && !w.hasItem(e, 13062) &&
			w.elderPos(e) == home && e.char.Hometown == birth && e.char.Elder == elder && e.char.SavePoints == flags
	}
	if cap != price-1 || cap != w.residentDiscretionaryGold(e) || !task.start.ConfirmGold || !same("running") ||
		w.trainingHasFreeLocalReturn(e, task) || !unspent(initialGold) {
		t.Error("fixture: same native binding must start exactly one spendable coin short, without a ticket")
		return false
	}
	clock := w.now
	now := w.now()
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	beat := func() {
		now = now.Add(time.Second)
		w.stepPlayerAssistTraining(e, task)
	}
	if scenario != "village_cash_without_gate" {
		for i := 0; i < 160 && e.floor == fishingVillage && same("running"); i++ {
			beat()
		}
		if e.floor != fishingOutskirts || !train.gate || !same("running") || !unspent(initialGold) {
			t.Errorf("first boundary: native exit into the fare gate not reached, floor=%d status=%s", e.floor, task.detail)
			return false
		}
		beat() // observe the safe, still-underfunded stationary branch before crediting any income
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if e.floor != fishingOutskirts || area == nil || area.ProbMax <= 0 || train.area != area.Index ||
			train.destination.floor != fishingOutskirts || !train.next.After(now) || !same("running") || !unspent(initialGold) {
			t.Errorf("first boundary: no real safe stationary fare step while short, floor=%d status=%s", e.floor, task.detail)
			return false
		}
		switch scenario {
		case "narrowed_during_funding":
			cap--
			task.start.GoldLimit = cap
		case "revoked_during_funding":
			task.start.ConfirmGold = false
		}
		low := scenario == "low_hp_return_without_funding"
		if low {
			e.char.HP = 1
			if w.residentDiscretionaryGold(e) >= price || !w.belowEncounterHP(e, 95) {
				t.Error("fixture: low-HP return is still short of usable funds")
				return false
			}
		} else {
			e.char.Gold = w.residentProtectedGold(e) + 2*price // simulated income, no fabricated transaction
		}
		returnGold := e.char.Gold
		goal := w.fishingResidentCircuit().returnVillage[0]
		warp, ok := w.game.WarpAt(fishingOutskirts, goal.x, goal.y)
		for i := 0; i < 80 && e.floor == fishingOutskirts && same("running"); i++ {
			beat()
		}
		if !ok || warp.Free != "" || e.floor != fishingVillage || e.floor != warp.ToFloor || e.x != warp.ToX || e.y != warp.ToY ||
			!same("running") || !unspent(returnGold) || train.clinic != low {
			t.Errorf("first boundary: native gate return/clinic split failed, floor=%d clinic=%t status=%s", e.floor, train.clinic, task.detail)
			return false
		}
		if low {
			// Isolate the later fare decision. This does not prove a clinic visit.
			if w.visitorFare(e, task) || !train.clinic || w.residentDiscretionaryGold(e) >= price || !unspent(returnGold) {
				t.Error("low-HP crossing must clear the gate without approving a fare")
				return false
			}
			train.clinic = false
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.char.Gold = w.residentProtectedGold(e) + 2*price
		}
	} else {
		e.char.Gold = w.residentProtectedGold(e) + 2*price // more cash at the counter is not a funding trip
	}
	if scenario == "cash_only_after_return" {
		// Walk to the counter on native steps, then isolate its live check
		// before visitorFare can send the resident back out to earn again.
		counter := residentCounter(offer.shop)
		before := e.char.Gold
		for i := 0; i < 160 && same("running") && e.floor == fishingVillage && !counter.reached(e.x, e.y); i++ {
			beat()
		}
		if !same("running") || e.floor != fishingVillage || !counter.reached(e.x, e.y) || !unspent(before) {
			t.Errorf("first boundary: native counter not reached before the spendable-gold control: %s", task.detail)
			return false
		}
		// A wallet large enough to pay is not enough after reserve/principal.
		e.char.Gold = w.residentProtectedGold(e) + price - 1
		if e.char.Gold < price || w.residentDiscretionaryGold(e) >= price {
			t.Error("fixture: expected nominal cash but insufficient discretionary gold")
			return false
		}
		before = e.char.Gold
		if !w.stepTrainingKit(e, task) || !same("paused") || !unspent(before) || task.start.GoldLimit != cap {
			t.Error("returned fare must not spend the reserve or principal")
			return false
		}
		return true
	}
	before := e.char.Gold
	if w.residentDiscretionaryGold(e) < 2*price {
		t.Error("fixture: enough spendable gold for two fares at the decision")
		return false
	}
	for i := 0; i < 160 && same("running") && !w.hasItem(e, 13062); i++ {
		if !unspent(before) || e.floor != fishingVillage {
			t.Error("changed assets or departed before the single native sale")
			return false
		}
		beat()
	}
	if task.start.GoldLimit != cap || e.floor != fishingVillage || w.elderPos(e) != home ||
		e.char.Hometown != birth || e.char.Elder != elder || e.char.SavePoints != flags {
		t.Error("fare decision must preserve the cap, village and original record")
		return false
	}
	if scenario != "funded_once" {
		if !same("paused") || !unspent(before) || !strings.Contains(task.detail, "足够预算") {
			t.Errorf("expected the fare gate to pause without one debit: %s", task.detail)
			return false
		}
		return true
	}
	slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58")
	if slot < data.EquipSlots || e.inv[slot].count() != 1 || w.countItem(e, 13062) != 1 || e.char.Gold != before-price ||
		!residentCounter(offer.shop).reached(e.x, e.y) || !same("running") {
		t.Errorf("first boundary: funded sale did not issue one native ticket and one exact debit: %s", task.detail)
		return false
	}
	ticket, bag := e.inv[slot], e.inv.String()
	beat()
	if !same("running") || e.char.Gold != before-price || e.inv.String() != bag || e.inv[slot] != ticket || task.start.GoldLimit != cap {
		t.Error("next beat must keep the same ticket without a second purchase or a budget change")
		return false
	}
	return true
}

// Use the same internal practice destination and the same numeric cap,
// without the scored planner's automatic-allowance binding.
func explicitPracticeCap615(w *World, e *entity, cmd proto.AssistTaskControl, cap int) *residentSharedAssist {
	cmd.ConfirmGold, cmd.GoldLimit = true, cap
	run, _ := w.holdResidentAssistAt(e, cmd, "明确限制的自选练习对照", nil, nil, assistResidentPractice)
	if run != nil {
		run.task.training.pairPractice = true
	}
	return run
}

func observePracticeFareAfterClinic615(t *testing.T, w *World, e *entity, run *residentSharedAssist, cmd proto.AssistTaskControl, scenario string) bool {
	t.Helper()
	task, tr := run.task, run.task.training
	goals := tr.destination.goals
	c := w.fishingResidentCircuit()
	offer, nurse := w.trainingReturnOffer(e), w.careNurse(c)
	if offer.shop == nil || nurse == nil {
		t.Error("fixture: native fare and nurse required")
		return false
	}
	price, fee, cap := offer.good.price, healerCost(e, nurse, true, false), task.start.GoldLimit
	entryGold, bag, home := e.char.Gold, e.inv.String(), w.elderPos(e)
	birth, elder, flags := e.char.Hometown, e.char.Elder, e.char.SavePoints
	if fee <= 0 || cap != price-1 || cap != w.residentDiscretionaryGold(e) || !task.start.ConfirmGold ||
		(tr.practiceFare == nil) != (scenario == "equal_explicit_cap_after_clinic") {
		t.Error("fixture: exact one-coin shortfall, paid care and the intended allowance source required")
		return false
	}
	clock, now := w.now, w.now()
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	same := func() bool {
		return !run.closed && e.aiActor.resident.sharedAssist == run && e.assistTask == task && task.state == "running" && task.training == tr &&
			tr.destination.goals == goals && goals.check(w, e) == "" && task.start.ConfirmGold && task.start.GoldLimit == cap &&
			w.elderPos(e) == home && e.char.Hometown == birth && e.char.Elder == elder && e.char.SavePoints == flags
	}
	beat := func() {
		now = now.Add(time.Second)
		w.stepPlayerAssistTraining(e, task)
	}
	noFare := func() bool { return !w.hasItem(e, 13062) && e.inv.String() == bag }
	walkDoor := func(goal aiWaypoint, gold int) bool {
		from, epoch := e.floor, e.moveEpoch
		warp, ok := w.game.WarpAt(from, goal.x, goal.y)
		for i := 0; i < 200 && same() && e.floor == from && e.moveEpoch == epoch && e.char.Gold == gold && noFare(); i++ {
			beat()
		}
		if !ok || warp.Free != "" || warp.ToFloor != goal.exitFloor || e.floor != warp.ToFloor || e.x != warp.ToX || e.y != warp.ToY ||
			e.moveEpoch != epoch+1 || e.char.Gold != gold || !noFare() || !same() {
			t.Errorf("expected native door %d→%d with no debit/warp substitution: floor=%d, %s", from, goal.exitFloor, e.floor, task.detail)
			return false
		}
		return true
	}
	field := func(gold int) *data.EncountArea {
		if !walkDoor(c.leaveVillage[0], gold) {
			return nil
		}
		beat() // safe, still short, on the original task's stationary beat
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if !same() || !tr.gate || tr.clinic || !noFare() || e.char.Gold != gold || e.floor != fishingOutskirts ||
			area == nil || area.ProbMax <= 0 || tr.area != area.Index || !tr.next.After(now) {
			t.Error("missing native short-of-fare beat at the actual gate encounter")
			return nil
		}
		return area
	}
	// Controlled victory, with the isolated reward set to the exact needed
	// difference. The real settlement owns both cash and earned; this is
	// not a natural fight, income rate, or evidence for the 120 s window.
	earn := func(area *data.EncountArea, credit int, low bool) bool {
		gold, earned, wins := e.char.Gold, tr.session.earned, tr.wins
		reward := w.Rules.BattleGold
		w.Rules.BattleGold = credit
		defer func() { w.Rules.BattleGold = reward }()
		w.startBattle(e, area)
		ft := e.fight
		if ft == nil || ft.room.practiceArea != area || e.trainingBattle(ft) != task {
			t.Error("controlled wild battle did not bind to the same gate/instance")
			return false
		}
		if low {
			ft.b.F[ft.slot].HP = 1
		}
		for _, foe := range ft.b.F {
			if foe != nil && !foe.Player && !foe.Pet {
				foe.HP, foe.Exp = 0, 0
			}
		}
		w.endBattle(ft.room, 0)
		if !same() || e.fight != nil || tr.wins != wins+1 || tr.session.earned-earned != credit || e.char.Gold-gold != credit ||
			!noFare() || w.belowEncounterHP(e, 95) != low {
			t.Errorf("native award/HP split differs: credit=%d/%d wallet=%d won=%d HP=%d", tr.session.earned-earned, credit, e.char.Gold-gold, tr.wins-wins, e.char.HP)
			return false
		}
		return true
	}
	area := field(entryGold)
	if area == nil {
		return false
	}
	secondTrip := scenario == "new_gate_trip_after_clinic"
	netShort := scenario == "clinic_fee_leaves_fare_short"
	if secondTrip {
		e.char.HP = 1 // force a short, low-HP return; no funding yet
	} else {
		credit := fee + 1
		if netShort {
			credit = fee
		}
		if !earn(area, credit, true) || w.residentDiscretionaryGold(e) < price {
			t.Error("fixture: first return must cross the gross fare threshold while hurt")
			return false
		}
	}
	beforeCare := e.char.Gold
	if !walkDoor(c.returnVillage[0], beforeCare) || !tr.clinic || !walkDoor(c.enterClinic[0], beforeCare) {
		return false
	}
	for i := 0; i < 120 && same() && e.floor == fishingClinic && tr.visits == 0 && e.char.Gold == beforeCare && noFare(); i++ {
		beat()
	}
	net := beforeCare - fee
	if !same() || e.floor != fishingClinic || !noFare() || e.char.Gold != net || tr.clinic || w.belowEncounterHP(e, 95) ||
		tr.visits != 1 || tr.session.fees != fee || tr.session.paidVisits != 1 || tr.session.freeVisits != 0 {
		t.Errorf("expected the one actual paid visit before any fare decision: paid=%d visits=%d HP=%d gold=%d", tr.session.fees, tr.visits, e.char.HP, e.char.Gold)
		return false
	}
	if !walkDoor(c.leaveClinic[0], net) {
		return false
	}
	if secondTrip {
		if w.residentDiscretionaryGold(e) >= price || tr.session.earned != 0 {
			t.Error("healing without enough gold must still require a fresh outing")
			return false
		}
		area = field(net)
		if area == nil || !earn(area, price-w.residentDiscretionaryGold(e), false) {
			return false
		}
		net = e.char.Gold
		if !walkDoor(c.returnVillage[0], net) || tr.clinic {
			return false
		}
	}
	if scenario == "replacement_cannot_use_clinic_fare" {
		w.finishPlayerAssistTask(e, "stopped", "换任务对照")
		w.closeResidentSharedAssist(e.aiActor, run, "换任务对照")
		next := explicitPracticeCap615(w, e, cmd, cap)
		if next == nil || next == run || next.task == task || next.task.training.practiceFare != nil || !run.closed ||
			next.task.start.GoldLimit != cap || !noFare() || e.char.Gold != net {
			t.Error("replacement must bind separately without the old trip or spend")
			return false
		}
		task = next.task
	}
	if netShort || scenario == "equal_explicit_cap_after_clinic" || scenario == "replacement_cannot_use_clinic_fare" {
		want := price
		if netShort {
			want--
		}
		// Check the live counter gate before a short wallet can choose a
		// fresh outing; the independent positive arm covers that outing.
		if w.residentDiscretionaryGold(e) != want || !w.stepTrainingKit(e, task) || task.state != "paused" ||
			!strings.Contains(task.detail, "足够预算") || !noFare() || e.char.Gold != net || e.floor != fishingVillage ||
			w.elderPos(e) != home || task.start.GoldLimit != cap {
			t.Errorf("insufficient net/explicit cap/new task must refuse without one fare debit: %s", task.detail)
			return false
		}
		return true
	}
	if w.residentDiscretionaryGold(e) != price {
		t.Error("positive control must pay at exactly the spendable fare boundary")
		return false
	}
	for i := 0; i < 160 && same() && e.floor == fishingVillage && e.char.Gold == net && noFare(); i++ {
		beat()
	}
	slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58")
	if !same() || e.floor != fishingVillage || slot < data.EquipSlots || w.countItem(e, 13062) != 1 ||
		e.char.Gold != net-price || tr.session.fees != fee || w.residentDiscretionaryGold(e) != 0 || !residentCounter(offer.shop).reached(e.x, e.y) {
		t.Errorf("expected one actual sale exactly at the protected-cash boundary: %s", task.detail)
		return false
	}
	ticket, paidBag := e.inv[slot], e.inv.String()
	beat()
	if !same() || e.inv[slot] != ticket || e.inv.String() != paidBag || e.char.Gold != net-price || tr.session.fees != fee {
		t.Error("next beat must not debit the same funding decision again")
		return false
	}
	return true
}

func registerPracticeReturn615(t *testing.T, w *World, e *entity, id int, landing data.Hometown) bool {
	t.Helper()
	birth := 0 // Different from the record, so birth fallback cannot pass.
	if id == 4 {
		birth = 2
	}
	e.char.Hometown, e.char.SavePoints = birth, 1<<birth
	beforeFlags := e.char.SavePoints
	var npc *entity
	for _, n := range w.floors[landing.Floor] {
		if n.npc == nil || n.npc.Function != "SavePoint" || n.hidden() {
			continue
		}
		if key, ok := savePointArg(n); ok && key == id && (npc == nil || n.id < npc.id) {
			npc = n
		}
	}
	if npc == nil || w.game.Elders[id] != landing || savePointFlag(e, id) || e.char.Elder != -1 || w.elderPos(e) == landing {
		t.Errorf("fixture: no unregistered native totem %d resolving to %+v from another birth village", id, landing)
		return false
	}
	spec, ok := data.ArgField(npc.npc.Arg, "GetItem")
	needs := parseNeeds(strings.Split(spec, ",")[0], "&", false)
	if !ok || len(needs) == 0 || strings.Contains(npc.npc.Arg, "NOITEM") {
		t.Error("fixture: expected the actual totem offering")
		return false
	}
	offerings := map[int]int{}
	for _, need := range needs {
		def := w.game.Items[need.ID]
		if def == nil || need.N <= 0 {
			t.Error("fixture: missing actual totem offering")
			return false
		}
		offerings[need.ID] += need.N
		for range need.N {
			if w.addItem(e.inv, w.newItem(def)) < data.EquipSlots {
				t.Error("fixture: could not carry the real totem offering")
				return false
			}
		}
	}
	gold, beforeBag := e.char.Gold, readShinzoWait615Trace(w, e).bag
	// Original facing reach is two, with no warp under the resident.
	for distance := 1; distance <= 2; distance++ {
		for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {-1, -1}, {-1, 1}, {1, -1}, {1, 1}} {
			x, y := npc.x+distance*d[0], npc.y+distance*d[1]
			if !w.aiWalkable(npc.floor, x, y) {
				continue
			}
			w.placeOnFloor(e, npc.floor, x, y, e.dir)
			w.talkNPC(e, npc)
			win := e.window
			if win == nil || win.npc != npc.id || win.seq != seqSavePoint || win.buttons&BtnYes == 0 {
				continue
			}
			if e.char.Elder != -1 || e.char.SavePoints != beforeFlags || e.char.Gold != gold || !maps.Equal(readShinzoWait615Trace(w, e).bag, beforeBag) {
				t.Error("totem changed the original record or assets before confirmation")
				return false
			}
			w.npcWindowReply(e.id, npc.id, win.seq, BtnYes, "")
			wantBag := maps.Clone(beforeBag)
			for item, count := range offerings {
				wantBag[item] -= count
				if wantBag[item] == 0 {
					delete(wantBag, item)
				}
			}
			if e.char.Elder != id || e.char.SavePoints != beforeFlags|1<<id || !savePointFlag(e, id) ||
				e.char.Hometown != birth || w.elderPos(e) != landing || e.char.Gold != gold || !maps.Equal(readShinzoWait615Trace(w, e).bag, wantBag) {
				t.Error("native confirmation did not consume exactly the real offering and preserve birth while registering the expected record")
				return false
			}
			w.dismissWindow(e)
			return true
		}
	}
	t.Errorf("native totem %d did not offer registration for %+v", id, landing)
	return false
}

func observePracticeReturnHandback615(t *testing.T, w *World, e *entity, task *playerAssistTask, run *residentSharedAssist, protected *Item) bool {
	t.Helper()
	clock := w.now
	start := clock()
	now := start
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	p, r := e.aiActor, e.aiActor.resident
	w.aiActors.nextTick = start // open the fixture's first real beat only
	p.suspended, p.nextStep = false, start
	// Same field leg and original practice, now genuinely needs recovery.
	// Do not call return, resume, drop, handback or cancellation from the test.
	e.char.HP = 1
	if !w.belowEncounterHP(e, 85) || w.residentCanFieldRecover(e) {
		t.Error("fixture: need actual low HP without field recovery")
		return false
	}
	before := readShinzoWait615Trace(w, e)
	record := w.elderPos(e)
	var paused, handed time.Time
	for !now.After(start.Add(3 * time.Minute)) {
		for _, step := range []func(){w.tickAIActors, w.tickConfiguredFieldRecovery, w.tickPlayerAssistTasks, w.tickHumanStayEncounters} {
			old := r.sharedAssistHandback
			step()
			current := readShinzoWait615Trace(w, e)
			originalItem := false
			for _, it := range e.inv {
				originalItem = originalItem || it == protected
			}
			if p.entity != e || e.aiActor != p || !originalItem || current.bag[protected.ID] != before.bag[protected.ID] || current.fares != before.fares ||
				w.elderPos(e) != record || e.floor == before.pos[0] && (current.gold != before.gold || !maps.Equal(current.bag, before.bag)) {
				t.Errorf("+%s original owner, protected goods, record or remote spend changed before safe return", now.Sub(start))
				return false
			}
			if current.task == task && task.state == "paused" {
				if task.reason != assistReasonAction || !strings.Contains(task.detail, returnHomeProtectedItem.message()) || run.closed || current.hold != run {
					t.Error("unexpected pause or loss of the original blocked return")
					return false
				}
				if paused.IsZero() {
					paused = now
				}
			} else if !paused.IsZero() && current.task == task && task.state == "running" && e.floor == before.pos[0] {
				t.Error("blocked return resumed while its original blocker remained")
				return false
			}
			if current.task != nil && current.task != task && current.training != nil && current.training.destination.campaign && e.floor == before.pos[0] {
				t.Error("blocked resident reselected a replacement training task while still out in the same field")
				return false
			}
			if hb := r.sharedAssistHandback; (!hb.at.Equal(old.at) || hb.id != old.id || hb.reason != old.reason) && hb.id == run.id && hb.reason == assistReasonAction && hb.at.Equal(now) &&
				!paused.IsZero() && run.closed && current.hold != run && current.task != task &&
				(task.result().Reason == assistReasonStopped || hb.planTask == task && hb.planEntity == e) {
				if !handed.IsZero() {
					t.Error("duplicate handback of the original blocked practice")
					return false
				}
				handed = now
			}
			if w.trainingBase(e) && e.floor != before.pos[0] && (current.task == task && current.hold == run || !handed.IsZero()) {
				t.Logf("+%s normal scheduler brought resident with original item to supported floor %d", now.Sub(start), e.floor)
				return true
			}
		}
		if !handed.IsZero() && now.Sub(handed) >= 30*time.Second {
			t.Logf("one explicit handback +%s; no replacement loop for 30s, still on floor %d (not a return)", handed.Sub(start), e.floor)
			return true
		}
		next := w.aiActors.nextTick
		if !next.After(now) {
			break
		}
		now = next
	}
	t.Errorf("blocked return still unresolved: natural_pause=%t handback=%t floor=%d task_state=%q reason=%q", !paused.IsZero(), !handed.IsZero(), e.floor, task.state, task.reason)
	return false
}
