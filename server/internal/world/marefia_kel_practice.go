package world

const mmKelReturn = "mm-journey-kel-return"
const kelPracticeRoad = "从萨村到柯尔克坑道 10103（43,43），备好人宠补给，练至当前上限。"
const kelReturnAdvice = "一代 MM 解限到 35 或 40 后，" + kelPracticeRoad + "单人羽毛仅限未组队时使用，带货或携带 2609、2704 时勿飞。萨村用 13061，到达上限后回加加村用 13063。" + kelStockAdvice + kelMedicineAdvice
const kelNoFlight = "暂勿使用羽毛。检查队伍、货物和传送限制，飞行会清除 2609、2704。"

func (w *World) kelFlightBlocked(e *entity) bool {
	return e.party != nil || noWarpFloors[e.floor] || residentHasFreight(e) || w.automaticWarpBlocked(e)
}

func kelReturnStage(e *entity, p *Pet) bool {
	return p != nil && !p.Away && p.Owner == e.char.ID && p.TempNo == transPetRebel && (p.LimitLevel == 35 || p.LimitLevel == 40) && p.Level >= p.LimitLevel-5 && p.Level < p.LimitLevel
}

var kelPracticeExit = aiWaypoint{x: 49, y: 26, exitFloor: 10103}
var kelPracticeAnchor = aiWaypoint{x: 43, y: 43}

const kelPracticeAdvice = "一代 MM 解限后，可从柯尔克（49,26）进坑道 10103，在（43,43）附近练到 25 级。敌人约 23–26 级，先核对战力和补给。"

func kelPracticeStage(e *entity, pet *Pet) bool {
	if e.floor == 10103 && kelReturnStage(e, pet) {
		return true
	}
	return (e.floor == 1200 || e.floor == 10103) && pet != nil && !pet.Away && pet.Owner == e.char.ID && pet.TempNo == transPetRebel && pet.Level >= 20 && pet.Level < 25 && pet.LimitLevel == 25
}

const poruPracticeArea = 663

var poruPracticeExit = aiWaypoint{x: 31, y: 11, exitFloor: 5540}
var poruPracticeAnchor = aiWaypoint{x: 226, y: 430}

const poruPracticeAdvice = "米兰达机场内没有野怪。由（31,11）出机场，在波拉岛 5540（226,430）附近练到 30 级。先核对战力和补给。"

func poruPracticeStage(e *entity, pet *Pet) bool {
	return (e.floor == 5542 || e.floor == 5540) && poruRaised(e, pet)
}

func (w *World) fieldPracticeReady(e *entity, slot int) bool {
	exit, anchor, index, reach := kelPracticeExit, kelPracticeAnchor, 81, 10
	if fordTraining(e, e.pets.Pets[slot]) {
		if e.pets.Pets[slot].LimitLevel == 79 && !w.finalMarefiaReady(e) && !w.mmFinalSupplied(e) {
			return false
		}
		site := practiceTripFor(e.pets.Pets[slot].LimitLevel).site()
		if mmFourthFloor(e) && e.pets.Pets[slot].LimitLevel == 79 {
			site = mmFourthSite()
		}
		exit, anchor, index = aiWaypoint{exitFloor: site.floor}, site.anchor, site.area
	}
	if poruPracticeStage(e, e.pets.Pets[slot]) {
		exit, anchor, index, reach = poruPracticeExit, poruPracticeAnchor, poruPracticeArea, 10
	}
	r := e.aiActor.resident
	pet := e.pets.Pets[slot]
	if !w.aiActors.expeditions || e.aiActor.owner != nil || e.assistTask != nil || r.sharedAssist != nil || e.bus != nil || e.follow != nil || e.window != nil || !w.residentBattlePetAvailable(e, slot) || pet.MailItem != nil || r.defeats > 0 || w.residentTripCommitment(e) != "" {
		return false
	}
	if e.floor != exit.exitFloor {
		warp, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
		if !ok || warp.ToFloor != exit.exitFloor || max(abs(e.x-exit.x), abs(e.y-exit.y)) > 24 {
			return false
		}
	} else if max(abs(e.x-anchor.x), abs(e.y-anchor.y)) > reach {
		return false
	}
	area := w.game.Battle.AreaAt(exit.exitFloor, anchor.x, anchor.y)
	if area == nil || area.Index != index || w.residentDownBlocked(e, area.Index) || w.residentRecentTrainingDanger(e, r.training.known[index]) {
		return false
	}
	probe := *residentWithBattlePet(e, slot)
	probe.floor, probe.x, probe.y = exit.exitFloor, anchor.x, anchor.y
	if w.encounterBlocked(&probe) || probe.eqRand >= 100 {
		return false
	}
	// Sample actual groups with the trainee before switching. Reuse the
	// native combat risk check without advancing the world's RNG.
	if (r.practicePet != pet || e.pets.Battle != slot) && !w.residentCaptureTripReady(&probe, anchor) && !w.mmBowPracticeReady(&probe, area, slot) {
		return false
	}
	probe.char.Level = pet.Level
	return w.residentTrainingAreaFitsWithin(&probe, area, 16, 20)
}

