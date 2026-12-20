package world

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

type kinzoTrip struct {
	north, road, id, destination string
	level, y, floor              int
}

var kinzoTrips = []kinzoTrip{
	{"s2-55fcabfba6d3", "s2-e61e5ff2e4b8-w2134", "mm-kinzo-35", "拉多拉回廊", 35, 510, 20301},
	{"s2-c51875862d9a", "s2-b6523c8aa9d5-w1615", "mm-kinzo-40", "乌鲁力", 40, 511, 3300},
}

// Share immutable walking instructions, keeping ordinary transport independent
// of pet selection and the arrival conversation.
func withKinzoScenery(programs []*activities.Script) []*activities.Script {
	for _, trip := range kinzoTrips {
		var road *activities.Script
		for _, p := range programs {
			if p.ID == trip.id {
				road = nil
				break
			}
			if p.ID == trip.road {
				road = p
			}
		}
		if road == nil || road.Category != "交通" || road.Floor != 200 ||
			road.Anchor != (activities.Point{479, trip.y}) || road.Contract == nil || road.Contract.Produces.At == nil ||
			road.Contract.Produces.At.Floor != trip.floor || road.Unavailable != "" {
			continue
		}
		p := *road
		p.ID, p.Aliases, p.Category = trip.id, nil, "宠物培养"
		p.Folder = "玛蕾菲雅 › 带MM看风景脚本"
		p.Title = fmt.Sprintf("MM · %d级（近藏桥南到%s） · 到景点", trip.level, trip.destination)
		p.Purpose = fmt.Sprintf("过桥后从地图 200（479，%d）出发，仅带路到%s。", trip.y, trip.destination)
		programs = append(programs, &p)
	}
	return programs
}

func kinzoLevel(id string) int {
	for _, trip := range kinzoTrips {
		if trip.id == id {
			return trip.level
		}
	}
	return 0
}

func kinzoWrongBank(e *entity, id string) bool {
	return kinzoLevel(id) != 0 && (e.floor != 200 || e.y <= 507)
}

const kinzoStart = "请先过近藏桥，在桥南起点单独启动看风景后半程。"

func (w *World) kinzoHandoff(id string) string {
	for _, trip := range kinzoTrips {
		if id != trip.north {
			continue
		}
		text := "这里只到桥北，尚未看风景。近藏在场时面南对话，打赢再过桥。"
		if d := w.importedAssistRoutes[trip.id]; d.program != nil {
			text += fmt.Sprintf("到桥南（479，%d）后选择「%s」。", trip.y, d.program.Title)
		}
		return text
	}
	return ""
}

var kinzoBattle = &sceneryBattle{
	floor: 200, approach: activities.Point{479, 506}, point: activities.Point{479, 507},
	name: "想成为山贼的近藏", prompt: "面向南方与近藏（479，507）对话，打赢后点继续。太阳神首饰不能代替挑战。",
	wait: "近藏仍在守桥，请先治疗、检查战宠和补给。", foes: []string{"440", "441"},
}

func (k kinzoTrip) fullID() string { return k.id + "-jaja" }
func kinzoCrossing(id string) int {
	for _, k := range kinzoTrips {
		if k.fullID() == id {
			return k.level
		}
	}
	return 0
}

// Keep the two original walks addressable. The guard's own tile is a
// mandatory waypoint, so both executors stop before an occupied bridge.
func (w *World) withKinzoCrossings(programs []*activities.Script) []*activities.Script {
	for _, k := range kinzoTrips {
		var north, south *activities.Script
		duplicate := false
		for _, p := range programs {
			switch p.ID {
			case k.north:
				north = p
			case k.id:
				south = p
			}
			if p.ID == k.fullID() || slices.Contains(p.Aliases, k.fullID()) {
				duplicate = true
			}
		}
		if duplicate || north == nil || south == nil || north.Unavailable != "" || south.Unavailable != "" ||
			north.Floor != 3000 || north.Contract == nil || north.Contract.Produces.At == nil ||
			north.Contract.Produces.At.Floor != 200 || north.Contract.Produces.At.Anchor != kinzoBattle.approach ||
			south.Floor != 200 || south.Anchor != (activities.Point{479, k.y}) || south.Contract == nil ||
			south.Contract.Produces.At == nil || south.Contract.Produces.At.Floor != k.floor {
			continue
		}
		if n := len(north.Code); n < 2 || !slices.Equal(north.Code[n-1], []string{"end"}) ||
			!slices.Equal(north.Code[n-2], []string{"walkpos", "479", "506"}) || len(south.Code) < 3 ||
			!slices.Equal(south.Code[0], []string{"waitmap", "200", "3"}) {
			continue
		}
		p := *north
		p.ID, p.Aliases, p.SourceLines = k.fullID(), nil, nil
		p.Title = fmt.Sprintf("MM · %d级（加加村经近藏桥到%s）", k.level, k.destination)
		p.Purpose = "经近藏桥去" + k.destination + "。近藏在场时需挑战，打赢后继续。"
		p.Code = append(slices.Clone(north.Code[:len(north.Code)-1]), []string{"walkpos", "479", "507"}, []string{"walkpos", "479", "508"})
		p.Code = append(p.Code, south.Code[1:]...)
		c := *north.Contract
		c.Produces = south.Contract.Produces
		c.Evidence = p.Purpose
		p.Contract = &c
		if route, err := w.compileScript2Route(&p, nil); err == nil && route.Destination.Floor == k.floor && route.Destination.At == c.Produces.At.Anchor && route.TravelBudget == 0 {
			programs = append(programs, &p)
		}
	}
	return programs
}

