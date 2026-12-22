package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
)

const (
	mmFordWalk   = "mm-journey-ford-practice"
	mmFordTicket = "mm-ford-practice-ticket"
	mmBlueTicket = "mm-blue-ticket"
	blueAdvice   = "换回主战宠，单人从奇喀喀村出发。人物须满 65 级并完成成人礼。"
)

var fordAnchor = aiWaypoint{x: 20, y: 40}

// Cut the transport road at both ends. Never enter Dana or run later actions.
func (w *World) withFordPractice(programs []*activities.Script) []*activities.Script {
	for _, p := range programs {
		if p.ID != "s2-219ba97dbc1e" {
			continue
		}
		if w.game == nil || p.Floor != 5001 || p.Unavailable != "" || p.Composite() || p.Goal != nil || p.Contract == nil || p.StartFeather != 0 {
			return programs
		}
		req, cost := p.Requirements(), p.Contract.Consumes
		if req.At == nil || req.At.Floor != 5001 || req.At.Anchor != (activities.Point{21, 16}) ||
			req.CharLevel != 0 || req.MaxLevel != 0 || req.Pet != nil || req.Gold != 0 ||
			req.FreeBag != 0 || req.FreePetSlots != 0 || len(req.Items)+len(req.Events)+len(req.Gates) != 0 ||
			cost.Gold != 0 || len(cost.Items) != 0 {
			return programs
		}
		road, err := w.compileScript2Route(p, nil)
		if err != nil {
			return programs
		}
		var path []classicWalkPoint
		for _, s := range road.Steps {
			if s.Action != activities.RouteWalk && s.Action != activities.RouteWarp || s.WalkOverride != (activities.Point{}) || s.ProtectPoint {
				return programs
			}
			if len(path) == 0 {
				if s.Floor == 5001 {
					continue
				}
				if s.Floor != 5000 || s.At != (activities.Point{50, 28}) || s.Action != activities.RouteWalk {
					return programs
				}
			}
			if s.Action == activities.RouteWarp && !(s.Floor == 5000 && s.To == 300 || s.Floor == 300 && s.To == 30104) {
				return programs
			}
			path = append(path, classicWalkPoint{s.At[0], s.At[1], s.To})
			if s.Floor == 30104 && s.Action == activities.RouteWalk && s.At == (activities.Point{fordAnchor.x, fordAnchor.y}) {
				n := len(programs)
				w.classicWalkBuilder(&programs, "MM · ", "从福村前往 30104（20,40），按当前上限练级。")(mmFordWalk, "40–59 级 · 福村到练宠点", 5000, path)
				if len(programs) > n {
					programs[n].Contract.Requires.WildLevel = req.WildLevel
					programs[n].Folder = "玛蕾菲雅 › 带MM看风景脚本"
				}
				break
			}
		}
		break
	}
	return programs
}

func fordStage(e *entity, m *Pet) bool {
	return m != nil && !m.Away && m.Owner == e.char.ID && m.TempNo == transPetRebel && practiceTripFor(m.LimitLevel) != nil && m.Level >= practiceTripFor(m.LimitLevel).firstLevel() && m.Level < m.LimitLevel
}

func mmFourthSite() mmTrainingSite {
	return mmTrainingSite{30004, 483, aiWaypoint{x: 48, y: 4}, 5106, 20, 36, 13067, mmFourthWalk, (*World).campaignDanaSlot}
}

func mmFourthFloor(e *entity) bool {
	return e.floor == 30004 && e.aiActor != nil && e.aiActor.resident != nil && e.aiActor.owner == nil &&
		residentCampaignProfile(e) && (e.aiActor.mmCareOnly || e.aiActor.mmTarget != nil)
}

func mmFinalPracticeFloor(e *entity) bool {
	return e.floor == 30007 || mmFourthFloor(e)
}

func mmPracticeFloor(e *entity) bool {
	return mmTrainingFloor(e.floor) || mmFourthFloor(e)
}

func fordTraining(e *entity, m *Pet) bool {
	return fordStage(e, m) && (e.floor == practiceTripFor(m.LimitLevel).site().floor || m.LimitLevel == 79 && mmFourthFloor(e))
}

func (w *World) blueTicket(e *entity) int { return w.marefiaSoloFeather(e, 13066, "0 3400 63 48") }

