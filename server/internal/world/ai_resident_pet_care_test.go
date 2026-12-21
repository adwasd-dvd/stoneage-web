package world

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentHealsWoundedPetToResumeSeaTraining(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.Charm, e.char.HP, e.char.Gold = 49, 100, -1, 60
		e.noenemy = 1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 35, 10000
		pet.HP = 3 * w.petMaxHP(pet) / 5
		petHP := pet.HP
		_, e.char.MP = w.maxHPMP(e)
		if w.residentNeedsTrainingPetClinic(e) {
			t.Error("should wait until the resident has checked whether it can train nearby")
		}
		w.seekResidentTraining(e)
		if w.residentReadyForSea(e) || pet.HP != petHP || !w.residentNeedsTrainingPetClinic(e) {
			t.Errorf("a dry training search should recognize the free treatment: %q, pet HP %d", p.goal, pet.HP)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for range 240 {
			now = now.Add(2 * time.Second)
			w.stepAIResident(e)
			if e.floor == fishingOutskirts && pet.HP == w.petMaxHP(pet) && !r.returning {
				break
			}
		}
		if e.floor != fishingOutskirts || pet.HP != w.petMaxHP(pet) || e.char.Gold != 60 ||
			!w.travelAIResident(e) || r.trainingRoute == nil || r.trainingRoute.floor != 31401 {
			t.Errorf("expected the original nurse to restore the pet and reopen the sea route: floor=%d (%d,%d) HP=%d/%d gold=%d goal=%q returning=%t clinic=%t",
				e.floor, e.x, e.y, pet.HP, w.petMaxHP(pet), e.char.Gold, p.goal, r.returning, r.clinicVisited)
		}
	})
}

func TestResidentPetRoleUsesCautiousReferenceGrowthBeforeMeasurement(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingOutskirts, 118, 663)
		if e == nil || e.pets == nil || e.pets.Pets[0] == nil {
			t.Fatal("expected resident starter pet")
		}
		base := *e.pets.Pets[0]
		base.Level, base.GetLevel, base.Rank = 40, 40, 0
		base.Vital, base.Str, base.Tgh, base.Dex = 10000, 10000, 10000, 10000
		base.Born = &[4]int{base.Vital, base.Str, base.Tgh, base.Dex}
		base.Alloc = [4]int{25, 25, 25, 25}
		lowGrowth, highGrowth := base, base
		lowGrowth.Alloc = [4]int{}
		highGrowth.Alloc = [4]int{100, 0, 0, 0}
		if measuredResidentGrowth(&highGrowth) || measuredResidentGrowth(&lowGrowth) {
			t.Fatal("same-level captures must remain unmeasured")
		}
		low := w.scoreResidentPetRole(e, &lowGrowth, true)
		high := w.scoreResidentPetRole(e, &highGrowth, true)
		if high <= low {
			t.Fatalf("expected a same-level candidate with substantially better reference growth to rank higher: low=%d high=%d lowExt=%+v highExt=%+v", low, high, w.petExt(&lowGrowth), w.petExt(&highGrowth))
		}
		baseValue := w.scoreResidentPet(e, &highGrowth, true, false)
		if w.residentPetRoleValue(e, &highGrowth) != baseValue || w.residentPetRoleValue(e, &lowGrowth) != baseValue {
			t.Fatal("forecast affected non-battle valuation")
		}
		missing := highGrowth
		missing.GetLevel, missing.Born = 0, nil
		if w.scoreResidentPetRole(e, &missing, true) != baseValue {
			t.Fatal("forecast used without a capture level")
		}
		measured := highGrowth
		measured.GetLevel = 35
		if !measuredResidentGrowth(&measured) || w.scoreResidentPetRole(e, &measured, true) != baseValue {
			t.Fatal("forecast overrode five measured levels of zero growth")
		}
		if high > baseValue+baseValue/6 {
			t.Fatalf("unmeasured growth must remain a capped tie-breaker, got candidate=%d base=%d", high, baseValue)
		}
	})
}

func TestResidentReturnsForInjuredPetDuringProductiveFieldPractice(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 300, 264, 417)
		if e == nil {
			t.Fatal("could not place resident at the field camp")
		}
		e.char.Level, e.char.HP = 58, -1
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Fatal("expected a battle pet")
		}
		pet.HP = w.petMaxHP(pet) / 4
		training := &profile.resident.training
		training.assigned, training.floor = true, e.floor
		if w.residentNeedsTrainingPetClinic(e) {
			t.Error("the resident should not try the field clinic branch before actual practice")
		}
		training.spotXP = 100
		if !w.residentNeedsTrainingPetClinic(e) {
			t.Error("a wounded battle pet should be eligible for the native clinic return")
		}
		e.inv[data.EquipSlots] = w.newItem(game.Items[2517])
		if w.residentNeedsTrainingPetClinic(e) {
			t.Error("the field clinic branch should not attempt a recall blocked by a task item")
		}
		e.inv[data.EquipSlots] = nil
		now := w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		w.Rules.EncounterRate = 0
		initialHP := pet.HP
		visitedClinic := false
		for range 220 {
			now = now.Add(2 * time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
			visitedClinic = visitedClinic || e.floor == profile.resident.circuit.clinicFloor
			if visitedClinic && pet.HP > initialHP {
				break
			}
		}
		if !visitedClinic || pet.HP <= initialHP {
			t.Errorf("normal resident loop did not reach the native clinic and heal the original pet: floor=%d goal=%q hp=%d", e.floor, profile.goal, pet.HP)
		}
	})
}

