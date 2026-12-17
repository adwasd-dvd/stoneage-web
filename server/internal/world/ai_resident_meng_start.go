package world

import (
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const mengDeparture = "meng-departure"

// North 34, lines 102–132 and 1132–1165. After exchanging the ore,
// price the trip from the actual record point. Rebuild on every step.
func (w *World) planMengDeparture(e *entity) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 10605, 2006, 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	origin := *e
	if e.floor == 10605 {
		home, block := w.checkReturnHome(e)
		if block != returnHomeAllowed {
			return none
		}
		origin.floor, origin.x, origin.y = home.Floor, home.X, home.Y
	}
	if !w.hasItem(e, 2474) || e.eventNow(9) || e.eventDone(9) || e.party != nil || e.bus != nil ||
		!w.residentIslandQuestReady(e) || residentHasFreight(e) || w.automaticWarpBlocked(e) ||
		!w.residentHuntEquipped(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: mengDeparture}) {
		return none
	}
	if _, n := sotProgress(e); n != 0 || !e.eventDone(38) && (e.eventNow(37) || e.eventDone(37) || w.hasItem(e, 2687)) {
		return none
	}
	var door aiWaypoint
	eden := false
	switch origin.floor {
	case 2006:
		door = w.northRecordExit(&origin)
		if door.exitFloor == 0 {
			return none
		}
	case 2000, 2009:
	case 7407, 7119, 7203, 7305:
		eden = true
	default:
		return none
	}
	// Only quote a withdrawal if all remaining tickets fit before the first flight.
	bag := *e.inv
	probe := *e
	probe.inv = &bag
	probe.floor, probe.x, probe.y = 2000, 65, 58
	need, target, missing, ok := w.previewNorthTickets(e, &bag, eden, []northTicket{{13062, 2000, "0 2000 65 58"}, {13072, 1300, "0 1300 27 23"}, {13070, 1400, "0 1400 74 104"}})
	if !ok {
		return none
	}
	if eden {
		// The flight spends one Marina ticket. The native plan prices its
		// replacement only if there is no other return ticket in the bag.
		slot := residentFreightFeatherItemSlot(&probe, 13062)
		previewFeatherUse(&bag, slot)
	} else {
		if e.floor == 2000 && need == 0 {
			return none
		}
		exit := aiWaypoint{x: 10, y: 26, exitFloor: 2000}
		wp, ok := w.game.WarpAt(2009, exit.x, exit.y)
		if !ok || wp.ToFloor != 2000 || wp.Free != "" || w.warpClosedReason(wp) != "" {
			return none
		}
		if origin.floor == 2009 && need == 0 {
			if !exit.reached(origin.x, origin.y) && len(w.searchAIResidentPath(&origin, origin.x, origin.y, exit, 50)) == 0 {
				return none
			}
			door = exit
		}
	}
	a, v := w.residentMeng(&probe)
	if v <= 0 {
		return none
	}
	if a.GoldBudget > 0 {
		o := w.activityShopOffer(activities.Route{Floor: 2000, At: activities.Point{67, 62}, NPC: "genout/ss_2000_67_62", Item: 13062})
		if o.shop == nil || o.good.price != a.GoldBudget {
			return none
		}
	}
	for _, pos := range [][3]int{{100, 472, 297}, {11107, 22, 41}} {
		n := w.mineNPC(&entity{floor: pos[0]}, pos[1], pos[2], mengNPCs[pos])
		if n == nil || !w.npcEnemyValid(n) || w.guardAttackRisk(e, n, "梦德") != "" {
			return none
		}
	}
	trip := southDeparturePlan{value: v}
	if need != 0 {
		trip = w.southPoolApproach(&origin, need, missing, 32, v)
		if trip.draw.npc != nil {
			trip.draw.shortfall.Need = target
		}
	}
	if door.exitFloor != 0 {
		trip.door = door
	}
	return trip
}

func (w *World) stepMengDeparture(e *entity) bool {
	trip := w.planMengDeparture(e)
	switch {
	case trip.value <= 0:
		return false
	case e.floor == 10605:
		if w.tryReturnHome(e) != returnHomeAllowed {
			return false
		}
	case trip.door.exitFloor != 0:
		w.walkAIResident(e, trip.door)
	case trip.draw.npc != nil:
		return w.prepareResidentScript(e, &activities.Script{ID: mengDeparture, Title: "为梦德三村委托取票"}, trip.draw)
	case e.floor == 7407 || e.floor == 7119 || e.floor == 7203 || e.floor == 7305:
		slot := residentFreightFeatherItemSlot(e, 13062)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != 2000 {
			return false
		}
		w.recordResidentTravel(e, "飞回渔村，准备接梦德三村委托")
	default:
		return false
	}
	if e.floor == 2000 {
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
	}
	return true
}

type northTicket struct {
	id, floor int
	arg       string
}

// Simulate distinct ticket withdrawals against a private copy of the bag.
func (w *World) previewNorthTickets(e *entity, bag *inventory, eden bool, tickets []northTicket) (need, target, missing int, ok bool) {
	pool := parsePool(e.char.Pool)
	for _, t := range tickets {
		d := w.game.Items[t.id]
		if !playerFeatherFits(e, d, t.floor) || strings.Join(strings.Fields(d.Argument), " ") != t.arg {
			return 0, 0, 0, false
		}
		// drawItem takes the first matching row in full. Quote one row
		// at a time, including a second Marina ticket if stored separately.
		have := w.countItem(e, t.id)
		want := 1 + boolInt(eden && t.id == 13062)
		for _, it := range pool {
			if have >= want {
				break
			}
			if it == nil || it.ID != t.id {
				continue
			}
			if it.count() != 1 || w.addItem(bag, it) < 0 {
				break
			}
			have++
			if need == 0 {
				need, target = t.id, have
			}
			missing++
		}
		if have == 0 {
			return 0, 0, 0, false
		}
	}
	return need, target, missing, true
}

// Check the path to the counter using a copy of the fishing village arrival.
func (w *World) northRecordExit(origin *entity) aiWaypoint {
	door := fishingCircuit.leaveHome[0]
	wp, ok := w.game.WarpAt(origin.floor, door.x, door.y)
	if !ok || !w.waypointExit(origin, wp, door) || w.warpClosedReason(wp) != "" || (!door.reached(origin.x, origin.y) && len(w.searchAIResidentPath(origin, origin.x, origin.y, door, 32)) == 0) {
		return aiWaypoint{}
	}
	origin.floor, origin.x, origin.y = wp.ToFloor, wp.ToX, wp.ToY
	return door
}
