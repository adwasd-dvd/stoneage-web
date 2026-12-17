package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"strconv"
)

// South Island 35 starts with two personal tickets. Recompute the next
// action from actual inventory so a restart needs no new trip cursor.
const cedarDeparture = "cedar-departure"

type southDeparturePlan struct {
	door  aiWaypoint
	draw  residentScriptRemedy
	value float64
}

func (w *World) planCedarDeparture(e *entity) southDeparturePlan {
	var none southDeparturePlan
	switch e.floor {
	case 2000, 2009, 7407, 7119, 7203, 7305:
	default:
		return none
	}
	if residentHasFreight(e) || e.eventNow(18) || e.eventDone(18) || e.party != nil || !w.residentIslandQuestReady(e) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: cedarDeparture}) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: "forestry-permit"}) {
		return none
	}
	p := w.aiActors.activityScripts["forestry-permit"]
	if p == nil {
		return none
	}
	if o := e.aiActor.resident.scriptExperience[p.ID]; !o.Useful && w.now().Before(o.Until) {
		return none
	}
	for _, id := range []int{2463, 2464, 2465, 2466} {
		if w.hasItem(e, id) {
			return none
		}
	}

	var need int
	missing := 0
	for _, ticket := range []struct{ id, floor int }{{13071, 3300}, {13063, 3000}} {
		if !playerFeatherFits(e, w.game.Items[ticket.id], ticket.floor) {
			return none
		}
		if residentFreightFeatherItemSlot(e, ticket.id) >= 0 {
			continue
		}
		if w.poolItemCount(e, activities.ContractItem{ID: ticket.id}) < 1 {
			return none
		}
		if need == 0 {
			need = ticket.id
		}
		missing++
	}
	if w.freeBagSlots(e) < 16+missing || !w.cedarJobReady(e) {
		return none
	}
	plan := southDeparturePlan{value: cedarWorkValue}
	if need == 0 {
		return plan
	}
	return w.southPoolApproach(e, need, missing, 32, plan.value)
}

// Recheck the actual door and counter every step. The quoted plan never
// holds an inventory slot across a map transition or a save.
func (w *World) southPoolApproach(e *entity, need, missing int, minutes, value float64) southDeparturePlan {
	var none southDeparturePlan
	plan := southDeparturePlan{value: value}
	probe := *e
	distance := 0
	if e.floor == 2000 {
		plan.door = aiWaypoint{x: 73, y: 103, exitFloor: 2009}
		wp, ok := w.game.WarpAt(e.floor, 73, 103)
		if !ok || !w.waypointExit(e, wp, plan.door) || w.warpClosedReason(wp) != "" {
			return none
		}
		distance = len(w.searchAIResidentPath(e, e.x, e.y, plan.door, 64))
		if distance == 0 && !plan.door.reached(e.x, e.y) {
			return none
		}
		probe.floor, probe.x, probe.y = wp.ToFloor, wp.ToX, wp.ToY
	}
	for _, n := range w.floors[probe.floor] {
		if n.npc == nil || n.hidden() || n.npc.Function != "PoolItemShop" {
			continue
		}
		goal := residentCounter(n)
		if !goal.reached(probe.x, probe.y) {
			steps := len(w.searchAIResidentPath(&probe, probe.x, probe.y, goal, 50))
			if steps == 0 {
				continue
			}
			distance += steps
		}
		// Use the permit reward estimate and travel rate from residentQuestOpportunity.
		plan.value *= minutes / (minutes + float64(distance)/30 + float64(missing)*prepMinutesWithdraw)
		if e.floor == probe.floor {
			item := activities.ContractItem{ID: need, Name: w.game.Items[need].Name}
			plan.draw = residentScriptRemedy{kind: remedyWithdraw, npc: n, count: 1,
				shortfall: scriptShortfall{Kind: shortfallItem, Item: item, Need: 1}}
		}
		return plan
	}
	return none
}

func (w *World) stepCedarDeparture(e *entity) bool {
	plan := w.planCedarDeparture(e)
	switch {
	case plan.value <= 0:
		return false
	case plan.door.exitFloor != 0:
		w.walkAIResident(e, plan.door)
	case plan.draw.npc != nil:
		return w.prepareResidentScript(e, &residentForestryPermitScript, plan.draw)
	default:
		slot := residentFreightFeatherItemSlot(e, 13071)
		if slot < 0 || !w.residentScriptUseItem(e, []string{strconv.Itoa(slot - data.EquipSlots + 1)}) || e.floor != 3300 {
			return false
		}
		r := e.aiActor.resident
		r.intent.Until, r.nextIntent = w.now(), w.now()
		w.recordResidentTravel(e, "自备加加羽毛，飞往乌鲁力找巴尔办证")
	}
	return true
}