func TestResidentMakesOneNativePetSlotForAReplacement(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		c := p.resident.circuit
		e := w.placeAIActor(p, c.villageFloor, 75, 56)
		e.char.Level, e.char.Charm, e.char.Gold, e.char.HP = 46, 60, 2500, -1
		active := w.petAt(e, e.pets.Battle)
		for i := range e.pets.Pets {
			if i == e.pets.Battle {
				continue
			}
			copy := *active
			copy.Owner = e.char.ID
			e.pets.Pets[i] = &copy
		}
		e.pets.Pets[1].EventPet = true
		e.pets.Standby = 1 << 2
		e.pets.Pets[3].Level = 33
		e.pets.Pets[3].VariableAI = -10000
		const spareSlot = 4
		spare := w.petFromEnemy(game.Battle.Enemies[140])
		spare.Owner = e.char.ID
		e.pets.Pets[spareSlot] = spare
		if w.residentCanRecruitBackup(e) || w.residentBackupStorageSlot(e) != spareSlot {
			t.Errorf("ordinary reserve was not chosen: slot=%d pet shop=%t protected=%t need=%t",
				w.residentBackupStorageSlot(e), w.residentPetStorageClerk(e) != nil,
				w.residentPetSaleProtected(e, spareSlot), w.residentNeedsReplacementPet(e))
			return
		}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		bid := slices.IndexFunc(ranking[:], func(b residentBid) bool {
			return b.Goal == "pet" && strings.Contains(b.Reason, "寄放闲置")
		})
		if bid < 0 {
			t.Error("the resident should consider freeing a pet slot against its other goals")
			return
		}
		gold := e.char.Gold
		now := w.now()
		w.now = func() time.Time { return now }
		for i := 0; i < 100 && e.pets.Pets[spareSlot] != nil; i++ {
			now = now.Add(time.Second)
			if !w.runResidentScoredAction(e, ranking[bid]) {
				break
			}
		}
		if e.pets.freeCount() != 1 || len(e.pets.Pool) != 1 || e.pets.Pool[0] != spare ||
			w.petAt(e, e.pets.Battle) != active || e.char.Gold != gold-petPoolCost(e) {
			t.Errorf("expected exactly one paid deposit, floor=%d position=(%d,%d) gold=%d goal=%q", e.floor, e.x, e.y, e.char.Gold, p.goal)
			return
		}
		w.placeOnFloor(e, c.villageFloor, 75, 56, 0)
		if !w.residentCanRecruitBackup(e) || w.residentBackupStorageSlot(e) >= 0 {
			t.Error("the freed slot should permit recruitment and end the storage action")
		}
		if next := w.aiActorSnapshot(e, e.char).NextBackupStorage; next.Sub(now) != 2*time.Hour {
			t.Errorf("the storage cooldown was not included in the save: %v", next)
		}
	})
}

func TestResidentStowsDangerousPetAndUsesVillageStylist(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingClinic, 11, 10)
		e.char.Level, e.char.Charm, e.char.Gold = 48, 0, 2500
		pet := w.petAt(e, e.pets.Battle)
		for _, candidate := range e.pets.Pets {
			if candidate != nil {
				candidate.VariableAI = -10000
			}
		}
		w.improveResidentBattlePet(e)
		w.maintainAIActorMount(e)
		if e.pets.Battle != -1 || w.petAt(e, 0) != pet {
			t.Error("the resident should retain ownership and keep a dangerous pet out of combat")
		}
		for _, n := range w.floors[fishingClinic] {
			if n.npc == nil || n.npc.Function != "Charm" {
				continue
			}
			front := MOVE[n.dir]
			w.placeOnFloor(e, n.floor, n.x+front[0], n.y+front[1], 0)
			now := w.now()
			w.now = func() time.Time { return now }
			if !runResidentCharmScript(t, w, e, &now) || e.char.Charm < 5 || e.char.Charm%5 != 0 ||
				e.char.Gold != 2500-charmCourseCost(e.char, 0) || w.petLoyalty(e, pet) != 0 {
				t.Errorf("the native paid dialogue should improve charm without directly changing existing pet loyalty: charm=%d gold=%d",
					e.char.Charm, e.char.Gold)
			}
			room := &battleRoom{b: battle.New(w.rnd)}
			w.joinRoom(room, e, 0)
			if e.fight.pet != -1 || room.b.F[5] != nil || e.pets.Battle != -1 {
				t.Errorf("joining a real battle must not automatically deploy a recalled pet: active slot %d, battle slot %d", e.pets.Battle, e.fight.pet)
			}
			return
		}
		t.Error("missing village stylist")
	})
}

// withRouteRequirement gives a native route a pet requirement for one test,
// so planning that reacts to a declared requirement keeps its coverage even
// when the shipped data changes.
func withRouteRequirement(t *testing.T, id string, loyalty, levelPercent int) {
	t.Helper()
	route := residentNativeRouteByID(id)
	if route == nil {
		t.Fatalf("missing native route %s", id)
	}
	previousLoyalty, previousPercent := route.MinPetLoyalty, route.MinPetLevelPercent
	route.MinPetLoyalty, route.MinPetLevelPercent = loyalty, levelPercent
	t.Cleanup(func() { route.MinPetLoyalty, route.MinPetLevelPercent = previousLoyalty, previousPercent })
}