func (w *World) fordHint(e *entity, m *Pet) (string, string) {
	if m.LimitLevel >= 75 && !(e.floor >= 30001 && e.floor <= 30007) && w.mmRedKeeper() == nil {
		return "", "深红洞窟守人或通行条件有变，先不要用羽毛。"
	}
	if m.LimitLevel >= 75 && (e.char.Level < 65 || !e.eventDone(4) || e.party != nil) {
		return "", mmRedGate
	}
	if m.LimitLevel >= 65 {
		return w.danaPracticeHint(e, practiceTripFor(m.LimitLevel))
	}
	fordAdvice := practiceTripFor(m.LimitLevel).training()
	if m.LimitLevel == 60 && e.floor == 6000 && w.fordTicketGap(e) > 0 {
		if !fordTripFor(60).allowed(e) || w.mmCaveGate() == nil {
			return "", mmGateAdvice
		}
		if w.quarryReturnReady(e, m) {
			return mmQuarryReturn, mmQuarryReturnAdvice
		}
		return "", mmQuarryReturnAdvice + "请检查通路、余额和队伍。"
	}
	if m.LimitLevel == 50 && w.jajaFeather(e) < 0 {
		fordAdvice = w.kelReturnShortage(e, 1) + fordAdvice
		if e.floor == 21201 || e.floor == fishingElderHouse || e.floor == fishingVillage {
			return "", fordAdvice
		}
	}
	if (m.LimitLevel == 45 || m.LimitLevel == 50) && w.storedFordFeather(e) {
		if m.LimitLevel == 50 && (e.floor == 21201 || e.floor == fishingElderHouse || e.floor == fishingVillage) {
			return "", fordStoredAdvice + fordAdvice
		}
		fordAdvice = fordStoredAdvice + fordAdvice
		if m.LimitLevel == 45 && (e.floor == 3300 || e.floor == 3400 || e.floor == 200) {
			return "", fordStoredAdvice + blueStockAdvice
		}
	}
	if m.LimitLevel == 45 && w.blueTicket(e) < 0 {
		if w.poolItemCount(e, activities.ContractItem{ID: 13066}) > 0 {
			return "", "奇喀喀单人羽毛（13066）已寄放，请先取票。"
		}
		if e.floor == 3300 || e.floor == 200 || e.floor == 3400 {
			if e.char.Gold < 2000 {
				return "", "当前余额不足。" + blueStockAdvice
			}
			return "", "请先确认人物满 65 级并完成成人礼，留一个空格，带上福村单人羽毛。" + blueStockAdvice
		}
	}
	switch e.floor {
	case 30104, 300, 5000:
		if e.floor == 30104 && max(abs(e.x-fordAnchor.x), abs(e.y-fordAnchor.y)) <= 2 {
			return "", "已到练宠点。" + fordAdvice
		}
		d := w.importedAssistRoutes[mmFordWalk]
		if d.script != nil {
			if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
				return mmFordWalk, fordAdvice
			}
		}
		return "", "请检查福村起点（50,28）或回到原路线。" + fordAdvice
	}
	if w.kelFlightBlocked(e) {
		return "", kelNoFlight + fordAdvice
	}
	if m.LimitLevel == 55 && w.fordTicketGap(e) > 0 {
		if w.poolItemCount(e, activities.ContractItem{ID: 13065}) > 0 {
			return "", fordStoredAdvice + qinuiStockAdvice
		}
		return "", "请先备齐往返票，可在福村商店（25,12）补票，或自行前往。" + qinuiStockAdvice
	}
	if w.importedAssistRoutes[mmFordWalk].script != nil && w.airportFeatherSlot(e) >= 0 {
		if m.LimitLevel >= 55 {
			return "", "往返福村各用一枚单人羽毛（13065），也可自行前往。" + fordAdvice
		}
		return "", "可手动使用福尔德单人羽毛（13065）。" + fordAdvice
	}
	return "", "请自行前往福村。" + fordAdvice
}

func (w *World) quarryReturnReady(e *entity, m *Pet) bool {
	d := w.importedAssistRoutes[mmQuarryReturn]
	if d.program == nil || d.program.ID != mmQuarryReturn || d.script == nil || d.script.ID != mmQuarryReturn || d.program.Floor != 6000 || d.floor != 5000 || d.script.TravelBudget != seaPassFare || e.party != nil || residentHasFreight(e) || !w.canPaySeaPass(e, mmQuarryReturn) {
		return false
	}
	grown := *m
	grown.Level = 60
	slot, _, _ := journeyPet(e)
	if petDropRestriction(e, slot) != "" || !w.canCareForPet(e, &grown) {
		return false
	}
	if reason, _ := w.script2StartBlock(e, d, false); reason != "" {
		return false
	}
	if !isResident(e) {
		return true
	}
	r := e.aiActor.resident
	if r.lastScript == mmQuarryReturn && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmQuarryReturn}) || w.residentScriptOnHold(mmQuarryReturn, 6000) || !w.marefiaRouteReady(e, mmQuarryFull, 5000, 31901) {
		return false
	}
	for _, s := range d.script.Steps {
		if w.residentFreshOwnDownOnFloor(e, s.Floor) {
			return false
		}
	}
	// Project the fare and the actual warehouse/stock situation at the
	// destination. A return feather already in the bag need not be rebought.
	landing := *e
	landing.floor, landing.x, landing.y = d.floor, d.anchor.x, d.anchor.y
	landing.char.Gold -= seaPassFare
	walk := w.importedAssistRoutes[mmFordWalk]
	if walk.script == nil || len(walk.script.Steps) == 0 || !w.residentPathReaches(&landing, nativeRouteWaypoint(walk.script.Steps[0]), 50) {
		return false
	}
	q, ok := w.mmFordQuote(&landing)
	if !ok || q.total() > 0 && w.residentMMFordSupply(&landing) != m {
		return false
	}
	return (q.doses > 0 || w.residentRecoverySlotFor(&landing, true, false, 1) >= 0) && (q.energy > 0 || w.residentRecoverySlot(&landing, false, false) >= 0)
}

