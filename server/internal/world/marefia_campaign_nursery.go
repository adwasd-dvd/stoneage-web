package world

// The ordinary training planner can retain an expedition after a supply
// stop. A route by itself blocks nursery offers, even back at the village.
// Only the MM campaign may replace that route with a verified next step.
func (w *World) resumeYoungMM(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !w.aiActors.adaptiveTraining || !w.aiActors.expeditions ||
		!residentCampaignProfile(e) || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" ||
		e.char.Trans != 0 || e.char.HP == 0 || e.eventNow(71) || !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) ||
		e.pets == nil || e.inv == nil || e.party != nil || e.busy() || e.follow != nil || e.window != nil || e.bus != nil ||
		e.assistTask != nil || e.assistOffer != nil || kingGateIncomplete(e) || !w.hasItem(e, 19624) {
		return false
	}
	slot, m, why := journeyPet(e)
	if why != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || m.incubating() ||
		m.Level < 1 || m.Level > m.LimitLevel || m.LimitLevel != 10 && m.LimitLevel != 15 && m.LimitLevel != 20 {
		return false
	}
	r := e.aiActor.resident
	if r.returning || r.defeats != 0 || r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil ||
		r.stockTrip != nil || r.captureStorage != nil || r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil ||
		r.nativeRouteCaptureStop || r.petChoiceRoom != nil || r.practicePet != nil && r.practicePet != m ||
		w.residentTripCommitment(e) != "" || w.residentWorkResumePending(e) || w.residentWorkBlocked(e, residentBid{Goal: "pet"}) {
		return false
	}
	if m.Level == m.LimitLevel {
		return w.resumeYoungMMScenery(e, m)
	}
	if katanPracticeStage(e, m) {
		if pet, ticket := w.katanPracticeReturn(e); pet == m && ticket >= 0 {
			return w.flyToPractice(e, residentBid{Goal: "pet", trainee: m, practiceFeather: e.inv[ticket]})
		}
		return false
	}
	switch e.floor {
	case fishingOutskirts, fishingElderHouse, fishingVillage, 1000:
	default:
		// A reloaded resident may already be training on another island.
		// Recheck the actual record point and respect the recall cooldown.
		if w.game.Battle != nil && (e.aiActor.goal == "train" || e.aiActor.goal == "explore") {
			if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.ProbMax > 0 {
				return w.recallYoungMM(e)
			}
		}
		return false
	}
	if !w.residentMarefiaTrainee(e, m) || !w.residentBattlePetAvailable(e, slot) || !w.Rules.ShareExp || w.Rules.EncounterRate <= 0 {
		return false
	}
	// A running session already has a turn after normal field care and
	// bag checks. Keep that order until the bid or the route changes.
	if r.practicePet == m && slot == e.pets.Battle && r.nativeRouteID == "" && r.trainingRoute == nil &&
		r.intent.Goal == "pet" && residentSelectedBid(r.intent).trainee == m && w.now().Before(r.intent.Until) {
		return false
	}
	if r.nativeRouteID != "" || r.trainingRoute != nil {
		at, actor, plan := *e, *e.aiActor, *r
		at.aiActor, actor.resident = &actor, &plan
		plan.nativeRouteID, plan.trainingRoute = "", nil
		if w.residentPetPracticeOffer(&at) != slot {
			return false
		}
		w.leaveYoungMMTrainingRoute(e)
	}
	// Includes the existing Samugir ticket quote, live pet bid and the
	// ordinary supervised encounter checks. No training slot is forced.
	return w.firstPetCampaignStep(e)
}

func (w *World) leaveYoungMMTrainingRoute(e *entity) {
	r := e.aiActor.resident
	if r.nativeRouteID == "" && r.trainingRoute == nil {
		return
	}
	w.pauseResidentTraining(e)
	r.nativeRouteID, r.nativeRouteStep, r.trainingRoute, r.trainingRouteStep = "", 0, nil, 0
	r.path, r.destination = nil, aiWaypoint{}
}

