package world

import (
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"time"
)

func (e *entity) soloTraining() *playerAssistTraining {
	task := e.assistTask
	if !isResident(e) || e.party != nil || task == nil || task.state != "running" || task.training == nil || !task.training.destination.campaign {
		return nil
	}
	return task.training
}

// A campaign suspends encounters for one prerequisite at a time. The
// parent task retains its stage, consent, remaining budget and win count.
type trainingCycle struct {
	session                     trainingSession
	avoidUntil                  time.Time
	gate                        bool
	clinic                      bool
	visits                      int
	restingSince, checkAgain    time.Time
	retreats, avoid, avoidLevel int
	gearLevel                   int
	stocked                     bool
}

// Only the selected solo encounter may start a return trip. Keep the
// original task, goals and fee allowance, even across a second retreat.
func (w *World) handleTrainingDefeat(e *entity, task *playerAssistTask, ft *fight) {
	t := task.training
	switch {
	case e.party != nil || len(ft.room.members) != 1:
		w.pausePlayerAssistTaskFor(e, assistReasonBattleLost, "练级战败，请恢复单人状态并治疗后继续")
	case t.destination.stage != 0:
		w.pausePlayerAssistTaskFor(e, assistReasonBattleLost, "本段练级战败，请治疗后继续，或选择全自动练级换区")
	case t.retreats >= 2:
		w.pausePlayerAssistTaskFor(e, assistReasonBattleLost, "连续三次练级战败，已停止自动回诊，请检查装备和宠物并治疗后继续")
	case !isResident(e) && t.budget <= 0:
		w.pausePlayerAssistTaskFor(e, assistReasonBudget, "练级战败，未授权回诊或额度已用完，请手动治疗后继续，或重新设置诊费额度")
	default:
		t.retreats++
		t.clinic = true
		t.avoid = t.area
		t.avoidLevel = w.trainingLevel(e, t.destination)
		t.avoidUntil = w.now().Add(25 * time.Minute)
		task.sendStatus(e, "running", fmt.Sprintf("练级战败，回诊后改去较低等级区域（%d/2） · %s", t.retreats, w.trainingReport(e, t)), true)
	}
}

func (w *World) trainingStatus(e *entity, t *playerAssistTraining, stop trainingTransportStop) string {
	msg := fmt.Sprintf("%s · 当前 %d 级，目标 %d 级 · 魅力 %d", stop.name, e.char.Level, t.destination.campaignFact().Until, w.stats(e).Charm)
	if t.destination.petPair {
		a, b := t.pair.ride, t.pair.battle
		msg = fmt.Sprintf("%s · 目标 %d 级 · 魅力 %d · 骑宠 %d 级 %d/%d 忠诚 %d · 战宠 %d 级 %d/%d 忠诚 %d", stop.name, t.destination.campaignFact().Until, w.stats(e).Charm, a.Level, a.HP, w.petMaxHP(a), w.petLoyalty(e, a), b.Level, b.HP, w.petMaxHP(b), w.petLoyalty(e, b))
	} else if pet := w.petAt(e, e.pets.Battle); pet != nil && !pet.Away {
		msg += fmt.Sprintf(" · 战宠体力 %d/%d，忠诚 %d", pet.HP, w.petMaxHP(pet), w.petLoyalty(e, pet))
	}
	if g := t.destination.goals; g != nil {
		msg = stop.name + " · " + g.progress(e)
	}
	if t.retreats > 0 && stop.encounter != t.avoid {
		msg = "战败后换区续练 · " + msg
	}
	if !isResident(e) && t.budget > 0 {
		msg += fmt.Sprintf(" · 剩余诊费额度 %d", t.budget)
	}
	if t.destination.trio {
		msg = fmt.Sprintf("人物 %d 级 · %s", e.char.Level, msg)
	}
	if !isResident(e) {
		msg += " · " + w.trainingReport(e, t)
	}
	return msg
}

