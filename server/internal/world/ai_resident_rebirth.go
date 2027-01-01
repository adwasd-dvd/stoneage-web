package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const spiritKingFloor = 32021

// residentCampaignRecallRetry spaces out the fixed campaign's recalls for
// rebirth work. When the step waiting in the village cannot go ahead yet (a
// quest feather it cannot get, the fare for the Forde feather), the resident
// goes straight back to training. Recalling it again on arrival made it ride
// the training transport every few seconds (#681); it now trains this long
// before the campaign recalls it to check again.
const residentCampaignRecallRetry = 20 * time.Minute

// recallResidentForRebirthWork returns the resident to its record point for
// the campaign's rebirth work, at most once per residentCampaignRecallRetry.
func (w *World) recallResidentForRebirthWork(e *entity) bool {
	r := e.aiActor.resident
	if w.now().Before(r.campaignRecallRetry) || !w.returnHome(e) {
		return false
	}
	r.campaignRecallRetry = w.now().Add(residentCampaignRecallRetry)
	return true
}

var residentRebirthScript = activities.Script{
	ID: "native-character-rebirth", Title: "精灵王人物转生",
	Purpose:  "核对转生条件、分配剩余点数，与精灵王走完原生对话。",
	Category: "任务", AutoMinLevel: transMinLevel, Code: [][]string{{"rebirth"}},
	Entries: []activities.ScriptEntry{{Floor: spiritKingFloor, Anchor: activities.Point{31, 28}}, {Floor: spiritKingFloor, Anchor: activities.Point{29, 57}}},
}

func (w *World) fixedResidentReadyForRebirth(e *entity) bool {
	return w.aiActors != nil && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && !w.aiActors.petFirstCampaign &&
		e.char.Trans < 5 && w.characterRebirthQualification(e) == ""
}

func residentUnrelatedActivityScript(p *activities.Script) bool {
	return len(p.Code) == 1 && len(p.Code[0]) == 2 && p.Code[0][0] == "activity" && !residentRebirthCavePlan(p.Code[0][1])
}

func residentRebirthCavePlan(id string) bool {
	return id == "dark-cave-entry" || id == "dark-cave-maze" || id == "dark-cave-upper"
}

func (w *World) residentRebirthNPC(e *entity) *entity {
	if e.floor != spiritKingFloor {
		return nil
	}
	npc, _ := w.characterRebirthReadiness(e)
	return npc
}

func (w *World) stepResidentRebirth(e, n *entity) (bool, string) {
	if w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) {
		return false, "MM 专训不执行人物转生"
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		r := e.aiActor.resident
		if (r.destination != goal || len(r.path) == 0) && len(w.aiResidentPath(e, goal)) == 0 {
			return false, "找不到通往精灵王的原生道路"
		}
		w.walkAIResident(e, goal)
		return false, ""
	}
	if n.npc.Function == "WarpMan" {
		if !w.passRebirthGate(e, n) {
			return false, "守门人未放行"
		}
		return false, ""
	}
	w.distributeResidentPoints(e, e.char.Points, e.char.Level)
	if !w.runCharacterRebirthDialogue(e, n) {
		return false, "精灵王没有确认人物转生"
	}
	return true, ""
}