func TestResidentBudgetsNativeStylistToUnlockTraining(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingClinic, 11, 10)
		w.RecordAIHistory = true
		e.char.Level, e.char.HP, e.char.Charm = 58, -1, 66
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.ModAI, pet.VariableAI = 58, 100, 0
		pet.HP = w.petMaxHP(pet)
		now := w.now()
		w.now = func() time.Time { return now }
		unsafe := residentTrainingSample{UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}
		p.resident.training.known = map[int]residentTrainingSample{-31401: unsafe, 921: unsafe, 996: unsafe}
		// Route data no longer asks for more than the safe line (#633); a
		// route that declares a higher requirement keeps the remedy covered.
		withRouteRequirement(t, "jaruga-namida-reef-training", 80, 0)
		reef := residentNativeRouteByID("jaruga-namida-reef-training")
		first := charmCost(&e.char)
		next := e.char
		next.Charm += 5
		second := charmCost(&next)
		var stylist *entity
		for _, npc := range w.floors[fishingClinic] {
			if npc.npc != nil && npc.npc.Function == "Charm" {
				stylist = npc
				break
			}
		}
		if stylist == nil {
			t.Fatal("missing village stylist")
		}
		front := MOVE[stylist.dir]
		w.placeOnFloor(e, stylist.floor, stylist.x+front[0], stylist.y+front[1], 0)
		reserve := w.residentCashReserve(e)
		budgeted := 4*(first+second) + reserve
		e.char.Gold = budgeted - 1
		if w.startResidentCharmScript(e) || e.char.Charm != 66 {
			t.Fatal("should not buy the first treatment when the full course exceeds the discretionary care budget")
		}
		now = now.Add(time.Minute)
		e.char.Gold++
		// The decision point's low-loyalty option (#570) starts the same
		// charm script through the resident's one hold; the script then
		// runs to its end and hands the resident back.
		opts := w.residentDecisionOptions(e, residentTrainingDiagnosis{Level: e.char.Level,
			Gaps: []residentGapCount{{Gap: residentGapLoyalty, Spots: 3}}})
		oi := slices.IndexFunc(opts, func(o residentDecisionOption) bool { return o.ID == residentOptionPetLoyalty })
		if oi < 0 || !strings.Contains(opts[oi].Label, "恢复魅力") {
			t.Fatalf("the decision point should offer the charm treatment: %+v", opts)
		}
		p.resident.nextCharmCare = now.Add(time.Hour) // the option clears the planner's retry timer
		if !opts[oi].run(w, e, nil, now) {
			t.Fatal("the decision option did not start the charm script")
		}
		hold := p.resident.sharedAssist
		if hold == nil || hold.care != careCharm || e.assistTask != hold.task || !residentPacesTask(e, hold.task) {
			t.Fatalf("the decision option must take the resident's hold with the charm script: %+v", hold)
		}
		if opts[oi].run(w, e, nil, now) || p.resident.sharedAssist != hold || e.assistTask != hold.task {
			t.Fatal("running the option again must not start a second task")
		}
		runCareTask(t, w, e, &now)
		w.stepResidentSharedAssist(e)
		if p.resident.sharedAssist != nil || e.assistTask != nil || !hold.closed || hold.task.result().State != assistTaskCompleted {
			t.Fatalf("the charm script must finish and hand back: hold=%v result=%+v", p.resident.sharedAssist, hold.task.result())
		}
		if e.char.Charm != 76 ||
			e.char.Gold != budgeted-first-second || w.petLoyalty(e, pet) < 80 {
			t.Fatalf("second native payment did not unlock the reef: charm=%d gold=%d loyalty=%d",
				e.char.Charm, e.char.Gold, w.petLoyalty(e, pet))
		}
		if w.startResidentCharmScript(e) {
			t.Error("should stop buying charm when ready to leave")
		}
		if !slices.ContainsFunc(p.history, func(event aiActorMilestone) bool {
			return event.Kind == "石币流水" && event.GoldDelta == -second &&
				strings.Contains(event.Text, "购买魅力服务")
		}) {
			t.Error("the actual native payment should be classified as a stylist service")
		}
		door := p.resident.circuit.returnVillage[p.resident.doorOffset]
		w.placeOnFloor(e, fishingOutskirts, door.x, door.y, 0)
		if d, ok := w.residentNativeTrainingDestination(e); !ok || d.script != reef {
			t.Errorf("expected reef after buying charm, got %+v", d)
		}
	})
}

// The sea passage needs only an obedient pet (#633): loyalty 30 is enough,
// and no practice stint is planned just to raise it.
func TestResidentSeaPassageNeedsOnlyTheSafeLoyaltyLine(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Charm, e.char.HP = 48, 100, -1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.ModAI, pet.VariableAI = 35, 100, -7000
		pet.HP = w.petMaxHP(pet)
		if loyalty := w.petLoyalty(e, pet); loyalty != 30 || !w.residentReadyForSea(e) {
			t.Fatalf("a loyalty-%d pet should pass the sea passage", loyalty)
		}
		if target := w.residentSeaLoyaltyPracticeTarget(e, pet); target != 0 {
			t.Errorf("no sea-loyalty practice should be planned, got target %d", target)
		}
		pet.VariableAI = -9000
		if w.residentReadyForSea(e) {
			t.Errorf("a pet below the safe battle line (loyalty %d) must not lead the sea passage", w.petLoyalty(e, pet))
		}
	})
}

func TestResidentQuotesMultiLevelLoyaltyRecovery(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Charm, e.char.HP = 48, 100, -1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.ModAI, pet.VariableAI = 35, 100, -7000
		pet.HP = w.petMaxHP(pet)
		// The sea passage no longer asks for loyalty 50 (#633); with the sea
		// closed by a fresh loss the low pet still gets an Abu practice plan.
		p.resident.training.known = map[int]residentTrainingSample{
			-31401: {UnsafeUntil: w.now().Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
		plan := w.residentAbuPetPractice(e)
		if plan.forSeaLoyalty || plan.target <= pet.Level || w.petLoyalty(e, pet) != 30 {
			t.Errorf("expected a multi-level plan without changing the pet: %+v loyalty=%d", plan, w.petLoyalty(e, pet))
		}
		e.char.Gold = 1000
		p.resident.intent.Goal = "pet"
		w.placeOnFloor(e, 10001, 34, 17, 0)
		if !w.residentDeferTrainingSale(e, 90) || w.residentDeferTrainingSale(e, 400) {
			t.Error("should continue through Abu's stairs past a small sale while keeping a larger sale available")
		}
		e.char.Gold = 0
		if w.residentDeferTrainingSale(e, 90) {
			t.Error("an actual cash shortfall should make the sale available")
		}
		pet.LimitLevel = pet.Level
		if plan := w.residentAbuPetPractice(e); plan.target > 0 {
			t.Errorf("a capped pet cannot finish this recovery plan: %+v", plan)
		}
	})
}

