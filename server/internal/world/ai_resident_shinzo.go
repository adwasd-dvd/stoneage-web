package world

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	shinzoPrepared = "travel:shinzo-return-prepared"
	shinzoQuest    = "king-find-shinzo"
	shinzoFlight   = "assa-58506317abd9"
)

type shinzoContact struct {
	x, y                 int
	name, fn, file, hash string
}

var shinzoContacts = map[int]shinzoContact{
	2000:  {50, 48, "愿藏的祖父", "ExChangeMan", "file:king/event69_3", "0aeff1ace8d5b4dd6acadc61ac4c961979894ef5ec33cd468cc86edd38059134"},
	30600: {15, 10, "库伊老爷爷", "ExChangeMan", "file:king/event69_1", "55ac1d8b1daf75e0b784c6c269528643915fc4f60fdae9ff772e1b59f5c7fe4b"},
	30606: {29, 9, "卡卡金宝", "WarpMan", "file:king/event69_2", "85cf4270f86f54f7de4649ed44c568cf90f74688fb169fc52aa9f1502756f21f"},
	30602: {47, 23, "新藏", "ExChangeMan", "file:king/event69_4", "3d9cf2027fa07d436b030835930afe341d17eec726cd52ed0b7e8431694b1479"},
	30605: {7, 9, "里昂蛙王", "NPCEnemy", "file:add80/king/event69_5.arg", "8b827f81ed1b4ee54d85938f24921838205f8637dbb2797a3e9e8d9bd40b0017"},
	30607: {7, 9, "里昂蛙王", "ExChangeMan", "file:add80/king/event69_6", "0077146df89354be60c292f08f90f66d75ab5810ad4de75b8eedd70104702d85"},
}

var shinzoGrandmaContact = shinzoContact{49, 47, "愿藏的祖母", "ExChangeMan", "file:king/event69_7", "0f764c3dbb66d228718f1172a96b018f4099f25a3b728bf47cd4e5c1f6c55dd3"}

func (w *World) shinzoNPC(floor int) *entity {
	c, ok := shinzoContacts[floor]
	if !ok {
		return nil
	}
	return w.shinzoContactAt(floor, c)
}

func (w *World) shinzoContactAt(floor int, c shinzoContact) *entity {
	var found *entity
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.hidden() || n.x != c.x || n.y != c.y {
			continue
		}
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg)))
		// The fishing-area copy uses 项炼 instead of 项链 and has a trailing newline.
		oldText := c == shinzoGrandmaContact && (hash == "a8f0fead6071585bbc868c34c6cde5892532c73d323f5eed003d354abbb95009" ||
			hash == "6823c31d5f4a77792f6de42853faa4dfcfaaf221bb929a9f59092e8acc6d94d1")
		if found != nil || n.name != c.name || n.npc.Function != c.fn || !slices.Contains(n.npc.Args, c.file) || hash != c.hash && !oldText {
			return nil
		}
		found = n
	}
	return found
}

