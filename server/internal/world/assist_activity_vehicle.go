package world

import (
	"slices"

	"sa/server/internal/activities"
)

func (w *World) activityVehicle(route activities.Route) (vehicle *entity, ready bool) {
	for _, n := range w.buses {
		b := n.bus
		if !slices.Contains(n.npc.Args, "file:"+route.NPC) {
			continue
		}
		stops := b.routes[b.cur].points
		from, to := stops[0], stops[len(stops)-1]
		forward := from == [3]int{route.Floor, route.At[0], route.At[1]} && to[0] == route.To
		backward := !b.oneway && to == [3]int{route.Floor, route.At[0], route.At[1]} && from[0] == route.To
		if forward || backward {
			return n, b.mode == 0 && b.reverse == backward &&
				n.floor == route.Floor && n.x == route.At[0] && n.y == route.At[1]
		}
	}
	return nil, false
}

func (w *World) boardActivityVehicle(e, vehicle *entity, budget int) (spent int, reason string) {
	if vehicle.bus.stone > budget {
		return 0, "请确认或补足这段原生航线的石币费用"
	}
	before := e.char.Gold
	w.busTalk(e, vehicle)
	if e.party == nil || e.party.leader() != vehicle {
		return 0, "原生交通拒绝登机，请检查队伍、费用和携带的物品"
	}
	return before - e.char.Gold, ""
}

func (w *World) playerAssistQuestGoldQuote(e *entity, plan activities.Plan) int {
	if plan.ID == kugaVisitID {
		if v, ok := w.kugaVisitAt(e); ok && v.item == 20167 {
			return kugaPrice
		}
		return 0
	}
	if plan.ID == heroWaterStonePlan {
		return w.heroWaterStoneGoldQuote(e, plan)
	}
	if w.nativeActivityComplete(e, plan) {
		return 0
	}
	switch plan.ID {
	case heroFireStonePlan:
		if e.floor == 5540 || e.floor == 5541 || e.floor == 5543 {
			return 0
		}
	case heroFourStonesPlan:
		if e.floor != 5540 && e.floor != 5541 && e.floor != 5543 && e.floor != 6000 {
			return 0
		}
	default:
		return 0
	}
	return w.activityVehicleFare(plan, e.floor)
}

func (w *World) activityVehicleFare(plan activities.Plan, floor int) int {
	var fare int
	for _, route := range plan.Travel {
		if route.Action != "vehicle" || floor == 6000 && route.Floor != 6000 {
			continue
		}
		if n, _ := w.activityVehicle(route); n != nil {
			fare += n.bus.stone
		}
	}
	return fare
}
