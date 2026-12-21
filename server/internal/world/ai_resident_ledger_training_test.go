package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func trainingOffer(t *testing.T, w *World, e *entity, reason, option string) (*residentWorkLedger, *residentLedgerPlanRequest) {
	t.Helper()
	if err := w.EnableResidentWorkLedger("on"); err != nil {
		t.Error(err)
		return nil, nil
	}
	w.EnableResidentLedgerModel()
	w.blockResidentWork(e, "goal:train", reason, "训练受阻", residentWorkNeed{})
	l := e.aiActor.resident.workLedger
	state := w.residentDecisionState(e)
	best := w.residentLedgerPlanRanking(e, state)[0]
	q := w.ledgerTrainingQuote(e, l, best, state)
	if q == nil || q.fact.Option != option {
		t.Errorf("expected %s, got %+v; best=%s HP=%d gold=%d reserve=%d ready=%t", option, q, best.Goal, state.HP, state.Gold, state.Reserve, w.residentLedgerPlanReady(e, l))
		return l, nil
	}
	return l, &residentLedgerPlanRequest{options: []string{"keep", option}, reply: option, training: q}
}

func TestResidentLedgerTrainingSale(t *testing.T) {
	t.Run("surviving-pet", func(t *testing.T) { testResidentLedgerTrainingSale(t, true, true) })
	t.Run("native", func(t *testing.T) { testResidentLedgerTrainingSale(t, false, false) })
	t.Run("shared", func(t *testing.T) { testResidentLedgerTrainingSale(t, true, false) })
}

func testResidentLedgerTrainingSale(t *testing.T, shared, petWon bool) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e, _, _ := bagFullResident(t, w)
		if shared {
			w.EnableResidentGoalSegments()
		}
		protected := e.inv[data.EquipSlots]
		protected.QuestReward = true
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Points = 55, -1, 100, 0
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 53, 10000
		pet.HP = w.petMaxHP(pet)
		l, q := trainingOffer(t, w, e, residentBlockNoSpot, ledgerSellJunk)
		if q == nil {
			return
		}
		stats := &w.aiActors.workLedgerStats.Model
		if w.freeBagSlots(e) != 0 || p.resident.sharedAssist != nil {
			t.Error("preview changed inventory or started task")
			return
		}
		w.aiActors.ledgerPlanner = false
		if w.applyResidentLedgerPlan(e, l, q) || p.resident.sharedAssist != nil {
			t.Error("disabled model dispatched")
			return
		}
		w.EnableResidentLedgerModel()
		item := q.training.items[0]
		item.QuestReward = true
		if w.applyResidentLedgerPlan(e, l, q) || p.resident.sharedAssist != nil {
			t.Error("changed item dispatched")
			return
		}
		if stats.Stale != 2 || stats.StaleAfterCallback != (ledgerStaleReasons{TrainingQuote: 2}) {
			t.Errorf("changed training prerequisites: %+v", stats)
		}
		item.QuestReward = false
		if !w.applyResidentLedgerPlan(e, l, q) || stats.TrainingPreparations != 1 || stats.DispatchByAction != (ledgerDispatchActions{Training: 1}) {
			t.Errorf("no sale: %+v", stats)
			return
		}
		runResidentSupply(t, w, e)
		if stats.TrainingRouteStarts != 0 || !l.planner.training.sold || w.freeBagSlots(e) != q.training.fact.Recoverable {
			t.Errorf("sale failed or counted early: %+v, slots=%d", stats, w.freeBagSlots(e))
			return
		}
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		d, ok := w.inspectResidentNativeTraining(w.residentDecisionProbe(e), nil)
		if !ok || d.script.ID != q.training.route {
			t.Error("sale did not open promised route")
			return
		}
		probe := w.residentDecisionProbe(e)
		w.placeOnFloor(e, probe.floor, probe.x, probe.y, 0)
		w.travelAIResident(e)
		if stats.TrainingRouteStarts != 1 {
			t.Errorf("expected route %s, active %s, goal %s", d.script.ID, p.resident.nativeRouteID, p.goal)
			return
		}
		if d.script.Approach == "giiru-sea" {
			// The resident crosses the sea before the shared script can start.
			if p.resident.nativeRouteID != d.script.ID || p.resident.nativeRouteStep != -1 || p.resident.sharedAssist != nil {
				t.Errorf("unexpected approach %+v route=%s step=%d", p.resident.sharedAssist != nil, p.resident.nativeRouteID, p.resident.nativeRouteStep)
				return
			}
			landing, ok := w.game.WarpAt(fishingOutskirts, 666, 235)
			if !ok || landing.ToFloor != 31401 {
				t.Error("missing sea entrance")
				return
			}
			w.placeOnFloor(e, landing.ToFloor, landing.ToX, landing.ToY, 0)
			e.noenemy = 1
			before := e.char.Gold
			now := w.now()
			w.now = func() time.Time { return now }
			for range 260 {
				now = now.Add(2 * time.Second)
				if !w.travelAIResident(e) || p.resident.sharedAssist != nil || e.floor == 31301 {
					break
				}
			}
			if e.floor != 31301 || p.resident.sharedAssist != nil || before-e.char.Gold != 300 || !now.Before(p.resident.nativeRouteFees[residentRouteFeeKey(d.script)]) {
				t.Errorf("expected native crossing and toll cooldown, map=%d gold delta=%d goal=%s", e.floor, before-e.char.Gold, p.goal)
				return
			}
			for range 260 {
				if e.floor == 300 {
					break
				}
				if p.resident.nativeRouteID != d.script.ID || p.resident.sharedAssist != nil {
					t.Error("paid reservation lost before village exit")
					return
				}
				now = now.Add(2 * time.Second)
				if !w.travelAIResident(e) {
					break
				}
			}
			if e.floor != 300 || p.resident.sharedAssist != nil || before-e.char.Gold != 300 {
				t.Errorf("failed to keep native passage through Forde: map=%d goal=%s", e.floor, p.goal)
				return
			}
			w.travelAIResident(e)
			if !shared && (p.resident.sharedAssist != nil || p.resident.nativeRouteID != d.script.ID) {
				t.Error("disabled goal segments changed native travel")
			}
		}
		if shared {
			if p.resident.nativeRouteID != "" {
				t.Error("shared route still has a native reservation")
			}
			run := p.resident.sharedAssist
			if run == nil || run.id != d.script.ID || run.task != e.assistTask || run.task.state != "running" {
				t.Errorf("no running shared route for %s native=%s step=%d goal=%s", d.script.ID, p.resident.nativeRouteID, p.resident.nativeRouteStep, p.goal)
				return
			}
			gold, free := e.char.Gold, w.freeBagSlots(e)
			if w.startResidentGoalTraining(e, d) || p.resident.sharedAssist != run || e.assistTask != run.task || w.freeBagSlots(e) != free || e.char.Gold != gold {
				t.Error("repeated dispatch changed the active route or sold twice")
			}
		}
		if !slices.Contains(e.inv[:], protected) || !protected.QuestReward {
			t.Error("lost protected item during preparation")
		}
		w.noteLedgerTrainingRoute(e, d.script.ID)
		if stats.TrainingRouteStarts != 1 || stats.TrainingPetLevels != 0 {
			t.Errorf("route receipt: %+v", stats)
		}
		if d.script.Approach != "giiru-sea" {
			t.Error("expected Giiru approach")
			return
		}
		checkGiiruLoss(t, w, e, d.script.Destination.Encounter, petWon)

	})
}