func (w *World) residentFordLeg(e *entity) (*Pet, string) {
	slot, m, block := journeyPet(e)
	if block != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || !e.eventDone(70) || !w.hasItem(e, 19624) || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return nil, ""
	}
	// A paid walk can finish even when the next practice session needs
	// supplies. Use the shared travel safety threshold until arrival.
	if m.LimitLevel == 60 && fordStage(e, m) && w.quarrySuffix(e) >= 0 && !w.belowEncounterHP(e, 40) {
		return m, mmQuarryReturn
	}
	trip := practiceTripFor(m.LimitLevel)
	if trip == nil || trip.cap == 79 && !fordStage(e, m) || (trip.cap == 60 || trip.cap == 65) && (!trip.allowed(e) || w.mmCaveGate() == nil) || e.pets.Battle == slot && (trip.cap == 45 || !fordStage(e, m) || w.fordVeteran(e, m) == nil) {
		return nil, ""
	}
	hp, mp := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 || e.char.MP >= 0 && e.char.MP*2 < mp {
		return nil, ""
	}
	site := trip.site()
	if m.Level == trip.cap {
		if w.mmDoorBlock(e, trip.walk) != "" {
			return nil, ""
		}
		if !trip.allowed(e) || !w.marefiaRouteReady(e, trip.walk, trip.start, trip.dest) || w.pickSceneryPet(e, trip.cap, trip.dest, true).pet != m {
			return nil, ""
		}
		d := w.importedAssistRoutes[trip.walk]
		at := *e
		flight := e.floor == site.floor || trip.cap == 70 && e.floor == fishingVillage && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && !w.needsCampaignStones(e, m) || trip.cap == 60 && w.quarryAtHome(e)
		if flight {
			ticket := trip.ticket(w, e)
			if w.kelFlightBlocked(e) || ticket < 0 || !w.aiWalkable(trip.start, trip.x, trip.y) {
				return nil, ""
			}
			at = afterPracticeFlight(e, ticket, trip.start, trip.x, trip.y)
		} else if e.floor != trip.start && e.floor != trip.dest && !fordResume(trip.walk, e.floor) {
			return nil, ""
		}
		if !w.residentScriptReadyWithSpace(&at, d.program, 0) {
			return nil, ""
		}
		if flight {
			if !w.practiceLandingReady(&at, d) {
				return nil, ""
			}
			return m, trip.leg
		}
		if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
			return m, trip.walk
		}
		return nil, ""
	}
	// The trainee now being in battle would skip the new-trip risk
	// sample for floor seven. Keep the verified fourth-floor stop
	// through the session, including after a reload at the anchor.
	if trip.cap == 79 && mmFourthFloor(e) && w.aiActors.petFirstCampaign && m.Alloc == [4]int{50, 50, 50, 50} {
		site = mmFourthSite()
	}
	if e.floor == site.floor && max(abs(e.x-site.anchor.x), abs(e.y-site.anchor.y)) <= 10 {
		return nil, ""
	}
	if trip.cap >= 75 && (e.char.Level < 65 || !e.eventDone(4) || fordDepartureFloor(e.floor) && w.mmRedKeeper() == nil) {
		return nil, ""
	}
	// Do not strand an autonomous resident in 30104 without a return ticket.
	if trip.cap == 45 && (e.floor == 3300 || e.floor == 3400) && w.blueTicket(e) < 0 {
		return nil, ""
	}
	// The departure switch below narrows the eligible origin floors.
	supplyDeparture := trip.cap == 45 && (e.floor == 3300 || e.floor == 3400) ||
		(trip.cap == 50 || trip.cap == 55 || trip.cap == 60) && (e.floor == trip.previous() || e.floor == fishingElderHouse || e.floor == fishingVillage)
	if !fordStage(e, m) || !supplyDeparture && w.residentRecoverySlotFor(e, true, false, 1) < 0 || !w.marefiaRouteReady(e, site.walk, site.village, site.floor) {
		return nil, ""
	}
	at := *e
	at.floor, at.x, at.y = site.floor, site.anchor.x, site.anchor.y
	if w.residentPetPracticeOffer(&at) != slot {
		// On the very same road, try an earlier stop with the same
		// supplies, ownership, encounter safety and yield checks.
		if site.walk == mmFourthWalk || trip.cap != 79 || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) ||
			m.Alloc != [4]int{50, 50, 50, 50} || e.aiActor.mmPracticeOnly ||
			!e.aiActor.mmCareOnly && (e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget) {
			return nil, ""
		}
		site = mmFourthSite()
		at.floor, at.x, at.y = site.floor, site.anchor.x, site.anchor.y
		if !w.marefiaRouteReady(e, site.walk, site.village, site.floor) || w.residentPetPracticeOffer(&at) != slot {
			return nil, ""
		}
		if e.floor == site.floor && max(abs(e.x-site.anchor.x), abs(e.y-site.anchor.y)) <= 10 {
			return nil, ""
		}
	}
	d := w.importedAssistRoutes[site.walk]
	switch e.floor {
	case 40, 3300, 3400, 21201, 20105, 6000, 31901, 30703, 31201, fishingElderHouse, fishingVillage:
		if trip.cap == 45 && e.floor != 3300 && e.floor != 3400 || trip.cap != 45 && e.floor != trip.previous() && e.floor != fishingElderHouse && e.floor != fishingVillage {
			return nil, ""
		}
		if trip.cap == 60 && e.floor == 6000 && w.fordTicketGap(e) > 0 {
			if w.quarryReturnReady(e, m) {
				return m, mmQuarryReturn
			}
			return nil, ""
		}
		ticket := site.ticket(w, e)
		if w.kelFlightBlocked(e) || ticket < 0 {
			return nil, ""
		}
		landing := afterPracticeFlight(e, ticket, site.village, site.x, site.y)
		if supplyDeparture {
			// A purchase can replace missing medicine. If shopping is unavailable,
			// already supplied residents still follow the ordinary walk checks.
			if w.residentMMFordSupply(&landing) == m {
				q, ok := w.mmFordQuote(&landing)
				if !ok || w.residentRecoverySlotFor(e, true, false, 1) < 0 && (q.doses == 0 || q.energy == 0 && w.residentRecoverySlot(e, false, false) < 0) {
					return nil, ""
				}
				// After forced recall from Qinui the only home ticket is
				// spent reaching Ford. Project the local shop order on the
				// disposable landing copy before checking the quarry leg.
				if trip.cap == 60 && e.floor == fishingVillage && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && q.feather == 1 {
					if !w.projectFordRestock(&landing, q, m) {
						return nil, ""
					}
				}
				if trip.cap >= 50 && !w.fordReturnReady(&landing, trip, m) || len(d.script.Steps) == 0 || !w.residentPathReaches(&landing, nativeRouteWaypoint(d.script.Steps[0]), 50) {
					return nil, ""
				}
				return m, mmFordTicket
			}
			if w.residentRecoverySlotFor(e, true, false, 1) < 0 {
				return nil, ""
			}
		}
		// This long trip can exhaust equipped healing spirits. Do not spend
		// the outbound feather without a usable field MP recovery option.
		if trip.cap >= 75 && w.residentRecoverySlot(&landing, false, false) < 0 {
			return nil, ""
		}
		// At 55 the same village ticket is needed twice. Check the bag
		// after the first use so the remaining ticket is a distinct use.
		if trip.cap == 79 {
			if w.campaignFordSlot(&landing) < 0 {
				return nil, ""
			}
		} else if trip.cap > 45 && !w.fordReturnReady(&landing, trip, m) {
			return nil, ""
		}
		if w.practiceLandingReady(&landing, d) {
			return m, mmFordTicket
		}
	default:
		if !d.script.IncludesFloor(e.floor) {
			return nil, ""
		}
		if trip.cap == 60 && e.floor == 5000 && w.exactMarefiaFeather(e, 13065, "0 5000 45 53") < 0 {
			return nil, ""
		}
		if site.walk == mmFourthWalk {
			if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
				return m, site.walk
			}
			return nil, ""
		}
		if id, _ := w.fordHint(e, m); id == site.walk {
			return m, id
		}
	}
	return nil, ""
}

