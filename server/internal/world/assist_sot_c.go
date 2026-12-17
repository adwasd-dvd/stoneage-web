package world

import (
	"fmt"

	"sa/server/internal/proto"
)

const (
	sotCSignup    = sotPrefix + "C-0"
	sotCCompleted = "sot:completed-C"
)

var sotCWalks = [...]string{2: sotFirstWalk, 3: sotThirdWalk, 4: sotFourthWalk, 5: sotFifthWalk, 6: sotSixthWalk, 7: sotSeventhWalk, 8: sotEighthWalk, 9: sotNinthWalk, 10: sotTenthWalk, 11: sotEleventhWalk, 12: sotTwelfthWalk}

func sotCWalkQuest(step int) string { return fmt.Sprintf("%sC-%d-walk", sotPrefix, step) }

func (w *World) sotCPathReady(step int) bool {
	return w.sotCProgramReady(sotCWalks[step])
}
func (w *World) sotCProgramReady(id string) bool {
	p := w.importedAssistRoutes[id].program
	return p != nil && p.Unavailable == "" && w.aiActors.scripts[id] == p
}

func (w *World) residentSOTCWalk(e *entity, step int) proto.AssistScript {
	if step < 2 || step > 12 || w.aiActors.activeScriptTrials >= 6 || !nearSOT(e, sotStops[0][step-1], 4) || !w.sotCPathReady(step) {
		return proto.AssistScript{}
	}
	if step == 9 && (w.sotFlightSlot(e, 0, 9) >= 0 || !w.sotBridgeCanPass(e)) || step == 6 && !sotBattle.ready(w, e) || step == 10 && w.sotThief() == nil || step == 11 && w.sotWellGate(e) == nil {
		return proto.AssistScript{}
	}
	return proto.AssistScript{ID: sotCWalkQuest(step), Title: w.aiActors.scripts[sotCWalks[step]].Title}
}

// Some imported routes can also be started as standalone guides. Only
// a resident that entered a C leg with that stone owes a C continuation.
func sotCWalkStep(id string) int {
	if sotCDetourRoute(id) {
		return 9
	}
	if id == "" {
		return 0
	}
	for i, walk := range sotCWalks {
		if walk == id {
			return i
		}
	}
	return 0
}

func sotCHolds(e *entity, step int) bool {
	b, n := sotProgress(e)
	return b == 0 && n == step && e.party == nil && e.bus == nil && !residentHasFreight(e)
}

const sotCClinic = sotPrefix + "C-9-clinic"

func (w *World) sotCClinicNurse() *entity {
	for _, n := range w.floors[1205] {
		if n.npc != nil && !n.hidden() && n.x == 13 && n.y == 7 && n.npc.Function == "WindowHealer" && n.name == "柯尔克的护士" && n.npc.Source == "genout/shop_m.create" {
			level, hp, mp := healerRates(n)
			if level != 10 || hp != 1.5 || mp != 3 {
				return nil
			}
			return n
		}
	}
	return nil
}

// C6 can leave an otherwise ready resident too hurt to challenge the
// bridge guard. Rejoin the previous checker using Kuruku's own hospital.
func (w *World) sotCTreatment(e, n *entity) (health, pets bool) {
	if n == nil {
		return false, false
	}
	hp, _ := w.maxHPMP(e)
	// Pet recovery is free even when the resident cannot pay for HP.
	pet := w.petAt(e, e.pets.Battle)
	pets = pet != nil && pet.HP*10 < w.petMaxHP(pet)*9
	health = e.char.HP >= 0 && e.char.HP*10 < hp*9 && healerCost(e, n, true, false) <= e.char.Gold-e.aiActor.resident.credit.Principal
	return
}

func (w *World) sotCClinicAvailable(e *entity) bool {
	if e.floor == 1205 {
		return true
	}
	if e.floor != 1200 || w.sotFlightSlot(e, 0, 9) >= 0 {
		return false
	}
	if w.sotBridgeCanPass(e) {
		return !nearSOT(e, sotStops[0][8], 4)
	}
	health, pets := w.sotCTreatment(e, w.sotCClinicNurse())
	return health || pets
}

func (w *World) stepSOTCClinic(e *entity) bool {
	r := e.aiActor.resident
	if e.floor == 1200 && w.sotBridgeCanPass(e) {
		goal := aiWaypoint{x: 85, y: 96}
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, 160)) == 0 {
			return false
		}
		e.aiActor.goal = "回到柯尔克检查站继续环岛"
		w.walkAIResident(e, goal)
		if nearSOT(e, sotStops[0][8], 4) {
			r.intent.Until, r.nextIntent = w.now(), w.now()
		}
		return true
	}
	if e.floor == 1205 {
		n := w.sotCClinicNurse()
		if health, pets := w.sotCTreatment(e, n); !w.sotBridgeCanPass(e) && (health || pets) {
			goal := residentCounter(n)
			if goal.reached(e.x, e.y) {
				w.residentClinicAt(e, n, health, false)
				return true
			}
			if len(w.aiResidentPath(e, goal)) > 0 {
				w.walkAIResident(e, goal)
				return true
			}
		}
		return w.walkPublicResidentExit(e, aiWaypoint{x: 10, y: 16, exitFloor: 1200}, "离开柯尔克医院")
	}
	return e.floor == 1200 && w.walkPublicResidentExit(e, aiWaypoint{x: 61, y: 50, exitFloor: 1205}, "挑战愿藏前先去柯尔克医院")
}

const sotCReserveBuy = sotPrefix + "C-1-buy"

// A returning northern traveller can finance one prize ticket in Samugir
// after registration. An unrelated resident still needs a ticket in hand.
func (w *World) northCReserve(e *entity) bool {
	r := e.aiActor.resident
	if !w.northAbuStage(e) || !e.eventDone(2) || !w.hasItem(e, 2415) || !w.now().Before(r.lastScriptUntil) || w.hasItem(e, 13061) {
		return false
	}
	// Starting the shared signup replaces lastScript before the NPC recheck.
	registering := r.sharedAssist != nil && r.sharedAssist.id == sotCSignup && r.sharedAssist.entity == e && r.sharedAssist.task == e.assistTask
	if !(r.lastScript == abuToMarina && e.floor == 2000 || e.floor == 1000 && (r.lastScript == sotApproach || registering)) {
		return false
	}
	return w.residentDiscretionaryGold(e) >= sotReturnPrice && w.sotReplacement(e, sotShop(1, 1000)).shop != nil && !w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sotCReserveBuy})
}

func (w *World) sotCPrizeHint(e *entity) string {
	if w.sotFeather(e, sotFlights[[2]int{0, 13}]) >= 0 {
		return "已有萨村羽毛，留一张供第十二站后返村领奖。"
	}
	if w.sotReturnOffer(e).shop != nil {
		return "可选「补购返程羽毛」，花 2000 石币备一张萨村单人羽毛供第十二站后领奖。"
	}
	return "第十二站后需返回萨村领奖，出发前核对萨村羽毛或自行安排返程。"
}