// Derive the next leg from the native event and inventory, including after rejoin.
func (w *World) shinzoLeg(e *entity) string {
	switch e.floor {
	case 2000, 5000, 300, 30600, 30601, 30602, 30603, 30604, 30605, 30606, 30607:
	default:
		return ""
	}
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.party != nil || e.bus != nil || e.busy() || e.window != nil ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || w.now().Before(r.nextPetQuest) ||
		!e.eventDone(4) || e.eventDone(70) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: shinzoQuest}) {
		return ""
	}
	if e.eventNow(70) {
		if !e.eventDone(69) {
			// event69_1/2 allow a replacement amulet after handing in
			// the jade, before the second conversation completes event 69.
			if !e.eventNow(69) || w.hasItem(e, 19622) || w.hasItem(e, 19623) {
				return ""
			}
			if e.floor == 30602 && !w.hasItem(e, 19621) {
				return shinzoJade
			}
			return w.shinzoApproach(e, w.hasItem(e, 19621))
		}
		// The backyard and the road to Ford are disconnected parts of 300.
		// Never send a resident back through the house from the village road.
		if w.hasItem(e, 19621) || w.hasItem(e, 19622) || w.hasItem(e, 19623) {
			return ""
		}
		if e.floor == 5000 || e.floor == fishingVillage {
			if !w.shinzoGrandmaReady(e) {
				return ""
			}
			if e.floor == 5000 {
				if _, held := w.playerHeldFeather(e, fishingVillage); held == nil || residentHasFreight(e) || w.automaticWarpBlocked(e) || noWarpFloors[e.floor] {
					return ""
				}
			}
			return shinzoGrandma
		}
		if e.floor == 30602 || e.floor == 30601 || e.floor == 30606 || e.floor == 30600 ||
			e.floor == 300 && e.x >= 260 && e.x <= 295 && e.y >= 282 && e.y <= 420 {
			return shinzoExit
		}
		return ""
	}
	if e.eventDone(69) {
		return ""
	}
	active := e.eventNow(69)
	if !active && (e.floor != 2000 || w.fixedResidentReadyForRebirth(e)) {
		return ""
	}
	amulet, bead, jade := w.hasItem(e, 19621), w.hasItem(e, 19622), w.hasItem(e, 19623)
	if bead && jade {
		return ""
	}
	switch e.floor {
	case 2000:
		retry := w.shinzoReentry(e)
		if (bead || jade) && (retry == "" || amulet || w.shinzoNeedsClinic(e) || w.freeBagSlots(e) < 6) ||
			w.belowEncounterHP(e, 65) {
			return ""
		}
		d := w.importedAssistRoutes[shinzoFlight]
		if d.script == nil || len(d.script.Steps) == 0 || d.floor != 5000 || playerTrainingFeather(e, d) != 5000 {
			return ""
		}
		_, prepared := r.milestones[shinzoPrepared]
		if active && prepared {
			if _, back := w.playerHeldFeather(e, fishingVillage); back == nil {
				return ""
			}
		}
		if e.pets.freeCount() == 0 || hasShinzoMarefia(e) || w.hasItem(e, 19624) || w.shinzoContactAt(2000, shinzoGrandmaContact) == nil || residentHasFreight(e) || w.automaticWarpBlocked(e) {
			return ""
		}
		slots, budget := w.freeBagSlots(e), w.residentDiscretionaryGold(e)
		for _, target := range []int{fishingVillage, 5000} {
			if _, held := w.playerHeldFeather(e, target); held != nil {
				continue
			}
			if active && retry != "" && target == 5000 {
				if _, paid := r.milestones[retry+":ticket"]; paid || slots <= 6 {
					return ""
				}
			} else if active {
				// Older saves may contain only the paid outbound ticket.
				// Resume that flight without authorizing either purchase.
				if target == fishingVillage && !prepared {
					continue
				}
				return ""
			}
			offer := w.playerFeatherOffer(e, target)
			if offer.shop == nil || slots < 1 || offer.good.price > budget {
				return ""
			}
			slots--
			budget -= offer.good.price
		}
		// Do not spend a ticket on a missing route or an unsafe solo fight.
		for _, key := range []string{shinzoStart, shinzoFord, shinzoGate, shinzoFirst, shinzoBoss, shinzoJade, shinzoExit, shinzoGrandma} {
			if !w.residentSharedAssistProgram(w.importedAssistRoutes[key].program) {
				return ""
			}
		}
		for floor := range shinzoContacts {
			if retry == shinzoJadeCare && floor == 30605 {
				continue
			}
			if w.shinzoNPC(floor) == nil {
				return ""
			}
		}
		if retry == shinzoJadeCare {
			return shinzoFlight
		}
		boss := w.shinzoNPC(30605)
		if boss == nil || !w.npcEnemyValid(boss) || !w.shinzoFormationReady(e, boss) {
			return ""
		}
		if active {
			return shinzoFlight
		}
		return shinzoStart
	case 5000, 300, 30600, 30606, 30601:
		if !bead && !jade || w.shinzoReentry(e) != "" {
			return w.shinzoApproach(e, amulet)
		}
	case 30602, 30603, 30604:
		if jade {
			return shinzoJade
		}
		if bead {
			return shinzoBoss
		}
		if e.floor == 30602 && w.freeBagSlots(e) > 0 {
			return shinzoFirst
		}
	case 30605:
		if bead {
			return shinzoBoss
		}
	case 30607:
		if bead || jade {
			return shinzoJade
		}
	}
	return ""
}

