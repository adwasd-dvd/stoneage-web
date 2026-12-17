package world

// North 34, lines 4515–4661. A Marina record already lands within
// walking distance of Yayoi. Only Eden needs the first flight.
const flowerDeparture = "north-flower-departure"

var flowerTickets = northTransfer{
	start: 1400, fly: 0, x: 65, y: 58,
	take:   [2]northTicket{{13062, 2000, "0 2000 65 58"}, {13061, 1000, "0 1000 92 99"}},
	script: &residentShellFlowerScript,
	reason: "飞到渔村，准备向弥生领取贝壳",
}

func (w *World) northFlowerReady(e *entity) bool {
	return e.eventDone(3) && e.eventDone(5) && e.eventDone(9) && e.eventDone(13) && e.eventDone(38) && w.hasItem(e, 2448) && w.hasItem(e, 2474) && w.hasItem(e, 2697) && !e.eventDone(2) && !e.eventNow(2) && !w.hasItem(e, 2414) && !w.hasItem(e, 2415)
}

// Quote both the withdrawal and the space to receive the shell. Never
// assume a ticket sold in Samugir can also be bought in Marina.
func (w *World) flowerTransfer(e *entity) (southDeparturePlan, string) {
	var none southDeparturePlan
	if e.party != nil || e.bus != nil || residentHasFreight(e) || w.automaticWarpBlocked(e) {
		return none, "请先核对队伍和飞行限制。"
	}
	if reason := w.shellFlowerEligibility(e); reason != "" {
		return none, reason
	}
	origin := *e
	if e.floor == 1400 {
		h, block := w.checkReturnHome(e)
		if block != returnHomeAllowed {
			return none, block.message()
		}
		origin.floor, origin.x, origin.y = h.Floor, h.X, h.Y
	}
	var door aiWaypoint
	switch origin.floor {
	case 7407, 7119, 7203, 7305:
		probe, trip, ok := w.northExchange(e, flowerTickets)
		if !ok {
			return none, "四城出发需渔村和萨村单人羽毛各一张，请核对寄放余票和空格。"
		}
		if w.freeBagSlots(&probe) < 1 {
			return none, "到渔村后需留一格领贝壳。"
		}
		hint := "四城出发，两张单人羽毛已备好，先飞渔村。"
		switch {
		case !w.hasItem(e, 13062) && !w.hasItem(e, 13061):
			hint = "四城取渔村和萨村单人羽毛，先飞渔村。"
		case !w.hasItem(e, 13062):
			hint = "四城取渔村单人羽毛，萨村票已在背包，先飞渔村。"
		case !w.hasItem(e, 13061):
			hint = "四城取萨村单人羽毛，渔村票已在背包，先飞渔村。"
		}
		return w.flowerOffer(&probe, trip), hint
	case 2006:
		door = w.northRecordExit(&origin)
		if door.exitFloor == 0 {
			return none, "请核对渔村记录点出口。"
		}
	case 2000, 2009:
	default:
		return none, "请核对渔村或四城记录点。"
	}
	bag := *e.inv
	need, _, missing, ok := w.previewNorthTickets(e, &bag, false, flowerTickets.take[1:])
	if !ok || poolString(parsePool(e.char.Pool)) != e.char.Pool {
		return none, "请先备萨村单人羽毛并核对背包空格。"
	}
	probe := *e
	probe.inv = &bag
	if w.freeBagSlots(&probe) < 1 {
		return none, "取票后需留一格领贝壳。"
	}
	trip := southDeparturePlan{value: 1}
	if need != 0 {
		trip = w.southPoolApproach(&origin, need, missing, 30, 1)
		if trip.value <= 0 {
			return none, "请先核对寄放店路线。"
		}
	} else if origin.floor == 2009 {
		door = aiWaypoint{x: 10, y: 26, exitFloor: 2000}
		wp, ok := w.game.WarpAt(2009, 10, 26)
		if !ok || wp.ToFloor != 2000 || wp.Free != "" || w.warpClosedReason(wp) != "" || (!door.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, door, 50)) == 0) {
			return none, "请核对寄放店出口。"
		}
	} else if e.floor == 2000 {
		return none, "已在渔村，带萨村单人羽毛找弥生。"
	}
	if door.exitFloor != 0 {
		trip.door = door
	}
	probe.floor, probe.x, probe.y = 2000, 55, 92
	return w.flowerOffer(&probe, trip), "从渔村记录点步行，只需备萨村单人羽毛。"
}

func (w *World) planFlowerDeparture(e *entity) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 1400, 2006, 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	if !w.northFlowerReady(e) || !w.residentIslandQuestReady(e) || w.aiActors.activityScripts[shellFlowerPlan] == nil || !e.aiActor.resident.livelihoodDue().IsZero() {
		return none
	}
	if _, next := sotProgress(e); next != 0 {
		return none
	}
	for _, q := range []string{flowerDeparture, shellFlowerPlan} {
		if w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: q}) {
			return none
		}
	}
	p := w.aiActors.activityScripts[shellFlowerPlan]
	if o := e.aiActor.resident.scriptExperience[p.ID]; !o.Useful && w.now().Before(o.Until) {
		return none
	}
	trip, _ := w.flowerTransfer(e)
	return trip
}

// Score the actual commission with the predicted inventory after travel.
// Dispatch calls this again before each withdrawal, walk or flight.
func (w *World) flowerOffer(probe *entity, trip southDeparturePlan) southDeparturePlan {
	if !isResident(probe) {
		return trip
	}
	plan, ok := playerAssistPlan(playerQuestPrefix + shellFlowerPlan)
	if !ok {
		return southDeparturePlan{}
	}
	step, ok := w.residentActivityStep(probe, plan)
	if !ok || step.Blocked != "" || step.Phase != "accept" {
		return southDeparturePlan{}
	}
	if remedies, gap := w.residentActivityStartCheck(probe, plan, step); gap != nil || len(remedies) != 0 {
		return southDeparturePlan{}
	}
	trip.value *= w.residentQuestOpportunity(probe, plan, step, w.residentDecisionState(probe)).value
	return trip
}

func (w *World) northFlowerHint(e *entity) string {
	if !w.northFlowerReady(e) {
		return ""
	}
	switch e.floor {
	case 1400, 2006, 2009, 7407, 7119, 7203, 7305:
	case 2000:
		if w.hasItem(e, 13061) {
			return ""
		}
	default:
		return ""
	}
	_, hint := w.flowerTransfer(e)
	return hint
}