func TestResidentPracticesPetToOpenNamedTrainingRoute(t *testing.T) {
	// Residents have no built-in pet level floor. This test gives Namida a
	// route-data level requirement to keep covering practice planning for
	// routes that do declare one.
	namida := residentNativeRouteByID("jaruga-namida-training")
	if namida == nil {
		t.Fatal("missing Namida training route")
	}
	previous := namida.MinPetLevelPercent
	namida.MinPetLevelPercent = 75
	t.Cleanup(func() { namida.MinPetLevelPercent = previous })
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		w.rnd = rand.New(rand.NewPCG(15, 937))
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		anchor := residentAbuSixthHunt
		e := w.placeAIActor(p, 10006, anchor.x, anchor.y)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Gold = 53, -1, 100, 3000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 39, 10000
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 8500, 8500, 8500, 6000
		pet.HP = w.petMaxHP(pet)
		pet.Exp = w.game.Battle.NextLevelExp(pet.Level) - 1
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1,
		}}
		plan := w.residentAbuPetPractice(e)
		if plan.target != 40 || plan.nextRoute == nil || plan.nextRoute.ID != "jaruga-namida-training" {
			t.Fatalf("expected one native pet level to unlock Namida, got level %d, route %+v", plan.target, plan.nextRoute)
		}
		if pet.Level != 39 || w.residentRoutePetReady(e, plan.nextRoute, e.pets.Battle) {
			t.Fatal("projecting the requirement must leave the resident's current pet unchanged")
		}
		w.chooseResidentIntent(e)
		if r.intent.Goal != "pet" || !strings.Contains(r.intent.Reason, plan.nextRoute.Title) {
			t.Fatalf("expected the resident to pick specific pet practice, got %+v", r.intent)
		}
		w.travelAIResident(e)
		if r.abuPracticeTarget != plan.target {
			t.Fatal("leaving for practice should retain the chosen route and target")
		}
		r.intent.Until = now
		pointsBefore := r.training.points
		for range 300 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if e.fight != nil {
				active := e.fight.b.F[e.fight.slot+5]
				active.HP = min(active.HP, active.MaxHP*3/5)
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
			} else if !r.returning {
				w.stepAIResident(e)
			}
			if r.returning && pet.Level >= plan.target {
				break
			}
		}
		if !r.returning || !w.residentRoutePetQualified(e, plan.nextRoute, pet) || w.residentRoutePetReady(e, plan.nextRoute, e.pets.Battle) {
			t.Fatalf("expected native pet practice to unlock Namida and trigger departure: Lv.%d returning=%t", pet.Level, r.returning)
		}
		if r.abuPracticeRoute != plan.nextRoute.ID || !now.Before(r.abuPracticeRouteUntil) {
			t.Fatal("the planned destination should survive a return to town for supplies")
		}
		if !slices.ContainsFunc(p.history, func(event aiActorMilestone) bool {
			return event.Kind == "战斗成长" && strings.Contains(event.Text, "宠物升 1 级")
		}) {
			t.Fatalf("actual growth should earn behavior points outside grinding, net score delta %.3f",
				r.training.points-pointsBefore)
		}
	})
}

func TestResidentLooksForCompatibleWildMountAndKeepsPetInBag(t *testing.T) {
	w, _, game := setup(t)
	var fed, capture bool
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 200, 432, 630)
		e.char.Sprite, e.char.Level, e.char.Charm, e.char.HP = 100005, 30, 100, -1
		starter := w.petAt(e, e.pets.Battle)
		e.pets = &petBag{Pets: [PetSlots]*Pet{starter}, Battle: 0, Ride: -1}
		if w.mountSprite(e, 100327) == 0 || w.mountSprite(e, 100328) != 0 {
			t.Error("the native tiger colours did not match the character")
		}
		if w.mountSprite(e, 100352) == 0 || w.mountSprite(e, 100396) != 0 {
			t.Error("the native dinosaur match did not use the character appearance")
		}
		if goal, name := w.residentWildMountOffer(e); name != "贝鲁卡" || !goal.reached(e.x, e.y) {
			t.Errorf("expected the compatible level-one tiger at (%d,%d), got %q at %+v; area %+v",
				e.x, e.y, name, goal, game.Battle.AreaAt(e.floor, e.x, e.y))
		}
		w.syncAIActorPet(e)
		pet := w.petAt(e, e.pets.Battle)
		if p.petFollower != nil || pet == nil {
			t.Error("the resident should keep its combat pet without displaying a follower")
			return
		}
		pet.VariableAI = -10000
		food := game.Items[1598] // 安抚之素. 24154 is the sprite, not the item ID.
		if food == nil || residentPetFoodLoyalty(food) != 30 {
			t.Error("missing native loyalty food 1598")
			return
		}
		e.inv[data.EquipSlots] = w.newItem(food)
		before := w.petLoyalty(e, pet)
		if !w.stepResidentPetCare(e) || w.petLoyalty(e, pet) <= before || e.inv[data.EquipSlots] != nil {
			t.Error("the resident did not use its own loyalty food through the ordinary item action")
		} else {
			fed = true
		}
		var enemy *data.Enemy
		for _, candidate := range game.Battle.Enemies {
			if candidate.TempNo == 191 && candidate.LvMin == 1 && candidate.LvMax == 1 && candidate.PetFlag != 0 {
				enemy = candidate
				break
			}
		}
		if enemy == nil || enemy.TempNo != 191 {
			t.Error("native level-one tiger is missing")
			return
		}
		tiger := battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: game.Battle.Temps[191], Level: 1},
			battle.EnemySlot(0), game.Battle.Skills, w.rnd)
		tiger.HP = 1
		w.startBattleWith(e, []*battle.Fighter{tiger}, nil, nil)
		if e.fight == nil {
			t.Error("native tiger encounter did not start")
			return
		}
		w.aiBattleCommands(e)
		if cmd := e.fight.cmd; cmd == nil || cmd.Kind != battle.Capture || cmd.Target != tiger.Slot {
			t.Errorf("resident did not try the native capture action for a compatible mount: %+v", cmd)
		} else {
			capture = true
		}
	})
	if n := w.Panics(); n != 0 || !fed || !capture {
		t.Fatalf("wild mount callback: panics=%d fed=%t capture=%t", n, fed, capture)
	}
}