const mmKelFeather = "mm-journey-kel-feather"

// Before spending a ticket, apply the nursery's checks as if already
// standing at the practice point. Do not switch pets during the journey.
func (w *World) residentKelReturn(e *entity) (*Pet, string) {
	switch e.floor {
	case 10103:
		if max(abs(e.x-kelPracticeAnchor.x), abs(e.y-kelPracticeAnchor.y)) <= 10 {
			return nil, ""
		}
	case 4000, 200, 3000, 20301, 1000, 100, 10101, 10102:
	default:
		return nil, ""
	}
	slot, m, block := journeyPet(e)
	if block != "" || !kelReturnStage(e, m) || m.EnemyID != 1479 || !e.eventDone(70) || !w.hasItem(e, 19624) || e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return nil, ""
	}
	hp, mp := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 || e.char.MP >= 0 && e.char.MP*2 < mp || w.residentRecoverySlotFor(e, true, false, 1) < 0 || !w.marefiaRouteReady(e, mmKelReturn, 1000, 10103) {
		return nil, ""
	}
	at := *e
	at.floor, at.x, at.y = 10103, kelPracticeAnchor.x, kelPracticeAnchor.y
	if w.residentPetPracticeOffer(&at) != slot {
		return nil, ""
	}
	d := w.importedAssistRoutes[mmKelReturn]
	if len(d.script.Steps) == 0 || d.script.Steps[0].Floor != 1000 {
		return nil, ""
	}
	// On a starting map the route cursor always returns step zero. Check
	// that the resident can actually walk there before committing a ticket.
	start := nativeRouteWaypoint(d.script.Steps[0])
	if e.floor == 4000 || e.floor == 20301 || e.floor == 200 || e.floor == 3000 || e.floor == 1000 {
		landing := *e
		landing.floor, landing.x, landing.y = 1000, 92, 99
		if e.floor != 1000 && !w.residentPathReaches(&landing, start, 32) {
			return nil, ""
		}
		if a, order := w.kelEntry(e); a.ID != "" {
			r := e.aiActor.resident
			if (r.lastScript != mmKelStock || !w.now().Before(r.lastScriptUntil)) && !w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmKelStock}) && (!order.needsJaja() || e.floor != 200 && e.floor != 4000 || w.marefiaRouteReady(e, kelToJaja, 4000, 3000)) {
				return m, mmKelStock
			}
		}
		if e.floor == 200 || e.floor == 3000 {
			return nil, ""
		}
	}
	if e.floor == 4000 && w.mmKelCampaign(e, m) && w.kelMissingReturns(e, m) > 0 {
		return nil, ""
	}
	if e.floor == 4000 || e.floor == 20301 {
		if w.kelFlightBlocked(e) || w.samugirPracticeTicket(e) < 0 || !w.aiWalkable(1000, 92, 99) {
			return nil, ""
		}
		return m, mmKelFeather
	}
	// The clinic exit is farther from the first waypoint than a feather landing.
	if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); !ok || e.floor == 1000 && !w.residentPathReaches(e, start, 64) {
		return nil, ""
	}
	return m, mmKelReturn
}

// A supervised island trainee can need field care before practicePet
// is restored at login. Require the actual fighter at the practice point,
// including the normal checks for its owner and MM stage.
func (w *World) supervisedPoruPractice(e *entity) bool {
	if e.floor != 5540 || w.aiActors == nil || !isResident(e) || e.aiActor.entity != e || e.pets == nil || e.inv == nil ||
		!w.Rules.ShareExp || w.Rules.EncounterRate <= 0 || !w.aiActors.expeditions || e.aiActor.owner != nil ||
		e.party != nil || e.aiActor.resident.returning || e.aiActor.resident.script != nil || residentHasFreight(e) ||
		max(abs(e.x-poruPracticeAnchor.x), abs(e.y-poruPracticeAnchor.y)) > 10 {
		return false
	}
	m := w.petAt(e, e.pets.Battle)
	return poruPracticeStage(e, m) && w.residentMarefiaTrainee(e, m)
}

// A reload drops practicePet before the scheduler selects an escort.
// Reserve one actual field ration only for the resident's current trainee.
func (w *World) resumedMMCare(e *entity) (int, *Pet) {
	if w.aiActors == nil || !(w.aiActors.petFirstCampaign && residentCampaignProfile(e) || w.supervisedPoruPractice(e)) || !w.aiActors.adaptiveTraining || !(e.floor == 5540 || e.floor == 10103 || mmPracticeFloor(e)) ||
		e.pets == nil || e.inv == nil || e.aiActor.owner != nil || e.party != nil || e.bus != nil || e.window != nil || e.follow != nil || e.busy() || e.assistTask != nil || residentHasFreight(e) {
		return -1, nil
	}
	r := e.aiActor.resident
	if r.returning || r.script != nil || r.sharedAssist != nil || r.practicePet != nil || r.petChoiceRoom != nil || r.defeats > 0 {
		return -1, nil
	}
	slot, m, why := journeyPet(e)
	if why != "" || m == nil || slot != e.pets.Battle || !w.residentMarefiaTrainee(e, m) || !w.residentBattlePetAvailable(e, slot) || m.HP*4 >= w.petMaxHP(m)*3 {
		return -1, nil
	}
	return w.residentRecoverySlotFor(e, true, false, w.petMaxHP(m)-m.HP), m
}