func (w *World) runCharacterRebirthDialogue(e, n *entity) bool {
	before := e.char.Trans
	e.window = nil
	w.talkNPC(e, n)
	for range 8 {
		win := e.window
		if win == nil || win.npc != n.id || win.event != before+1 {
			break
		}
		button := 0
		switch win.seq {
		case seqTransStart:
			button = win.buttons & BtnNext
		case seqTransMain:
			button = win.buttons & BtnOK
		case seqTransEnd:
			button = win.buttons & (BtnOK | BtnNext)
		}
		if button != BtnOK && button != BtnNext {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	e.window = nil
	return e.char.Trans == before+1
}

// The fifth rebirth consumes all four guardians together.
func residentMissingRebirthGuardian(e *entity) int {
	trans := e.char.Trans
	if trans < 0 || trans > len(transGuardians) {
		return 0
	}
	required := transGuardians[:]
	if trans < len(required) {
		required = required[trans : trans+1]
	}
	for _, kind := range required {
		if transFindPet(e, func(p *Pet) bool { return p.TempNo == kind }) < 0 {
			return kind
		}
	}
	return 0
}

// Reserve the same number of slots shown in the player guide. Only a full
// roster warrants interrupting a trip already in progress.
func (w *World) prepareResidentGuardianSlot(e *entity) bool {
	r := e.aiActor.resident
	if e.char.Level < transMinLevel ||
		r.script != nil || r.returning || e.busy() || e.party != nil || residentHasFreight(e) {
		return false
	}
	if w.aiActors.petFirstCampaign && e.eventDone(70) && !e.eventNow(71) {
		return false
	}
	free := e.pets.freeCount()
	if free > 0 && (e.char.Trans != len(transGuardians) ||
		(e.floor != r.circuit.homeFloor && e.floor != r.circuit.villageFloor && e.floor != r.circuit.petShopFloor)) {
		return false
	}
	if free >= len(missingDarkGuardians(e)) {
		return false
	}
	for _, event := range transNeedEvents {
		if !e.eventDone(event) {
			return false
		}
	}
	slot := -1
	for i, pet := range e.pets.Pets {
		if pet == nil {
			continue
		}
		// An idle Bangino can also stay at the native inn. Keep its active
		// combat, ride and standby roles protected by residentDepositSlot.
		starter := pet.TempNo >= 1 && pet.TempNo <= 3
		// Additional idle pets may take the only remaining slot before
		// the cave rewards arrive. Use reversible native storage only.
		idleExtra := e.char.Trans == 0 && w.reserveMilestonePetSlot(e) && !w.residentPetSlotProtected(e, i) && !w.kinzoPetReserved(e, i) && pet.Level < transMinLevel &&
			pet.LimitLevel == 0 && pet.Fused == 0 && pet.MailItem == nil && !pet.AutoSwap && !petIsMarefia(pet) &&
			!slices.Contains(transGuardians[:], pet.TempNo) && len(captureNeeds[pet.TempNo]) == 0 &&
			pet != r.practicePet && pet != r.abuPracticePet && pet != r.previousBattlePet && !katanProspect(pet)
		if (!starter && pet.TempNo != 94 && !idleExtra) || pet.Trans != 0 || pet.EventPet || pet.FreeName != "" ||
			pet.CommissionID != 0 || w.residentDepositSlot(e, pet.Name) != i {
			continue
		}
		if slot < 0 || pet.Level < e.pets.Pets[slot].Level {
			slot = i
		}
	}
	if slot < 0 {
		return false
	}
	if e.floor == r.circuit.homeFloor {
		w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
		return true
	}
	if e.floor != r.circuit.villageFloor && e.floor != r.circuit.petShopFloor {
		return w.canRecallForActivity(e, activities.Plan{RecordFloors: []int{r.circuit.villageFloor, r.circuit.homeFloor}}) &&
			w.recallResidentForRebirthWork(e)
	}
	name, before := e.pets.Pets[slot].displayName(), e.char.Gold
	stored, reason := w.residentPetPoolStep(e, slot)
	if stored {
		w.recordAIProfile(e.aiActor, "转生准备", fmt.Sprintf("寄放%s，为转生守护兽留位，实付 %d 石币", name, before-e.char.Gold))
		w.saveAIActor(e)
	}
	return reason == ""
}

// Keep room for the guardian. A commissioned catch and the native
// guardian target have priority over this optional-capture guard.
// Leave two slots for the guardian and a cave reward. This reservation
// begins after the adult rite at level 140, never during leveling.
func (w *World) reserveMilestonePetSlot(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) || e.pets == nil || e.pets.freeCount() > 2 || e.party != nil {
		return false
	}
	r := e.aiActor.resident
	if r.marlon != nil || r.doctorFirst != nil || r.script != nil && r.script.catch || e.assistTask != nil && e.assistTask.capture != nil {
		return false
	}
	return e.char.Trans == 0 && e.char.Level == MaxLevel && e.eventDone(4) && residentMissingRebirthGuardian(e) != 0
}

func (w *World) residentSeeksRebirthGuardian(e *entity) bool {
	if !w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) || residentMissingRebirthGuardian(e) == 0 || e.char.Level < transMinLevel ||
		e.pets.freeCount() == 0 {
		return false
	}
	for _, event := range transNeedEvents {
		if !e.eventDone(event) {
			return false
		}
	}
	return true
}

