package world

import (
	"strconv"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

type northTransfer struct {
	start, fly, x, y int
	take             [2]northTicket
	store            [2]int
	script           *activities.Script
	reason           string
}

var sadonTickets = northTransfer{
	start: 1200, fly: 1, x: 48, y: 91,
	take:   [2]northTicket{{13062, 2000, "0 2000 65 58"}, {13068, 1100, "0 1100 48 91"}},
	store:  [2]int{13072, 13070},
	script: &activities.Script{ID: sadonDeparture, Title: "为萨顿家秘药取票"},
	reason: "飞到柯奥，准备接萨顿委托",
}

var marjuTickets = northTransfer{
	start: 1112, fly: 0, x: 27, y: 23,
	take:   [2]northTicket{{13072, 1300, "0 1300 27 23"}, {13061, 1000, "0 1000 92 99"}},
	store:  [2]int{13062, 13068},
	script: &residentMarjuScript,
	reason: "飞到霍特尔，准备马祖送信",
}

// North 34 alternates withdrawals and deposits before each flight.
// Simulate those in order, including free slots and the protected balance.
// Return a landing preview and the next single action, never permission
// to spend on a later tick.
func (w *World) northExchange(e *entity, route northTransfer) (entity, southDeparturePlan, bool) {
	origin := *e
	if e.floor == route.start {
		h, block := w.checkReturnHome(e)
		if block != returnHomeAllowed {
			return entity{}, southDeparturePlan{}, false
		}
		origin.floor, origin.x, origin.y = h.Floor, h.X, h.Y
	}
	var door aiWaypoint
	switch origin.floor {
	case 2006:
		door = w.northRecordExit(&origin)
		if door.exitFloor == 0 {
			return entity{}, southDeparturePlan{}, false
		}
	case 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return entity{}, southDeparturePlan{}, false
	}
	bag := *e.inv
	// Quote both exchanges in manuscript order. Each withdrawal frees a
	// pool row. Only plain spare personal tickets may be put away.
	pool := parsePool(e.char.Pool)
	if poolString(pool) != e.char.Pool {
		return entity{}, southDeparturePlan{}, false
	}
	rows, first, steps, fees := len(pool), 0, 0, 0
	for i, ticket := range route.take {
		need, _, _, ok := w.previewNorthTickets(e, &bag, false, []northTicket{ticket})
		if !ok {
			return entity{}, southDeparturePlan{}, false
		}
		if need != 0 {
			if steps == 0 {
				first = need
			}
			steps++
			rows--
		}
		id := route.store[i]
		if id == 0 {
			continue
		}
		slot := residentFreightFeatherItemSlot(e, id)
		if slot < 0 {
			continue
		}
		it := bag[slot]
		if rows >= itemPoolLimit(e) || w.countItem(e, id) != 1 || !plainPoolItem(it, w.itemDef(it)) {
			return entity{}, southDeparturePlan{}, false
		}
		if steps == 0 {
			first = id
		}
		steps++
		rows++
		fees += 50
		bag[slot] = nil
	}
	if fees > 0 && (!isResident(e) || fees > w.residentDiscretionaryGold(e)) {
		return entity{}, southDeparturePlan{}, false
	}
	probe := *e
	probe.inv = &bag
	probe.char.Gold -= fees
	flight := route.take[route.fly]
	probe.floor, probe.x, probe.y = flight.floor, route.x, route.y
	slot := residentFreightFeatherItemSlot(&probe, flight.id)
	if slot < 0 {
		return entity{}, southDeparturePlan{}, false
	}
	previewFeatherUse(&bag, slot)
	trip := southDeparturePlan{value: 1}
	if steps != 0 {
		trip = w.southPoolApproach(&origin, first, steps, 32, 1)
		if trip.value <= 0 {
			return entity{}, southDeparturePlan{}, false
		}
		if n := trip.draw.npc; n != nil && fees > 0 && poolCost(n.npc.Arg) != 50 {
			return entity{}, southDeparturePlan{}, false
		}
		if door.exitFloor != 0 {
			trip.door = door
		}
	}
	return probe, trip, true
}

func (w *World) stepNorthExchange(e *entity, trip southDeparturePlan, route northTransfer) bool {
	switch {
	case trip.value <= 0:
		return false
	case e.floor == route.start:
		return w.tryReturnHome(e) == returnHomeAllowed
	case trip.door.exitFloor != 0:
		w.walkAIResident(e, trip.door)
	case trip.draw.npc != nil:
		if id := trip.draw.shortfall.Item.ID; id == route.store[0] || id == route.store[1] {
			n := trip.draw.npc
			goal := residentCounter(n)
			if !goal.reached(e.x, e.y) {
				w.walkAIResident(e, goal)
				return true
			}
			w.face(e, n)
			slot := residentFreightFeatherItemSlot(e, id)
			if w.poolItem(e, n, slot, parsePool(e.char.Pool)) != "" {
				return false
			}
			w.saveAIActor(e)
			return true
		}
		return w.prepareResidentScript(e, route.script, trip.draw)
	default:
		flight := route.take[route.fly]
		slot := residentFreightFeatherItemSlot(e, flight.id)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != flight.floor {
			return false
		}
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordResidentTravel(e, route.reason)
	}
	return true
}
