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

// North Island 34, lines 376–397. Re-evaluate the native mine job as it
// would look after landing. Keep tickets available for ongoing mail and island circuits.
func (w *World) planMineDeparture(e *entity) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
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
	d := w.game.Items[13061]
	if !playerFeatherFits(e, d, 1000) || strings.Join(strings.Fields(d.Argument), " ") != "0 1000 92 99" {
		return none
	}
	slot := residentFreightFeatherItemSlot(e, 13061)
	if w.automaticWarpBlocked(e) {
		return none
	}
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
		// drawItem moves the first matching entry in full.
		found := false
		for _, it := range parsePool(e.char.Pool) {
			if it != nil && it.ID == 13061 {
				found = it.count() == 1
				break
			}
		}
		if !found {
			return none
		}
	}
	a, value := w.residentMine(&probe)
	if value <= 0 {
		return none
	}
	if !w.mineDepartureReady(&probe, a.GoldBudget) {
		return none
	}
	if slot >= 0 {
		return southDeparturePlan{value: value}
	}
	// Use the same 32-minute permit estimate as the forestry departure.
	return w.southPoolApproach(e, 13061, 1, 32, value)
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
	case plan.draw.npc != nil:
		return w.prepareResidentScript(e, &activities.Script{ID: mineDeparture, Title: "去萨村办矿证"}, plan.draw)
	default:
		slot := residentFreightFeatherItemSlot(e, 13061)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != 1000 {
			return false
		}
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordResidentTravel(e, "飞往萨村，准备入坑办矿证")
	}
	return true
}
