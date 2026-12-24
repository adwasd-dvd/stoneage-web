package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/data"
)

const (
	angelChinuiAirport  = 6000
	angelMirandaAirport = 5543
	angelPolaris        = 5540
	angelEdenAirport    = 5579
	angelEdenTown       = 7000
	earthInn            = 7119
	earthClinic         = 7120
	earthGearShop       = 7117
)

func residentAngelEdenFloor(floor int) bool {
	switch floor {
	case angelEdenTown, earthEdenInnShop, 700, 701, 707, 708, 60001, 60002, 60003, 60004,
		7100, 7105, 7111, earthInn, earthClinic, earthGearShop, earthWarriors, earthKitchen, earthIsland, earthBossFloor, 159:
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
			if !w.canAffordResidentAngelFlights(e, legs...) {
				return false
			}
			if inEden && e.aiActor.angelJourney && !e.eventDone(earthMeal) {
				want := fmt.Sprintf("feather:%d", fishingVillage)
				if _, item := w.residentScriptNamedItem(e, want); item == nil {
					offer := w.residentFeatherOffer(e, e.floor, want, w.residentDiscretionaryGold(e))
					if offer.shop != nil && w.buyResidentAngelItem(e, offer.shop, offer.good, "准备往返地城的渔村羽毛") {
						return true
					}
				}
			}
			return w.boardResidentAngelFlight(e, angelChinuiAirport)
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

// Record at the original inn only when the resident already carries its
// admission item or has unlocked this record point on a previous visit.
func (w *World) saveResidentEarthRecord(e *entity) bool {
	if !residentAngelEdenFloor(e.floor) || residentAngelEdenFloor(w.elderPos(e).Floor) {
		return false
	}
	for _, keeper := range w.floors[earthInn] {
		if keeper.npc == nil || keeper.npc.Function != "SavePoint" || keeper.hidden() {
			continue
		}
		id, ok := savePointArg(keeper)
		if !ok || w.game.Elders[id].Floor != earthInn {
			continue
		}
		if !savePointFlag(e, id) {
			if _, ok := w.savePointItems(e, keeper.npc.Arg); !ok {
				continue
			}
		}
		const title = "到地城旅馆登记记录点"
		if e.floor != earthInn {
			return w.travelResidentEarthMission(e, earthInn, title)
		}
		e.aiActor.goal = "精灵召唤 · " + title
		if chebyshev(e, keeper) > 1 {
			return w.walkResidentAngel(e, aiWaypoint{x: keeper.x, y: keeper.y, radius: 1})
		}
		w.talkNPC(e, keeper)
		defer func() { e.window = nil }()
		if win := e.window; win != nil && win.npc == keeper.id && win.seq == seqSavePoint && win.buttons&BtnYes != 0 {
			w.npcWindowReply(e.id, keeper.id, win.seq, BtnYes, "")
		}
		if e.char.Elder == id {
			w.recordAIProfile(e.aiActor, "赶路", "已按地城旅馆原生规则登记记录点")
			w.saveAIActor(e)
			return true
		}
		return false
	}
	return false
}

func residentEarthClinicTown(floor int) bool {
	switch floor {
	case earthCity, 7105, 7111, earthInn, earthClinic:
		return true
	}
	return false
}

func (w *World) retainResidentEarthClinicParty(e *entity, now time.Time) bool {
	p, r := e.aiActor, e.aiActor.resident
	if !p.angelJourney || !r.returning || !e.eventNow(earthHunt) || !residentOwnTeam(e) {
		return false
	}
	if residentEarthClinicTown(e.floor) {
		return now.Before(r.residentTeamUntil)
	}
	if (e.floor == earthIsland || e.floor == earthApproach) && w.elderPos(e).Floor == earthInn && w.returnHome(e) {
		r.residentTeamUntil = now.Add(5 * time.Minute)
		w.recordAIProfile(p, "补给", "队伍一起返回塔耳塔的原生记录点治疗")
		w.saveAIActor(e)
		return true
	}
	return false
}

func (w *World) stepResidentAngelClinic(e *entity) bool {
	p, r := e.aiActor, e.aiActor.resident
	clinicParty := e.party != nil && e.eventNow(earthHunt) && residentOwnTeam(e) && residentEarthClinicTown(e.floor)
	if !p.angelJourney || !r.returning || !residentAngelEdenFloor(e.floor) || e.party != nil && !clinicParty ||
		e.busy() || r.script != nil || e.window != nil {
		return false
	}
	p.angelCombat = angelTransit
	// Solo hunters can use the same registered inn as a returning team.
	// Keep the walking route for cargo, protected items and foreign inns.
	if e.party == nil && e.eventNow(earthHunt) && (e.floor == earthIsland || e.floor == earthApproach) {
		if home, block := w.checkReturnHome(e); home.Floor == earthInn && block == returnHomeAllowed && w.returnHome(e) {
			w.recordAIProfile(p, "补给", "独自返回塔耳塔的原生记录点治疗")
			w.saveAIActor(e)
			return true
		}
	}
	const title = "去塔耳塔医者处补给"
	if e.floor != earthClinic {
		acted := w.travelResidentEarthMission(e, earthClinic, title)
		if !acted {
			p.angelCombat = angelOrdinaryCombat
		}
		return acted
	}
	for _, n := range w.floors[earthClinic] {
		if n.npc == nil || n.npc.Function != "WindowHealer" || n.hidden() {
			continue
		}
		p.goal = "精灵召唤 · " + title
		rangeLimit := min(2, healerRange(n))
		if chebyshev(e, n) > rangeLimit {
			acted := w.walkResidentAngel(e, aiWaypoint{x: n.x, y: n.y, radius: rangeLimit})
			if !acted {
				p.angelCombat = angelOrdinaryCombat
			}
			return acted
		}
		w.residentClinic(e)
		if w.residentEarthNeedsTreatment(e) {
			break
		}
		if clinicParty {
			for _, peer := range e.party.slots[1:] {
				if peer == nil || !w.residentEarthNeedsTreatment(peer) {
					continue
				}
				if peer.aiActor.resident != nil && peer.floor == e.floor {
					if chebyshev(peer, n) > rangeLimit && w.gatherResidentClinicParty(e, n, rangeLimit) {
						return true
					}
					if nearDialogueNPC(peer, n) && chebyshev(peer, n) <= healerRange(n) {
						w.residentClinic(peer)
					}
				}
				if w.residentEarthNeedsTreatment(peer) {
					w.releaseCompanion(peer.aiActor)
				}
			}
			r.residentTeamUntil = w.now().Add(5 * time.Minute)
			r.residentTeamTravelUntil = w.now().Add(30 * time.Minute)
		}
		r.returning, r.defeats = false, 0
		p.nextAngelHandoff = w.now()
		w.recordAIProfile(p, "补给", "在塔耳塔治疗后继续精灵召唤")
		w.saveAIActor(e)
		return true
	}
	p.angelCombat = angelOrdinaryCombat
	return false
}

// Pull the trailing members into the healer's actual range with a normal step.
func (w *World) gatherResidentClinicParty(leader, healer *entity, radius int) bool {
	x, y := leader.x, leader.y
	for dir, step := range MOVE {
		nx, ny := x+step[0], y+step[1]
		if max(abs(nx-healer.x), abs(ny-healer.y)) <= radius && w.residentWalkable(leader, nx, ny) {
			w.movePlayer(leader, x, y, dir)
			return leader.x != x || leader.y != y
		}
	}
	return false
}

func (w *World) residentEarthNeedsTreatment(e *entity) bool {
	hp, _ := w.maxHPMP(e)
	pet := w.petAt(e, e.pets.Battle)
	return decisionHP(e.char.HP, hp) < 80 || pet != nil && pet.HP*4 < w.petMaxHP(pet)*3
}

// Prepare in the city before heading back out across the long field route.
func (w *World) prepareResidentEarthHunt(e *entity) bool {
	switch e.floor {
	case 7100, 7105, 7111, earthInn, earthClinic, earthGearShop, earthWarriors:
	default:
		return false
	}
	if e.inv[data.SlotArm] == nil || e.inv[data.SlotBody] == nil {
		var shops []*entity
		for _, n := range w.floors[earthGearShop] {
			shops = append(shops, n)
		}
		if offer := w.residentEquipmentPurchase(e, shops); offer.shop != nil && fillsResidentBasicGear(e, offer.good.def) {
			const title = "在塔耳塔补齐武器和防具"
			e.aiActor.goal = "精灵召唤 · " + title
			switch {
			case e.floor != earthGearShop:
				if w.travelResidentEarthMission(e, earthGearShop, title) {
					return true
				}
			case !residentCounter(offer.shop).reached(e.x, e.y):
				if w.walkResidentAngel(e, residentCounter(offer.shop)) {
					return true
				}
			default:
				if w.upgradeResidentEquipment(e, []*entity{offer.shop}) {
					return true
				}
			}
		}
	}
	if w.freeBagSlots(e) < 4 {
		return false
	}
	hp, _ := w.maxHPMP(e)
	reserve := 0
	for _, it := range e.inv[data.EquipSlots:] {
		if heal := residentEarthHuntMedicine(w.itemDef(it)); heal > 0 {
			reserve += heal * it.count()
		}
	}
	if reserve >= min(1600, 2*hp) {
		return false
	}
	budget := w.residentDiscretionaryGold(e)
	var best residentSupplyPurchase
	for _, n := range w.floors[earthClinic] {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) ||
			!slices.Contains(n.npc.Args, "file:add80/genout/ss_7120_13_4") {
			continue
		}
		for _, good := range w.npcShopGoods(n) {
			heal := residentEarthHuntMedicine(good.def)
			if heal == 0 || good.price <= 0 || good.price > budget || good.fame > e.char.Fame ||
				best.shop != nil && heal <= residentEarthHuntMedicine(best.good.def) {
				continue
			}
			best = residentSupplyPurchase{n, good, 1}
		}
	}
	if best.shop == nil {
		return false
	}
	const title = "在塔耳塔备好出征药品"
	if e.floor != earthClinic {
		return w.travelResidentEarthMission(e, earthClinic, title)
	}
	return w.buyResidentAngelItem(e, best.shop, best.good, title)
}

func residentEarthHuntMedicine(def *data.ItemDef) int {
	if def == nil || def.UseFunc != "ITEM_useRecovery" || def.Field == 1 || def.Field == 2 ||
		isEarthQuestDish(def.ID) {
		return 0
	}
	return argNum(def.Argument, "体", 0)
}