// Earn the missing first-rebirth fare through profitable overland deliveries.
func (w *World) stepResidentRebirthFare(e *entity) bool {
	r := e.aiActor.resident
	if !w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) || e.char.Trans != 0 ||
		r.script != nil || r.returning || e.busy() || e.party != nil || residentHasFreight(e) ||
		w.characterRebirthQualification(e) != "" || w.residentQuestTravelPet(e) < 0 ||
		w.automaticWarpBlocked(e) || !w.residentQuestRecordInVillage(e) {
		return false
	}
	if _, item := w.playerHeldFeather(e, 5000); item != nil {
		return false
	}
	fare := w.residentFeatherOffer(e, r.circuit.villageFloor, fordeFeather, maxGold(e.char.Trans))
	if fare.shop == nil {
		return false
	}
	gap := fare.good.price - w.residentDiscretionaryGold(e)
	if gap <= 0 {
		if e.floor == r.circuit.homeFloor {
			w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
			return true
		}
		if e.floor == fishingFreight.floor || e.floor == samugirFreight.floor {
			return w.returnHome(e)
		}
		return false
	}
	source, target, backhaul := w.residentWorkOffer(e, true)
	if source == nil || backhaul {
		return false
	}
	clerk := w.freightClerk(source)
	_, count := w.residentFreightOffer(e, clerk, target)
	_, _, margin := w.residentFreightQuote(clerk, target)
	return count > 0 && margin > 0 && w.residentFreightBetween(e, source, target, -1, true)
}

func (w *World) approachResidentRebirth(e *entity) bool {
	r := e.aiActor.resident
	if e.char.Trans < 0 || e.char.Trans > len(transGuardians) || r.script != nil || r.returning || e.busy() || e.party != nil || residentHasFreight(e) ||
		w.residentQuestTravelPet(e) < 0 || e.char.HP == 0 {
		return false
	}
	seeking := w.residentSeeksRebirthGuardian(e)
	if !seeking && w.characterRebirthQualification(e) != "" {
		return false
	}
	if !seeking && e.floor == spiritKingFloor {
		if npc := w.residentRebirthNPC(e); npc != nil {
			_, reason := w.stepResidentRebirth(e, npc)
			return reason == ""
		}
		return false
	}
	if seeking && w.guardianAvailableHere(e) {
		if slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
			return false
		}
		w.restGuardianOffering(e)
		// Guard orders are unreliable below the battle loyalty threshold.
		if pet := w.petAt(e, e.pets.Battle); pet != nil && w.petLoyalty(e, pet) < guardianGuardLoyalty {
			return false
		}
		// BATTLE_adjustRidePet3A adds mount attack. Hunt on foot before
		// rolling encounters so a single blow can leave the guardian alive.
		if e.char.Trans == 0 && e.pets.Ride >= 0 && e.assist.lockedRide == nil {
			w.dismount(e)
			w.petsChanged(e)
		}
		e.aiActor.goal = guardianHuntGoal
		w.assistStationary(e, &e.assist.nextEncounter)
		return true
	}
	plan, step, reason := w.playerRebirthApproach(e)
	if plan.ID == "rebirth-travel" && step.Lack != nil && step.Lack.Name == fordeFeather &&
		e.floor == r.circuit.villageFloor && w.freeBagSlots(e) > 0 {
		offer := w.residentFeatherOffer(e, e.floor, fordeFeather, w.residentDiscretionaryGold(e))
		if offer.shop == nil {
			return false
		}
		goal := residentCounter(offer.shop)
		if !goal.reached(e.x, e.y) {
			if len(w.aiResidentPath(e, goal)) == 0 {
				return false
			}
			w.walkAIResident(e, goal)
			return true
		}
		if !w.buyActivityShopItem(e, offer) {
			return false
		}
		w.recordAIProfile(e.aiActor, "转生准备", fmt.Sprintf("实付 %d 石币购买前往转生守护兽路线的羽毛", offer.good.price))
		return true
	}
	if reason != "" {
		if !seeking && step.Target.Action == "" && w.residentQuestRecordInVillage(e) && !w.playerAtCaveDeparture(e) {
			return w.recallResidentForRebirthWork(e)
		}
		return false
	}
	step.Plan = "前往转生守护兽出没处"
	if !seeking {
		step.Plan = "前往精灵王房间"
	}
	return w.executeResidentActivity(e, plan, step)
}

// battle.loyalCheck only cancels a disobeyed Guard at 40 or above.
// Below that it can substitute a random skill or attack.
const guardianGuardLoyalty = 40

const guardianHuntGoal = "寻找本次转生守护兽"

