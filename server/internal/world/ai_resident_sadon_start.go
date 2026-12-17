package world

import (
	"strconv"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const sadonDeparture = "sadon-departure"

// North 34, lines 133–162 and 2213–2239. Use the actual awards and
// commission flags as the checkpoint, without renaming the first pet.
func (w *World) planSadonDeparture(e *entity) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 1200, 2006, 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	if !e.eventDone(9) || !e.eventDone(4) || e.eventNow(13) || e.eventDone(13) ||
		e.eventDone(38) || e.eventNow(37) || e.eventDone(37) || w.hasItem(e, 2687) ||
		!w.hasItem(e, 2474) || e.party != nil || e.bus != nil || w.automaticWarpBlocked(e) ||
		!w.residentIslandQuestReady(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sadonDeparture}) {
		return none
	}
	origin := *e
	if e.floor == 1200 {
		h, block := w.checkReturnHome(e)
		if block != returnHomeAllowed {
			return none
		}
		origin.floor, origin.x, origin.y = h.Floor, h.X, h.Y
	}
	var door aiWaypoint
	switch origin.floor {
	case 2006:
		door = w.northRecordExit(&origin)
		if door.exitFloor == 0 {
			return none
		}
	case 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	bag := *e.inv
	need, target, missing, ok := w.previewNorthTickets(e, &bag, false, []northTicket{{13062, 2000, "0 2000 65 58"}, {13068, 1100, "0 1100 48 91"}})
	if !ok {
		return none
	}
	probe := *e
	probe.inv = &bag
	probe.floor, probe.x, probe.y = 1100, 48, 91
	slot := residentFreightFeatherItemSlot(&probe, 13068)
	if slot < 0 {
		return none
	}
	previewFeatherUse(&bag, slot)
	_, v := w.residentSadon(&probe)
	if v <= 0 || !w.sadonDepartureReady(&probe) {
		return none
	}
	trip := southDeparturePlan{value: v}
	if need != 0 {
		trip = w.southPoolApproach(&origin, need, missing, 32, v)
		if trip.draw.npc != nil {
			trip.draw.shortfall.Need = target
		}
		if door.exitFloor != 0 {
			trip.door = door
		}
	}
	return trip
}

func (w *World) stepSadonDeparture(e *entity) bool {
	trip := w.planSadonDeparture(e)
	switch {
	case trip.value <= 0:
		return false
	case e.floor == 1200:
		return w.tryReturnHome(e) == returnHomeAllowed
	case trip.door.exitFloor != 0:
		w.walkAIResident(e, trip.door)
	case trip.draw.npc != nil:
		return w.prepareResidentScript(e, &activities.Script{ID: sadonDeparture, Title: "为萨顿家秘药取票"}, trip.draw)
	default:
		slot := residentFreightFeatherItemSlot(e, 13068)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != 1100 {
			return false
		}
		w.recordResidentTravel(e, "飞到柯奥，准备接萨顿委托")
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
	}
	return true
}
