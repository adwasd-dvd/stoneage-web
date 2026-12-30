package world

import (
	"maps"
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

// Keep the four original arms independently runnable. These are additional
// controls, with the same native kit, transport and return APIs.
func TestResidentPracticeReturnRecordAndHandback615(t *testing.T) {
	for _, scenario := range []string{"native_registered_fishing_record", "foreign_record_single_spare", "late_block_native_handback"} {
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
	registered := scenario == "native_registered_fishing_record"
	foreign := scenario == "foreign_record_single_spare"
	if registered || foreign {
		village := fishingVillage
		if foreign {
			village = 1000
		}
		if !registerPracticeReturn615(t, w, e, village) {
			return false
		}
		// The record control isolates the same kit counter after registration,
		// not the journey between villages.
		w.placeOnFloor(e, fishingVillage, 65, 64, e.dir)
	}
	wantRecord, wantBirth, wantElder, wantFlags := w.elderPos(e), e.char.Hometown, e.char.Elder, e.char.SavePoints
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
		!residentCounter(offer.shop).reached(e.x, e.y) || w.hasItem(e, 13062) || w.trainingHasFreeLocalReturn(e, task) == foreign {
		t.Error("fixture: nonlocal training landing, expected local-recall eligibility and affordable 13062 required", why)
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

// Select the loaded totem whose ID actually resolves to the village's elder
// house. Never assign Elder or SavePoints to force the desired resolution.
func registerPracticeReturn615(t *testing.T, w *World, e *entity, village int) bool {
	t.Helper()
	e.char.Hometown = 0
	if village == 1000 {
		e.char.Hometown = 2
	}
	e.char.SavePoints = 1 << e.char.Hometown
	birth := e.char.Hometown
	var npc *entity
	id := -1
	for _, floor := range []int{village, village + 6} {
		for _, n := range w.floors[floor] {
			if n.npc == nil || n.npc.Function != "SavePoint" || n.hidden() {
				continue
			}
			key, ok := savePointArg(n)
			if ok && key >= 0 && key < 64 && !savePointFlag(e, key) && w.game.Elders[key].Floor == village+6 && (npc == nil || n.id < npc.id) {
				npc, id = n, key
			}
		}
	}
	if npc == nil || e.char.Elder != -1 || w.elderPos(e).Floor == village+6 {
		t.Errorf("fixture: no unregistered native totem resolving to %d from a different birth village", village+6)
		return false
	}
	if spec, ok := data.ArgField(npc.npc.Arg, "GetItem"); ok && !strings.Contains(npc.npc.Arg, "NOITEM") {
		needs := parseNeeds(strings.Split(spec, ",")[0], "&", false)
		for _, need := range needs {
			def := w.game.Items[need.ID]
			if def == nil || need.N <= 0 {
				t.Error("fixture: missing actual totem offering")
				return false
			}
			for range need.N {
				if w.addItem(e.inv, w.newItem(def)) < data.EquipSlots {
					t.Error("fixture: could not carry the real totem offering")
					return false
				}
			}
		}
	}
	// The loaded fishing totem has no walkable one-tile ring. Use the
	// original facing reach of two, with no warp under the resident.
	for distance := 1; distance <= 2; distance++ {
		for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {-1, -1}, {-1, 1}, {1, -1}, {1, 1}} {
			x, y := npc.x+distance*d[0], npc.y+distance*d[1]
			if _, warp := w.game.WarpAt(npc.floor, x, y); warp || !w.aiWalkable(npc.floor, x, y) {
				continue
			}
			w.placeOnFloor(e, npc.floor, x, y, e.dir)
			w.talkNPC(e, npc)
			if win := e.window; win != nil && win.npc == npc.id && win.seq == seqSavePoint && win.buttons&BtnYes != 0 {
				w.npcWindowReply(e.id, npc.id, win.seq, BtnYes, "")
			}
			if e.char.Elder == id && savePointFlag(e, id) && e.char.Hometown == birth && w.elderPos(e) == w.game.Elders[id] {
				w.dismissWindow(e)
				return true
			}
		}
	}
	t.Errorf("native totem did not register the real %d landing", village+6)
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