func trainingPetResident(t *testing.T, w *World) (*entity, *Pet) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return nil, nil
	}
	w.EnableAIResidentExpeditions()
	w.RecordAIHistory = true
	w.rnd = rand.New(rand.NewPCG(15, 937))
	p := w.aiActors.profiles[aiCompanionProfiles]
	r := p.resident
	e := w.placeAIActor(p, fishingOutskirts, 118, 663)
	e.char.Level, e.char.HP, e.char.Charm, e.char.Gold, e.char.Points = 53, -1, 100, 50000, 0
	e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
	pet := w.petAt(e, e.pets.Battle)
	pet.Level, pet.VariableAI = 39, 10000
	pet.Vital, pet.Str, pet.Tgh, pet.Dex = 8500, 8500, 8500, 6000
	pet.HP = w.petMaxHP(pet)
	pet.Exp = w.game.Battle.NextLevelExp(pet.Level) - 1
	now := w.now()
	w.now = func() time.Time { return now }
	loadout := w.residentTrainingLoadout(e)
	r.training.known = map[int]residentTrainingSample{-31401: {UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}, 478: {UnsafeUntil: now, UnsafeLevel: e.char.Level, UnsafeLoadout: &loadout}}
	return e, pet
}

func TestResidentLedgerTrainingForumPet(t *testing.T) {
	// As in TestResidentPracticesPetToOpenNamedTrainingRoute, require one
	// level in this fixture so the quote carries a specific next destination.
	withRouteRequirement(t, "jaruga-namida-training", 20, 75)
	w, _, _ := setup(t)
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/training/practice-pet"}`}
	var e *entity
	w.Do(func() {
		w.UseAIDialogue(t.Context())
		e, _ = trainingPetResident(t, w)
		if e == nil {
			return
		}
		e.char.Gold = 3000
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		l, q := trainingOffer(t, w, e, residentBlockPetWeak, ledgerRaisePet)
		if q == nil || q.training.practice.nextRoute == nil {
			t.Error("missing practice destination")
			return
		}
		d := q.training.practice.nextRoute.Destination
		post := bbsTrainingPost(w, d.Floor, d.Encounter, 0, 0, e.char.Level, 0)
		post.CrossChecks = map[string]string{"other": "close"}
		l.planner.events = ledgerPlanBlocked
		w.askResidentLedgerPlanner(e, l, w.now())
	})
	if t.Failed() {
		return
	}
	select {
	case obs := <-model.input:
		if obs.LedgerPlanFacts == nil || obs.LedgerPlanFacts.Training == nil || obs.LedgerPlanFacts.Training.Forum == "" ||
			!slices.Contains(obs.Options, ledgerRaisePet) {
			t.Fatal("expected a practice offer with destination evidence")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no practice request")
	}
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		stats := &w.aiActors.workLedgerStats.Model
		want := ledgerForumTrainingStats{Practice: ledgerTrainingStages{Offers: 1, Replies: 1, Dispatched: 1}}
		if !w.stepResidentLedgerPlanner(e) || stats.ForumTraining != want {
			t.Errorf("practice dispatch: %+v", stats)
			return
		}
		x := e.aiActor.resident.workLedger.planner.training.quote.practice
		w.noteLedgerTrainingPet(e, e.pets.Battle, x.area+1)
		if stats.ForumTraining != want {
			t.Error("wrong area credited")
		}
		finishTrainingPet(t, w, e, w.petAt(e, e.pets.Battle))
		w.noteLedgerTrainingPet(e, e.pets.Battle, x.area)
		want.Practice.Progressed++
		if stats.ForumTraining != want || stats.TrainingPetLevels != 1 {
			t.Errorf("expected one matching level receipt: %+v", stats.ForumTraining)
		}
	})
}

