package world

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

const (
	earthAngelMission = 1
	earthReport       = 224
	earthMeal         = 225
	earthHunt         = 226
	earthFang         = 2890
	earthTrophy       = 2894
	earthAccessShell  = 2414
	earthCity         = 7100
	earthApproach     = 708
	earthIsland       = 150
	earthFangArea     = 1082
	earthFangEnemy    = 2516
	earthBossFloor    = 158
	earthKitchen      = 7130
	earthEdenInnShop  = 7012
	earthLunchSet     = 12742
	earthWarriors     = 7129
	angelRewardFloor  = 1000
)

type residentAngelCombat uint8

const (
	angelOrdinaryCombat residentAngelCombat = iota
	angelTransit
	angelFangHunt
)

type residentAngelVisit struct {
	title, action, file, phase string
	floor, event               int
}

var (
	earthKuga = residentAngelVisit{file: "file:add80/eden2/fight/fight-kuga", floor: earthKitchen, action: "exchange"}
	earthCarf = residentAngelVisit{file: "file:add80/eden2/fight/fight-carf", floor: earthWarriors, action: "exchange"}
)

func (w *World) stepResidentAngelJourney(e *entity) bool {
	p := e.aiActor
	now := w.now()
	if !p.angelJourney || now.Before(p.nextAngelHandoff) || p.resident.returning ||
		p.resident.script != nil || e.busy() || e.window != nil || residentHasFreight(e) {
		return false
	}
	// Own parties can use the native route between the safe city and the
	// cave. All other quest phases keep their existing individual control.
	huntTeam := e.party != nil && residentOwnTeam(e) && e.eventNow(earthHunt) &&
		(residentEarthClinicTown(e.floor) || e.floor == earthApproach || e.floor == earthIsland)
	if e.party != nil && !huntTeam {
		return false
	}
	p.nextAngelHandoff = now.Add(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, e.angelMissionActor())
	if err != nil {
		w.log.Warn("读取居民勇者任务失败", "err", err)
		return false
	}
	p.angelCombat = angelTransit
	var acted bool
	switch {
	case m.State == store.AngelMissionHeroComplete:
		claimed := m.HeroClaimed
		if m.Angel() == e.angelMissionActor() {
			claimed = m.AngelClaimed
		}
		if claimed {
			p.angelJourney, p.angelCombat = false, angelOrdinaryCombat
			return false
		}
		acted = w.visitResidentAngelNPC(e, residentAngelVisit{
			title: "前往萨姆吉尔领取精灵召唤奖励", action: "reward", floor: angelRewardFloor, file: "file:sa75/angel/angelitem",
		})
	case m.State == store.AngelMissionActive && m.Mission == earthAngelMission && m.Hero() == e.angelMissionActor():
		if residentHeroTokenSlot(e, m.ID) >= 0 {
			if huntTeam {
				// The party is managed by this resident. Release it through
				// the standard party path before resuming the solo handoff.
				if w.countItem(e, earthFang) >= 5 || w.hasItem(e, earthTrophy) {
					w.leaveParty(e, true)
					return true
				}
				if e.eventDone(earthReport) && e.eventDone(earthMeal) && w.hasItem(e, earthAccessShell) {
					acted = w.huntResidentEarthFangs(e)
				}
			} else {
				acted = w.stepResidentEarthMission(e)
			}
		}
	default:
		p.angelJourney, p.angelCombat = false, angelOrdinaryCombat
		return false
	}
	if acted {
		// Keep the active route between native actions, including when the
		// idle-world scheduler can otherwise run the next behavior early.
		if p.nextStep.Before(p.nextAngelHandoff) {
			p.nextStep = p.nextAngelHandoff
		}
		return true
	}
	// When the route, funds or supplies are unavailable, let regular behavior
	// proceed until the next attempt rather than pinning the resident in place.
	p.nextAngelHandoff = now.Add(20 * time.Second)
	p.angelCombat = angelOrdinaryCombat
	return false
}