// Re-evaluate the bank and pet after a restart. The walk south of the
// bridge does not require a second fight, even after the NPC respawns.
func (w *World) residentKinzoLeg(e *entity) (*Pet, string) {
	if e.floor != 3000 && e.floor != 200 {
		return nil, ""
	}
	for _, k := range kinzoTrips {
		pick := w.pickSceneryPet(e, k.level, k.floor, true)
		if pick.pet == nil {
			continue
		}
		id, from := k.fullID(), 3000
		if e.floor == 200 && e.y > 507 {
			id, from = k.id, 200
		}
		if !w.marefiaRouteReady(e, id, from, k.floor) {
			continue
		}
		d := w.importedAssistRoutes[id]
		if !w.residentScriptReadyWithSpace(e, d.program, 0) {
			continue
		}
		if e.floor == 200 {
			if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); !ok {
				continue
			}
		} else if w.residentScriptStartDistance(e, aiWaypoint{x: d.program.Anchor[0], y: d.program.Anchor[1]}) < 0 {
			continue
		}
		return pick.pet, id
	}
	return nil, ""
}

// A high level alone does not make an unbuilt resident ready for the pair.
// Estimate native retaliation at the maximum levels without consuming combat RNG.
func (w *World) kinzoFightReady(e *entity) bool {
	return w.bridgeFightReady(e, kinzoBattle.foes)
}
func (w *World) bridgeFightReady(e *entity, enemies []string) bool {
	rng := rand.New(rand.NewPCG(440, 441))
	bd := w.game.Battle
	var foes []*battle.Fighter
	for _, id := range enemies {
		enemy := bd.Enemies[scriptNumber(id)]
		if enemy == nil || bd.Temps[enemy.TempNo] == nil {
			return false
		}
		spec := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: enemy.LvMax}
		foes = append(foes, battle.NewEnemy(spec, battle.EnemySlot(len(foes)), bd.Skills, rng))
	}
	probe := *e
	slot := e.pets.Battle
	bag, pet := *e.pets, *e.pets.Pets[slot]
	bag.Pets[slot], probe.pets = &pet, &bag
	_, lethal := residentCaptureFightPressure(battle.New(rng), w.playerFighter(&probe, 0), w.petFighter(&probe, slot, 5), foes)
	return !lethal
}

const kinzoAdvice = "从加加村出发，到地图 200（479，506）面南。近藏在场须先打赢，已过桥可从南岸继续。"

func kinzoDestination(level, floor int) bool {
	for _, k := range kinzoTrips {
		if level == k.level && floor == k.floor {
			return true
		}
	}
	return false
}

const mmKinzoFeather = "mm-kinzo-from-kel"