func TestResidentLedgerTrainingPet(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, pet := trainingPetResident(t, w)
		if e == nil {
			return
		}
		r := e.aiActor.resident
		l, q := trainingOffer(t, w, e, residentBlockPetWeak, ledgerRaisePet)
		if q == nil {
			return
		}
		stats := &w.aiActors.workLedgerStats.Model
		pet.HP = 1
		if w.applyResidentLedgerPlan(e, l, q) || r.abuPracticeTarget != 0 {
			t.Error("unsafe practice accepted")
			return
		}
		pet.HP = w.petMaxHP(pet)
		if !w.applyResidentLedgerPlan(e, l, q) || stats.TrainingPetLevels != 0 || r.abuPracticeTarget != 40 {
			t.Errorf("practice not committed: %+v", stats)
			return
		}
		// Recommitting the same plan cannot inherit the original receipt.
		w.commitResidentAbuPractice(e, q.training.practice)
		if l.planner.training != nil {
			t.Error("replacement inherited stale receipt")
			return
		}
		r.abuPracticeTarget, r.abuPracticePet, r.abuPracticeRoute = 0, nil, ""
		r.abuPracticeRouteUntil = time.Time{}
		if !w.applyResidentLedgerPlan(e, l, q) {
			t.Error("fresh commitment rejected")
			return
		}
		finishTrainingPet(t, w, e, pet)
		if stats.ForumTraining != (ledgerForumTrainingStats{}) {
			t.Error("credited practice without forum evidence")
		}
	})
}

func finishTrainingPet(t *testing.T, w *World, e *entity, pet *Pet) {
	t.Helper()
	stats := &w.aiActors.workLedgerStats.Model
	p, r := e.aiActor, e.aiActor.resident
	now := w.now()
	w.now = func() time.Time { return now }
	e.noenemy = 1
	start := now
	// Keep the whole trip within ten minutes. Match the shared resident
	// scheduler's native walking and battle ticks, including the climb.
	for deadline := start.Add(10 * time.Minute); now.Before(deadline); {
		gap := baseWalkStep
		if e.fight != nil {
			gap = w.residentBattleInterval(true)
		}
		if now.Add(gap).After(deadline) {
			break
		}
		now = now.Add(gap)
		p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
		e.stepTokens = 2
		if e.fight != nil {
			room := e.fight.room
			w.aiBattleCommands(e)
			w.tryResolve(room)
		} else if pet.Level < 40 && !r.returning {
			if e.floor == 10006 {
				e.noenemy = 0
			}
			if !w.stepResidentCommittedAbuPractice(e) {
				_, reason := w.inspectResidentAbuPetPractice(e, false)
				t.Errorf("no step: %s - target %d floor %d (%d,%d) %s", reason, r.abuPracticeTarget, e.floor, e.x, e.y, p.goal)
				return
			}
		} else {
			break
		}
	}
	t.Logf("native practice %v, %d battles", now.Sub(start), w.battleSeq)
	if pet.Level < 40 || stats.TrainingPetLevels != 1 || stats.TrainingRouteStarts != 0 {
		t.Errorf("practice at %d level %d, %+v", e.floor, pet.Level, stats)
	}
}