func TestResidentChoosesCaptureScriptAndSettlesOnlyAYieldedPet(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.scripts = map[string]*activities.Script{residentCaptureScript.ID: &residentCaptureScript}
		w.rnd = rand.New(rand.NewPCG(84, 12))
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.disposition.Style = "养宠"
		e := w.placeAIActor(p, 200, 432, 630)
		e.char.Sprite, e.char.Level, e.char.Charm, e.char.HP = 100005, 30, 100, -1
		e.char.Dex = 180
		starter := w.petAt(e, e.pets.Battle)
		e.pets = &petBag{Pets: [PetSlots]*Pet{starter}, Battle: 0, Ride: -1}
		for slot := 1; slot < PetSlots-1; slot++ {
			spare := *starter
			spare.GetLevel = 2
			e.pets.Pets[slot] = &spare
		}
		if _, name := w.residentBabyHuntOffer(e, 2); name != "" {
			t.Fatal("opportunistic pet hunting should still keep a spare slot")
		}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		if ranking[0].Goal != "pet" || ranking[0].Script != residentCaptureScript.ID {
			t.Fatalf("the resident should choose the native local capture script: %+v", ranking[0])
		}
		if stop := w.residentCaptureStopDuration(e, aiWaypoint{x: 352, y: 693}); stop != 0 {
			t.Fatalf("the resident should keep the current route when the hunting ground is too far, got stop %s", stop)
		}
		anchor, _ := w.residentBabyHuntOffer(e, 1)
		e.char.Tgh, e.char.Vital, starter.HP = 0, 1, 1
		if w.residentCaptureTripReady(e, anchor) {
			t.Fatal("a fragile build should decline the same-level hunt")
		}
		if w.startResidentCaptureScript(e) || p.resident.deferredHunt == nil {
			t.Fatal("a failed readiness check should remember the opportunity and build")
		}
		note := p.resident.deferredHunt
		if persisted := w.aiActorSnapshot(e, e.char).DeferredHunt; persisted == nil || *persisted != *note {
			t.Fatal("the resident's deferred hunt should survive a save")
		}
		p.resident.nextBabyHunt = time.Time{}
		if w.startResidentCaptureScript(e) || p.resident.deferredHunt != note {
			t.Fatal("an unchanged build should not repeatedly renew the same failed opportunity")
		}
		p.resident.nextBabyHunt = time.Time{}
		e.char.Tgh, e.char.Vital, e.char.Str = 130, 80, 150
		spare := e.pets.Pets[1]
		spare.Level, spare.Tgh, spare.Vital, spare.Str, spare.VariableAI = 30, 15000, 10000, 12000, 10000
		spare.HP = w.petMaxHP(spare)
		if w.residentCaptureTripReady(e, anchor) {
			t.Fatal("the endangered active pet should still prevent the hunt")
		}
		p.resident.intent = residentIntent{Goal: "train", Until: w.now().Add(4 * time.Minute)}
		p.resident.nativeRouteID = "giiru-danna-training"
		p.resident.nativeRouteStep = 2
		p.resident.nativeRouteFailures = 1
		if w.tryResidentCaptureOpportunity(e) || p.resident.script != nil {
			t.Fatal("leave a route that is recovering from a navigation failure alone")
		}
		p.resident.nativeRouteFailures = 0
		e.noenemy = 1
		w.stepAIResident(e)
		if p.resident.script == nil || !p.resident.nativeRouteCaptureStop ||
			p.resident.nativeRouteID != "giiru-danna-training" || p.resident.nativeRouteStep != 2 ||
			p.resident.intent.Goal != "train" {
			t.Fatalf("local mount stop: script=%t stopped=%t route=%q step=%d goal=%q",
				p.resident.script != nil, p.resident.nativeRouteCaptureStop, p.resident.nativeRouteID, p.resident.nativeRouteStep, p.resident.intent.Goal)
		}
		run := p.resident.script
		if e.pets.Battle != 1 || !run.battleChosen || p.resident.deferredHunt != nil {
			t.Fatal("the resident should switch to the ready reserve and resume the remembered hunt")
		}
		if remaining := run.expires.Sub(w.now()); remaining > 75*time.Second || remaining < 74*time.Second {
			t.Fatalf("unexpected route stop duration: %s", remaining)
		}
		if run.catchNames != "贝鲁卡" {
			t.Fatalf("selected unexpected capture target %s", run.catchNames)
		}
		var enemy *data.Enemy
		for _, candidate := range game.Battle.Enemies {
			if candidate.TempNo == 191 && candidate.LvMin == 1 && candidate.LvMax == 1 && candidate.PetFlag != 0 &&
				(enemy == nil || candidate.ID < enemy.ID) {
				enemy = candidate
			}
		}
		if enemy == nil {
			t.Fatal("native level-one tiger is missing")
		}
		tiger := battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: game.Battle.Temps[191], Level: 1},
			battle.EnemySlot(0), game.Battle.Skills, w.rnd)
		tiger.HP = 1
		w.startBattleEncounter(e, []*battle.Fighter{tiger}, nil, nil, game.Battle.AreaAt(e.floor, e.x, e.y))
		for range 5 {
			if e.fight == nil {
				break
			}
			w.aiBattleCommands(e)
			w.tryResolve(e.fight.room)
		}
		if e.fight != nil || !run.huntCaught {
			t.Fatal("native capture did not put the selected pet into the resident's bag")
		}
		if run.huntBattles != 1 || run.huntSightings != 1 || run.huntAttempts == 0 || run.huntTravelBattles != 0 {
			t.Fatalf("unexpected capture activity: battles=%d sightings=%d attempts=%d transit=%d",
				run.huntBattles, run.huntSightings, run.huntAttempts, run.huntTravelBattles)
		}
		run.expires = w.now()
		w.stepResidentScript(e)
		outcome := p.resident.scriptExperience[residentCaptureScript.ID]
		if p.resident.script != nil || !outcome.Useful || !slices.Contains(outcome.Pets, "贝鲁卡") || e.pets.freeCount() != 0 {
			t.Fatalf("expected real capture to finish the script, got %+v", outcome)
		}
		w.startResidentScript(e, &residentCaptureScript)
		p.resident.script.earnedXP = 100
		p.resident.script.expires = w.now()
		w.stepResidentScript(e)
		if p.resident.scriptExperience[residentCaptureScript.ID].Useful {
			t.Fatal("combat XP alone must not satisfy the capture script")
		}
		w.startResidentScript(e, &residentCaptureScript)
		p.resident.script.casualtyCost = 2
		if w.stepResidentScript(e) || p.resident.script != nil || p.resident.scriptExperience[residentCaptureScript.ID].Useful {
			t.Fatal("an unsuccessful hunt should stop after a casualty rather than trying again immediately")
		}
	})
}