// Consult the live encounter table rather than assuming the first spawn
// floor. The original group 754 also occurs on 6F, 8F and 12F.
func (w *World) guardianAvailableHere(e *entity) bool {
	if e.floor < 32001 || e.floor >= spiritKingFloor || w.game.Battle == nil {
		return false
	}
	target := residentMissingRebirthGuardian(e)
	if target == 0 {
		return false
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	return area != nil && w.residentAreaOffersCapture(e, *area, target, false)
}

// An incidental encounter while walking onto a capture floor can still
// carry the travel goal. Only the missing guardian overrides that escape.
func (w *World) residentGuardianTarget(e *entity, ft *fight) int {
	if e.floor < 32001 || e.floor >= spiritKingFloor || slices.Contains(w.Rules.NoEscapeFloors, e.floor) || e.party != nil || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil ||
		len(ft.room.members) != 1 || e.aiActor.resident.script != nil || e.aiActor.resident.sharedAssist != nil || e.aiActor.resident.returning || !w.residentSeeksRebirthGuardian(e) || !w.guardianAvailableHere(e) {
		return -1
	}
	wanted := residentMissingRebirthGuardian(e)
	for i, enemy := range ft.b.F {
		if enemy.Alive() && enemy.Enemy() && enemy.Seed != nil && enemy.Seed.Capture && enemy.Seed.TempNo == wanted && w.canCapture(e, enemy) {
			return i
		}
	}
	return -1
}

// A fifth-rebirth offering can be auto-selected both between fights and
// on entry. Leave it resting while the resident hunts the remaining types.
func (w *World) restGuardianOffering(e *entity) {
	if e.char.Trans != 4 || e.party != nil || !residentCampaignProfile(e) || e.aiActor.resident.script != nil ||
		e.aiActor.resident.sharedAssist != nil || e.aiActor.resident.returning || !w.residentSeeksRebirthGuardian(e) ||
		!w.guardianAvailableHere(e) || slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
		return
	}
	changed := false
	if pet := w.petAt(e, e.pets.Ride); pet != nil && slices.Contains(transGuardians[:], pet.TempNo) {
		w.dismount(e)
		changed = true
	}
	if pet := w.petAt(e, e.pets.Battle); pet != nil && slices.Contains(transGuardians[:], pet.TempNo) {
		e.pets.Battle = -1
		changed = true
	}
	if changed {
		w.publishPets(e)
	}
}

// At the post-cave, pre-Shinzo checkpoint the campaign still needs the
// character's own level cap. This is not authorization to enter Shinzo.
func residentShinzoOwnLevelGap(e *entity) bool {
	return e.char.Trans == 0 && e.char.Level < MaxLevel && e.eventDone(4) && !kingGateIncomplete(e) &&
		!e.eventNow(69) && !e.eventDone(69) && !e.eventNow(70) && !e.eventDone(70) && !e.eventNow(71)
}

// A fixed campaign resident who already cleared the caves still needs its
// own level cap. Give the free village training transport a chance before the
// optional village spending below, without assigning a new quest or fare.
// The caller has already run recovery and committed controllers for this tick.
func (w *World) stepResidentShinzoOwnTraining(e *entity) bool {
	if !w.aiActors.petFirstCampaign || !w.aiActors.adaptiveTraining || e.floor != fishingVillage || !residentShinzoOwnLevelGap(e) {
		return false
	}
	p, r := e.aiActor, e.aiActor.resident
	if r.circuit == nil || r.circuit.villageFloor != fishingVillage || p.owner != nil || p.commission.State == "accepted" ||
		e.party != nil || e.busy() || e.window != nil || e.bus != nil || e.follow != nil || e.assistTask != nil || e.assistOffer != nil ||
		r.returning || r.defeats != 0 || r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil ||
		r.prepTrip != nil || r.pendingSupply != nil || r.afterSupply != nil || r.stockTrip != nil ||
		r.nativeRouteID != "" || r.trainingRoute != nil || r.supportRoute != "" || r.shinzoStorage != nil ||
		w.residentTripCommitment(e) != "" || w.residentWorkResumePending(e) {
		return false
	}
	if r.intent.Goal != "" && (r.intent.Goal != "train" || residentSelectedBid(r.intent).trainingPets != (trainingPair{})) {
		return false
	}
	// A carried departure ticket or quest property is not authority to
	// redirect a trip, even if the owner is not ready for a new one.
	if _, held := w.playerHeldFeather(e, 5000); held != nil || w.hasItem(e, 19621) || w.hasItem(e, 19622) || w.hasItem(e, 19623) {
		return false
	}
	now := w.now()
	if now.Before(r.nextTravel) || now.Before(r.retryTrainingRoute) || now.Before(r.nativeRouteFees[heroEntryFareKey]) ||
		w.residentCashShortfall(e) > 0 || w.freeBagSlots(e) == 0 || w.residentReturnNeedsClinic(e) || w.automaticWarpBlocked(e) {
		return false
	}
	// The normal selector checks experience yield, risk, legal landing,
	// reachability and per-stop backoff; an unavailable stop gives way.
	floor, x, y := e.floor, e.x, e.y
	return w.takeResidentNativeTrainingTransport(e) && (e.floor != floor || e.x != x || e.y != y)
}