func (w *World) stepResidentEarthMission(e *entity) bool {
	visit := func(target residentAngelVisit, title, phase string, event int) bool {
		target.title, target.phase, target.event = title, phase, event
		return w.visitResidentAngelNPC(e, target)
	}
	if (e.floor == angelEdenTown || e.floor == earthEdenInnShop) && !e.eventDone(earthMeal) &&
		!w.hasItem(e, earthLunchSet) && w.buyResidentEarthLunch(e) {
		return true
	}
	switch {
	case !e.eventDone(earthReport):
		if e.eventNow(earthReport) {
			return visit(earthCarf, "向卡尔夫转达古瓜的发现", "submit", earthReport)
		}
		return visit(earthKuga, "向古瓜打听地城的异状", "accept", earthReport)
	case !e.eventDone(earthMeal):
		if !e.eventNow(earthMeal) {
			return visit(earthKuga, "接古瓜的料理委托", "accept", earthMeal)
		}
		if !w.hasItem(e, earthLunchSet) && w.buyResidentEarthLunch(e) {
			return true
		}
		if recipe := w.residentEarthRecipe(e); recipe != nil {
			if w.saveResidentEarthRecord(e) {
				return true
			}
			return w.stockResidentEarthIngredients(e) || w.prepareResidentEarthDish(e, recipe)
		}
		return visit(earthKuga, "向古瓜交付五道料理", "submit", earthMeal)
	case !e.eventNow(earthHunt):
		return visit(earthCarf, "向卡尔夫询问怪兽栖息地", "accept", earthHunt)
	case w.countItem(e, earthTrophy) > 0:
		return visit(earthCarf, "向卡尔夫交付地系头目战利品", "submit", earthHunt)
	case !w.hasItem(e, earthAccessShell):
		if !e.eventDone(6) && w.pursueResidentActivity(e, "goaya") {
			return true
		}
		e.aiActor.goal = "精灵召唤 · 需要不可思议的贝壳"
		return false
	case w.countItem(e, earthFang) < 5:
		return w.prepareResidentEarthHunt(e) || w.huntResidentEarthFangs(e)
	case e.floor != earthBossFloor:
		return w.visitResidentAngelNPC(e, residentAngelVisit{
			title: "请古斯特放行", action: "gate", floor: earthIsland, file: "file:add80/sa75/angel/earth_10_6.arg",
		})
	default:
		return w.visitResidentAngelNPC(e, residentAngelVisit{
			title: "挑战地龙蜥头目", action: "battle", floor: earthBossFloor, file: "file:add80/sa75/angel/earth.arg",
		})
	}
}

func (w *World) residentAngelNPC(floor int, file string) *entity {
	var n *entity
	for _, candidate := range w.floors[floor] {
		if candidate.npc != nil && !candidate.hidden() && slices.Contains(candidate.npc.Args, file) {
			if n == nil || candidate.id < n.id {
				n = candidate
			}
		}
	}
	return n
}

