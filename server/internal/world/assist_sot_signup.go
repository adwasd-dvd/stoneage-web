package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const (
	sotDSignup    = sotPrefix + "D-0"
	sotDCompleted = "sot:completed-D"
)

func sotCompleted(b int) string { return [...]string{sotCCompleted, sotDCompleted}[b] }
func (s sotStop) route() activities.Route {
	return activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: "sainasu/event/oev_" + s.key}
}

// Resident policy only. Check the native REQUEST branch, not the withdrawal
// dialogue exposed by the same NPC when a stone is already in the bag.
func (w *World) residentSOTDeparture(e *entity) bool {
	r := e.aiActor.resident
	b, n := sotProgress(e)
	if _, done := r.milestones[sotCompleted(b)]; done || r.scriptCheckpoint != nil || w.aiActors.activeScriptTrials >= 6 ||
		!w.aiActors.adaptiveTraining || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.char.Level < 60 ||
		e.party != nil || e.bus != nil || residentHasFreight(e) || w.residentTrainingFeatherHazard(e) ||
		e.pets.freeCount() < 1 || w.freeBagSlots(e) < 2 {
		return false
	}
	if n != 0 {
		return false
	}
	// D4 may fly via Sa. D6 and D7 need independent return tickets.
	// The village shop offers one replacement at each landing.
	if !w.sotBridgeCanPass(e) || !sotBattle.ready(w, e) || w.sotThief() == nil {
		return false
	}
	if b == 0 {
		if w.sotWellGate(e) == nil || (w.sotFeather(e, sotFlights[[2]int{0, 13}]) < 0 && !w.northCReserve(e)) {
			return false
		}
		for step := 2; step <= 12; step++ {
			if !w.sotCPathReady(step) {
				return false
			}
		}
	} else {
		if !w.sotWellReady(e) || !w.sotFifthReady() || !w.sotMineReady(e) || !w.sotSeventhReady() ||
			!w.sotCaveExits(8) || !w.sotCaveExits(9) || !w.sotThievesExits() {
			return false
		}
		if !w.sotTicketPlan(e) {
			return false
		}
	}
	var guard bool
	for _, n := range w.floors[sotBattle.floor] {
		if !n.hidden() && sotGuardian(n) {
			guard = true
			break
		}
	}
	if !guard {
		return false
	}
	own := w.residentPetCombatStats(w.petAt(e, e.pets.Battle))
	for _, id := range sotBattle.foes {
		foe := w.game.Battle.Enemies[scriptNumber(id)]
		template := w.game.Battle.Temps[foe.TempNo]
		if template == nil || !residentPetWinsDuel(own, residentTypicalEnemyStats(template, foe.LvMax)) {
			return false
		}
	}
	if b == 1 {
		for _, id := range []string{sotDFirst, sotDSecond, sotDThird, sotDFourth, sotDOut, sotDFifth, sotDMine, sotDInside, sotDSeventh, sotDEighth, sotDNinth, sotDGate, sotDThieves} {
			p := w.importedAssistRoutes[id].program
			if p == nil || p.Unavailable != "" || w.aiActors.scripts[id] != p {
				return false
			}
		}
	}
	for i, s := range sotStops[b] {
		npc := w.residentActivityNPC(s.route())
		if npc == nil {
			return false
		}
		if i == 0 {
			_, block, _, _, ok := w.exSelect(e, npc, 0)
			typ, _ := data.ArgField(block, "TYPE")
			item, _ := data.ArgField(block, "GetItem")
			if !ok || typ != "REQUEST" || item != "2575" {
				return false
			}
		}
	}
	return true
}

// Budget every replacement along the selected route. Group feathers stay
// in the bag. The actual purchase rechecks credit, reserves and shop stock.
func (w *World) sotTicketPlan(e *entity) bool {
	held := func(stage int) bool { return w.sotFeather(e, sotFlights[[2]int{1, stage}]) >= 0 }
	if held(2) && !w.sotHotelExitReady() {
		return false
	}
	// Count single tickets spent plus one retained at the last shop.
	// In particular, having two tickets avoids a purchase at the first landing.
	sa := sotShop(1, 1000)
	marina := sotShop(10, 2000)
	// The shop skips a held ticket. A changed landing cannot be repaired
	// by a purchase, even if the bag contains enough copies for every flight.
	if w.hasItem(e, sa.item) && !held(6) {
		return false
	}
	saNeed := 3 // D6, D7 and the replacement at D7
	if !held(4) {
		saNeed++ // D4 via Sa
	}
	ids := []string{sotDTenth, sotDSaFinal, sotDPrizeReturn}
	buys := 0
	if held(10) {
		buys = max(0, 4-w.countItem(e, marina.item)) // D10, D12, prize and replacement
		if buys > 0 && w.sotReplacement(e, marina).shop == nil {
			return false
		}
		ids = []string{sotDMarina, sotDMarinaFinal, sotDPrizeVillage}
	} else {
		saNeed++ // D12 via Sa
	}
	saBuys := max(0, saNeed-w.countItem(e, sa.item))
	if saBuys > 0 && w.sotReplacement(e, sa).shop == nil {
		return false
	}
	buys += saBuys
	if w.residentDiscretionaryGold(e) < buys*sotReturnPrice {
		return false
	}
	for _, id := range ids {
		p := w.importedAssistRoutes[id].program
		if p == nil || w.aiActors.scripts[id] != p || p.Unavailable != "" {
			return false
		}
	}
	return w.sotAbuExits(ids[0]) && w.sotFinalExits(ids[1]) && w.sotFinalExits(ids[2])
}

// After clinic care the resident completes the normal trip home before
// deciding again. Leave through a public door with the same stone.
const sotHomeExit = sotPrefix + "D-home-exit"

func (w *World) residentSOTHomeExit(e *entity, step int) (aiWaypoint, bool) {
	r := e.aiActor.resident
	if e.floor != fishingElderHouse || r.circuit.homeFloor != fishingElderHouse || w.aiActors.activeScriptTrials >= 6 || r.scriptCheckpoint != nil || step != 11 && step != 12 && step != 13 {
		return aiWaypoint{}, false
	}
	id := sotDMarinaFinal
	if step == 13 {
		if e.pets.freeCount() < 1 {
			return aiWaypoint{}, false
		}
		id = sotDPrizeVillage
	}
	if step == 11 {
		if !w.sotGuardReturnReady(e) {
			return aiWaypoint{}, false
		}
	} else if !w.sotFinalReady(id) || w.aiActors.scripts[id] != w.importedAssistRoutes[id].program {
		return aiWaypoint{}, false
	}
	for _, door := range fishingCircuit.leaveHome {
		warp, ok := w.game.WarpAt(e.floor, door.x, door.y)
		if ok && warp.Free == "" && warp.ToFloor == fishingVillage && len(w.searchAIResidentPath(e, e.x, e.y, door, 64)) > 0 {
			return door, true
		}
	}
	return aiWaypoint{}, false
}
