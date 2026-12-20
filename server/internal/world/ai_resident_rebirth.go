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
	return w.aiActors != nil && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && (!w.aiActors.petFirstCampaign || e.char.Trans != 0 || e.eventNow(71)) &&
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
func (w *World) reserveMilestonePetSlot(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.fixedLevelingCampaign || !residentCampaignProfile(e) || e.pets.freeCount() > 2 || e.party != nil {
		return false
	}
	r := e.aiActor.resident
	if r.marlon != nil || r.doctorFirst != nil || r.script != nil && r.script.catch || e.assistTask != nil && e.assistTask.capture != nil {
		return false
	}
	return e.char.Trans == 0 && e.char.Level >= transMinLevel && residentMissingRebirthGuardian(e) != 0 ||
		e.char.Trans == 1 && !e.eventDone(70)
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
		if e.floor == fishingVillage && !e.eventNow(69) && w.shinzoPartner(e) == nil && !w.belowEncounterHP(e, 75) {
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
		if w.needsCampaignStones(e, m) && w.feedResidentMarefia(e) {
			return true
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
		if e.floor == fishingVillage && m.Level == 25 && m.LimitLevel == 25 && !w.hasItem(e, 13065) && !w.hasItem(e, 13045) && w.freeBagSlots(e) >= 3 {
			const ticketKey = "travel:mm-first-miranda"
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
				if target, leg := w.residentMarefiaLeg(&at); target == m && leg == mmAirportFeather {
					goal := residentCounter(offer.shop)
					if !goal.reached(e.x, e.y) {
						e.aiActor.goal = "米兰达航程先备福村羽毛"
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
		// A full pack on the landing square can trigger an immediate retreat.
		// Consolidate plain, identical rations before quoting a return trip.
		if (e.floor == 20301 || e.floor == 3300 || e.floor == 4000) && w.freeBagSlots(e) < 5 && e.aiActor.owner == nil && e.follow == nil && e.window == nil && e.bus == nil {
			for _, id := range []int{1234, 1238, 1247, 1248} {
				if w.stackResidentPiles(e, 5, id) {
					return true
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
		if m.Level >= 25 && e.window == nil && e.bus == nil && e.follow == nil && e.aiActor.owner == nil && w.residentTripCommitment(e) == "" {
			if other, leg := w.residentMarefiaLeg(e); other == m && leg != "" {
				bids := w.rankResidentActions(e, w.residentDecisionState(e))
				for _, bid := range bids {
					if bid.Goal == "pet" && bid.trainee == m && bid.marefiaLeg == leg && bid.Script == "" {
						return w.takeResidentMarefiaLeg(e, bid)
					}
				}
			}
		}
		if m.Level < m.LimitLevel {
			return false // Regular practice must retain its live pet bid.
		}
		if e.floor == fishingOutskirts && !w.belowEncounterHP(e, 75) {
			id := map[int]string{10: mmSamugir, 15: mmKatanFromCamp, 20: mmKelFromCamp}[m.Level]
			if prog := w.aiActors.scripts[id]; prog != nil && id != "" && w.residentSceneryReady(e, prog, m.Level) {
				if _, ok := w.residentScriptStart(e, prog); ok {
					return w.runResidentScoredAction(e, residentBid{Goal: "script", Script: id})
				}
				if max(abs(e.x-residentPetTrailAnchor.x), abs(e.y-residentPetTrailAnchor.y)) <= 90 && !residentPetTrailAnchor.reached(e.x, e.y) {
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
	return w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && petIsMarefia(m) && m.Owner == e.char.ID && m.Alloc != [4]int{50, 50, 50, 50}
}
