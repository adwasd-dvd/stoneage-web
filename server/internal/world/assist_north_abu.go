package world

import "fmt"

func (w *World) northAbuStage(e *entity) bool {
	return e.eventDone(5) && e.eventDone(9) && e.eventDone(13) && e.eventDone(38) && w.hasItem(e, 2448) && w.hasItem(e, 2474)
}

func (w *World) abuReturnHint(e *entity) string {
	if !w.northAbuStage(e) {
		return ""
	}
	h := w.elderPos(e)
	if h.Floor == 2006 {
		return "保留仙尼亚的花，回渔村记录点后步行至（65,58），无需渔村票。"
	}
	if w.hasItem(e, 13062) {
		return "保留花，持有渔村单人羽毛 13062，可回渔村（65,58）。"
	}
	if e.floor == 2000 && w.sotReplacement(e, sotShop(12, 2000)).shop != nil {
		return fmt.Sprintf("换花后若去阿布，可在飞往萨村前先核对寄放余票，缺票再到渔村（67,62）自选购买渔村单人羽毛 13062，单价 %d 石币。", sotReturnPrice)
	}
	return "保留花，先核对寄放的渔村单人羽毛 13062，回渔村（65,58）。"
}

func (w *World) abuHint(e *entity, id string) string {
	switch id {
	case abuFromMarina:
		if e.floor == 1000 && e.eventDone(2) && w.hasItem(e, 2415) {
			return w.abuReturnHint(e)
		}
	case abuToShop:
		if w.hasItem(e, abuWater) {
			return "已有阿布的水，无需重复购买。"
		}
		if w.abuCounter(e) == nil {
			return "未确认卖水人和售价，请核对柜台。"
		}
		if w.freeBagSlots(e) < 1 {
			return "背包已满，买水需一格。"
		}
		if e.char.Gold < abuPrice {
			return "石币不足，买水需 100 石币。"
		}
		return "阿布的水每瓶 100 石币，回复约 100 气力。按需购买，可直接步行返村。"
	}
	return ""
}

// Only finishing the actual exchange can offer a visit. The flower alone
// never starts an expedition. Recheck needs and safety on every transition.
func (w *World) offerNorthAbu(e *entity) {
	r := e.aiActor.resident
	if e.floor != 1000 || r.abuVisit != "" || !w.northAbuStage(e) || !e.eventDone(2) || !w.hasItem(e, 2415) {
		return
	}
	_, mp := w.maxHPMP(e)
	if w.elderPos(e).Floor == 2006 && w.residentSupplyWalkReady(e) && w.needsAbuWater(e, mp) && r.defeats == 0 && sotBattle.ready(w, e) {
		r.abuVisit = abuFromMarina
	}
}

func (w *World) stepNorthAbu(e *entity, mp int) bool {
	r := e.aiActor.resident
	if _, next := jotProgress(e); next != 0 || w.elderPos(e).Floor != 2006 || !w.residentSupplyWalkReady(e) {
		return false
	}
	if !w.northAbuStage(e) || !e.eventDone(2) || !w.hasItem(e, 2415) || r.defeats > 0 {
		return false
	}
	if !w.needsAbuWater(e, mp) || !sotBattle.ready(w, e) || w.abuCounter(e) == nil || !sotGuardian(sotBattle.guard(w, &entity{floor: 10007}, sotBattle.point)) {
		return false
	}
	if w.automaticWarpBlocked(e) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: abuFromMarina}) {
		return false
	}
	// A local order covering the deficit for the same money avoids the gate.
	need := w.energyShortfall(e, mp-e.char.MP)
	for _, floor := range []int{1005, fishingClinic} {
		if o := w.energySupplyOffer(e, floor, abuPrice, need, 6); o.shop != nil && o.count*argNum(o.good.def.Argument, "气", 0) >= need {
			return false
		}
	}
	switch e.floor {
	case 1000:
		if !w.abuRoutesReady() {
			return false
		}
		if h, block := w.checkReturnHome(e); h.Floor == 2006 {
			probe := *e
			probe.floor, probe.x, probe.y = h.Floor, h.X, h.Y
			return block == returnHomeAllowed && w.northRecordExit(&probe).exitFloor != 0 && w.tryReturnHome(e) == returnHomeAllowed
		}
		return false
	case 2006:
		probe := *e
		exit := w.northRecordExit(&probe)
		if exit.exitFloor == 0 {
			return false
		}
		w.walkAIResident(e, exit)
		return true
	case 2000:
		goal := aiWaypoint{x: 65, y: 58}
		if !goal.reached(e.x, e.y) {
			if len(w.searchAIResidentPath(e, e.x, e.y, goal, 32)) == 0 {
				return false
			}
			w.walkAIResident(e, goal)
			return true
		}
		r.abuVisit = ""
		return w.startAbuWalk(e, abuFromMarina)
	}
	return false
}