func (w *World) firstPetCampaignStep(e *entity) bool {
	if w.aiActors.petFirstCampaign && e.floor == 30607 && e.isLeader() && !e.busy() && e.party.slots[1] != nil && e.party.slots[1] == w.shinzoPartner(e) && e.party.slots[2] == nil {
		w.leaveParty(e, false)
		return true
	}
	if !w.aiActors.petFirstCampaign || e.char.Trans != 0 || e.eventNow(71) {
		return w.approachResidentRebirth(e)
	}
	r := e.aiActor.resident
	if !e.eventDone(4) || kingGateIncomplete(e) || e.busy() || r.script != nil || r.sharedAssist != nil || r.returning || e.party != nil || e.assistTask != nil || residentHasFreight(e) {
		return false
	}
	if !e.eventDone(70) {
		// A nil partner also means that this resident is not eligible yet.
		if e.floor == fishingVillage && !e.eventNow(69) && w.shinzoParticipant(e) && w.shinzoPartner(e) == nil && !w.belowEncounterHP(e, 75) {
			e.aiActor.goal = "等同伴完成四洞"
			return true
		}
		if id := w.shinzoLeg(e); id != "" {
			e.aiActor.goal = "找新藏 · " + id
			return w.advanceShinzo(e, id)
		}
		if e.floor == r.circuit.homeFloor {
			w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
			return true
		}
	} else if _, m, reason := journeyPet(e); reason == "" && m != nil && e.eventDone(69) && w.hasItem(e, 19624) {
		if m.Level >= 20 && m.Level < 79 {
			if e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || r.scriptCheckpoint != nil || r.prepTrip != nil || r.afterSupply != nil || r.pendingSupply != nil || r.defeats > 0 || e.window != nil || e.follow != nil || e.bus != nil || w.residentTripCommitment(e) != "" {
				return false
			}
			if w.mmStoreOre(e, m) || w.mmFinalRation(e, m) || w.mmDoorRation(e, m) {
				return true
			}
			if w.needsCampaignStones(e, m) && (w.feedResidentMarefia(e) || w.stepMarefiaStoneCampaign(e, m)) {
				return true
			}
			// Use one ordinary ration for real wounds when the next
			// independent ticket order would otherwise be impossible.
			if w.aiActors.adaptiveTraining && (kelStockLeg(e, m) && w.freeBagSlots(e) < 3 || e.floor == 3300 && m.Level == 40 && m.LimitLevel == 45 && w.freeBagSlots(e) < 1) && w.mmTravelRation(e) {
				return true
			}
			// A sightseeing escort may be healthy while the parked trainee
			// is still below the next practice gate. Avoid a second paid trip.
			if m.LimitLevel == 25 && kelPracticeStage(e, m) && w.prepareMMKelPractice(e, m) {
				return true
			}
			if w.belowEncounterHP(e, 65) {
				return w.recoverWithAssist(e, basicResidentFieldRecovery())
			}
			// Kel's admission check includes the parked trainee. Heal
			// that pet before using a ticket, even with a fit escort.
			if (kelReturnStage(e, m) && (e.floor == 20301 || e.floor == 1000 || e.floor == 4000) || m.Level >= 25 && m.Level < 79) && m.HP > 0 && m.HP*4 < w.petMaxHP(m)*3 {
				if ration := w.residentRecoverySlotFor(e, true, false, w.petMaxHP(m)-m.HP); ration >= 0 {
					before := m.HP
					w.useRecoveryField(e, e, ration, w.itemDef(e.inv[ration]), m)
					if m.HP > before {
						w.recordAIProfile(e.aiActor, "补给", "练宠前为待命 MM 恢复耐久")
						return true
					}
				}
			}
		}

		if e.floor == 1000 && m.Level == 10 && m.LimitLevel == 15 && w.samugirPracticeTicket(e) < 0 && w.freeBagSlots(e) > 2 && !w.automaticWarpBlocked(e) {
			offer := w.playerFeatherOffer(e, 1000)
			if offer.shop != nil && offer.good.def.ID == samugirSoloFeather && offer.good.price <= w.residentDiscretionaryGold(e) {
				goal := residentCounter(offer.shop)
				if !goal.reached(e.x, e.y) {
					e.aiActor.goal = "备卡坦回萨村的单人羽毛"
					w.walkAIResident(e, goal)
					return true
				}
				if w.buyActivityShopItem(e, offer) {
					w.saveAIActor(e)
					return true
				}
			}
		}
		// A full bag can prevent buying the Ford spare before visiting
		// Blue Cave. Recheck the entire next leg from home before buying
		// a replacement. A stored ticket or an earlier purchase blocks it.
		miranda := m.Level == 25 && m.LimitLevel == 25
		if miranda && w.mmMirandaRecall(e, m) {
			return true
		}
		forest := m.Level >= 45 && m.Level < 50 && m.LimitLevel == 50
		if m.Level >= 25 && m.Level < 79 && w.aiActors.adaptiveTraining && w.freeBagSlots(e) < 10 && (w.packMarefiaSupplies(e, 10) || w.mmSupplyRoom(e) || m.Level >= 40 && w.aiActors.mmDiscardSurplus && (w.discardResidentOverflow(e, true) || w.dropResidentFieldJunk(e))) {
			return true
		}
		if w.mmBlueReturn(e, m) {
			return true
		}
		if w.prepareMMIsland(e, m) {
			return true
		}
		if forest && !w.hasItem(e, 13065) && !w.hasItem(e, 13045) && !w.storedFordFeather(e) && !w.kelFlightBlocked(e) {
			if e.floor == 21201 {
				if home, why := w.checkReturnHome(e); why == returnHomeAllowed && (home.Floor == fishingElderHouse || home.Floor == fishingVillage) {
					return w.returnHome(e)
				}
			}
			if e.floor == fishingElderHouse {
				w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
				return true
			}
		}
		if e.floor == fishingVillage && (miranda || forest) && w.aiActors.adaptiveTraining && !w.hasItem(e, 13065) && !w.hasItem(e, 13045) && !w.storedFordFeather(e) && w.freeBagSlots(e) >= 3 {
			ticketKey, required, reason := "travel:mm-first-miranda", mmAirportFeather, "米兰达航程先备福村羽毛"
			if forest {
				ticketKey, required, reason = "travel:mm-forest-ford", mmFordTicket, "碧青观景后补福村羽毛，继续森林洞窟陪练"
			}
			if _, paid := r.milestones[ticketKey]; paid {
				return false
			}
			offer := w.playerFeatherOffer(e, 5000)
			if offer.shop != nil && (offer.good.def.ID == 13065 || offer.good.def.ID == 13045) && offer.good.price > 0 && offer.good.price <= 7500 && offer.good.price+1000 <= w.residentDiscretionaryGold(e) {
				at, bag := *e, *e.inv
				at.inv = &bag
				for i := data.EquipSlots; i < len(bag); i++ {
					if bag[i] == nil {
						bag[i] = &Item{ID: offer.good.def.ID}
						break
					}
				}
				if target, leg := w.residentMarefiaLeg(&at); target == m && leg == required {
					goal := residentCounter(offer.shop)
					if !goal.reached(e.x, e.y) {
						e.aiActor.goal = reason
						w.walkAIResident(e, goal)
						return true
					}
					if w.buyActivityShopItem(e, offer) {
						w.awardResidentMilestone(e, ticketKey, 0)
						w.saveAIActor(e)
						return true
					}
				}
			}
		}
		// Rebuild the escort after a relog or a scenery dialogue. An MM
		// left in the battle slot blocks both paid flights and the next trail.
		if m.Level >= 25 && m.Level < 79 && e.aiActor.owner == nil && e.follow == nil && e.window == nil && e.bus == nil && w.residentTripCommitment(e) == "" && r.scriptCheckpoint == nil {
			if w.packMarefiaSupplies(e, 8) {
				return true
			}
			// Keep the three slots needed by the Kel ticket order. Use
			// the existing field surplus rules before leaving Poru, or
			// immediately after the cap increase before a town recall.
			if w.aiActors.mmDiscardSurplus && w.aiActors.adaptiveTraining && w.freeBagSlots(e) < residentFieldJunkFree &&
				(e.floor == 5540 && m.LimitLevel == 30 && m.Level >= 25 && m.Level <= 30 ||
					kelStockLeg(e, m)) &&
				(w.discardResidentOverflow(e, true) || w.dropResidentFieldJunk(e)) {
				return true
			}
			if w.petAt(e, e.pets.Battle) == m && !w.residentMarefiaTrainee(e, m) && r.petChoiceRoom == nil && !w.residentPetSwapHolds(e) && !w.assistPetSwapHolds(e) {
				if veteran := w.fordVeteran(e, m); veteran != nil {
					for slot, pet := range e.pets.Pets {
						if pet != veteran {
							continue
						}
						at := residentWithBattlePet(e, slot)
						if other, leg := w.residentMarefiaLeg(at); other == m && leg != "" {
							e.pets.Battle = slot
							r.practicePet, r.previousBattlePet = nil, nil
							w.petsChanged(e)
							return true
						}
					}
				}
			}
		}
		if m.Level == m.LimitLevel && (m.Level == 35 || m.Level == 40) && (e.floor == 10103 || e.floor == fishingVillage || e.floor == fishingElderHouse) {
			if w.freeBagSlots(e) < 3 && (w.stackResidentMaterials(e) || w.stackResidentBag(e, true)) {
				return true
			}
			if w.prepareKinzoCrossing(e, m) {
				return true
			}
		}
		if m.Level == 30 && m.LimitLevel == 30 && e.floor == 5540 && w.petAt(e, e.pets.Battle) != m && e.aiActor.owner == nil && e.follow == nil && e.bus == nil && e.window == nil && w.residentTripCommitment(e) == "" {
			// Below the onward MP reserve, use the free recorded return for
			// resupply. Do not issue or consume a Kalu ticket here.
			_, mp := w.maxHPMP(e)
			if e.char.MP >= 0 && e.char.MP*2 < mp && !w.kelFlightBlocked(e) {
				if home, why := w.checkReturnHome(e); why == returnHomeAllowed && (home.Floor == fishingElderHouse || home.Floor == fishingVillage) {
					if w.returnHome(e) {
						return true
					}
				}
			}
		}
		if m.Level >= 25 && m.Level < 79 && e.window == nil && e.bus == nil && e.follow == nil && e.aiActor.owner == nil && w.residentTripCommitment(e) == "" {
			if other, leg := w.residentMarefiaLeg(e); other == m && leg != "" {
				bid := residentBid{Goal: "pet", trainee: m, Reason: marefiaPracticeGoal(m)}
				if leg == mmFourthWalk {
					bid.Reason = mmFourthAdvice
				}
				w.quoteMarefiaLeg(e, &bid, m, leg)
				return w.takeResidentMarefiaLeg(e, bid)
			}
		}
		if m.Level < m.LimitLevel {
			if i := w.residentPetPracticeOffer(e); i >= 0 && w.petAt(e, i) == m {
				if r.intent.Goal != "pet" || residentSelectedBid(r.intent).trainee != m || !w.now().Before(r.intent.Until) {
					b := residentBid{Goal: "pet", trainee: m, Reason: marefiaPracticeGoal(m)}
					if !w.setResidentIntentRanking(e, b.Goal, b.Reason, &[13]residentBid{b}, nil) {
						return false
					}
				}
				return w.stepResidentPetPracticeFor(e, m)
			}
			return false // Regular practice must retain its live pet bid.
		}
		if m.Level == m.LimitLevel && (m.Level == 10 || m.Level == 15 || m.Level == 20) && w.resumeKelCamp(e) {
			return true
		}
		if e.floor == fishingOutskirts && m.Level == m.LimitLevel && (m.Level == 10 || m.Level == 15 || m.Level == 20) && !w.belowEncounterHP(e, 75) && e.aiActor.owner == nil && e.window == nil && e.bus == nil && e.follow == nil && w.residentTripCommitment(e) == "" {
			if _, maxMP := w.maxHPMP(e); e.char.MP >= 0 && e.char.MP*2 < maxMP {
				if slot := w.residentRecoverySlotFor(e, false, false, maxMP-e.char.MP); slot >= 0 {
					before := e.char.MP
					w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
					return e.char.MP > before
				}
				if home, why := w.checkReturnHome(e); why == returnHomeAllowed && (home.Floor == fishingElderHouse || home.Floor == fishingVillage) && !w.automaticWarpBlocked(e) {
					return w.returnHome(e)
				}
				return false
			}
			id := map[int]string{10: mmSamugir, 15: mmKatanFromCamp, 20: mmKelFromCamp}[m.Level]
			if prog := w.aiActors.scripts[id]; prog != nil && id != "" && w.residentSceneryReady(e, prog, m.Level) {
				if _, ok := w.residentScriptStart(e, prog); ok {
					return w.runResidentScoredAction(e, residentBid{Goal: "script", Script: id})
				}
				if w.packMarefiaSupplies(e, 2) {
					return true
				}
				if distance := max(abs(e.x-residentPetTrailAnchor.x), abs(e.y-residentPetTrailAnchor.y)); distance > residentScriptStartRadius && distance <= 90 && w.residentScriptReady(e, prog) {
					e.aiActor.goal = "带 MM 回到看风景脚本起点"
					w.walkAIResident(e, residentPetTrailAnchor)
					return true
				}
			}
		}
	}
	return false
}