// A supervised campaign can also use carried field medicine on the final
// stretch. Recheck care and the return ticket each time practice is offered.
// A fight can temporarily release practicePet while the same MM stays
// at the anchor. A route quote also projects a copy onto that tile.
// Require the real actor to have arrived before using the field reserve.
func (w *World) mmFinalOnSite(e *entity) bool {
	if e.aiActor == nil || !mmFinalPracticeFloor(e) {
		return false
	}
	live := e.aiActor.entity
	if live == nil || live.aiActor != e.aiActor || live.floor != e.floor || live.x != e.x || live.y != e.y || live.aiActor.mmPracticeOnly {
		return false
	}
	m := w.mmBetweenTrips(live)
	if m == nil || m.LimitLevel != 79 || !fordTraining(live, m) || m.Alloc != [4]int{50, 50, 50, 50} {
		return false
	}
	anchor := mmFinalAnchor
	if mmFourthFloor(live) {
		anchor = mmFourthSite().anchor
	}
	return max(abs(live.x-anchor.x), abs(live.y-anchor.y)) <= 10
}

func (w *World) mmFinalSupplied(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || e.aiActor.owner != nil ||
		w.campaignFordSlot(e) < 0 || w.residentRecoverySlotFor(e, true, false, 1) < 0 {
		return false
	}
	doses := 4
	energy := w.residentRecoverySlot(e, false, false) >= 0
	if mmFinalPracticeFloor(e) && e.pets != nil {
		if m := e.aiActor.resident.practicePet; m != nil && w.petAt(e, e.pets.Battle) == m && m.LimitLevel == 79 && fordTraining(e, m) {
			doses = 1
		}
		if w.mmFinalOnSite(e) {
			doses = 1
			// The last bottle has already restored MP. Use the charge
			// above half before returning for another one.
			_, mp := w.maxHPMP(e)
			energy = energy || mp > 0 && e.char.MP*2 >= mp
		}
	}
	return energy && w.kelDoses(e) >= doses
}

// Use field recovery on the actual trainee while still at Kel. The
// combat-only group spirit cannot be cast here. Preserve half the MP
// for the continuing trip and never use a protected item as a fallback.
func (w *World) prepareMMKelPractice(e *entity, m *Pet) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !w.aiActors.adaptiveTraining || !residentCampaignProfile(e) ||
		e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.char.Trans != 0 || e.eventNow(71) || e.pets == nil || e.inv == nil || e.party != nil || e.busy() || e.window != nil || e.bus != nil || e.follow != nil || e.assistTask != nil || e.assistOffer != nil || residentHasFreight(e) || !e.eventDone(70) || !w.hasItem(e, 19624) {
		return false
	}
	if !e.aiActor.mmCareOnly && (e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget) {
		return false
	}
	slot, pet, why := journeyPet(e)
	if why != "" || pet == nil || pet != m || m.LimitLevel != 25 || !kelPracticeStage(e, m) || !w.residentBattlePetAvailable(e, slot) || m.HP <= 0 || m.MailItem != nil || m.Guard || m.Fused != 0 || m.CommissionID != 0 || e.toxicated {
		return false
	}
	r := e.aiActor.resident
	if r.returning || r.defeats != 0 || r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil || r.petChoiceRoom != nil || w.residentTripCommitment(e) != "" || w.residentWorkResumePending(e) {
		return false
	}
	before, hp := m.HP, w.petMaxHP(m)
	if before*4 < hp*3 {
		_, mp := w.maxHPMP(e)
		if arm, cost, magic := w.residentHealingSpirit(e, hp-before, e.char.MP, false, true); arm >= 0 && magic != nil && cost >= 0 && (e.char.MP-cost)*2 >= mp {
			w.magicUseField(e, arm, slot+1)
			if m.HP > before {
				w.recordResidentSpiritUse(e, magic, cost, "柯尔克练宠前")
				return true
			}
			return false
		}
		if i := w.residentRecoverySlotFor(e, true, false, hp-before); i >= 0 {
			it := e.inv[i]
			if it != nil && !it.QuestReward && !it.Merged && !residentReservesQuestItem(e, it.ID) {
				w.useRecoveryField(e, e, i, w.itemDef(it), m)
				return m.HP > before
			}
		}
		return false
	}
	return w.freeBagSlots(e) < 4 && (w.packMarefiaSupplies(e, 4) || w.mmSupplyRoom(e))
}