// Score the actual Jaja walk at the projected landing, including guard
// strength, recent losses and a reachable first step. Never use a Kalu ticket.
func (w *World) residentKinzoDeparture(e *entity) *Pet {
	_, m, block := journeyPet(e)
	if block != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || m.Level != m.LimitLevel || (m.Level != 35 && m.Level != 40) {
		return nil
	}
	ticket := w.jajaFeather(e)
	if w.kelFlightBlocked(e) || ticket < 0 || !w.aiWalkable(3000, 94, 97) {
		return nil
	}
	if !w.residentBattlePetAvailable(e, e.pets.Battle) || w.petAt(e, e.pets.Battle) == m {
		return nil
	}
	// Validate the state after landing, including the ticket just consumed.
	at := afterPracticeFlight(e, ticket, 3000, 94, 97)
	pick, leg := w.residentKinzoLeg(&at)
	if pick != m || kinzoCrossing(leg) != m.Level {
		return nil
	}
	d := w.importedAssistRoutes[leg]
	if !w.practiceLandingReady(&at, d) {
		return nil
	}
	return m
}
func afterPracticeFlight(e *entity, ticket, f, x, y int) entity {
	at, inv := *e, *e.inv
	at.inv = &inv
	if inv[ticket].count() == 1 {
		inv[ticket] = nil
	} else {
		left := *inv[ticket]
		left.Pile--
		inv[ticket] = &left
	}
	at.floor, at.x, at.y = f, x, y
	return at
}
func (w *World) practiceLandingReady(at *entity, d residentTrainingDestination) bool {
	if reason, _ := w.script2StartBlock(at, d, false); reason != "" {
		return false
	}
	route := d.script
	if len(route.Steps) == 0 || route.Steps[0].Floor != at.floor || !w.residentPathReaches(at, nativeRouteWaypoint(route.Steps[0]), 50) {
		return false
	}
	return true
}

// Only use carried recovery items if a healthy team could actually depart.
func (w *World) prepareKinzoCrossing(e *entity, m *Pet) bool {
	if m == nil || m.Level != m.LimitLevel || (m.Level != 35 && m.Level != 40) || e.char.HP == 0 || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.residentReadyForDangerRetry(e) {
		return false
	}
	at := w.healthyKinzoTeam(e)
	if p, leg := w.residentMarefiaLeg(&at); leg != mmKinzoFeather || p != m {
		return false
	}
	return w.recoverSceneryTeam(e)
}

// Match the two points for limited bag space in residentMarketValue.
// Only a funded, supplied practice trip can compete with selling the loot.
func (w *World) kinzoContinuity(e *entity, bid residentBid, state residentDecisionState) (residentScoreFactor, bool) {
	if (e.floor != 10103 && !mmTrainingFloor(e.floor)) || bid.trainee == nil || state.FreeBag >= 5 || state.Spendable < state.Reserve || state.ReviewShortfall > 0 || w.residentCashShortfall(e) > 0 {
		return residentScoreFactor{}, false
	}
	if (bid.marefiaLeg == mmKinzoFeather || fordTicketLeg(bid.marefiaLeg) != nil) && bid.practiceFeather != nil && bid.practiceFeather.count() == 1 {
		return residentScoreFactor{"使用回程羽毛可腾出一个背包空位", 2}, true
	}
	if bid.marefiaLeg == "" && (kelReturnStage(e, bid.trainee) && w.jajaFeather(e) >= 0 || fordTraining(e, bid.trainee) && practiceTripFor(bid.trainee.LimitLevel).ticket(w, e) >= 0) && e.aiActor.resident.practicePet == bid.trainee && !w.kelFlightBlocked(e) && w.residentRecoverySlotFor(e, true, false, 1) >= 0 {
		return residentScoreFactor{"有药和回程羽毛，继续当前 MM 陪练可省去往返", 2}, true
	}
	return residentScoreFactor{}, false
}

// Project only health. Never modify the real team or spend a ration until
// the same guard, quest and combat checks pass with the projected team.
func (w *World) healthyKinzoTeam(e *entity) entity {
	at, bag := *e, *e.pets
	pet := *bag.Pets[bag.Battle]
	pet.HP = w.petMaxHP(&pet)
	bag.Pets[bag.Battle] = &pet
	at.pets = &bag
	at.char.HP, _ = w.maxHPMP(e)
	return at
}

func (w *World) recoverAtSceneryGuard(e, guard *entity, program *activities.Script, b *sceneryBattle) bool {
	if b == kinzoBattle && w.switchKinzoAtGuard(e, guard, program) {
		return true
	}
	level := kinzoCrossing(program.ID)
	if b == mineBattle && program.ID == mineSceneryID {
		level = sceneryLevel(program.ID)
	} else if b != kinzoBattle {
		return false
	}
	if level == 0 || e.aiActor.owner != nil || e.aiActor.resident == nil || e.party != nil || e.busy() || e.window != nil || e.char.HP == 0 || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.residentReadyForDangerRetry(e) {
		return false
	}
	if !slices.Equal(enemyNo(guard.npc.Arg, 64), b.foes) || !b.validVictory(guard) {
		return false
	}
	at := w.healthyKinzoTeam(e)
	d := w.importedAssistRoutes[program.ID]
	if w.pickSceneryPet(e, level, d.floor, true).pet == nil || !w.residentSceneryReady(&at, program, level) {
		return false
	}
	return w.recoverSceneryTeam(e)
}