func (w *World) recallYoungMM(e *entity) bool {
	home, why := w.checkReturnHome(e)
	if why != returnHomeAllowed || home.Floor != fishingVillage && home.Floor != fishingElderHouse || w.automaticWarpBlocked(e) {
		return false
	}
	if !w.recallResidentForRebirthWork(e) {
		return false
	}
	w.leaveYoungMMTrainingRoute(e)
	e.aiActor.goal = "回渔村继续培养 MM"
	return true
}

func (w *World) resumeYoungMMScenery(e *entity, m *Pet) bool {
	id := mmSamugir
	switch m.Level {
	case 15:
		id = mmKatanFromCamp
	case 20:
		id = mmKelFromCamp
	}
	d := w.importedAssistRoutes[id]
	if d.script == nil || d.program == nil || d.program != w.aiActors.scripts[id] ||
		w.pickSceneryPet(e, m.Level, d.floor, true).pet != m || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: id}) {
		return false
	}
	r := e.aiActor.resident
	// The normal camp walk leaves town at 75%. A return specifically
	// for the bridge must first finish ordinary treatment at the nurse.
	if m.Level == 15 && (e.floor == fishingVillage || e.floor == fishingClinic) && w.belowEncounterHP(e, 90) {
		c := w.fishingResidentCircuit()
		if e.floor == fishingVillage {
			return w.walkPublicResidentExitWithin(e, c.enterClinic[r.doorOffset], "愿藏桥前到医院休整", 0)
		}
		if !c.nurse.reached(e.x, e.y) {
			w.walkAIResident(e, c.nurse)
			return true
		}
		before, hurt := e.char.HP, w.petsHurt(e)
		w.residentClinic(e)
		return e.char.HP != before || hurt && !w.petsHurt(e)
	}
	if e.floor != fishingOutskirts || max(abs(e.x-residentPetTrailAnchor.x), abs(e.y-residentPetTrailAnchor.y)) > 44 {
		return false
	}
	if w.petAt(e, e.pets.Battle) == m {
		if w.residentPetSwapHolds(e) || w.assistPetSwapHolds(e) {
			return false
		}
		veteran := w.fordVeteran(e, m)
		for i, p := range e.pets.Pets {
			if p != nil && p == veteran && w.requestPetState(e, i, "battle") {
				r.practicePet, r.previousBattlePet = nil, nil
				return true
			}
		}
		return false
	}
	if m.Level == 15 && !w.residentReadyForDangerRetry(e) {
		// Ordinary care stops below the 90% bridge requirement. An
		// unrelated exploration bid must not suppress the extra heal.
		if w.prepareKatanCrossing(e, m) {
			return true
		}
		escort := w.petAt(e, e.pets.Battle)
		if !w.residentBattlePetAvailable(e, e.pets.Battle) || w.petLoyalty(e, escort) < residentSafeBattleLoyalty {
			return false
		}
		hp, _ := w.maxHPMP(e)
		target, missing := 0, hp-e.char.HP
		if e.char.HP < 0 || e.char.HP*10 >= hp*9 {
			target, missing = e.pets.Battle+1, w.petMaxHP(escort)-escort.HP
		}
		if slot, cost, magic := w.residentHealingSpirit(e, missing, e.char.MP, false, target != 0); slot >= 0 {
			before, petHP := e.char.HP, escort.HP
			w.magicUseField(e, slot, target)
			if e.char.HP != before || escort.HP > petHP {
				w.recordResidentSpiritUse(e, magic, cost, "愿藏桥前恢复")
				return true
			}
		}
		return w.recallYoungMM(e)
	}
	if !w.residentSceneryReady(e, d.program, m.Level) {
		return false
	}
	w.leaveYoungMMTrainingRoute(e)
	// Reach the public camp instead of alternating between the two
	// planners at the outer edge of the script's offer radius.
	camp := residentPetTrailAnchor
	camp.radius = 1
	if !camp.reached(e.x, e.y) && w.residentPathReaches(e, camp, 64) {
		e.aiActor.goal = "回营地衔接 MM 观景"
		w.walkAIResident(e, camp)
		return true
	}
	// The caller's normal capped-pet branch still verifies the script,
	// starts the shared walk and leaves both the guard and talk intact.
	return false
}