func (w *World) stepTrainingCycle(e *entity, task *playerAssistTask) bool {
	t := task.training
	resident := isResident(e)
	policy, state := e.fieldRecoveryPolicy()
	if !resident && t.budget <= 0 {
		// Running assist tasks skip the global field-recovery tick.
		// With no encounter hold the campaign must still honor STW.
		return !t.clinic && policy.stwField && policy.pauseBelow == 0 && w.trainingCampaignAtStop(e) && w.tickFieldRecovery(e)
	}
	origin := w.trainingOrigin(e)
	if origin != 0 {
		if t.gate && e.floor != fishingVillage {
			return w.visitorFare(e, task)
		}
		if !w.trainingBase(e) && !w.trainingCampaignAtStop(e) {
			w.stepTrainingOrigin(e, task, origin)
			return true
		}
	}
	threshold := 85
	if policy.pauseBelow > 0 {
		threshold = policy.pauseBelow
		if state.paused {
			threshold = policy.resumeAt
		}
	}
	if !t.clinic {
		low := w.belowEncounterHP(e, threshold)
		stw := e.aiActor == nil && policy.stwField && w.trainingCampaignAtStop(e)
		if stw && (e.busy() || e.window != nil) {
			return true
		}
		if low && w.tickAssistRecovery(e) || !low && stw && w.tickFieldRecovery(e) {
			return true
		}
		if low {
			if stw {
				if state.paused {
					threshold = policy.resumeAt
					policy = encounterCareGoals(policy, true)
				}
				if w.holdTrainingFieldRecovery(e, policy, threshold) {
					return true
				}
			}
			t.clinic = true
		}
	}
	if resident && !t.clinic && t.destination.trio && w.freeBagSlots(e) < residentFieldJunkFree &&
		w.trainingCampaignAtStop(e) && w.dropResidentFieldJunk(e) {
		return true
	}
	if resident && w.stepTrainingOverflow(e, task) {
		return true
	}
	if origin != 0 && w.visitorFare(e, task) {
		return true
	}
	if resident && w.stepTrainingKit(e, task) {
		return true
	}
	return w.stepTrainingClinic(e, task)
}

// A delayed STW action is not evidence of exhausted supplies. When there
// is a legal supply but its configured trigger has not been reached, stop
// at the existing safety line instead of raising the trigger or paying.
func (w *World) holdTrainingFieldRecovery(e *entity, a fieldRecovery, threshold int) bool {
	delayed := func(p *Pet, target, value int) bool {
		if e.assist.stwAttempts == nil {
			return false
		}
		last := e.assist.stwAttempts[target]
		return last.pet == p && last.value == value && w.now().Before(last.until)
	}
	maxHP, maxMP := w.maxHPMP(e)
	if !e.toxicated && delayed(nil, PetSlots+1, e.char.MP) && w.assistMPSlot(e, a, maxMP) >= 0 {
		return true
	}
	if e.toxicated {
		a.spirits = false
	}
	battle, ride := e.pets.Battle, e.pets.Ride
	rideTrigger := a.mountThreshold()
	if battle == ride {
		a.petHP = max(a.petHP, rideTrigger)
		ride = -1
	}
	type subject struct {
		role                       stwRole
		pet                        *Pet
		target, hp, maxHP, trigger int
	}
	var blocked stwRole
	reason := assistReasonPetHP
	unavailable := false
	check := func(s subject, permitted bool) bool {
		if s.hp < 0 || s.hp*100 >= threshold*s.maxHP {
			return false
		}
		if !permitted || s.trigger <= 0 || s.hp == 0 || w.assistHealingSlot(e, a, s.pet, s.maxHP, s.hp) < 0 {
			unavailable = true
			return false
		}
		if a.needsHP(s.hp, s.maxHP, s.trigger) {
			return delayed(s.pet, s.target, s.hp)
		}
		if blocked == "" {
			blocked = s.role
			if s.role == stwOwner {
				reason = assistReasonPlayerHP
			}
		}
		return false
	}
	if check(subject{stwOwner, nil, 0, e.char.HP, maxHP, a.healHP}, !e.toxicated) {
		return true
	}
	for _, role := range [...]struct {
		name          stwRole
		slot, trigger int
	}{{stwBattlePet, battle, a.petHP}, {stwRidePet, ride, rideTrigger}} {
		if pet := w.petAt(e, role.slot); pet != nil && !pet.Away && check(subject{role.name, pet, role.slot + 1, pet.HP, w.petMaxHP(pet), role.trigger}, true) {
			return true
		}
	}
	if blocked == "" || unavailable {
		return false
	}
	w.pausePlayerAssistUntil(e, reason, fmt.Sprintf("%s还未达到%d%%续练安全线，也未触发当前野外补血设置；已原地暂停，请手动治疗或检查回复设置", blocked, threshold),
		assistResumeCondition{encounterHP: threshold})
	return true
}