// Inspect the actual post-flight inventory before the first ticket is
// committed. Only a copy is checked against the native pickup limit.
func (w *World) fordReturnReady(landing *entity, trip *fordTrip, m *Pet) bool {
	grown := *m
	grown.Level = trip.cap
	petSlot, pet, block := journeyPet(landing)
	if block != "" || pet != m || petDropRestriction(landing, petSlot) != "" || !w.canCareForPet(landing, &grown) {
		return false
	}
	slot := trip.ticket(w, landing)
	if slot < 0 || !w.aiWalkable(trip.start, trip.x, trip.y) || !w.marefiaRouteReady(landing, trip.walk, trip.start, trip.dest) {
		return false
	}
	if f, next := w.marefiaScenery(transPetRebel, trip.cap, trip.dest); f != trip.dest || next != min(trip.cap+5, 79) {
		return false
	}
	at := afterPracticeFlight(landing, slot, trip.start, trip.x, trip.y)
	return (trip.walk != mineSceneryID || w.mineReady(&at)) && w.practiceLandingReady(&at, w.importedAssistRoutes[trip.walk])
}

// The scheduler chooses a battle pet before field care. A hard hit can
// invalidate the practice bid itself. Preserve the trainee for one recovery
// action while training if the resident has appropriate supplies.
func (w *World) mmPracticeCarePending(e *entity) bool {
	if !mmPracticeFloor(e) {
		if (e.floor != 10103 && e.floor != 5540) || e.aiActor == nil || e.aiActor.entity != e {
			return false
		}
		// Apply the same one-action hold to the earlier practice sites
		// only while the resident is actually training there.
		kel := e.floor == 10103 && max(abs(e.x-kelPracticeAnchor.x), abs(e.y-kelPracticeAnchor.y)) <= 10
		if w.aiActors == nil || !w.aiActors.adaptiveTraining || !w.aiActors.expeditions ||
			!w.Rules.ShareExp || w.Rules.EncounterRate <= 0 || residentHasFreight(e) ||
			!kel && !w.supervisedPoruPractice(e) {
			return false
		}
	}
	if e.party != nil || e.aiActor.owner != nil || e.busy() || e.window != nil || e.assistTask != nil || e.char.HP == 0 {
		return false
	}
	r := e.aiActor.resident
	m := r.practicePet
	if r.intent.Goal != "pet" || r.script != nil || r.returning || m == nil || m != w.petAt(e, e.pets.Battle) ||
		!w.residentBattlePetAvailable(e, e.pets.Battle) || !w.residentMarefiaTrainee(e, m) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 {
		return w.residentRecoverySlot(e, true, false) >= 0
	}
	return m.HP*4 < w.petMaxHP(m)*3 && w.residentRecoverySlotFor(e, true, false, w.petMaxHP(m)-m.HP) >= 0
}