func TestResidentLedgerTrainingModelRequest(t *testing.T) {
	t.Run("available", func(t *testing.T) { testTrainingModelRequest(t, false, false) })
	t.Run("cooldown", func(t *testing.T) { testTrainingModelRequest(t, true, false) })
	t.Run("crossing", func(t *testing.T) { testTrainingModelRequest(t, false, true) })
}

func fullBagTrainingOffer(t *testing.T, w *World, model ledgerPlannerTestModel, crossing bool) (*entity, *residentTrainingQuote) {
	t.Helper()
	w.UseAIDialogue(t.Context())
	_, e, _, _ := bagFullResident(t, w)
	w.aiActors.nextTick = w.now().Add(time.Hour)
	w.placeOnFloor(e, fishingVillage, 91, 90, 0)
	e.char.Level, e.char.HP, e.char.Charm, e.char.Points = 55, -1, 100, 0
	// Give the crossing control enough combat stats before quoting.
	// Keep both levels, the full bag and the native guard battle.
	pet := w.petAt(e, e.pets.Battle)
	pet.Level, pet.VariableAI = 53, 10000
	if crossing {
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		pet.Vital, pet.Str, pet.Dex = 18000, 26000, 20000
	}
	pet.HP = w.petMaxHP(pet)
	w.UseAIActorBrain(NewAIDialogue(model, fishingVillage, "", "").NewActorBrain())
	_, q := trainingOffer(t, w, e, residentBlockNoSpot, ledgerSellJunk)
	if q == nil {
		return e, nil
	}
	return e, q.training
}

