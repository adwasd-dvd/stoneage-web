package world

import (
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const mineDeparture = "mine-departure"

// Match useUp without mutating items shared with the live inventory.
// The caller passes a shallow copy of the bag with a known ticket slot.
func previewFeatherUse(bag *inventory, slot int) {
	ticket := *bag[slot]
	ticket.Pile = ticket.count() - 1
	if ticket.Pile == 0 {
		bag[slot] = nil
	} else {
		bag[slot] = &ticket
	}
}

// Both villages are on floor 100. The checkpoints start at Samugir,
// hundreds of tiles from the fishing gate on the same map.
func mineAtFishingGate(e *entity) bool {
	door := fishingCircuit.returnVillage[0]
	return e.floor == fishingOutskirts && max(abs(e.x-door.x), abs(e.y-door.y)) <= 64
}

func mineFlightFits(e *entity, d *data.ItemDef) bool {
	if !playerFeatherFits(e, d, 1000) {
		return false
	}
	arg := strings.Join(strings.Fields(d.Argument), " ")
	return d.ID == 13061 && arg == "0 1000 92 99" || d.ID == 13041 && arg == "1 1000 92 99"
}

type mineTravelPlan struct {
	southDeparturePlan
	ticket int
	buy    residentSupplyPurchase
}

// North Island 34, lines 376–397. Re-evaluate the native mine job as it
// would look after landing. Keep tickets available for ongoing mail and island circuits.
func (w *World) planMineDeparture(e *entity) mineTravelPlan {
	var none mineTravelPlan
	resuming := w.hasItem(e, 2477) || w.hasItem(e, 2471)
	switch e.floor {
	case fishingOutskirts:
		if !resuming || !mineAtFishingGate(e) {
			return none
		}
	case 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	// The cutting stone stays in the bag even after Marju pays the reward.
	delivering := !e.eventDone(38) && (e.eventNow(37) || e.eventDone(37) || w.hasItem(e, 2687))
	if e.party != nil || delivering ||
		residentHasFreight(e) || !w.residentIslandQuestReady(e) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: mineDeparture}) ||
		(!e.eventDone(4) && !w.hasItem(e, 2477) && !w.hasItem(e, 2471)) {
		return none
	}
	if _, next := sotProgress(e); next != 0 {
		return none
	}
	allowGroup := resuming && (e.floor == fishingVillage || e.floor == fishingOutskirts || e.floor == 2009)
	ticket := 13061
	if allowGroup && !w.hasItem(e, 13061) && w.hasItem(e, 13041) {
		ticket = 13041
	}
	if !mineFlightFits(e, w.game.Items[ticket]) {
		return none
	}
	slot := residentFreightFeatherItemSlot(e, ticket)
	if w.automaticWarpBlocked(e) {
		return none
	}
	// Only walk back if the village can actually supply the missing flight.
	if slot < 0 && e.floor == fishingOutskirts {
		for _, door := range fishingCircuit.returnVillage {
			wp, ok := w.game.WarpAt(e.floor, door.x, door.y)
			if !ok || wp.ToFloor != fishingVillage || wp.Free != "" || w.warpClosedReason(wp) != "" || len(w.searchAIResidentPath(e, e.x, e.y, door, 64)) == 0 {
				continue
			}
			landing := *e
			landing.floor, landing.x, landing.y = wp.ToFloor, wp.ToX, wp.ToY
			if next := w.planMineDeparture(&landing); next.value > 0 {
				return mineTravelPlan{southDeparturePlan: southDeparturePlan{door: door, value: next.value}}
			}
		}
		return none
	}
	var buy residentSupplyPurchase
	probe := *e
	probe.floor, probe.x, probe.y = 1000, 92, 99
	if slot >= 0 {
		bag := *e.inv
		previewFeatherUse(&bag, slot)
		probe.inv = &bag
	} else {
		if w.freeBagSlots(e) == 0 {
			return none
		}
		// drawItem moves the first matching stack in full. Prefer the
		// single ticket, then an equivalent group ticket, before buying.
		var stored *Item
		for _, it := range parsePool(e.char.Pool) {
			if it == nil {
				continue
			}
			if it.ID == 13061 {
				stored = it
				break
			}
			if stored == nil && allowGroup && it.ID == 13041 && mineFlightFits(e, w.game.Items[it.ID]) {
				stored = it
			}
		}
		if stored != nil {
			if stored.count() != 1 {
				return none
			}
			ticket = stored.ID
		} else {
			// Only buy for an existing job and preserve the permit budget.
			if !resuming || e.floor != fishingVillage {
				return none
			}
			_, reserve := w.mineRequirements(e)
			buy = w.featherOffer(e, fishingVillage, "feather:1000", w.residentDiscretionaryGold(e)-reserve, func(g shopGood) bool {
				return mineFlightFits(e, g.def)
			})
			if buy.shop == nil {
				return none
			}
			goal := residentCounter(buy.shop)
			if !goal.reached(e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 80)) == 0 {
				return none
			}
		}
	}
	a, value := w.residentMine(&probe)
	if value <= 0 {
		return none
	}
	if !w.mineDepartureReady(&probe, a.GoldBudget) {
		return none
	}
	if slot >= 0 || buy.shop != nil {
		return mineTravelPlan{southDeparturePlan: southDeparturePlan{value: value}, ticket: ticket, buy: buy}
	}
	// Use the same 32-minute permit estimate as the forestry departure.
	return mineTravelPlan{southDeparturePlan: w.southPoolApproach(e, ticket, 1, 32, value)}
}

func (w *World) mineDepartureReady(landing *entity, budget int) bool {
	probe := *landing
	if w.countItem(landing, 2471) < 5 {
		probe.floor, probe.x, probe.y = mineSite.Floor, mineSite.At[0], mineSite.At[1]
		if !w.activityEncounterEnabled(&probe, mineSite) {
			return false
		}
	}
	exit, ok := w.game.WarpAt(1000, 49, 118)
	if !ok || exit.ToFloor != 100 || w.warpClosedReason(exit) != "" {
		return false
	}
	if gate := w.mineGate(); gate == nil || gate.hidden() {
		return false
	}
	if budget > 0 {
		offer := w.mineOffer()
		if offer.shop == nil || offer.good.price != budget {
			return false
		}
	}
	return true
}

func (w *World) stepMineDeparture(e *entity) bool {
	plan := w.planMineDeparture(e)
	switch {
	case plan.value <= 0:
		return false
	case plan.door.exitFloor != 0:
		w.walkAIResident(e, plan.door)
	case plan.buy.shop != nil:
		return w.stepSouthPurchase(e, plan.buy)
	case plan.draw.npc != nil:
		return w.prepareResidentScript(e, &activities.Script{ID: mineDeparture, Title: "去萨村办矿证"}, plan.draw)
	default:
		slot := residentFreightFeatherItemSlot(e, plan.ticket)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != 1000 {
			return false
		}
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordResidentTravel(e, "飞往萨村，准备入坑办矿证")
	}
	return true
}