// Once the veteran is back, spend a ration for the next leg only if
// restoring the resident would leave a usable ticket and a viable route.
func (w *World) prepareBlueDeparture(e *entity, hp, mp int) bool {
	hurt := e.char.HP > 0 && e.char.HP*4 < hp*3
	if !hurt && e.char.MP*2 >= mp && e.floor != 31705 || e.char.HP == 0 || e.inv == nil || e.pets == nil {
		return false
	}
	_, m, block := journeyPet(e)
	if block != "" || m == nil || m.Level != m.LimitLevel {
		return false
	}
	trip := fordTripFor(m.Level)
	if trip == nil || trip.ticket(w, e) < 0 {
		return false
	}
	mine := w.mineRecoveryNeeded(e, trip)
	if !hurt && e.char.MP*2 >= mp && !mine {
		return false
	}
	if !w.fordRecoveryReady(e, trip, hp, mp) {
		return false
	}
	if mine {
		return w.recoverSceneryTeam(e)
	}
	return w.prepareResidentFieldRecovery(e, hp, hurt, e.char.MP*2 < mp, true)
}

// Check the same recoverable state both before selecting a reserve on
// wake and before using supplies. Only the projected copy is healthy.
func (w *World) fordRecoveryReady(e *entity, trip *fordTrip, hp, mp int) bool {
	if e.char.HP == 0 {
		return false
	}
	hurt := e.char.HP > 0 && e.char.HP*4 < hp*3
	// Do not spend a single-resource ration on an impossible departure.
	if e.char.MP*2 < mp && w.residentRecoverySlot(e, false, false) < 0 {
		return false
	}
	if hurt && w.residentRecoverySlot(e, true, false) < 0 {
		if i, _, _ := w.residentHealingSpirit(e, hp-e.char.HP, e.char.MP, false, false); i < 0 {
			return false
		}
	}
	at := *e
	if w.mineRecoveryNeeded(e, trip) {
		if w.residentRecoverySlot(e, true, false) < 0 {
			return false
		}
		at = w.healthyKinzoTeam(e)
	}
	at.char.HP, at.char.MP = hp, mp
	if _, leg := w.residentMarefiaLeg(&at); leg != trip.leg {
		return false
	}
	return true
}