func (w *World) trainingBase(e *entity) bool {
	return e.floor == fishingVillage || e.floor == fishingClinic || e.floor == fishingElderHouse ||
		isResident(e) && (e.floor == fishingCircuit.gearShopFloor || e.floor == fishingCircuit.marketFloor)
}

// The training trip owns its cursor until the nurse has actually restored
// the party. A rejected return or a missing treatment never starts a new trip.
func (w *World) stepTrainingClinic(e *entity, task *playerAssistTask) bool {
	t := task.training
	if !t.clinic {
		return false
	}
	c := w.fishingResidentCircuit()
	var goal aiWaypoint
	switch e.floor {
	case fishingElderHouse, fishingVillage:
		goal, _ = careApproach(e, c, 0)
	case fishingClinic:
		goal = c.nurse
		if goal.reached(e.x, e.y) {
			nurse := w.careNurse(c)
			if nurse == nil || !nearDialogueNPC(e, nurse) || chebyshev(e, nurse) > healerRange(nurse) {
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "未找到可接诊的渔村护士")
				return true
			}
			budget := t.budget
			if isResident(e) {
				budget = max(0, e.char.Gold-e.aiActor.resident.credit.Principal)
			}
			// Do not spend the last coins on MP if HP treatment is
			// mandatory for a restart. A rejected quote is not a free visit.
			hp, _ := w.maxHPMP(e)
			policy, _ := e.fieldRecoveryPolicy()
			resumeHP := max(85, policy.resumeAt)
			budget = min(budget, e.char.Gold)
			if cost := healerCost(e, nurse, true, false); t.retreats > 0 && e.char.HP >= 0 && e.char.HP*100 < hp*resumeHP && cost > budget {
				w.pausePlayerAssistTaskFor(e, assistReasonBudget, fmt.Sprintf("战败回诊需 %d 石币，可用 %d，请手动治疗或补足诊费额度", cost, budget))
				return true
			}
			paid := w.playerClinicTreatment(e, nurse, budget)
			t.session.fees += paid
			if paid > 0 {
				t.session.paidVisits++
			} else {
				t.session.freeVisits++
			}
			if !isResident(e) {
				t.budget -= paid
			}
			w.saveProgress(e)
			if w.belowEncounterHP(e, resumeHP) {
				w.pausePlayerAssistTaskFor(e, assistReasonBudget, "治疗后仍未达到续练条件，请检查诊费和宠物")
				return true
			}
			t.clinic = false
			t.visits++
			if t.retreats > 0 && !isResident(e) {
				task.sendStatus(e, "running", "回诊完成，正在重新选区 · "+w.trainingReport(e, t), true)
			}
			return true
		}
	default:
		if !w.trainingCampaignAtStop(e) {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "无法从当前位置返村补给")
			return true
		}
		w.returnFromTraining(e)
		return true
	}
	task.sendStatus(e, "running", "回渔村医院补给", false)
	w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, Action: "care"}, goal)
	return true
}