// Quote only missing tickets and a necessary deposit. Retry the normal
// preflight on a copy so money alone cannot bypass the solo risk check.
func (w *World) shinzoSavingsTarget(e *entity) int {
	if e.floor != fishingVillage || !e.eventDone(4) || e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) || e.pets == nil || e.inv == nil || !w.canBidToEarn(e) || e.aiActor.resident.shinzoStorage != nil {
		return 0
	}
	cost := 0
	if e.pets.freeCount() == 0 {
		cost = petPoolCost(e)
	}
	for _, dst := range []int{fishingVillage, 5000} {
		if _, held := w.playerHeldFeather(e, dst); held != nil {
			continue
		}
		offer := w.playerFeatherOffer(e, dst)
		if offer.shop == nil {
			return 0
		}
		cost += offer.good.price
	}
	target := cost + w.residentProtectedGold(e)
	if cost == 0 || target <= e.char.Gold || target > maxGold(e.char.Trans) {
		return 0
	}
	probe := *e
	probe.char.Gold = target
	if w.shinzoBidLeg(&probe) != shinzoStart {
		return 0
	}
	return target
}

func (w *World) stepShinzo(e *entity) bool {
	r := e.aiActor.resident
	if !w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).Quest != shinzoQuest {
		return false
	}
	if target := residentSelectedBid(r.intent).shinzoSavings; target > 0 {
		// Savings never authorize a purchase, even if money arrived in the meantime.
		r.intent.Until, r.nextIntent = w.now(), w.now()
		if w.shinzoSavingsTarget(e) != target {
			return false
		}
		w.commitResidentGoldGap(e, residentLedgerQuestTitle(shinzoQuest), &scriptShortfall{Kind: shortfallGold, Need: target})
		// Give the first earning trip a chance before optional equipment shopping.
		if until := w.now().Add(2 * time.Minute); r.nextGearSupply.Before(until) {
			r.nextGearSupply = until
		}
		return true
	}
	id := w.shinzoLeg(e)
	if id == "" {
		if bid := residentSelectedBid(r.intent); bid.shinzoStorage != nil && r.shinzoStorage == nil && e.floor == fishingVillage {
			trip := *bid.shinzoStorage
			r.shinzoStorage = &trip
			return w.stepShinzoStorage(e)
		}
		return false
	}
	if w.advanceShinzo(e, id) {
		return true
	}
	r.nextPetQuest = w.now().Add(3 * time.Minute)
	return false
}