func (w *World) needsCampaignStones(e *entity, m *Pet) bool {
	return w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && !e.aiActor.mmPracticeOnly && petIsMarefia(m) && m.Owner == e.char.ID && m.Alloc != [4]int{50, 50, 50, 50}
}

// After refilling at home the capped trainee no longer qualifies for
// ordinary practice. Follow the same public trail without assigning the MM
// to battle. The standard scenery script still owns its own start checks.
func (w *World) resumeKelCamp(e *entity) bool {
	r := e.aiActor.resident
	if e.aiActor.owner != nil || e.follow != nil || e.bus != nil || e.window != nil || r.scriptCheckpoint != nil || r.prepTrip != nil || r.afterSupply != nil || r.pendingSupply != nil || r.defeats != 0 || w.residentTripCommitment(e) != "" || w.aiActors.scripts[mmKelFromCamp] == nil {
		return false
	}
	_, mp := w.maxHPMP(e)
	ready := !w.belowEncounterHP(e, 75) && (e.char.MP < 0 || e.char.MP*2 >= mp)
	c := w.fishingResidentCircuit()
	var goal aiWaypoint
	switch e.floor {
	case fishingElderHouse:
		goal = c.leaveHome[r.doorOffset]
	case fishingVillage:
		if ready {
			goal = c.leaveVillage[r.doorOffset]
		} else {
			goal = c.enterClinic[r.doorOffset]
		}
	case fishingClinic:
		if ready {
			goal = c.leaveClinic[r.doorOffset]
		} else if !c.nurse.reached(e.x, e.y) {
			goal = c.nurse
		} else {
			for _, n := range w.floors[e.floor] {
				if n.npc == nil || n.npc.Function != "WindowHealer" || !nearDialogueNPC(e, n) || chebyshev(e, n) > healerRange(n) {
					continue
				}
				hp, energy := w.residentClinicTreatment(e, n)
				if !energy && e.char.MP >= 0 && e.char.MP*2 < mp && !w.residentReservesMPFee(e, n) && w.residentDiscretionaryGold(e) >= healerCost(e, n, hp, true) {
					energy = true
				}
				if !energy && !hp && !w.petsHurt(e) {
					return false
				}
				w.residentClinicAt(e, n, hp, energy)
				return true
			}
			return false
		}
	case fishingOutskirts:
		if !ready || max(abs(e.x-residentPetTrailAnchor.x), abs(e.y-residentPetTrailAnchor.y)) <= residentScriptStartRadius {
			return false
		}
		trail := residentPetMarinusTrail
		idx := slices.Index(trail, r.destination)
		if idx < 0 || max(abs(e.x-trail[idx].x), abs(e.y-trail[idx].y)) > 90 {
			idx = nearestResidentWaypoint(trail, e.x, e.y)
		}
		if max(abs(e.x-trail[idx].x), abs(e.y-trail[idx].y)) > 90 {
			return false
		}
		if idx+1 < len(trail) && trail[idx].reached(e.x, e.y) {
			idx++
		}
		goal = trail[idx]
	default:
		return false
	}
	e.aiActor.goal = "回营地衔接 MM 观景"
	w.walkAIResident(e, goal)
	return true
}

func (w *World) reservedMarefiaFordTrip(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || e.pets == nil || e.inv == nil || e.char.Trans != 0 || !e.eventDone(70) || !w.hasItem(e, 19624) || e.eventNow(71) {
		return false
	}
	_, m, why := journeyPet(e)
	return why == "" && m != nil && m.TempNo == transPetRebel && m.EnemyID == 1479 && m.Level >= 25 && m.Level < 60
}