// Quote the very same single-person feather that the return leg can
// consume, even when another cheaper warp leads to the same map.
func (w *World) trainingReturnOffer(e *entity) residentSupplyPurchase {
	return w.featherOffer(e, fishingVillage, "feather:2000", maxGold(e.char.Trans), func(good shopGood) bool {
		def := good.def
		return good.fame <= 0 && def.ID == 13062 && def.UseFunc == "ITEM_useWarp" && def.Argument == "0 2000 65 58" && def.Field != 1
	})
}

func trainingBottles(w *World, e *entity) int {
	n := 0
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && isEnergyRecovery(w.itemDef(it)) {
			n += it.count()
		}
	}
	return n
}

// Use the same doors, counters and budgets as the ordinary resident. Never
// issue a second assist while the training route owns the movement cursor.
func (w *World) stepTrainingKit(e *entity, task *playerAssistTask) bool {
	t, c := task.training, w.fishingResidentCircuit()
	walk := func(goal aiWaypoint, action string) bool {
		if goal.reached(e.x, e.y) && goal.exitFloor == 0 {
			return false
		}
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, Action: action}, goal)
		return true
	}
	leg := func(target int) bool {
		goal, why := supplyLeg(e, c, 0, target)
		if why != "" {
			w.pausePlayerAssistTask(e, why)
			return true
		}
		return walk(goal, "walk")
	}
	if e.floor == c.gearShopFloor {
		if !t.clinic && t.gearLevel != e.char.Level {
			offer := w.residentSupplyAt(e, c.gearShopFloor, false)
			if offer.shop != nil {
				if walk(residentCounter(offer.shop), "buy") {
					return true
				}
				w.face(e, offer.shop)
				w.upgradeResidentEquipment(e, []*entity{offer.shop})
			}
			t.gearLevel = e.char.Level
		}
		return leg(fishingVillage)
	}
	pet := w.petAt(e, e.pets.Battle)
	for _, slot := range []int{e.pets.Battle, e.pets.Ride} {
		if p := w.petAt(e, slot); p != nil && !p.Away && p.HP > 0 && w.petLoyalty(e, p) < residentReliableBackupLoyalty && w.feedResidentPet(e, p, 70) {
			return true
		}
	}
	if pet != nil && !pet.Away && w.petLoyalty(e, pet) < residentSafeBattleLoyalty {
		if w.residentLoyaltyCharmPet(e) != nil {
			if e.floor != fishingClinic {
				t.clinic = true
				return false
			}
			stylist := w.careStylist(c)
			if stylist != nil {
				if walk(charmNPCGoal(stylist), "charm-pet") {
					return true
				}
				_, why := w.buyActivityPracticeCharm(e, stylist, w.residentDiscretionaryGold(e)/4)
				if why != "" {
					w.pausePlayerAssistTask(e, why)
				}
				return true
			}
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle < 0 || w.petAt(e, e.pets.Battle) == pet {
			w.pausePlayerAssistTask(e, fmt.Sprintf("魅力 %d，战宠忠诚 %d，请先喂养或选择可靠战宠", e.char.Charm, w.petLoyalty(e, pet)))
		}
		return true
	}
	if t.clinic {
		return false
	}
	cash := w.residentDiscretionaryGold(e)
	if e.floor == fishingVillage {
		if w.marefiaSoloFeather(e, 13062, "0 2000 65 58") < 0 && w.freeBagSlots(e) > 0 {
			offer := w.trainingReturnOffer(e)
			if offer.shop != nil && offer.good.price <= cash {
				if walk(residentCounter(offer.shop), "buy") {
					return true
				}
				w.face(e, offer.shop)
				if !w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
					w.pausePlayerAssistTask(e, "返村羽毛购买失败，请检查余额和空位")
				} else {
					w.itemsChanged(e)
				}
				return true
			}
		}
		if w.aiActors.adaptiveTraining && (w.equipResidentLoot(e) || w.trainingExchange(e)) {
			return true
		}
		if t.gearLevel != e.char.Level && w.residentSupplyAt(e, c.gearShopFloor, false).shop != nil {
			return leg(c.gearShopFloor)
		}
	}
	if w.residentHasHealingSpirit(e) {
		bottles := trainingBottles(w, e)
		if bottles <= 2 {
			offer := w.energySupplyOffer(e, fishingClinic, cash/4, 80, 2)
			if offer.shop != nil && offer.good.price > 0 {
				// Keep space for drops and a spare ticket. Smaller batches
				// are still useful if protected items limit the available bag.
				free := w.freeBagSlots(e)
				count := min(max(free-16, min(4, free-3)), cash/4/offer.good.price)
				if count+bottles > 2 {
					switch e.floor {
					case fishingVillage:
						return leg(fishingClinic)
					case fishingClinic:
						if walk(residentCounter(offer.shop), "buy") {
							return true
						}
						w.face(e, offer.shop)
						if !w.shopBuyUnits(e, offer.shop, offer.good, count, offer.good.price, true) {
							w.pausePlayerAssistTask(e, "气瓶补货失败，请检查商店和剩余空位")
						} else {
							w.itemsChanged(e)
							t.stocked = true
						}
						return true
					default:
						if t.stocked && w.trainingCampaignAtStop(e) {
							t.clinic = true
							t.stocked = false
						}
					}
				}
			}
		}
	}
	return false
}

