package world

import (
	"fmt"
	"sa/server/internal/data"
)

func visiblePetGrowthValue(growth []int) int {
	return 5*growth[0] + 4*growth[1] + 2*growth[2] + growth[3]
}

func residentKeepsMarefia(pet *Pet) bool {
	return pet != nil && pet.Level >= 79 && (pet.TempNo == transPetRebel || pet.TempNo == transPetRebl2)
}

func (w *World) awardResidentMilestone(e *entity, key string, points int) bool {
	if e.aiActor.resident == nil || w.aiActors == nil || !w.aiActors.adaptiveTraining {
		return false
	}
	r := e.aiActor.resident
	if _, earned := r.milestones[key]; earned {
		return false
	}
	if r.milestones == nil {
		r.milestones = make(map[string]int)
	}
	r.milestones[key] = points
	if kind, v2 := residentMilestoneScore(key, points); v2 != 0 {
		w.scoreResident(e, residentScoreEvent{Kind: kind, Points: v2})
	}
	return true
}

// Compare combat values and a short growth projection. A speculative catch
// should only displace a proven battle pet if it can already contribute.
func (w *World) residentPetFit(e *entity, pet *Pet) int {
	if pet == nil {
		return 0
	}
	return w.residentPetRoleUsable(e, pet)
}

func (w *World) residentBattlePetAvailable(e *entity, slot int) bool {
	pet := w.petAt(e, slot)
	return w.residentPetRoleAvailable(e, slot) && !(isResident(e) && katanAtTarget(&e.char, pet)) &&
		!(petIsMarefia(pet) && pet.Level >= 70 && pet.Level < 74 && w.needsCampaignStones(e, pet))
}

// A resting quest fish must still pass the ordinary status checks for
// delivery, even though it is no longer eligible for combat.
func (w *World) residentPetRoleAvailable(e *entity, slot int) bool {
	pet := w.petAt(e, slot)
	return pet != nil && !pet.incubating() && pet.CommissionID == 0 && slot != e.pets.Ride && e.pets.Standby&(1<<slot) == 0 &&
		!pet.Away && !pet.Guard && (!pet.EventPet || residentHumanDragon(pet.TempNo)) &&
		!residentKeepsMarefia(pet) && pet.HP > 0
}

func (w *World) residentBattlePetValue(e *entity, pet *Pet) int {
	// Compare usable strength right now. A healthy reserve should get a
	// chance to fight while the veteran is nearly knocked out.
	loyalty := w.petLoyalty(e, pet)
	if loyalty < residentSafeBattleLoyalty {
		return 0
	}
	hp := min(100, 100*pet.HP/max(1, w.petMaxHP(pet)))
	fit := w.scoreResidentPetRole(e, pet, true) * (50 + loyalty/2) / 100
	return fit * (25 + 75*hp/100) / 100
}