func (w *World) visitResidentAngelNPC(e *entity, visit residentAngelVisit) bool {
	if e.floor != visit.floor {
		return w.travelResidentEarthMission(e, visit.floor, visit.title)
	}
	n := w.residentAngelNPC(e.floor, visit.file)
	if n == nil {
		return false
	}
	e.aiActor.goal = "精灵召唤 · " + visit.title
	if chebyshev(e, n) > 1 {
		return w.walkResidentAngel(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
	}
	if visit.action == "battle" && (w.residentEarthNeedsTreatment(e) || w.petAt(e, e.pets.Battle) == nil) {
		e.aiActor.resident.returning = true
		return false
	}

	defer func() { e.window = nil }()
	step := activities.Step{Phase: visit.phase, DialogueEvent: visit.event, Target: activities.Route{Action: visit.action}}
	tokensBefore := 0
	if visit.action == "reward" {
		tokensBefore = w.countItem(e, angelTokenID) + w.countItem(e, heroTokenID)
	}
	w.talkNPC(e, n)
	for range 12 {
		win := e.window
		if win == nil || win.npc != n.id {
			break
		}
		button := activityReply(step, visit.event, win)
		if visit.action == "reward" || visit.action == "gate" && win.seq == seqNewWarpMan && win.cost < 0 {
			button = win.buttons & BtnYes
		}
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
		if visit.action != "exchange" {
			break
		}
	}
	advanced := visit.event > 0 && (visit.phase == "accept" && e.eventNow(visit.event) || visit.phase == "submit" && e.eventDone(visit.event))
	claimed := visit.action == "reward" && w.countItem(e, angelTokenID)+w.countItem(e, heroTokenID) < tokensBefore
	if advanced || claimed {
		w.recordAIProfile(e.aiActor, "精灵召唤", visit.title)
		w.saveAIActor(e)
	}
	return e.fight != nil || e.floor != visit.floor || advanced || claimed
}

func (w *World) walkResidentAngel(e *entity, goal aiWaypoint) bool {
	if !w.planResidentAngelWalk(e, goal) {
		return false
	}
	x, y, floor := e.x, e.y, e.floor
	w.walkAIResident(e, goal)
	return x != e.x || y != e.y || floor != e.floor
}

func (w *World) planResidentAngelWalk(e *entity, goal aiWaypoint) bool {
	if goal.reached(e.x, e.y) {
		return true
	}
	r := e.aiActor.resident
	if r.destination == goal && r.pathFloor == e.floor && r.pathX == e.x && r.pathY == e.y && len(r.path) > 0 {
		return true
	}
	// Named outdoor quest legs may cross most of a map. Reuse the planned
	// path for regular movement and leave the routine training budget alone.
	budget := 22000
	if e.floor == angelPolaris || e.floor == fishingOutskirts {
		if f := w.game.Floors[e.floor]; f != nil {
			budget = max(budget, f.W*f.H)
		}
	} else if residentAngelEdenFloor(e.floor) {
		budget = 160000
	}
	path := w.searchAIResidentPathBounded(e, e.x, e.y, goal, 0, budget)
	if len(path) == 0 {
		return false
	}
	r.destination, r.path, r.pathFloor, r.pathX, r.pathY = goal, path, e.floor, e.x, e.y
	return true
}

func (w *World) travelResidentEarthMission(e *entity, target int, title string) bool {
	// These pairs are direct public doors, including the market and skill shops.
	if goal, ok := w.residentAngelWalkExit(e, target); ok {
		e.aiActor.goal = "精灵召唤 · " + title
		return w.walkResidentAngel(e, goal)
	}
	inEden := residentAngelEdenFloor(target)
	toPolaris := target == angelPolaris || target == 5542
	if !inEden && residentAngelEdenFloor(e.floor) {
		destination := 0
		switch target {
		case fishingVillage, 2003, 2009:
			destination = fishingVillage
		case angelRewardFloor, 1003:
			destination = angelRewardFloor
		}
		if destination != 0 && w.useResidentAngelFeather(e, destination, title) {
			return true
		}
	}
	record := w.elderPos(e).Floor
	if record != e.floor && (record == target || inEden && target != earthEdenInnShop && residentAngelEdenFloor(record) && !residentAngelEdenFloor(e.floor)) &&
		w.returnHome(e) {
		e.aiActor.goal = "精灵召唤 · " + title
		return true
	}
	if w.travelResidentAngelAir(e, inEden, toPolaris, title) {
		return true
	}
	eastbound := inEden && target != earthEdenInnShop
	var next int
	switch e.floor {
	case earthKitchen:
		next = earthWarriors
	case earthWarriors:
		if target == earthKitchen {
			return w.enterResidentEarthKitchen(e, title)
		}
		next = 7105
	case 7105:
		next = 7100
		if target == earthKitchen || target == earthWarriors {
			next = earthWarriors
		}
	case 7100:
		switch target {
		case earthInn:
			next = 7111
		case earthKitchen, earthWarriors, earthClinic, earthGearShop:
			next = 7105
		default:
			next = 708
		}
	case earthClinic, earthGearShop:
		next = 7105
	case 7111, earthInn:
		next = 7100
		if e.floor == earthInn {
			next = 7111
		}
	case 708:
		switch target {
		case earthIsland, earthBossFloor:
			next = earthIsland
		case earthKitchen, earthWarriors, earthInn, earthClinic, earthGearShop:
			next = 7100
		default:
			next = 707
		}
	case 701:
		if inEden {
			next = 708
		}
	case 707:
		if eastbound {
			next = 708
		} else {
			next = 60002
		}
	case 60002:
		if eastbound {
			next = 707
		} else {
			next = 60001
		}
	case 60001:
		if eastbound {
			next = 60002
		} else {
			next = 700
		}
	case 60003:
		if eastbound {
			next = 60004
		} else {
			next = 700
		}
	case 60004:
		if eastbound {
			next = 701
		} else {
			next = 60003
		}
	case 700:
		if eastbound {
			next = 60003
		} else {
			next = 7000
		}
	case earthEdenInnShop:
		next = angelEdenTown
	case angelEdenTown:
		if eastbound {
			next = 700
		}
	case earthIsland, earthBossFloor, 159:
		next = 708
	case 1003, 1006:
		next = 1000
	case 2003, 2009:
		next = 2000
	case 5542, angelMirandaAirport, 5577, 5578:
		next = angelPolaris
	case angelEdenAirport:
		if !inEden {
			next = 5578
		}
	case 100:
		next = fishingVillage
		if target == angelRewardFloor || target == 1003 {
			next = angelRewardFloor
		}
	case angelRewardFloor:
		if inEden || toPolaris || target == 2009 || target == 2003 {
			next = 100
		}
	case fishingVillage:
		if target == 2009 || target == 2003 {
			next = target
		} else if target == angelRewardFloor || target == 1003 {
			next = 100
		}
	case angelPolaris:
		if !inEden && !toPolaris {
			next = angelMirandaAirport
		}
	}
	if next != 0 {
		if goal, ok := w.residentAngelWalkExit(e, next); ok {
			e.aiActor.goal = "精灵召唤 · " + title
			return w.walkResidentAngel(e, goal)
		}
	}
	destination := target
	switch target {
	case earthWarriors, earthKitchen, earthIsland, earthBossFloor, earthInn, earthEdenInnShop:
		// The gold-flight ticket uses the same field-warp backend as
		// feathers. It arrives at the Eden town, before the walking route.
		switch e.floor {
		case fishingVillage, angelChinuiAirport, angelMirandaAirport, angelPolaris, angelEdenAirport, 5577, 5578:
			return false
		}
		if w.travelResidentAngelFeather(e, angelEdenTown, title) {
			return true
		}
		destination = fishingVillage
	case 1003:
		destination = 1000
	case 2003, 2009:
		destination = 2000
	case 5542:
		if e.floor == angelPolaris || e.floor == angelMirandaAirport || e.floor == angelChinuiAirport ||
			e.floor == fishingVillage || e.floor == angelEdenTown {
			return false
		}
		destination = fishingVillage
	}
	return w.travelResidentAngelFeather(e, destination, title)
}

// Prefer a reachable native door. Test ties by tile number so replay choices
// are stable across map iteration order.
func (w *World) residentAngelWalkExit(e *entity, next int) (aiWaypoint, bool) {
	r := e.aiActor.resident
	if goal := r.destination; goal.exitFloor == next && e.floor == r.pathFloor && len(r.path) > 0 {
		return goal, true
	}
	var goals []aiWaypoint
	for _, warp := range w.game.Warps[e.floor] {
		if warp.Free != "" || warp.ToFloor != next {
			continue
		}
		if e.floor == angelEdenTown && next == 700 &&
			(warp.X != 9 || warp.Y < 119 || warp.Y > 122) {
			// Use the west exit into the sector with the bone arch and
			// desert passage. Other town gates land across the terrain.
			continue
		}
		goals = append(goals, aiWaypoint{x: warp.X, y: warp.Y, exitFloor: next})
	}
	slices.SortFunc(goals, func(a, b aiWaypoint) int {
		distance := cmp.Compare(max(abs(e.x-a.x), abs(e.y-a.y)), max(abs(e.x-b.x), abs(e.y-b.y)))
		if distance != 0 {
			return distance
		}
		if a.x != b.x {
			return cmp.Compare(a.x, b.x)
		}
		return cmp.Compare(a.y, b.y)
	})
	for _, goal := range goals {
		if w.planResidentAngelWalk(e, goal) {
			return goal, true
		}
	}
	return aiWaypoint{}, false
}

func (w *World) enterResidentEarthKitchen(e *entity, title string) bool {
	// These steps use the original FREEMORE map event. Choose only the two
	// kitchen entrances, then let normal movement evaluate the conditions.
	f := w.game.Floors[e.floor]
	var via aiWaypoint
	best := 0
	for _, x := range []int{32, 33} {
		const y = 29
		warp, ok := w.game.WarpAt(earthWarriors, x, y)
		if !ok || !strings.HasPrefix(warp.Source, "add80/eden2/fight.create") ||
			!strings.Contains(warp.Free, "TO:7130,10,3") {
			continue
		}
		e.aiActor.goal = "精灵召唤 · " + title
		if !w.game.Tiles.Walkable(f, x, y) || w.blockedByGround(e.floor, x, y) {
			continue
		}
		// A diagonal approach can be adjacent but still blocked at the corner.
		// Choose a reachable final step; movement still evaluates FREEMORE.
		for dir, offset := range MOVE {
			from := aiWaypoint{x: x - offset[0], y: y - offset[1]}
			if !f.In(from.x, from.y) || !w.game.Tiles.ClearStepSides(f, from.x, from.y, x, y) {
				continue
			}
			if from.reached(e.x, e.y) {
				w.movePlayer(e, e.x, e.y, dir)
				return e.floor == earthKitchen
			}
			if length := len(w.aiResidentPath(e, from)); length > 0 && (best == 0 || length < best) {
				via, best = from, length
			}
		}
	}
	return best > 0 && w.walkResidentAngel(e, via)
}

func (w *World) travelResidentAngelFeather(e *entity, target int, title string) bool {
	if e.floor == target || w.game.Floors[target] == nil {
		return false
	}
	if target == 7000 {
		for i, item := range e.inv[data.EquipSlots:] {
			if item == nil || item.ID != 20148 && item.ID != 20593 {
				continue
			}
			if def := w.itemDef(item); def != nil && def.UseFunc == "ITEM_useWarp" {
				e.aiActor.goal = "精灵召唤 · " + title
				w.useWarp(e, data.EquipSlots+i, def)
				return e.floor == target
			}
		}
	}
	wanted := fmt.Sprintf("feather:%d", target)
	if _, item := w.residentScriptNamedItem(e, wanted); item != nil {
		return w.useResidentAngelFeather(e, target, title)
	}
	if offer := w.residentFeatherOffer(e, e.floor, wanted, w.residentDiscretionaryGold(e)); offer.shop != nil {
		return w.buyResidentAngelItem(e, offer.shop, offer.good, title)
	}
	record := w.elderPos(e)
	if record.Floor == target {
		e.aiActor.goal = "精灵召唤 · " + title
		return w.returnHome(e)
	}
	return false
}

func (w *World) useResidentAngelFeather(e *entity, target int, title string) bool {
	wanted := fmt.Sprintf("feather:%d", target)
	if e.floor == target || residentHasFreight(e) || !w.residentScriptUseItem(e, []string{wanted}) || e.floor != target {
		return false
	}
	e.aiActor.goal = "精灵召唤 · " + title
	w.recordResidentTravel(e, e.aiActor.goal)
	return true
}

func (w *World) buyResidentAngelItem(e, shop *entity, good shopGood, title string) bool {
	e.aiActor.goal = "精灵召唤 · " + title
	goal := residentCounter(shop)
	if !goal.reached(e.x, e.y) {
		return w.walkResidentAngel(e, goal)
	}
	w.face(e, shop)
	if !w.shopBuyUnits(e, shop, good, 1, good.price, true) {
		return false
	}
	w.itemsChanged(e)
	return true
}

func (w *World) residentPatrolsEarthFangArea(e *entity) bool {
	if e.floor != earthIsland || !e.eventNow(earthHunt) || e.aiActor.resident.returning || w.game.Battle == nil {
		return false
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	return area != nil && area.Index == earthFangArea
}

func (w *World) residentEarthSoloHuntBlocked(e *entity) bool {
	if w.residentDownBlocked(e, earthFangArea) {
		return true
	}
	// A loadout-only warning has no expiry: it can keep an actor
	// at the clinic forever. Use the existing timed withdrawal or the
	// repeated-down cooldown above, never a permanent training veto.
	sample := e.aiActor.resident.training.known[earthFangArea]
	return w.now().Before(sample.UnsafeUntil) && w.residentRecentTrainingDanger(e, sample)
}

func (w *World) huntResidentEarthFangs(e *entity) bool {
	if e.floor == earthCity && w.game.Battle != nil && !w.residentEarthNeedsTreatment(e) && w.recruitResidentEarthFangPeer(e) {
		return true
	}
	// A clinic visit restores HP, not the strength lost to a bad matchup.
	// Give nearby allies a chance to join first. Hand control back to
	// normal planning while a solo trip still carries the original warning.
	if e.party == nil && residentEarthClinicTown(e.floor) && w.residentEarthSoloHuntBlocked(e) {
		e.aiActor.goal = "精灵召唤 · 洞内战败，先提升战力或结伴"
		return false
	}
	if e.floor != earthIsland {
		return w.travelResidentEarthMission(e, earthIsland, "前往地系怪兽的岛屿")
	}
	if w.residentEarthNeedsTreatment(e) {
		// Ordinary field care triggers below the expedition's departure
		// thresholds. Try the supplies actually carried before a long walk.
		// A party needs the joint clinic trip, and a critically wounded
		// solo hunter must not delay the retreat for a small heal.
		if e.party == nil && !w.belowEncounterHP(e, 65) && w.recoverWithAssist(e, fieldRecovery{healHP: 80, petHP: 75, medicine: true, spirits: true}) {
			return true
		}
		e.aiActor.resident.returning = true
		e.aiActor.goal = "精灵召唤 · 先去塔耳塔治疗再收集地龙蜥的牙"
		return true
	}
	e.aiActor.angelCombat = angelFangHunt
	if w.game.Battle == nil || w.freeBagSlots(e) == 0 {
		return false
	}
	if w.recruitResidentEarthFangPeer(e) {
		return true
	}
	e.aiActor.goal = "精灵召唤 · 走动遇敌收集地龙蜥的牙"
	// The entire island shares the same encounter table. Patrol beside
	// Gust so the fifth fang does not leave us across the maze. Reuse
	// the ordinary path until close, then walk on legal encounter cells.
	if gate := w.residentAngelNPC(earthIsland, "file:add80/sa75/angel/earth_10_6.arg"); gate != nil && chebyshev(e, gate) > 2 {
		goal := aiWaypoint{x: gate.x, y: gate.y, radius: 1}
		if w.planResidentAngelWalk(e, goal) {
			return w.walkResidentAngel(e, goal)
		}
	}
	for dir, step := range MOVE {
		x, y := e.x+step[0], e.y+step[1]
		if area := w.game.Battle.AreaAt(e.floor, x, y); area != nil && area.Index == earthFangArea && w.residentCanStep(e, x, y) {
			w.movePlayer(e, e.x, e.y, dir)
			return e.x == x && e.y == y
		}
	}
	for _, area := range w.game.Battle.Areas {
		if area.Floor != earthIsland || area.Index != earthFangArea {
			continue
		}
		x, y := (area.X1+area.X2)/2, (area.Y1+area.Y2)/2
		for _, offset := range MOVE {
			goal := aiWaypoint{x: x + offset[0], y: y + offset[1]}
			if here := w.game.Battle.AreaAt(e.floor, goal.x, goal.y); here != nil && here.Index == earthFangArea &&
				len(w.aiResidentPath(e, goal)) > 0 {
				return w.walkResidentAngel(e, goal)
			}
		}
	}
	return false
}

// Invite one nearby resident at a time. Use the existing companion party
// path so the same scheduler leads the party and releases its members.
func (w *World) recruitResidentEarthFangPeer(leader *entity) bool {
	if !w.aiActors.adaptiveTraining || leader.party != nil && leader.party.free() < 0 {
		return false
	}
	enemy := w.game.Battle.Enemies[earthFangEnemy]
	if enemy == nil {
		return false
	}
	var peer *entity
	bestDistance, bestLevel := ViewRadius+1, 0
	for _, candidate := range w.floors[leader.floor] {
		distance := chebyshev(leader, candidate)
		if distance > ViewRadius || distance > bestDistance || !residentSupportPeerAvailable(leader, candidate) {
			continue
		}
		hp, _ := w.maxHPMP(candidate)
		pet := w.petAt(candidate, candidate.pets.Battle)
		if decisionHP(candidate.char.HP, hp) < 75 || pet == nil || pet.HP*4 < w.petMaxHP(pet)*3 {
			continue
		}
		level := max(candidate.char.Level, pet.Level)
		if level < enemy.LvMin || distance == bestDistance && (level < bestLevel || level == bestLevel && candidate.id > peer.id) {
			continue
		}
		if distance > 1 && len(w.searchAIResidentPath(leader, leader.x, leader.y,
			aiWaypoint{x: candidate.x, y: candidate.y, radius: 1}, ViewRadius+4)) == 0 {
			continue
		}
		peer, bestDistance, bestLevel = candidate, distance, level
	}
	if peer == nil {
		return false
	}
	if bestDistance > 1 {
		leader.aiActor.goal = "精灵召唤 · 去和" + peer.name + "集合"
		return w.walkResidentAngel(leader, aiWaypoint{x: peer.x, y: peer.y, radius: 1})
	}
	w.residentTell(leader, peer, "我在收地龙蜥的牙，一起打几场吗？")
	w.residentTell(peer, leader, "好，我跟上。")
	leader.fs |= fsParty
	first := leader.party == nil
	w.attachCompanion(leader, peer.aiActor)
	r, now := leader.aiActor.resident, w.now()
	r.residentTeamUntil = now.Add(5 * time.Minute)
	if first || r.residentTeamTravelUntil.IsZero() {
		r.residentTeamTravelUntil = now.Add(30 * time.Minute)
	}
	w.recordAIProfile(leader.aiActor, "组队", "在洞区集合后一起打地龙蜥")
	return true
}

func earthFangEnemyInBattle(foe *battle.Fighter) bool {
	return foe != nil && foe.Enemy() && foe.Seed != nil && foe.Seed.EnemyID == earthFangEnemy
}

func residentEarthFangHunter(room *battleRoom) *entity {
	if room.practiceArea == nil || room.practiceArea.Floor != earthIsland ||
		room.practiceArea.Index != earthFangArea || len(room.members) < 2 ||
		!slices.ContainsFunc(room.b.F[:], earthFangEnemyInBattle) {
		return nil
	}
	for _, member := range room.members {
		p, ft := member.aiActor, member.fight
		if p != nil && p.angelJourney && p.angelCombat == angelFangHunt && member.eventNow(earthHunt) &&
			ft != nil && !ft.rescuePending && ft.b.F[ft.slot].Alive() {
			return member
		}
	}
	return nil
}

// Clear the ghosts together before weakening a lone fang target. The hero
// takes the finishing attacks, with loot still assigned by the native fight.
func residentEarthFangTarget(ft *fight, hunter *entity) int {
	var fang, other *battle.Fighter
	for _, foe := range ft.b.F {
		if !foe.Alive() || !foe.Enemy() {
			continue
		}
		if earthFangEnemyInBattle(foe) {
			if fang == nil || foe.HP < fang.HP {
				fang = foe
			}
		} else if other == nil || foe.HP < other.HP {
			other = foe
		}
	}
	if other != nil {
		return other.Slot
	}
	if ft == hunter.fight && fang != nil {
		return fang.Slot
	}
	if fang != nil && ft == residentEarthFangWeakener(ft.room, hunter, fang) {
		return fang.Slot
	}
	return -1
}

// Allow one helper to attack early. Leave a margin for the game's damage
// rolls and combos before restricting the target to the hero and their pet.
func residentEarthFangWeakener(room *battleRoom, hunter *entity, foe *battle.Fighter) *fight {
	arena := room.b
	power := func(ft *fight) int {
		return arena.EstimateNormalHit(arena.F[ft.slot], foe) +
			arena.EstimateNormalHit(arena.F[ft.slot+5], foe)
	}
	heroPower := power(hunter.fight)
	for _, member := range room.members {
		ft, p := member.fight, member.aiActor
		if member == hunter || ft == nil || ft.rescuePending || p == nil || p.owner != nil || p.resident == nil {
			continue
		}
		player := arena.F[ft.slot]
		if player.Alive() && player.HP*4 >= player.MaxHP*3 && 3*(heroPower+power(ft)) < foe.HP {
			return ft
		}
	}
	return nil
}