func TestResidentRotatesInjuredBattlePetAndActuallyDeploysBaby(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP = 30, -1
		w.Rules.ShareExp = true
		active := w.petAt(e, e.pets.Battle)
		copy := *active
		copy.HP = w.petMaxHP(&copy)
		reserve := w.addPet(e, &copy)
		active.HP = 1
		w.improveResidentBattlePet(e)
		if e.pets.Battle != reserve {
			t.Error("a nearly knocked-out pet was preferred over an otherwise equivalent healthy reserve")
		}
		active.HP, active.GetLevel, active.Level, active.VariableAI = w.petMaxHP(active), 1, 1, 10000
		p.resident.intent = residentIntent{Goal: "pet", Until: w.now().Add(time.Minute)}
		e.noenemy = 1
		if !w.stepResidentPetPractice(e) || w.petAt(e, e.pets.Battle) != active {
			t.Error("pet practice did not place the baby into the native battle slot")
		}
		w.improveResidentBattlePet(e)
		if w.petAt(e, e.pets.Battle) != active {
			t.Error("automatic pet selection interrupted deliberate practice")
		}
		active.Level = 6
		w.improveResidentBattlePet(e)
		if e.pets.Battle != reserve || p.resident.practicePet != nil {
			t.Error("resident did not resume the main pet after the first growth check")
		}
	})
}

func TestResidentSendsCriticallyInjuredBattlePetToFreeClinic(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		active := w.petAt(e, e.pets.Battle)
		if active == nil {
			t.Error("expected the resident's starter pet")
			return
		}
		e.char.HP, e.char.Gold, active.HP = -1, 0, 1
		e.inv = &inventory{}
		w.prepareAIResident(e)
		if !p.resident.returning {
			t.Error("a healthy resident should take the injured main pet to the clinic even without cash")
			return
		}
		floor := p.resident.circuit.clinicFloor
		for _, nurse := range w.floors[floor] {
			if nurse.npc == nil || nurse.npc.Function != "WindowHealer" {
				continue
			}
			w.placeOnFloor(e, floor, nurse.x-1, nurse.y, 0)
			w.residentClinic(e)
			if active.HP != w.petMaxHP(active) || e.char.Gold != 0 {
				t.Errorf("ordinary clinic reply failed to heal the battle pet for free: HP %d", active.HP)
			}
			return
		}
		t.Error("resident's village clinic has no native healer")
	})
}

func TestResidentBudgetsTheWholeCharmTreatment(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingClinic, 11, 10)
		e.char.Level, e.char.Charm, e.char.Gold = 50, 0, 1100
		if w.residentUsefulCharmTreatment(e) {
			t.Error("partial treatment must leave funds for the resident's recovery")
		}
		e.char.Gold = 2650
		if !w.residentUsefulCharmTreatment(e) {
			t.Error("the same resident should invest once they can afford to reach capture readiness")
		}
		e.char.Charm = 15
		if w.residentUsefulCharmTreatment(e) {
			t.Error("the resident should try recruiting before paying for extra charm with no reliable existing pet")
		}
	})
}

func TestResidentPreservesAndCapturesANativeAbuBackup(t *testing.T) {
	t.Run("emergency", func(t *testing.T) { testResidentAbuCaptureInvestment(t, false) })
	t.Run("upgrade", func(t *testing.T) { testResidentAbuCaptureInvestment(t, true) })
}

func testResidentAbuCaptureInvestment(t *testing.T, investing bool) {
	t.Helper()
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 25, 50)
		e.char.Level, e.char.Charm, e.char.HP = 48, 25, -1
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 40, 62, 75, 95
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.inv = &inventory{}
		source := game.Battle.Enemies[275]
		newSlot := 0
		if investing {
			old := w.petFromEnemy(source)
			old.Owner, old.Level, old.VariableAI = e.char.ID, 36, 10000
			old.Vital, old.Str, old.Tgh, old.Dex = 1800, 1800, 1800, 1800
			old.HP = w.petMaxHP(old)
			e.pets.Pets[0], e.pets.Battle = old, 0
			newSlot = 1
			// Start on the public village exit's actual outdoor landing.
			w.placeOnFloor(e, fishingOutskirts, 114, 662, 0)
			if w.residentNeedsReplacementPet(e) || w.residentCanRecruitBackup(e) {
				t.Error("a healthy established pet should wait for evidence of a weak build")
				return
			}
			loadout := w.residentTrainingLoadout(e)
			p.resident.training.known = map[int]residentTrainingSample{
				478: {UnsafeLoadout: &loadout, UnsafeLevel: e.char.Level, UnsafeUntil: w.now()},
			}
			if !w.residentCanRecruitBackup(e) {
				t.Error("the real Abu encounter should justify an expedition despite the old pet meeting the level and loyalty rules")
				return
			}
			p.resident.intent.Goal = "pet"
			now := w.now()
			w.now = func() time.Time { return now }
			e.noenemy = 1 // Keep incidental encounters from obscuring the selected route.
			for range 1800 {
				if e.floor == 10006 {
					break
				}
				now = now.Add(time.Second)
				p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				e.stepTokens = 2
				if !w.runResidentScoredAction(e, residentBid{Goal: "pet"}) {
					break
				}
			}
			if e.floor != 10006 {
				t.Errorf("the selected investment did not use the original Abu entrance and stairs: floor=%d goal=%q", e.floor, p.goal)
				return
			}
			e.noenemy = 0
		}
		for range 36 {
			e.char.HP = -1
			f := enemyFighter(w, source, 29, battle.EnemySlot(0))
			f.HP = 12
			f.Tactics = "gu:1"
			other := enemyFighter(w, source, 30, battle.EnemySlot(1))
			other.Tactics = "gu:1"
			w.startBattleWith(e, []*battle.Fighter{f, other}, nil, nil)
			if e.fight == nil {
				t.Error("could not start the native fight")
				return
			}
			ft := e.fight
			if x := w.residentBackupCaptureTarget(e, ft.b.F[ft.slot]); x != f.Slot {
				t.Errorf("expected to preserve the weakened native target, got slot %d, chance %.1f", x, battle.CaptureRate(ft.b.F[ft.slot], f))
				return
			}
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != other.Slot {
				t.Errorf("expected to clear the other opponent first, got %+v", ft.cmd)
				return
			}
			for range 50 {
				if e.fight == nil {
					break
				}
				room := e.fight.room
				w.aiBattleCommands(e)
				w.tryResolve(room)
			}
			if ft.backupCaptureAttempts > 3 {
				t.Errorf("continued past the maximum attempts: %d", ft.backupCaptureAttempts)
				return
			}
			if pet := w.petAt(e, newSlot); pet != nil {
				if !w.residentNeedsTrainingPetClinic(e) {
					t.Error("the wounded captured pet should be taken to the clinic")
					return
				}
				for _, nurse := range w.floors[fishingClinic] {
					if nurse.npc != nil && nurse.npc.Function == "WindowHealer" {
						w.placeOnFloor(e, fishingClinic, nurse.x-1, nurse.y, 0)
						w.residentClinic(e)
						break
					}
				}
				w.improveResidentBattlePet(e)
				if pet.Level < 29 || w.petLoyalty(e, pet) < residentSafeBattleLoyalty || e.pets.Battle != newSlot {
					t.Errorf("captured pet did not become the usable native backup: level=%d loyalty=%d slot=%d", pet.Level, w.petLoyalty(e, pet), e.pets.Battle)
				}
				return
			}
			if e.fight != nil {
				t.Error("native battle still running after bounded capture")
				return
			}
		}
		t.Error("no successful native capture")
	})
}