func (w *World) improveResidentBattlePet(e *entity) {
	if e.assistOwnsLineup() || w.pendingScriptFormation(e) {
		return
	}
	if w.restKatanFish(e) {
		w.publishPets(e)
	}
	r := e.aiActor.resident
	if r.doctorTraining != nil && e.party == nil && e.aiActor.owner == nil && w.game.Battle != nil {
		// Between rolls the scheduler also chooses a battle pet. Keep
		// this catch selected during the stationary encounter countdown.
		if room := r.petChoiceRoom; room == nil {
			if w.doctorAtCamp(e, w.game.Battle.AreaAt(e.floor, e.x, e.y)) {
				return
			}
		} else if !room.pvp && room.npc == nil && room.onEnd == nil && w.doctorAtCamp(e, room.practiceArea) {
			return
		}
	}
	if e.floor == 31701 && e.aiActor.owner == nil && e.inv != nil && e.pets != nil && e.eventDone(70) && w.hasItem(e, 19624) && w.freeBagSlots(e) < 3 {
		if _, pet, block := journeyPet(e); block == "" && pet != nil && pet.TempNo == transPetRebel && pet.Level == 65 && pet.LimitLevel == 65 {
			w.stackResidentBag(e, true)
		}
	}
	if ration, _ := w.resumedMMCare(e); ration >= 0 {
		return
	}
	// Keep an already valid escort through the handoff. The next
	// scheduler step rechecks the live ticket and route before spending.
	if w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) &&
		(e.floor == 20301 || e.floor == 3300) && r.petChoiceRoom == nil && !w.belowEncounterHP(e, 65) {
		if _, leg := w.residentMarefiaLeg(e); leg == mmKelFeather || leg == mmBlueStock || leg == mmFordTicket {
			return
		}
	}
	if w.restoreFordVeteran(e) {
		return
	}
	if r.practicePet != nil {
		if w.mmPracticeCarePending(e) {
			return
		}
		if w.fixedResidentLeveling(e) && !r.returning && r.intent.Goal == "pet" &&
			r.practicePet.TempNo >= 901 && r.practicePet.TempNo <= 904 &&
			r.practicePet == w.petAt(e, e.pets.Battle) &&
			r.practicePet.Level < w.residentPetPracticeTarget(e, r.practicePet) {
			return
		}
		if w.fixedResidentLeveling(e) && r.practicePet.TempNo >= 901 && r.practicePet.TempNo <= 904 &&
			r.practicePet == w.petAt(e, e.pets.Battle) && w.residentPetPracticeOffer(e) == e.pets.Battle {
			return
		}
		limit := w.residentSubstituteLimit(e, r.practicePet)
		finished := limit > 0 && r.practicePet.Level >= limit
		if r.mountCampArea != 0 {
			// Clinic holds and Abu handoffs do not apply to a remote camp.
			if !finished && r.intent.Goal == "pet" {
				if _, ok := w.residentMountCamp(e, e.pets.Battle); ok {
					return
				}
			}
		} else if !finished && r.intent.Goal == "pet" && r.practicePet == w.petAt(e, e.pets.Battle) &&
			(w.residentPetPracticeOffer(e) == e.pets.Battle || w.residentAbuPetPractice(e).target > 0) {
			return
		}
		if r.mountCampArea == 0 && !finished && r.practicePet == w.petAt(e, e.pets.Battle) && e.char.Level >= 43 && r.practicePet.Level >= 6 &&
			(r.returning || r.intent.Goal == "pet" && w.residentNeedsTrainingPetClinic(e)) {
			return
		}
		for slot, pet := range e.pets.Pets {
			if pet != nil && pet == r.previousBattlePet && w.residentBattlePetAvailable(e, slot) &&
				pet.HP*2 >= w.petMaxHP(pet) {
				e.pets.Battle = slot
				w.petsChanged(e)
				// A later practice cycle must not extend this visit's one return window.
				if v := r.samugirVisit; v != nil && v.recalled && v.escort == nil && pet != r.practicePet && e.pets.freeCount() > 0 {
					v.escort, v.resumeUntil = pet, w.now().Add(residentLedgerResumeIntent)
				}
				break
			}
		}
		r.campTrial = nil
		r.practicePet, r.previousBattlePet, r.mountCampArea = nil, nil, 0
	}
	if route := residentNativeRouteByID(r.nativeRouteID); !r.returning && residentRouteNeedsPet(route) &&
		w.equipResidentRoutePet(e, route) {
		return
	}
	if w.residentPetSwapHolds(e) || w.assistPetSwapHolds(e) {
		return // a recent pet_swap for this target area (#610) or by the assist (#623) stands
	}
	current := e.pets.Battle
	if w.keepKatanTrainee(e) || w.keepBlueVeteran(e) {
		return
	}
	// With the assist's pet swap on, this choice and the assist share one
	// judgement and do not undo each other (#652). It sends out only a pet
	// the assist itself may send: one that holds the area it fights in, clear
	// of the swap lines. Where the assist keeps the current pet, so does
	// this choice: a pet the resident is levelling on purpose, and any pet
	// while the area it fights in next is unknown (the choice is made once
	// it gets there). Only a pet that may attack its owner is still put
	// away below.
	// A battle against no area's monsters (an event or a duel) has nothing
	// to judge the pet against; the normal choice picks as without the assist.
	var swap *petSwapState
	keep := false
	if w.aiActors != nil && w.aiActors.petSwap && (r.petChoiceRoom == nil || r.petChoiceRoom.practiceArea != nil) {
		pet := w.petAt(e, current)
		if keep = w.residentLevelsPet(e, pet) || w.residentPetSwapArea(e) == nil; keep &&
			(pet == nil || w.petLoyalty(e, pet) >= residentSafeBattleLoyalty) {
			return
		}
		swap = w.assistPetSwap(e)
	}
	before, beforeAffinity, bestFit := 0, 0, 0
	score, compareTempo := w.residentPetChoiceScore(e)
	if pet := w.petAt(e, current); pet != nil && pet.HP > 0 && !pet.Away && !pet.Guard && !residentKeepsMarefia(pet) {
		before, beforeAffinity, bestFit = score(pet)
	}
	slot, best, bestAffinity := current, before, beforeAffinity
	// A current pet that does not hold the area (or the battle being joined)
	// is no baseline: any pet the assist may send replaces it, even one with
	// a lower general score. With none, it stays (#652).
	if swap != nil && current >= 0 && !w.residentSwapCandidate(e, current) {
		before, beforeAffinity, bestFit = 0, 0, 0
	}
	for index, pet := range e.pets.Pets {
		if keep || index == current || !w.residentBattlePetAvailable(e, index) || pet.HP*2 < w.petMaxHP(pet) ||
			w.residentSeaReadinessBlocks(e, index) {
			continue
		}
		fit, affinity, petScore := score(pet)
		stronger := fit*100 >= before*115
		matchesTempo := compareTempo && fit*100 >= before*95 && affinity >= beforeAffinity+30
		if (stronger || matchesTempo) && petScore > bestFit &&
			(swap == nil || w.petSwapEligible(e, swap, index)) {
			slot, best, bestFit, bestAffinity = index, fit, petScore, affinity
		}
	}
	if best == 0 {
		if current >= 0 {
			e.pets.Battle = -1
			w.petsChanged(e)
			w.recordAIProfile(e.aiActor, "战宠", "主战宠可能攻击主人，先收起并寻找可用替补")
			w.saveAIActor(e)
		}
		return
	}
	if slot == current {
		return
	}
	// A positive baseline rules out unsafe loyalty and any mandatory swap
	// recognized above. Also require the current pet to pass the normal
	// role and HP checks before postponing a score-only improvement.
	if before > 0 && w.residentBattlePetAvailable(e, current) {
		pet := e.pets.Pets[current]
		if pet.HP*2 >= w.petMaxHP(pet) && w.deferHeroBagClinicLineupReview(e) {
			return
		}
	}
	selected := e.pets.Pets[slot]
	e.pets.Battle = slot
	stats, _ := w.petDerive(selected)
	reason := fmt.Sprintf("选 %s 出战 · 攻 %d、防 %d、敏 %d、HP %d/%d、忠诚 %d · 实战估分 %d → %d",
		selected.displayName(), stats.Atk, stats.Def, stats.Quick, selected.HP, stats.HP, w.petLoyalty(e, selected), before, best)
	if heal := w.residentPetHealPower(selected); heal > 0 {
		reason += fmt.Sprintf("，会用团队回复（技能基础回复 %d）", heal)
	}
	if bestAffinity > beforeAffinity {
		reason += "，与人宠及队友的出手速度更接近"
	}
	w.recordAIProfile(e.aiActor, "战宠", reason)
	w.petsChanged(e)
}

// Spend an earned skill point item through its native use path; the
// resident's normal build decides where the resulting points go.
func (w *World) useResidentBlessing(e *entity) bool {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		def := w.itemDef(e.inv[slot])
		if def == nil || def.UseFunc != "ITEM_useSkup" || def.Field == 1 {
			continue
		}
		before := e.char.Points
		w.useItem2(e, slot, def, nil)
		gain := e.char.Points - before
		if gain <= 0 {
			return false
		}
		w.distributeResidentPoints(e, gain, e.char.Level)
		w.recordAIProfile(e.aiActor, "培养", fmt.Sprintf("使用%s，分配实际获得的 %d 点", def.Name, gain))
		w.saveAIActor(e)
		return true
	}
	return false
}
