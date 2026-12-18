package world

import "sa/server/internal/data"

// Restrict this estimate to a walk to the last actual pickup and back.
// No tickets, feathers, conditional warps or inferred guide destinations.
func (w *World) nearbyMaterialReturn(e *entity, id int) bool {
	if !w.recentMaterialReceipt(e, id) || e.party != nil {
		return false
	}
	r := e.aiActor.resident
	f := r.materialFinds[id]
	c := r.circuit
	if c == nil || e.floor != f.floor && e.floor != c.villageFloor && e.floor != c.marketFloor {
		return false
	}
	a := w.game.Battle.AreaAt(f.floor, f.x, f.y)
	if a == nil || a.Index != f.area || a.ProbMax <= 0 {
		return false
	}
	pos := *e
	const maxSteps = 64
	left := maxSteps
	walk := func(goal aiWaypoint) bool {
		if goal.reached(pos.x, pos.y) {
			return goal.exitFloor == 0
		}
		if left <= 0 || max(abs(goal.x-pos.x), abs(goal.y-pos.y)) > left {
			return false
		}
		path := w.searchAIResidentPath(&pos, pos.x, pos.y, goal, left)
		if len(path) == 0 || w.residentPathCrossesDownBlock(&pos, pos.x, pos.y, path) {
			return false
		}
		left -= len(path)
		pos.x, pos.y = goal.x, goal.y
		return true
	}
	gate := func(doors [2]aiWaypoint, to int) bool {
		for _, d := range doors {
			wp, ok := w.game.WarpAt(pos.floor, d.x, d.y)
			if !ok || d.exitFloor != to || wp.ToFloor != to || wp.Period != "" || wp.Free != "" {
				continue
			}
			landing := pos
			landing.floor, landing.x, landing.y = to, wp.ToX, wp.ToY
			// Market doorways land on the reverse warp. It only fires
			// when stepped onto again, not on arrival.
			if reverse, door := w.game.WarpAt(to, wp.ToX, wp.ToY); door {
				floor := w.game.Floors[to]
				if reverse.Free != "" || reverse.Period != "" || reverse.ToFloor != pos.floor || reverse.ToX != d.x || reverse.ToY != d.y ||
					floor == nil || !w.game.Tiles.Walkable(floor, wp.ToX, wp.ToY) || w.blockedByGround(to, wp.ToX, wp.ToY) {
					continue
				}
			} else if !w.residentWalkable(&landing, wp.ToX, wp.ToY) {
				continue
			}
			if b := w.game.Battle.AreaAt(to, wp.ToX, wp.ToY); b != nil && w.residentDownBlocked(e, b.Index) {
				continue
			}
			if walk(d) {
				pos = landing
				return true
			}
		}
		return false
	}
	cross := pos.floor != f.floor
	market := cross && pos.floor == c.marketFloor
	if market && !gate(c.leaveMarket, c.villageFloor) {
		return false
	}
	if cross && !gate(c.leaveVillage, f.floor) {
		return false
	}
	if !w.residentWalkable(&pos, f.x, f.y) || !walk(aiWaypoint{x: f.x, y: f.y}) {
		return false
	}
	left = maxSteps
	if cross && !gate(c.returnVillage, c.villageFloor) {
		return false
	}
	if market && !gate(c.enterMarket, c.marketFloor) {
		return false
	}
	return pos.floor == e.floor && walk(aiWaypoint{x: e.x, y: e.y})
}

func fishingRation(id int) bool { return id == 1234 || id == 1612 || id == 2044 }

// A single sale must actually release a slot. Leave at least two meals;
// never relax the normal cash-emergency rules or sell a protected input.
func (w *World) marketSpaceRation(e *entity, stock int) int {
	if stock < 3 || stock > residentMeatReserve || w.freeBagSlots(e) >= residentFieldJunkFree || w.residentLedgerMode() != residentLedgerOn || !w.aiActors.adaptiveTraining {
		return -1
	}
	hp, _ := w.maxHPMP(e)
	if decisionHP(e.char.HP, hp) < 85 {
		return -1
	}
	for _, s := range []int{e.pets.Battle, e.pets.Ride} {
		if p := w.petAt(e, s); p != nil && p.HP*4 < w.petMaxHP(p)*3 {
			return -1
		}
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || !fishingRation(it.ID) || it.count() != 1 || *it != (Item{ID: it.ID, Pile: it.Pile}) {
			continue
		}
		d := w.itemDef(it)
		if residentMeat(d) && !w.residentMaterialNeeded(e, d) && w.nearbyMaterialReturn(e, it.ID) {
			return i
		}
	}
	return -1
}