func testTrainingModelRequest(t *testing.T, cooldown, crossing bool) {
	w, _, _ := setup(t)
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/training/sell-junk"}`}
	var e *entity
	var quoted *residentTrainingQuote
	var feeKey string
	w.Do(func() {
		e, quoted = fullBagTrainingOffer(t, w, model, crossing)
		if quoted == nil {
			return
		}
		l := e.aiActor.resident.workLedger
		// Replay the same quoted sale on a copy. Only the route cooldown
		// changes between cases, never the resident's real bag or balance.
		after := w.residentDecisionProbe(e)
		if after == e {
			t.Error("missing village exit")
			return
		}
		bag := *e.inv
		after.inv = &bag
		for _, item := range quoted.items[:quoted.fact.Recoverable] {
			bag[slices.Index(bag[:], item)] = nil
		}
		after.char.Gold += quoted.revenue
		if cooldown {
			e.aiActor.resident.retryTrainingRoute = w.now().Add(time.Minute)
		}
		var checks []residentStallAttempt
		dest, ok := w.inspectResidentNativeTraining(after, &checks)
		if cooldown {
			if ok || len(checks) != 1 || checks[0].Result != "原生路线的失败冷却尚未结束" {
				t.Errorf("expected route cooldown after sale, got %+v", checks)
			}
		} else if !ok || dest.script.ID != quoted.route {
			t.Errorf("missing quoted route after sale: %+v", checks)
		} else {
			feeKey = residentRouteFeeKey(dest.script)
		}
		l.Wishes = []residentWish{{ID: "collector", Weight: 65}}
		w.observeResidentWorkLedger(e)
		w.stepResidentLedgerPlanner(e)
	})
	if t.Failed() {
		return
	}
	select {
	case input := <-model.input:
		if input.LedgerPlanFacts == nil {
			t.Fatal("missing ledger facts")
		}
		if cooldown {
			f := input.LedgerPlanFacts.Training
			if (f != nil && f.Option != "") || slices.Contains(input.Options, ledgerSellJunk) || slices.Contains(input.Options, ledgerRaisePet) {
				t.Fatalf("unexpected training offer during cooldown: %+v, %v", f, input.Options)
			}
		} else if input.LedgerPlanFacts.Training == nil || input.LedgerPlanFacts.Training.Option != ledgerSellJunk || !slices.Equal(input.Options, []string{"keep", ledgerSellJunk}) {
			t.Fatalf("training options %+v", input.Options)
		} else if *input.LedgerPlanFacts.Training != quoted.fact || quoted.fact.Free != 0 || quoted.fact.Recoverable <= 0 {
			t.Fatal("model did not receive the full-bag sale quote")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no model request")
	}
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		w.stepResidentLedgerPlanner(e)
		s := w.aiActors.workLedgerStats.Model
		if s.ForumTraining != (ledgerForumTrainingStats{}) {
			t.Errorf("credited training without forum evidence: %+v", s.ForumTraining)
		}
		if cooldown {
			if s.TrainingOffers != 0 || s.TrainingPreparations != 0 || s.TrainingRouteStarts != 0 || e.aiActor.resident.sharedAssist != nil {
				t.Errorf("unexpected offer or dispatch during cooldown: %+v", s)
			}
			return
		}
		if s.TrainingOffers != 1 || s.TrainingPreparations != 1 || s.TrainingRouteStarts != 0 || e.aiActor.resident.sharedAssist == nil {
			t.Errorf("expected supply start only: %+v", s)
			return
		}
		x := w.ledgerTrainingReceipt(e, ledgerSellJunk)
		if x == nil || x.quote.route != quoted.route || x.quote.key != quoted.key || x.quote.at != quoted.at {
			t.Error("dispatch changed the quoted route or blocked episode")
			return
		}
		runResidentSupply(t, w, e)
		stats := &w.aiActors.workLedgerStats.Model
		slots := quoted.fact.Recoverable
		freed := w.freeBagSlots(e)
		if !residentShopInterior(e) || freed != slots || stats.TrainingRouteStarts != 0 {
			t.Errorf("after sale: shop=%t free=%d quote=%d starts=%d", residentShopInterior(e), freed, slots, stats.TrainingRouteStarts)
			return
		}
		// Keep the resident at the counter. Let the normal scheduler choose
		// the walk out, any further sales and the eventual route.
		r := e.aiActor.resident
		now := w.now()
		w.now = func() time.Time { return now }
		// As in the actor tick, observe the ledger after each decision.
		step := func() {
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
		}
		inVillage, exited := false, false
		for range 300 {
			now = now.Add(time.Second)
			if now.Before(e.aiActor.nextStep) {
				continue
			}
			step()
			inVillage = inVillage || e.floor == fishingVillage
			exited = exited || inVillage && e.floor == fishingOutskirts
			if stats.TrainingRouteStarts != 0 || r.nativeRouteID != "" {
				break
			}
		}
		t.Logf("sale=%d free=%d quote=%s active=%s starts=%d", freed, w.freeBagSlots(e), quoted.route, r.nativeRouteID, stats.TrainingRouteStarts)
		if !exited || r.nativeRouteID != quoted.route || stats.TrainingRouteStarts != 1 {
			t.Errorf("expected quoted route after village exit, exited=%t floor=%d goal=%s", exited, e.floor, e.aiActor.goal)
			return
		}

		// Walk to the sea entrance as well. Suppress random encounters as in
		// the sale test, but leave movement and payment to the scheduler.
		e.noenemy = 1
		w.rnd = rand.New(rand.NewPCG(15, 937))
		if w.bridgeResting(e) {
			t.Error("unexpected bridge cooldown before approach")
			return
		}
		before, defeats := e.char.Gold, r.defeats
		foughtBridge, entered := false, false
		payments := 0
		for range 3600 {
			now = now.Add(time.Second)
			gold := e.char.Gold
			if e.fight != nil {
				room := e.fight.room
				if room.npc == nil || !residentBridgeGuard(room.npc) {
					t.Error("unexpected battle on sea approach")
					return
				}
				foughtBridge = true
				w.aiBattleCommands(e)
				w.tryResolve(room)
				if e.fight == nil {
					t.Logf("settled floor=%d hp=%d defeats=%d route=%s", e.floor, e.char.HP, r.defeats, r.nativeRouteID)
				}
				// A fallen rider can still win through the pet. Only a solo
				// loss to this guard sets the cooldown in noteBridgeLoss.
				if w.bridgeResting(e) {
					if crossing {
						t.Error("crossing control lost to the bridge guard")
						return
					}
					if e.fight != nil || r.defeats != defeats+1 || entered || e.char.Gold != before || payments != 0 ||
						now.Before(r.nativeRouteFees[feeKey]) || stats.TrainingRouteStarts != 1 {
						t.Error("expected settled bridge loss before any sea crossing or toll")
						return
					}
					checkTrainingRetryAfterBridge(t, w, e, quoted, &now, step)
					return
				}
			} else if !now.Before(e.aiActor.nextStep) {
				step()
			}
			entered = entered || e.floor == 31401
			if delta := gold - e.char.Gold; delta != 0 {
				payments++
				if delta != 300 || payments != 1 || !now.Before(r.nativeRouteFees[feeKey]) {
					t.Errorf("unexpected toll: floor=%d delta=%d payments=%d key=%s", e.floor, delta, payments, feeKey)
					return
				}
			}
			if r.nativeRouteID != quoted.route || stats.TrainingRouteStarts != 1 || e.floor == 31301 {
				break
			}
		}
		t.Logf("bridge=%t entered=%t floor=%d route=%s payments=%d spent=%d", foughtBridge, entered, e.floor, r.nativeRouteID, payments, before-e.char.Gold)
		if crossing {
			if e.fight != nil || r.defeats != defeats || before-e.char.Gold != 300 || stats.TrainingPetLevels != 0 {
				t.Error("expected a clean crossing with one toll and no pet training credit")
			}
			checkTrainingBlock(t, w, r.workLedger, quoted)
		}
		if !foughtBridge || !entered || e.floor != 31301 || r.nativeRouteID != quoted.route || stats.TrainingRouteStarts != 1 || payments != 1 {
			t.Errorf("expected one crossing on quoted route, at (%d,%d) step=%d goal=%s starts=%d", e.x, e.y, r.nativeRouteStep, e.aiActor.goal, stats.TrainingRouteStarts)
			return
		}
		if crossing {
			checkQuotedTrainingEncounter(t, w, e, quoted, &now, step, 1)
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("world caught %d panics during training request", n)
	}
}

// Keep road encounters disabled until the quoted area. Measure from
// arrival so XP earned at the bridge cannot count as training.
func checkQuotedTrainingEncounter(t *testing.T, w *World, e *entity, quoted *residentTrainingQuote, now *time.Time, step func(), wantStarts uint64) {
	t.Helper()
	r := e.aiActor.resident
	dest := residentNativeRouteByID(quoted.route).Destination
	atDestination := func() bool {
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		return e.floor == dest.Floor && area != nil && area.Index == dest.Encounter
	}
	for range 3600 {
		if atDestination() || e.fight != nil || r.nativeRouteID != quoted.route {
			break
		}
		*now = now.Add(time.Second)
		if !now.Before(e.aiActor.nextStep) {
			step()
		}
	}
	if !atDestination() || e.fight != nil || r.nativeRouteID != quoted.route {
		t.Errorf("quoted approach stopped on floor=%d at (%d,%d) route=%s goal=%s", e.floor, e.x, e.y, r.nativeRouteID, e.aiActor.goal)
		return
	}
	checkTrainingBlock(t, w, r.workLedger, quoted)
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil {
		t.Error("missing battle pet on arrival")
		return
	}
	// Released blocks stay in the ledger. The retry timer has already
	// elapsed on the road, before training XP can close the gap.
	b := r.workLedger.block(quoted.key)
	if b == nil || b.Released.IsZero() || b.Released.Before(b.RetryAfter) ||
		w.aiActors.workLedgerStats.BlockReleases != 1 || w.residentWorkGapClosed(e, b) {
		t.Error("expected one timed release with the training gap still open on arrival")
		return
	}
	released := b.Released
	level, xp, petLevel, petXP := e.char.Level, e.char.Exp, pet.Level, pet.Exp
	e.noenemy = 0
	for range 1200 {
		*now = now.Add(time.Second)
		if e.fight == nil {
			if !now.Before(e.aiActor.nextStep) {
				step()
			}
			continue
		}
		room := e.fight.room
		if !atDestination() || room.practiceArea != w.game.Battle.AreaAt(e.floor, e.x, e.y) || room.npc != nil || e.aiActor.goal != "train" {
			t.Errorf("unexpected training fight on floor=%d goal=%s", e.floor, e.aiActor.goal)
			return
		}
		w.aiBattleCommands(e)
		w.tryResolve(room)
		if e.fight != nil {
			continue
		}
		t.Logf("area=%d level=%d→%d XP=%d→%d pet level=%d→%d XP=%d→%d", room.practiceArea.Index, level, e.char.Level, xp, e.char.Exp, petLevel, pet.Level, petXP, pet.Exp)
		if e.char.Level != level || pet.Level != petLevel || e.char.Exp <= xp || pet.Exp <= petXP {
			t.Error("expected first encounter XP for rider and pet without a level change")
		}
		stats := w.aiActors.workLedgerStats.Model
		if stats.TrainingRouteStarts != wantStarts || stats.TrainingPetLevels != 0 {
			t.Error("unexpected sale or pet preparation credit after training")
		}
		checkTrainingBlock(t, w, r.workLedger, quoted)
		w.observeResidentWorkLedger(e)
		checkTrainingBlock(t, w, r.workLedger, quoted)
		b = r.workLedger.block(quoted.key)
		if b == nil || b.Released != released || w.aiActors.workLedgerStats.BlockReleases != 1 ||
			!w.residentWorkGapClosed(e, b) {
			t.Error("expected training XP to close the gap without a second release")
		}
		return
	}
	t.Error("no settled training encounter at quoted destination")
}

// A second approach is not evidence of a ledger handback or a crossing.
func checkTrainingRetryAfterBridge(t *testing.T, w *World, e *entity, quoted *residentTrainingQuote, now *time.Time, step func()) {
	t.Helper()
	r := e.aiActor.resident
	stats := &w.aiActors.workLedgerStats
	back := false
	for range 300 {
		*now = now.Add(time.Second)
		if now.Before(e.aiActor.nextStep) {
			continue
		}
		step()
		if e.fight != nil || e.floor == 31401 || e.floor == 31301 || stats.Model.TrainingRouteStarts != 1 {
			t.Errorf("unexpected battle, crossing or duplicate sale credit: floor=%d starts=%d", e.floor, stats.Model.TrainingRouteStarts)
			return
		}
		back = back || (r.returning && e.floor == fishingVillage && r.nativeRouteID == "")
		if !back || r.nativeRouteID == "" {
			continue
		}
		t.Logf("bridge loss, returned to village, retry=%s floor=%d", r.nativeRouteID, e.floor)
		if r.returning || e.floor != fishingOutskirts || r.nativeRouteID != quoted.route {
			t.Errorf("expected another approach on %s after returning to the village", quoted.route)
		}
		checkTrainingBlock(t, w, r.workLedger, quoted)
		return
	}
	t.Errorf("no route retry after bridge loss: returned=%t floor=%d goal=%s", back, e.floor, e.aiActor.goal)
}

// Route progress alone does not resume the blocked training goal.
func checkTrainingBlock(t *testing.T, w *World, l *residentWorkLedger, quoted *residentTrainingQuote) {
	t.Helper()
	stats := &w.aiActors.workLedgerStats
	b := l.block(quoted.key)
	t.Logf("queued=%d resumed=%d pending=%d", stats.ResumeQueued, stats.Resumed, l.pendingResumes())
	if b == nil || b.Since != quoted.since || b.At != quoted.at || b.Reason != residentBlockNoSpot ||
		l.current.Key == quoted.key || stats.ResumeQueued != 0 || stats.Resumed != 0 || l.pendingResumes() != 0 {
		t.Errorf("expected original %s block without a ledger handback", quoted.key)
	}
}

// Inject a defeat in the field, before the destination. Use the native
// settlement path so that the task pauses before recording the loss.
func checkGiiruLoss(t *testing.T, w *World, e *entity, destination int, petWon bool) {
	t.Helper()
	r := e.aiActor.resident
	w.placeOnFloor(e, 300, 324, 384, 0)
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.Index == destination {
		t.Error("need a different en-route encounter")
		return
	}
	if run := r.sharedAssist; run != nil {
		if residentRiskRouteID(e) != run.id {
			t.Error("missing shared approach")
			return
		}
		task := e.assistTask
		e.assistTask = nil
		if residentRiskRouteID(e) != "" {
			t.Error("detached task attributed")
		}
		e.assistTask = task
		task.training.area = destination
		if residentRiskRouteID(e) != "" {
			t.Error("completed approach attributed")
		}
		task.training.area = 0
	}
	before := w.residentTrainingLoadout(e)
	foe := &battle.Fighter{Slot: battle.EnemySlot(0), Name: "练级对照", Level: 52, HP: 800, MaxHP: 800}
	w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
	ft := e.fight
	if ft == nil {
		t.Error("no battle")
		return
	}
	ft.b.F[ft.slot].HP = 0
	if petWon {
		if !ft.b.F[ft.slot+5].Alive() {
			t.Error("no surviving pet")
			return
		}
		foe.HP = 0
		w.endBattle(ft.room, 0)
		if r.sharedAssist != nil || e.assistTask != nil {
			t.Error("continued shared task after owner fell")
		}
	} else {
		w.endBattle(ft.room, 1)
	}
	for _, id := range []int{area.Index, destination} {
		sample := r.training.known[id]
		if sample.UnsafeLoadout == nil || *sample.UnsafeLoadout != before || len(w.residentAreaLosses[id]) != 1 || len(r.downGuard.downs[id]) != 1 || !w.residentRecentTrainingDanger(e, sample) || !w.residentSharedTrainingDanger(e, id) {
			t.Errorf("missing loss area=%d personal=%v shared=%d downs=%d", id, sample.UnsafeLoadout != nil, len(w.residentAreaLosses[id]), len(r.downGuard.downs[id]))
		}
	}
	if residentRiskRouteID(e) != "" || r.nativeRouteID != "" {
		t.Error("spent evidence survived loss")
	}
}

// Isolate one decision. Movement starts at +7s in both arms, after a
// +3s rule rerank and a fixed four seconds of simulated model latency.
// Run the same planner case on the parent of #2277 to measure the old
// timing. An early request fails the timing assertion but still follows
// the rules through the original training gap.
func TestResidentLedgerTrainingRenewal(t *testing.T) {
	t.Run("rules", func(t *testing.T) { testTrainingRenewal(t, false) })
	t.Run("planner", func(t *testing.T) { testTrainingRenewal(t, true) })
}

func testTrainingRenewal(t *testing.T, planner bool) {
	w, _, _ := setup(t)
	start := time.Unix(1800000000, 0)
	now := start
	const rerank, latency = 3 * time.Second, 4 * time.Second
	release := make(chan struct{})
	defer close(release)
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), release: release, reply: `{"goal":"action/training/sell-junk"}`}
	var e *entity
	var quoted *residentTrainingQuote
	var early bool
	w.Do(func() {
		w.now = func() time.Time { return now }
		w.rnd = rand.New(rand.NewPCG(15, 937))
		e, quoted = fullBagTrainingOffer(t, w, model, true)
		if quoted == nil {
			return
		}
		r := e.aiActor.resident
		r.workLedger.Wishes = []residentWish{{ID: "collector", Weight: 65}}
		w.aiActors.ledgerPlanner = planner
		w.chooseResidentIntent(e)
		r.intent.Until = start.Add(time.Second)
		r.nextIntent = start.Add(rerank)
		w.observeResidentWorkLedger(e)
		w.stepResidentLedgerPlanner(e)
		early = e.aiActor.planning
	})
	if t.Failed() {
		return
	}
	receive := func() {
		t.Helper()
		select {
		case input := <-model.input:
			f := input.LedgerPlanFacts
			if f == nil || f.Training == nil || *f.Training != quoted.fact || !slices.Equal(input.Options, []string{"keep", ledgerSellJunk}) {
				t.Fatal("missing original full-bag quote")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing request")
		}
	}
	if early {
		receive()
	}
	w.Do(func() {
		now = start.Add(rerank)
		w.chooseResidentIntent(e)
		if !e.aiActor.resident.intent.Until.After(now) {
			t.Error("missing rule rerank")
		}
		w.stepResidentLedgerPlanner(e)
	})
	if planner {
		requested := time.Duration(0)
		if !early {
			receive()
			requested = rerank
		}
		t.Logf("request=%v reply=%v", requested, requested+latency)
		w.Do(func() { now = start.Add(requested + latency) })
		release <- struct{}{}
		waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	}
	w.Do(func() {
		w.stepResidentLedgerPlanner(e)
		s := &w.aiActors.workLedgerStats.Model
		r := e.aiActor.resident
		t.Logf("key=%s route=%s calls=%d stale=%d intent=%d dispatched=%d goal=%s", quoted.key, quoted.route, s.Calls, s.Stale, s.StaleBeforeCallback.IntentUntil, s.Dispatched, r.intent.Goal)
		if planner {
			if early || s.Calls != 1 || s.Stale != 0 || s.Dispatched != 1 || s.TrainingPreparations != 1 {
				t.Error("expected one fresh sale dispatch after the rerank")
			}
		} else if s.Calls != 0 || s.Stale != 0 || s.Dispatched != 0 {
			t.Error("unexpected planner intervention")
		}
		// Allow no further model calls. Keep the receipt and the native
		// scheduler active, including shop purchases and the bridge fight.
		w.aiActors.brain = nil
		now = start.Add(rerank + latency)
		feeKey := residentRouteFeeKey(residentNativeRouteByID(quoted.route))
		e.noenemy = 1
		w.rnd = rand.New(rand.NewPCG(15, 937))
		payments := 0
		step := func() {
			gold, paid := e.char.Gold, r.nativeRouteFees[feeKey]
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
			if r.nativeRouteFees[feeKey] != paid {
				payments++
				if gold-e.char.Gold != 300 || payments > 1 {
					t.Errorf("unexpected toll %d at %d", gold-e.char.Gold, e.floor)
				}
			}
		}
		for range 3600 {
			now = now.Add(time.Second)
			if e.fight != nil {
				room := e.fight.room
				if room.npc == nil || !residentBridgeGuard(room.npc) {
					t.Error("unexpected battle before sea crossing")
					return
				}
				w.aiBattleCommands(e)
				w.tryResolve(room)
			} else if !now.Before(e.aiActor.nextStep) {
				step()
			}
			if e.floor == 31301 {
				break
			}
		}
		t.Logf("elapsed=%v free=%d route=%s floor=%d payments=%d starts=%d", now.Sub(start), w.freeBagSlots(e), r.nativeRouteID, e.floor, payments, s.TrainingRouteStarts)
		if e.floor != 31301 || r.nativeRouteID != quoted.route || payments != 1 || w.freeBagSlots(e) == 0 {
			t.Error("missing quoted crossing")
			return
		}
		checkQuotedTrainingEncounter(t, w, e, quoted, &now, step, s.Dispatched)
		t.Logf("elapsed=%v", now.Sub(start))
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