func TestResidentRoutePetGateHasNoBuiltInLevelFloor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 10, 10)
		e.char.Level, e.char.Charm = 61, 100
		pet := w.petAt(e, e.pets.Battle)
		route := residentNativeRouteByID("jaruga-namida-training")
		// Far below 75% of the character, but fit for the route's monsters.
		area := w.residentRouteArea(route)
		pet.Level, pet.VariableAI = max(1, usualMonsterLevel(w, area)-residentPetMonsterGap+2), 10000
		if pet.Level*100 >= e.char.Level*75 {
			t.Fatalf("scenario: pet Lv%d should be well below the character Lv%d", pet.Level, e.char.Level)
		}
		if route == nil || route.MinPetLevelPercent != 0 {
			t.Error("expected Namida route data without a pet level requirement")
			return
		}
		if loyalty := w.petLoyalty(e, pet); loyalty < max(residentSafeBattleLoyalty, route.MinPetLoyalty) {
			t.Errorf("test pet should be loyal enough, got %d", loyalty)
			return
		}
		if !w.residentRoutePetQualified(e, route, pet) {
			t.Error("a loyal pet must qualify regardless of its level relative to the character")
		}
		if got := w.residentPetGateShortfall(e, 0, route.MinPetLevelPercent, route.MinPetLoyalty); strings.Contains(got, "等级") {
			t.Errorf("shortfall must not mention a level requirement, got %q", got)
		}
	})
}

// runResidentCharmScript lets the resident planner start the charm script
// and runs it on the shared executor until it ends.
func runResidentCharmScript(t *testing.T, w *World, e *entity, now *time.Time) bool {
	t.Helper()
	if !w.startResidentCharmScript(e) {
		return false
	}
	if e.assistTask == nil || e.assistTask.care == nil || e.assistTask.care.kind != careCharm {
		t.Fatal("the resident should run the shared charm script")
	}
	runCareTask(t, w, e, now)
	w.stepResidentSharedAssist(e)
	return true
}

// charmCourseCost is the native price of raising charm from `from` to the
// character's current charm.
func charmCourseCost(c store.Character, from int) int {
	total, probe := 0, c
	for probe.Charm = from; probe.Charm < c.Charm; probe.Charm += 5 {
		total += charmCost(&probe)
	}
	return total
}

// readyCaptureResident places a pet-raising resident at the 贝鲁卡 hunt with
// a build that passes the capture trip checks.
func readyCaptureResident(t *testing.T, w *World, goalSegments bool) (*aiActorProfile, *entity) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	if goalSegments {
		w.EnableResidentGoalSegments()
	}
	w.aiActors.scripts = map[string]*activities.Script{residentCaptureScript.ID: &residentCaptureScript}
	w.rnd = rand.New(rand.NewPCG(84, 12))
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.resident.disposition.Style = "养宠"
	e := w.placeAIActor(p, 200, 432, 630)
	e.char.Sprite, e.char.Level, e.char.Charm, e.char.HP = 100005, 30, 100, -1
	e.char.Dex, e.char.Tgh, e.char.Vital, e.char.Str = 180, 130, 80, 150
	starter := w.petAt(e, e.pets.Battle)
	e.pets = &petBag{Pets: [PetSlots]*Pet{starter}, Battle: 0, Ride: -1}
	for slot := 1; slot < PetSlots-1; slot++ {
		spare := *starter
		spare.GetLevel = 2
		e.pets.Pets[slot] = &spare
	}
	spare := e.pets.Pets[1]
	spare.Level, spare.Tgh, spare.Vital, spare.Str, spare.VariableAI = 30, 15000, 10000, 12000, 10000
	spare.HP = w.petMaxHP(spare)
	starter.HP = 1
	return p, e
}

// With goal segments on, a capture stop on a training route still runs the
// resident capture script: its stay deadline holds and the route resumes.
func TestResidentRouteCaptureStopKeepsScriptWithGoalSegments(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := readyCaptureResident(t, w, true)
		p.resident.intent = residentIntent{Goal: "train", Until: w.now().Add(4 * time.Minute)}
		p.resident.nativeRouteID, p.resident.nativeRouteStep = "giiru-danna-training", 2
		e.noenemy = 1
		if !w.tryResidentCaptureOpportunity(e) {
			t.Fatal("the route capture stop did not start")
		}
		r := p.resident
		if r.script == nil || r.sharedAssist != nil || e.assistTask != nil || !r.nativeRouteCaptureStop {
			t.Fatalf("a route stop must run the resident script alone: script=%v shared=%v", r.script != nil, r.sharedAssist != nil)
		}
		if remaining := r.script.expires.Sub(w.now()); remaining > 75*time.Second || remaining < 74*time.Second {
			t.Fatalf("stay deadline %s", remaining)
		}
		r.script.expires = w.now()
		w.stepResidentScript(e)
		if r.script != nil || r.nativeRouteID != "giiru-danna-training" || r.nativeRouteStep != 2 {
			t.Fatalf("the route must resume after the stop: script=%v route=%q step=%d", r.script != nil, r.nativeRouteID, r.nativeRouteStep)
		}
	})
}

