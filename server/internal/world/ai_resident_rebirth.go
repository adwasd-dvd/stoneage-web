package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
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
	return w.aiActors != nil && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) &&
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
		idleExtra := e.char.Trans == 0 && w.reserveMilestonePetSlot(e) && !w.residentPetSlotProtected(e, i) && pet.Owner == e.char.ID && !pet.KatanCatch && !transSixPetOK(pet) && pet.TempNo != 946 && pet.TempNo != 913 && pet.TempNo != 914 && pet.Level < transMinLevel &&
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
		if e.char.Trans == 0 && e.pets.Ride >= 0 {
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