func (w *World) advanceShinzo(e *entity, id string) bool {
	d := w.importedAssistRoutes[id]
	if id == shinzoGrandma && e.floor == 5000 {
		slot, item := w.playerHeldFeather(e, fishingVillage)
		if item == nil || w.shinzoLeg(e) != id {
			return false
		}
		w.useWarp(e, slot, w.itemDef(item))
		if e.floor != fishingVillage {
			return false
		}
		w.saveAIActor(e)
		return true
	}
	// Prepare both tickets before the NPC records event 69. After a
	// restart an accepted quest can no longer distinguish loss from nonpayment.
	if id == shinzoStart {
		if w.shinzoLeg(e) != id {
			return false
		}
		for _, target := range []int{fishingVillage, 5000} {
			if _, held := w.playerHeldFeather(e, target); held != nil {
				continue
			}
			offer := w.playerFeatherOffer(e, target)
			goal := residentCounter(offer.shop)
			if !goal.reached(e.x, e.y) {
				x, y := e.x, e.y
				w.walkAIResident(e, goal)
				return x != e.x || y != e.y
			}
			if !w.buyActivityShopItem(e, offer) {
				return false
			}
			w.saveAIActor(e)
			return true
		}
	}
	if id == shinzoFlight {
		if w.shinzoLeg(e) != id {
			return false
		}
		if _, held := w.playerHeldFeather(e, 5000); held == nil {
			key := w.shinzoReentry(e)
			offer := w.playerFeatherOffer(e, 5000)
			if key == "" || offer.shop == nil || offer.good.price > w.residentDiscretionaryGold(e) {
				return false
			}
			if goal := residentCounter(offer.shop); !goal.reached(e.x, e.y) {
				w.walkAIResident(e, goal)
				return true
			}
			if !w.buyActivityShopItem(e, offer) {
				return false
			}
			w.awardResidentMilestone(e, key+":ticket", 0)
			w.saveAIActor(e)
			return true
		}
		r := e.aiActor.resident
		if !w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: id, ConfirmTicket: true}, d.name, nil) {
			return false
		}
		r.sharedAssist.task.training.budget = 0
		return true
	}
	if !w.residentSharedAssistProgram(d.program) {
		return false
	}
	if e.floor == d.floor || e.floor == 30607 && w.hasItem(e, 19622) {
		n := w.shinzoNPC(e.floor)
		if id == shinzoGrandma {
			n = w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
		}
		if n == nil {
			return false
		}
		if chebyshev(e, n) > 1 {
			x, y := e.x, e.y
			w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
			return e.x != x || e.y != y
		}
		if e.floor == 30605 && w.assembleShinzo(e, n) {
			return true
		}
		return w.talkShinzo(e, n)
	}
	// Rejoin an interrupted walk at the next exit on the current floor.
	if e.floor != d.program.Floor {
		for _, s := range d.script.Steps {
			if s.Floor == e.floor && s.Action == activities.RouteWarp {
				if id == shinzoExit && e.floor == 300 && (s.To == 30600) != shinzoRearYard(e) {
					continue
				}
				x, y, f := e.x, e.y, e.floor
				w.walkAIResident(e, nativeRouteWaypoint(s))
				return e.x != x || e.y != y || e.floor != f
			}
		}
		return false
	}
	if r := e.aiActor.resident; r.lastScript == id && w.now().Before(r.lastScriptUntil) {
		return false
	}
	return w.startResidentSharedAssist(e, id, d.name)
}

func (w *World) talkShinzo(e, n *entity) bool {
	floor := e.floor
	finishing := e.eventNow(70)
	step := activities.Step{DialogueType: "exchange", Target: activities.Route{Action: "exchange"}}
	switch floor {
	case 2000:
		if finishing {
			if !w.shinzoGrandmaReady(e) || n != w.shinzoContactAt(fishingVillage, shinzoGrandmaContact) {
				return false
			}
		} else {
			step.DialogueType, step.DialogueEvent = "request", 69
		}
	case 30602:
		if w.hasItem(e, 19623) {
			step.DialogueType, step.DialogueEvent = "request", 70
		}
	case 30605:
		if w.belowEncounterHP(e, 65) || !w.npcEnemyValid(n) || w.npcEnemyBusy(n) {
			return false
		}
		if why := w.guardAttackRisk(e, n, n.name); why != "" && !w.shinzoFormationReady(e, n) {
			w.recordAIProfile(e.aiActor, "暂缓挑战", why)
			return false
		}
		step.Target.Action = "battle"
	}
	w.runShinzoDialogue(e, n, step)
	if floor == 30605 {
		return e.fight != nil
	}
	if floor == 2000 && finishing {
		if !e.eventDone(70) || !w.hasItem(e, 19624) || !hasShinzoMarefia(e) {
			return false
		}
		w.saveAIActor(e)
		return true
	}
	if floor == 2000 && e.eventNow(69) {
		// Zero points. Remember the prepared trip across restarts so a lost
		// return ticket cannot make this look like an old one-way save.
		w.awardResidentMilestone(e, shinzoPrepared, 0)
		w.saveAIActor(e)
		return true
	}
	if floor == 30600 && w.hasItem(e, 19621) ||
		floor == 30606 && e.floor == 30601 && !w.hasItem(e, 19621) ||
		floor == 30602 && (finishing && e.eventDone(69) || !finishing && (w.hasItem(e, 19622) || e.eventNow(70))) ||
		floor == 30607 && w.hasItem(e, 19623) && !w.hasItem(e, 19622) {
		w.saveAIActor(e)
		return true
	}
	return false
}