// A manual capture assignment names its target and starts exactly one task:
// the shared capture task with goal segments on, the resident script without.
func TestResidentManualCaptureNamesTargetAndStartsOneTask(t *testing.T) {
	for _, on := range []bool{false, true} {
		w, _, _ := setup(t)
		w.Do(func() {
			p, e := readyCaptureResident(t, w, on)
			w.aiActors.adaptiveTraining = true
			r := p.resident
			_, name := w.residentBabyHuntOffer(e, 1)
			if name == "" {
				t.Fatal("fixture offers no hunt")
			}
			reply := w.assignResidentScript(e, residentCaptureScript.ID)
			if !strings.Contains(reply, "已安排附近的原生捕宠："+name) {
				t.Fatalf("flag %v: reply must name the target %q: %q", on, name, reply)
			}
			shared := r.sharedAssist != nil && e.assistTask != nil && e.assistTask.capture != nil
			if on && (!shared || r.script != nil) || !on && (shared || e.assistTask != nil || r.script == nil) {
				t.Fatalf("flag %v: exactly one task: shared=%v script=%v", on, r.sharedAssist != nil, r.script != nil)
			}
			if again := w.assignResidentScript(e, residentCaptureScript.ID); !strings.Contains(again, "已有脚本") {
				t.Fatalf("flag %v: a second assignment must be refused: %q", on, again)
			}
		})
	}
}

func TestResidentAbuRecruitCoversMissingBackup(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
		e.char.Level, e.char.Charm, e.char.HP = 56, 80, -1
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 40, 62, 75, 95
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.inv = &inventory{}
		// A weaker active pet also enables the opportunistic capture path.
		old := w.petFromEnemy(game.Battle.Enemies[270])
		old.Owner, old.Level, old.VariableAI = e.char.ID, 15, 10000
		old.HP = w.petMaxHP(old)
		e.pets.Pets[1], e.pets.Battle = old, 1
		foe := enemyFighter(w, game.Battle.Enemies[275], 28, battle.EnemySlot(0))
		foe.HP = 12
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil || ft.pet != 1 {
			t.Error("could not start Abu fight with the existing pet")
			return
		}
		for _, tc := range []struct{ owner, level int }{{56, 28}, {57, 28}, {57, 29}, {58, 29}, {59, 29}, {59, 30}, {60, 30}} {
			e.char.Level, foe.Level = tc.owner, tc.level
			target := w.residentBackupCaptureTarget(e, ft.b.F[ft.slot])
			prospect := petFromFighter(foe, e.char.ID)
			e.pets.Pets[0] = prospect
			covered := !w.residentNeedsReplacementPet(e)
			e.pets.Pets[0] = nil
			if covered != (tc.level*2 >= tc.owner) || (target == foe.Slot) != covered {
				t.Errorf("owner %d target level %d: slot %d covers need %v", tc.owner, tc.level, target, covered)
			}
			ft.backupCaptureAttempts = 0
			e.aiActor.resident.nextCapture = time.Time{}
			cmd := w.residentCaptureCommand(e, ft.b.F[ft.slot])
			if (cmd != nil && cmd.Kind == battle.Capture && cmd.Target == foe.Slot) != covered {
				t.Errorf("owner %d target level %d: fallback capture %+v covers need %v", tc.owner, tc.level, cmd, covered)
			}
			if tc.level < residentBackupMinLevel(tc.owner, false) || !w.residentBackupProspectFits(e, prospect, 1) {
				t.Errorf("level %d strength upgrade should remain eligible at owner level %d", tc.level, tc.owner)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic in recruitment check")
	}
}

func TestResidentFiveBrothersDragonBoundary(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 118, 663)
		e.pets = parsePets("")
		e.char.Level = 30
		for _, id := range []int{90, 91, 92, 93, 94, 95, 96, 702, 1285} {
			want := id >= 91 && id <= 95
			if residentHumanDragon(id) != want {
				t.Errorf("bad dragon classification %d", id)
			}
			// An occupied mount slot excludes other mount candidates.
			e.pets.Ride = 1
			if w.residentWantsBaby(e, id, g.Battle.Temps[id].Image) != want {
				t.Errorf("baby policy %d", id)
			}
			e.pets.Ride = -1
			p := &Pet{Name: g.Battle.Temps[id].Name, TempNo: id, HP: 50, Level: 1, EventPet: true}
			e.pets.Pets[0] = p
			if w.residentBattlePetAvailable(e, 0) != want || strings.Contains(w.residentPetGateShortfall(e, 30, 0, 0), "保留宠") == want {
				t.Errorf("battle/travel policy %d", id)
			}
			p.CommissionID = 1
			if w.residentBattlePetAvailable(e, 0) {
				t.Errorf("commissioned pet %d", id)
			}
			e.pets.Pets[0] = nil
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentFiveBrothersBrutonPractice(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.rnd = rand.New(rand.NewPCG(95, 481))
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Charm = 30, -1, 100
		w.Rules.ShareExp = true
		starter := w.petAt(e, e.pets.Battle)
		starter.Level = 30
		e.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{starter}}
		// giiru/event/ev28_ed5 gives enemy 481. The player exchange itself
		// is exercised by TestPlayerFiveBrothersRewardChoices.
		if !w.exGetPet(e, "481", 1) {
			t.Error("missing award")
			return
		}
		e.pets = parsePets(e.pets.String())
		p := w.petAt(e, 1)
		if p == nil || p.Name != "布鲁顿" || p.TempNo != 95 || p.EventPet || !w.residentRaisedFromLevelOne(p) {
			t.Errorf("award after reload: %+v", p)
			return
		}
		p.VariableAI = 10000
		profile.resident.intent = residentIntent{Goal: "pet", Until: w.now().Add(time.Minute)}
		e.noenemy = 1
		if !w.stepResidentPetPractice(e) || e.pets.Battle != 1 {
			t.Error("could not start training")
			return
		}
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("no encounter")
			return
		}
		w.startBattle(e, area)
		if ft := e.fight; ft == nil || ft.pet != 1 || ft.b.F[ft.slot+5] == nil || ft.b.F[ft.slot+5].Name != p.Name {
			t.Error("award not deployed")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