// On the departure tick the normal strength ranking can immediately put a
// well-grown MM back in battle. Keep a fit veteran for this handoff only.
func (w *World) keepBlueVeteran(e *entity) bool {
	// Ordinary pet ranking can replace the veteran as soon as we leave Ford.
	// Only retain it for the current live walk, never a saved intent.
	run := e.aiActor.resident.sharedAssist
	mine := run != nil && !run.closed && run.id == mineSceneryID && run.entity == e && e.assistTask != nil && run.task == e.assistTask && fordResume(mineSceneryID, e.floor)
	quarry := run != nil && !run.closed && run.id == mmQuarryFull && run.entity == e && e.assistTask != nil && run.task == e.assistTask && fordResume(mmQuarryFull, e.floor)
	if room := e.aiActor.resident.petChoiceRoom; room != nil && (room.pvp || room.npc != nil || room.onEnd != nil || !quarry && (!mine || !w.mineReady(e))) {
		return false
	}
	if !mine && !quarry && !mmPracticeFloor(e) && e.floor != 3400 && e.floor != 3000 && e.floor != 5000 || e.party != nil || e.aiActor.owner != nil ||
		e.aiActor.resident.returning || e.inv == nil || e.pets == nil || (e.aiActor.resident.intent.Goal != "pet" && !(mmPracticeFloor(e) && e.aiActor.resident.intent.Goal == "")) {
		return false
	}
	slot, m, block := journeyPet(e)
	if block != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || m.Level != m.LimitLevel || slot == e.pets.Battle ||
		!w.residentBattlePetAvailable(e, e.pets.Battle) || !e.eventDone(70) || !w.hasItem(e, 19624) {
		return false
	}
	trip := fordTripFor(m.Level)
	if trip == nil || !trip.allowed(e) || e.floor != trip.site().floor && e.floor != trip.start && !(mine && trip.walk == mineSceneryID) && !(quarry && trip.walk == mmQuarryFull) {
		return false
	}
	d := w.importedAssistRoutes[trip.walk]
	if w.aiActors == nil || !w.aiActors.expeditions || d.program == nil || d.program.Unavailable != "" || d.script == nil || d.floor != trip.dest {
		return false
	}
	if e.floor == trip.site().floor && (trip.ticket(w, e) < 0 || w.kelFlightBlocked(e)) {
		return false
	}
	veteran := e.pets.Pets[e.pets.Battle]
	return veteran.HP*2 >= w.petMaxHP(veteran) && w.petLoyalty(e, veteran) >= residentSafeBattleLoyalty
}

const (
	forestID       = "s2-71c1475a4f0b"
	qinuiID        = "s2-4345f718b24f"
	mmMineTicket   = "mm-mine-ticket"
	mmForestTicket = "mm-forest-ticket"
	mmQinuiTicket  = "mm-qinui-ticket"
)

// Each practice interval ends with a separate native walk and pet dialogue.
// The same Ford feather is used for two different purposes at level 55.
type fordTrip struct {
	cap, start, dest, item, x, y int
	walk, leg, village, advice   string
	ticket                       func(*World, *entity) int
}

var fordTrips = []fordTrip{
	{45, 3400, 21201, 13066, 63, 48, blueSceneryID, mmBlueTicket, "奇喀喀", blueAdvice, (*World).blueTicket},
	{50, 3000, 20105, 13063, 94, 97, forestID, mmForestTicket, "加加村", "换回主战宠，从加加村走到森林洞窟 20105（25,36）。", (*World).jajaFeather},
	{55, 5000, 6000, 13065, 45, 53, qinuiID, mmQinuiTicket, "福尔德", "换回主战宠，从福村走到奇努伊 6000（32,76），无需登机。", (*World).campaignFordSlot},
	{60, 5000, 31901, 13065, 45, 53, mmQuarryFull, mmQuarryTicket, "福尔德", "前往吉鲁采石场。" + mmGateAdvice, (*World).campaignFordSlot},
	{65, 5000, 30703, 13065, 45, 53, mmDoorFull, mmDoorTicket, "福尔德", "预留三个空位。" + mmDoorAdvice, (*World).campaignFordSlot},
	{70, 5000, 31201, 13065, 45, 53, mineSceneryID, mmMineTicket, "福尔德", "换回主战宠，从福村前往没落矿坑一层（23,40）。四层遇到走失的格鲁西斯时需挑战。", (*World).campaignFordSlot},
	{75, 5000, 40, 13065, 45, 53, mmPool, mmPoolTicket, "福尔德", "换回主战宠，从福村到奇努伊水池 40（9,4），放宠对话，收回后核对上限 79。", (*World).campaignFordSlot},
}

