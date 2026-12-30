package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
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
	pet := w.residentLevelOnePet(w.game.Battle.Enemies[1479], e.char.ID)
	if pet == nil {
		t.Error("fixture: no ordinary home-raised prospect")
		return false
	}
	e.pets.Battle, e.pets.Pets[1] = 1, pet
	e.char.HP, e.char.MP = w.maxHPMP(e)
	pets, _ := w.residentPracticeGoals(e)
	if pets[1] != pet || !w.runResidentScoredAction(e, residentBid{Goal: "pet", Script: trainingCampaignID, practiceGoals: pets}) {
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
	stop, why := w.trainingCampaignPlan(e, train.destination)
	offer := w.trainingReturnOffer(e)
	gold := e.char.Gold
	if why != "" || stop.floor == 0 || stop.floor == fishingVillage || noWarpFloors[stop.floor] ||
		offer.shop == nil || offer.good.price <= 0 || offer.good.price > w.residentDiscretionaryGold(e) ||
		!residentCounter(offer.shop).reached(e.x, e.y) || w.hasItem(e, 13062) || !w.trainingHasFreeLocalReturn(e, task) {
		t.Error("fixture: nonlocal training landing, usable native recall and affordable 13062 at its counter required", why)
		return false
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
	needSpare := scenario == "protected_carry_needs_spare" || scenario == "recall_blocked_before_departure"
	if scenario != "protected_carry_needs_spare" {
		bag := e.inv.String()
		if w.stepTrainingKit(e, task) || e.char.Gold != gold || e.inv.String() != bag || !same("running") {
			t.Error("safe local practice must pass the real kit gate without a purchase or counter walk")
			return false
		}
	}
	wantGold := gold
	if needSpare {
		if !blockRecall() || w.trainingHasFreeLocalReturn(e, task) || !w.stepTrainingKit(e, task) || !same("running") {
			t.Error("recall became blocked in the village, but the old necessary purchase path did not run")
			return false
		}
		wantGold -= offer.good.price
		slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58")
		if slot < data.EquipSlots || e.inv[slot].count() != 1 || e.char.Gold != wantGold {
			t.Error("necessary spare did not buy exactly one at the real price")
			return false
		}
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
	late := scenario == "recall_blocked_after_landing"
	if late && !blockRecall() {
		t.Error("fixture: could not introduce the native recall block at the field stop")
		return false
	}
	bagAtReturn := e.inv.String()
	w.returnFromTraining(e)
	wantFloor, wantState := fishingElderHouse, "running"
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
	if !needSpare && !late {
		home := w.elderPos(e)
		if e.x != home.X || e.y != home.Y {
			t.Error("free return did not land on the original fishing-village record")
			return false
		}
	}
	return true
}