// Keep the spare for a failed native recall with a protected item. No
// consuming player items, freight, quest tickets or a different village.
func (w *World) returnFromTraining(e *entity) {
	if !isResident(e) && w.elderPos(e).Floor != fishingElderHouse {
		w.pausePlayerAssistTask(e, "记录点不在渔村，请自行回渔村或村长家后继续")
		return
	}
	_, block := w.checkReturnHome(e)
	visitor := w.trainingOrigin(e) != 0
	if (visitor || block == returnHomeProtectedItem) && isResident(e) && e.party == nil && !w.automaticWarpBlocked(e) && !w.residentTrainingFeatherHazard(e) {
		if slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58"); slot >= 0 {
			w.useWarp(e, slot, w.itemDef(e.inv[slot]))
			if e.floor != fishingVillage {
				w.pausePlayerAssistTask(e, "未能使用备用羽毛回渔村")
			}
			return
		}
	}
	if visitor {
		w.pausePlayerAssistTask(e, "缺少可用的回渔村单人羽毛")
		return
	}
	if block := w.tryReturnHome(e); block != returnHomeAllowed {
		w.pausePlayerAssistTask(e, block.message())
	}
}

const noTrainingSpot = "当前没有可用的适级练级点，请核对进度和练级地图。"

// Only rest if a real danger report or repeated-down ban is due to expire.
// Never waive the native checks. A dead end returns to the planner.
func (w *World) restTraining(e *entity, task *playerAssistTask) bool {
	t, now, r := task.training, w.now(), e.aiActor.resident
	if t.restingSince.IsZero() {
		t.restingSince = now
	}
	if now.Sub(t.restingSince) > residentDangerReportLifetime+time.Minute {
		return false
	}
	if w.trainingCampaignAtStop(e) {
		w.returnFromTraining(e)
		return true
	}
	if w.belowEncounterHP(e, 85) {
		t.clinic = true
		return w.stepTrainingClinic(e, task)
	}
	var wake time.Time
	consider := func(at time.Time) {
		if at.After(now) && (wake.IsZero() || at.Before(wake)) {
			wake = at
		}
	}
	for _, stop := range trainingTransportStops {
		if level := w.trainingLevel(e, t.destination); stop.level > level || level > stop.level+32 || stop.event != 0 && !e.eventDone(stop.event) {
			continue
		}
		sample := r.training.known[stop.encounter]
		if sample.UnsafeLoadout != nil {
			consider(sample.UnsafeUntil.Add(residentDangerReportLifetime))
		} else {
			consider(sample.UnsafeUntil)
		}
		consider(sample.Until)
		consider(r.downGuard.blocked[stop.encounter])
		if t.avoid == stop.encounter {
			consider(t.avoidUntil)
		}
		// A single new down on this floor keeps an older loadout warning
		// in force even without another area-specific warning (#633).
		if at, ok := r.downGuard.floorDowns[stop.floor]; ok {
			consider(at.Add(residentDangerReportLifetime))
		}
		for _, loss := range w.residentAreaLosses[stop.encounter] {
			consider(loss.at.Add(residentSharedLossWindow))
		}
	}
	if wake.IsZero() {
		return false
	}
	t.checkAgain = wake
	task.sendStatus(e, "running", "练级区暂时危险，休整至保护期结束后重新选区", false)
	return true
}