// The caller verifies the native contact and current quest phase first.
func (w *World) runShinzoDialogue(e, n *entity, step activities.Step) {
	floor := e.floor
	result := e.captureResidentNPC()
	defer func() { w.dismissWindow(e); e.residentNPC = nil }()
	w.face(e, n)
	w.talkNPC(e, n)
	for range 10 {
		win := e.window
		if win == nil || win.npc != n.id || result.refused != "" {
			break
		}
		button := 0
		if floor == 30606 {
			if win.seq == seqWarpMan && win.cost == -1 && win.buttons == BtnYesNo {
				button = BtnYes
			}
		} else {
			button = activityReply(step, 69, win)
		}
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
}

func hasShinzoMarefia(e *entity) bool {
	return slices.ContainsFunc(e.pets.Pets[:], func(p *Pet) bool { return p != nil && p.TempNo == 718 })
}

func (w *World) shinzoGrandmaReady(e *entity) bool {
	space := w.freeBagSlots(e) > 0
	if !space && e.floor == 5000 {
		_, ticket := w.playerHeldFeather(e, fishingVillage)
		space = ticket != nil && ticket.count() == 1
	}
	return e.eventDone(4) && e.eventDone(69) && e.eventNow(70) && !e.eventDone(70) &&
		e.pets.freeCount() > 0 && space && !hasShinzoMarefia(e) && !w.hasItem(e, 19624) &&
		w.residentSharedAssistProgram(w.importedAssistRoutes[shinzoGrandma].program) && w.shinzoContactAt(fishingVillage, shinzoGrandmaContact) != nil
}

// Only the uncommitted helper's standalone walk may wait for outside aid.
// Quest holders and planned chains retain their own handback rules.
func (w *World) shinzoHelperReturning(e *entity, run *residentSharedAssist) bool {
	if (run.id != shinzoReturn && run.id != shinzoJade) || e == nil || run.entity != e || run.task == nil || e.assistTask != run.task || run.task.training == nil || len(run.task.training.chain) != 0 ||
		e.party != nil || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" ||
		e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) ||
		w.hasItem(e, 19622) || w.hasItem(e, 19623) {
		return false
	}
	switch e.floor {
	case 30602, 30603, 30604:
		return true
	case 30605:
		return run.id == shinzoReturn
	case 30607:
		return run.id == shinzoJade
	}
	return false
}

// Shared route toward Shinzo. After handing in the jade there is no
// new bead to receive, so the conversation needs no extra bag slot.
func (w *World) shinzoApproach(e *entity, amulet bool) string {
	switch e.floor {
	case 5000:
		if amulet || w.freeBagSlots(e) > 0 {
			return shinzoFord
		}
	case 300:
		// Only resume in the corridor between Ford and the cave.
		if e.x >= 250 && e.x <= 300 && e.y >= 275 && e.y <= 420 {
			// Map 300 has two disconnected sides of Kui's house.
			// Reuse one exit step, then choose again in the house.
			if shinzoRearYard(e) {
				if amulet {
					return shinzoGate
				}
				return shinzoExit
			}
			return shinzoFord
		}
	case 30600:
		if amulet {
			return shinzoGate
		}
		if w.freeBagSlots(e) > 0 {
			return shinzoFord
		}
	case 30606:
		if amulet {
			return shinzoGate
		}
		return shinzoExit
	case 30601:
		if !amulet && (e.eventNow(70) || w.freeBagSlots(e) > 0) {
			return shinzoFirst
		}
	}
	return ""
}

// Map 300's cave landing and back door share a small enclosed yard.
// The village road also extends north of the front door at (266,294).
func shinzoRearYard(e *entity) bool {
	return e.floor == 300 && e.x >= 264 && e.x <= 266 && e.y >= 284 && e.y <= 287
}

// As with a cash shortfall, prefer one market visit over a training trip
// when existing surplus can cover the whole gap. Never boost a pet sale.
func (w *World) shinzoSaleCoversFare(e *entity) bool {
	g := e.aiActor.resident.earnGoal
	if e.floor != fishingVillage || g == nil || g.For != residentLedgerQuestTitle(shinzoQuest) || w.canBidToEarn(e) {
		return false
	}
	offer, _ := w.residentBestTownSale(e)
	return offer.shop != nil && offer.shop.floor == e.aiActor.resident.circuit.marketFloor && max(offer.total, offer.batchTotal) >= g.Target-e.char.Gold
}