func fordTripFor(cap int) *fordTrip {
	for i := range fordTrips {
		if fordTrips[i].cap == cap {
			return &fordTrips[i]
		}
	}
	return nil
}
func (t *fordTrip) allowed(e *entity) bool {
	switch t.cap {
	case 45, 60, 65:
		return e.char.Level >= 65 && e.eventDone(4)
	default:
		return true
	}
}
func (t *fordTrip) training() string {
	if t.cap == 79 {
		return mmFinalAdvice
	}
	if t.cap == 75 {
		return mmRedGate + "备好人宠体力及气力回复品，从达那走到 30003（6,42），练到 75 级。若要满石，最迟 73 级补满四项。"
	}
	if t.cap == 70 {
		return "从达那走到五兄弟洞窟五层 31705（13,63），练到 70 级。"
	}
	if t.cap == 65 {
		return "从达那出发，到五兄弟洞窟一层 31701（29,45）练至 65 级，野怪约 50–54 级。"
	}
	return fmt.Sprintf("从福尔德村出发，到 30104（20,40）附近练至 %d 级。野怪约 44–46 级，先检查战力和人宠补给。", t.cap)
}
func fordResume(id string, floor int) bool {
	switch id {
	case mmPool:
		return floor == 31301
	case mineSceneryID:
		return floor == 300 || floor >= 31202 && floor <= 31205
	case mmQuarryFull, mmDoorFull:
		return floor == 300 || floor >= 30301 && floor <= 30307 || id == mmDoorFull && (floor == 30701 || floor == 30702)
	case blueSceneryID:
		return floor == 200
	case forestID:
		return floor == 200 || floor >= 20101 && floor <= 20104
	case qinuiID:
		return floor == 31301 || floor == 40
	}
	return false
}
func fordTicketLeg(leg string) *fordTrip {
	for i := range fordTrips {
		if fordTrips[i].leg == leg {
			return &fordTrips[i]
		}
	}
	return nil
}
func fordScenery(id string) bool {
	return id == blueSceneryID || id == forestID || id == qinuiID || id == mmQuarryFull || id == mmDoorFull || id == mineSceneryID || id == mmPool
}
func (t *fordTrip) firstLevel() int {
	if t.cap == 79 {
		return 75
	}
	return t.cap - 5
}
func (t *fordTrip) previous() int {
	if t.cap == 79 {
		return 40
	}
	if t.cap == 45 {
		return 3300
	}
	return fordTripFor(t.cap - 5).dest
}

// A previous trip can end at home with MM still selected for battle.
// Choose an available reserve without changing the battle slot during scoring.
func (w *World) fordVeteran(e *entity, m *Pet) *Pet {
	var best *Pet
	score := 0
	for i, p := range e.pets.Pets {
		if p == nil || p == m || !w.residentBattlePetAvailable(e, i) || p.HP*2 < w.petMaxHP(p) {
			continue
		}
		if value := w.residentBattlePetValue(e, p); value > score {
			best, score = p, value
		}
	}
	return best
}

func (t *fordTrip) publicAdvice() string {
	if t.cap == 79 {
		return mmFinalAdvice
	}
	travel := fmt.Sprintf("去福村用 13065，练满去%s用 %d。", t.village, t.item)
	if t.cap == 45 {
		travel = forestStockAdvice + blueStockAdvice + "福村商店（25,12）可补下一程羽毛，医院（14,7）可补体力和气力药。"
	} else if t.cap == 50 {
		travel = "先查加加单人羽毛 13063，已寄放的先取出。" + travel + qinuiStockAdvice
	} else if t.cap >= 65 {
		travel = "去达那用 13067，练满回福村用 13065。"
	} else if t.item == 13065 {
		travel = "两程都用福村单人羽毛 13065，全程飞行需备两枚。"
		if t.cap == 60 {
			travel += mmQuarryReturnAdvice
			travel += quarrySafetyAdvice
		}
	}
	return fmt.Sprintf("一代 MM 解限到 %d 后，先确认 MM 可放出。未转生且没有特殊收宠装备时，人物至少 %d 级才能收回练满的 MM。", t.cap, t.cap-20) + t.training() + t.advice + travel + "仅限单人，带货或携带 2609、2704 时勿飞。"
}

func fordDepartureFloor(floor int) bool {
	return floor == 3400 || floor == 40 || floor == 3300 || floor == 21201 || floor == 20105 || floor == 6000 || floor == 31901 || floor == 30703 || floor == 31201 || floor == fishingElderHouse || floor == fishingVillage
}

