package world

import (
	"fmt"
	"slices"
)

const (
	angelChinuiAirport  = 6000
	angelMirandaAirport = 5543
	angelPolaris        = 5540
	angelEdenAirport    = 5579
	angelEdenTown       = 7000
)

func residentAngelEdenFloor(floor int) bool {
	switch floor {
	case angelEdenTown, 700, 701, 707, 708, 60001, 60002, 60003, 60004,
		7100, 7105, earthWarriors, earthKitchen, earthIsland, earthBossFloor, 159:
		return true
	}
	return false
}

// Use the public flights and the same eligibility checks as the airport NPCs.
// The guide on Poru will not send an unqualified visitor into the terminal.
func (w *World) travelResidentAngelAir(e *entity, inEden, toPolaris bool, title string) bool {
	switch e.floor {
	case fishingVillage:
		if inEden || toPolaris {
			if inEden && w.travelResidentAngelFeather(e, angelEdenTown, title) {
				return true
			}
			legs := [][2]int{{fishingVillage, angelChinuiAirport}, {angelChinuiAirport, angelMirandaAirport}}
			if inEden {
				legs = append(legs, [2]int{angelEdenAirport, angelEdenTown})
			}
			return w.canAffordResidentAngelFlights(e, legs...) && w.boardResidentAngelFlight(e, angelChinuiAirport)
		}
	case angelChinuiAirport:
		end := fishingVillage
		if inEden || toPolaris {
			end = angelMirandaAirport
		}
		return w.boardResidentAngelFlight(e, end)
	case angelMirandaAirport:
		if !inEden && !toPolaris {
			return w.boardResidentAngelFlight(e, angelChinuiAirport)
		}
	case angelPolaris:
		if inEden {
			return w.visitResidentAngelNPC(e, residentAngelVisit{
				title: "向霍特雷敦助手出示赴伊甸资格", action: "gate", floor: angelPolaris,
				file: "file:add80/eden1/init/eden81_5w",
			})
		}
	case 5577, 5578:
		if inEden {
			return w.visitResidentAngelNPC(e, residentAngelVisit{
				title: "经霍特雷敦助手前往伊尼机场", action: "gate", floor: e.floor,
				file: "file:add80/eden1/init/eden81_9w",
			})
		}
	case angelEdenAirport:
		if inEden {
			return w.boardResidentAngelFlight(e, angelEdenTown)
		}
	case angelEdenTown:
		if !inEden {
			legs := [][2]int{{angelEdenTown, angelEdenAirport}}
			if !toPolaris {
				legs = append(legs, [2]int{angelMirandaAirport, angelChinuiAirport}, [2]int{angelChinuiAirport, fishingVillage})
			}
			return w.canAffordResidentAngelFlights(e, legs...) && w.boardResidentAngelFlight(e, angelEdenAirport)
		}
	}
	return false
}

func residentAngelFlightStop(b *bus, start, destination int) (at [3]int, reverse, ok bool) {
	if b == nil || !b.airplane {
		return at, false, false
	}
	points := b.routes[b.cur].points
	at, end := points[0], points[len(points)-1]
	if at[0] == destination && end[0] == start && !b.oneway {
		return end, true, true
	}
	return at, false, at[0] == start && end[0] == destination
}

func (w *World) residentAngelFlightEligible(e *entity, b *bus) bool {
	return b.level <= e.char.Level &&
		!slices.ContainsFunc(b.deny, func(id int) bool { return w.hasItem(e, id) }) &&
		!slices.ContainsFunc(b.allow, func(id int) bool { return !w.hasItem(e, id) })
}

// Keep enough stones for every leg before departing the mainland or Eden.
func (w *World) canAffordResidentAngelFlights(e *entity, legs ...[2]int) bool {
	total := 0
	for _, leg := range legs {
		best := -1
		for _, vehicle := range w.buses {
			b := vehicle.bus
			if _, _, ok := residentAngelFlightStop(b, leg[0], leg[1]); ok && w.residentAngelFlightEligible(e, b) &&
				(best < 0 || b.stone < best) {
				best = b.stone
			}
		}
		if best < 0 {
			return false
		}
		total += best
	}
	if total > w.residentDiscretionaryGold(e) {
		e.aiActor.goal = fmt.Sprintf("精灵召唤 · 本程机票需 %d 石币", total)
		return false
	}
	return true
}

// Match the actual route endpoints and direction. The aircraft can be absent
// or busy on the reverse leg, so the resident waits at the configured stop.
func (w *World) boardResidentAngelFlight(e *entity, destination int) bool {
	target := w.game.Floors[destination]
	if target == nil {
		return false
	}
	var stop aiWaypoint
	var ready *entity
	for _, vehicle := range w.buses {
		b := vehicle.bus
		at, reverse, ok := residentAngelFlightStop(b, e.floor, destination)
		if !ok || b.stone > w.residentDiscretionaryGold(e) || !w.residentAngelFlightEligible(e, b) {
			continue
		}
		if stop.radius == 0 {
			stop = aiWaypoint{x: at[1], y: at[2], radius: 1}
		}
		if vehicle.floor == e.floor && b.reverse == reverse && b.mode == 0 &&
			(vehicle.party == nil || vehicle.party.free() >= 0) {
			ready = vehicle
			break
		}
	}
	if stop.radius == 0 {
		return false
	}
	e.aiActor.goal = fmt.Sprintf("精灵召唤 · 候机去%s", target.Name)
	if ready == nil {
		return stop.reached(e.x, e.y) || w.walkResidentAngel(e, stop)
	}
	if chebyshev(e, ready) > 1 {
		return w.walkResidentAngel(e, aiWaypoint{x: ready.x, y: ready.y, radius: 1})
	}
	w.busTalk(e, ready)
	if e.party == nil || e.party.leader() != ready {
		return false
	}
	w.recordAIProfile(e.aiActor, "赶路", fmt.Sprintf("乘%s前往%s", ready.name, target.Name))
	w.busChat(e, "go")
	w.saveAIActor(e)
	return true
}