// Use the existing village exchange only for immediately usable gear or
// experience supplies. Leave pet slots, personal reserves and quest items alone.
func (w *World) trainingExchange(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if r.spendPending || r.spendRoom != nil || now.Before(r.nextBehaviorSpend) || r.netPoints() < residentSpendSurplus || !w.residentAtExchangeCounter(e) {
		return false
	}
	r.nextBehaviorSpend = now.Add(residentSpendCheckGap)
	risk := w.residentSpendRisk(e)
	budget, _ := w.residentSpendBudgetFor(e, risk)
	offers, _ := w.residentSpendCandidates(e, budget)
	var best *residentExchangeOffer
	gain := 0
	for _, o := range offers {
		switch w.residentItemUseKind(o.item) {
		case "equip":
			slot := residentGearSlot(e, o.item, w.residentItemValue)
			if slot < 0 {
				continue
			}
			if delta := w.residentEquipmentOfferValue(o.item) - w.residentItemValue(e.inv[slot]); delta > gain {
				best, gain = o, delta
			}
		case "exp":
			if best == nil && e.addExp.secs <= 0 && w.residentHeldItems(e, residentExperienceKind) == 0 {
				best = o
			}
		}
	}
	if best == nil {
		return false
	}
	w.aiActors.spendFunnel.consider(spendTriggerSurplus, risk)
	return w.exchangeResidentOffer(e, best, "练级整备", "规则", "优先补足可穿戴装备，其次补充经验道具")
}

// Pack first, then use the resident's ordinary sales and protected
// overflow policies. Human campaigns never enter this path.
func (w *World) stepTrainingOverflow(e *entity, task *playerAssistTask) bool {
	c := w.fishingResidentCircuit()
	if e.floor != fishingVillage && e.floor != c.marketFloor {
		return false
	}
	var offer residentShopOffer
	if e.floor == fishingVillage && !task.training.clinic && w.freeBagSlots(e) < 16 && w.stackPilesDuringTask(e, 16, 0, task) {
		return true
	}
	if !task.training.clinic && !residentHasFreight(e) && w.freeBagSlots(e) < residentTownJunkFree {
		offer = w.residentSupplyOffer(e, c.marketFloor, false, true)
		if offer.shop == nil {
			offer = w.residentJunkOffer(e, c.marketFloor, false)
		}
		if offer.shop == nil && e.floor == fishingVillage && w.dropResidentTownJunk(e) {
			return true
		}
	}
	var goal aiWaypoint
	switch {
	case e.floor == fishingVillage && offer.shop == nil:
		return !task.training.clinic && w.freeBagSlots(e) < 3 && w.clearResidentFishingOverflow(e)
	case e.floor == fishingVillage:
		goal = c.enterMarket[0]
	case offer.shop == nil:
		goal = c.leaveMarket[0]
	default:
		goal = residentCounter(offer.shop)
		if goal.reached(e.x, e.y) {
			if !w.sellResidentSupplyOffer(e, offer) {
				w.pausePlayerAssistTask(e, "练级余货未成交，请检查收购条件")
			}
			return true
		}
	}
	w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, To: goal.exitFloor, Action: "walk"}, goal)
	return true
}