// A wake between the last fight and the return flight has no practice
// pointer. Reconstruct a viable reserve from the saved team, without
// restoring spending authority or relying on the old battle slot number.
func (w *World) restoreFordVeteran(e *entity) bool {
	home := w.quarryAtHome(e)
	if !mmPracticeFloor(e) && !home || e.aiActor.owner != nil || e.pets == nil || e.inv == nil {
		return false
	}
	r := e.aiActor.resident
	if r.practicePet != nil || r.petChoiceRoom != nil || r.intent.Goal != "" && r.intent.Goal != "pet" && !(home && (r.intent.Goal == "train" || r.intent.Goal == "explore")) {
		return false
	}
	slot, m, block := journeyPet(e)
	if block != "" || m == nil || slot != e.pets.Battle && !home || m.Level != m.LimitLevel || fordTripFor(m.Level) == nil || home && w.quarryCustomer(e) != m {
		return false
	}
	veteran := w.fordVeteran(e, m)
	if veteran == nil {
		return false
	}
	for i, p := range e.pets.Pets {
		if p != veteran {
			continue
		}
		at := residentWithBattlePet(e, i)
		hp, mp := w.maxHPMP(at)
		if !w.fordRecoveryReady(at, fordTripFor(m.Level), hp, mp) {
			return false
		}
		if e.pets.Battle == i {
			return true
		}
		e.pets.Battle = i
		w.petsChanged(e)
		return true
	}
	return false
}

// Later stages need opponents above the Ford practice range.
type mmTrainingSite struct {
	floor, area         int
	anchor              aiWaypoint
	village, x, y, item int
	walk                string
	ticket              func(*World, *entity) int
}

func (t *fordTrip) site() mmTrainingSite {
	if t.cap == 79 {
		return mmTrainingSite{30007, 486, mmFinalAnchor, 5106, 20, 36, 13067, mmFinalWalk, (*World).campaignDanaSlot}
	}
	if t.cap == 75 {
		return mmTrainingSite{30003, 482, mmRedAnchor, 5106, 20, 36, 13067, mmRedWalk, (*World).campaignDanaSlot}
	}
	if t.cap == 70 {
		return mmTrainingSite{31705, 342, mmDeepAnchor, 5106, 20, 36, 13067, mmDeepWalk, (*World).campaignDanaSlot}
	}
	if t.cap == 65 {
		return mmTrainingSite{31701, 338, mmDanaAnchor, 5106, 20, 36, 13067, mmDanaWalk, (*World).campaignDanaSlot}
	}
	return mmTrainingSite{30104, 392, fordAnchor, 5000, 45, 53, 13065, mmFordWalk, (*World).mirandaDepartureSlot}
}
func mmTrainingFloor(f int) bool {
	return f == 30104 || f == 31701 || f == 31705 || f == 30003 || f == 30007
}

// A hit on the sea crossing can leave MM just below the nursery threshold.
// Spend a carried ration only if the healed team could resume practice.
func (w *World) prepareQuarryPractice(e *entity, m *Pet) bool {
	if m == nil || m.LimitLevel != 60 || m != w.petAt(e, e.pets.Battle) || m.HP <= 0 || m.HP*4 >= w.petMaxHP(m)*3 || e.char.HP == 0 || e.inv == nil || e.party != nil || e.busy() || e.window != nil || e.assistTask != nil {
		return false
	}
	at := w.healthyKinzoTeam(e)
	at.char.HP = e.char.HP
	if _, leg := w.residentMarefiaLeg(&at); leg != mmFordWalk {
		return false
	}
	slot := w.residentRecoverySlotFor(e, true, false, w.petMaxHP(m)-m.HP)
	if slot < 0 {
		return false
	}
	before := m.HP
	w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), m)
	return m.HP > before
}

// Dana's long practice legs need at least half MP to leave. If a field
// heal and one emergency cast would dip below that with at most one dose left,
// prefer an available HP ration. Never prevent an emergency cast.
func (w *World) useDanaRation(e *entity, target, missing, cost int) bool {
	if !isResident(e) || target == 0 && e.toxicated || e.aiActor.owner != nil || e.aiActor.entity != e || e.inv == nil || e.party != nil || e.assistTask != nil || e.busy() || e.window != nil || residentHasFreight(e) {
		return false
	}
	m := e.aiActor.resident.practicePet
	if m == nil || m.LimitLevel < 65 || m != w.petAt(e, e.pets.Battle) || !fordTraining(e, m) || target != 0 && target != e.pets.Battle+1 {
		return false
	}
	_, mp := w.maxHPMP(e)
	if cost <= 0 || (e.char.MP-2*cost)*2 >= mp {
		return false
	}
	energy := w.residentRecoverySlot(e, false, false)
	if energy >= 0 && w.countItem(e, e.inv[energy].ID) > 1 {
		return false
	}
	slot := w.residentRecoverySlotFor(e, true, false, missing)
	if slot < 0 || slot == energy || residentReservesQuestItem(e, e.inv[slot].ID) || strings.ContainsAny(w.itemDef(e.inv[slot]).Argument, "气全") {
		return false
	}
	var pet *Pet
	if target != 0 {
		pet = m
	}
	before := e.inv[slot].count()
	w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), pet)
	return e.inv[slot] == nil || e.inv[slot].count() < before
}
