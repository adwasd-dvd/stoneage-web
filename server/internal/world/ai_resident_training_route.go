package world

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Compare the usual encounters at this spot using the game's level-difference
// experience calculation. One rare strong spawn is not a training route.
func (w *World) residentTrainingAreaFits(e *entity, area *data.EncountArea) bool {
	return w.residentTrainingAreaFitsWithin(e, area, 12, 50)
}

func (w *World) residentTrainingAreaFitsWithin(e *entity, area *data.EncountArea, maxGap, minPercent int) bool {
	if area == nil || area.ProbMax <= 0 {
		return false
	}
	if e.char.Level >= MaxLevel {
		return true // Level-capped residents may still train their pets.
	}
	bd := w.game.Battle
	maxEnemyLevel := e.char.Level + 18
	minRaw := 2
	if residentIsNewcomer(e) {
		maxEnemyLevel, minRaw = e.char.Level+3, 1
	}
	groups, goodGroups := 0, 0
	for i, gid := range area.Groups {
		group := bd.Groups[gid]
		weight := area.GroupProbs[i]
		if group == nil || weight <= 0 || group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) ||
			group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		total, good := 0, 0
		for j, id := range group.Enemies {
			enemy := bd.Enemies[id]
			weight := group.Probs[j]
			if enemy == nil || weight <= 0 {
				continue
			}
			total += weight
			// Use the usual level in the group, not its strongest possible roll.
			level := (enemy.LvMin + enemy.LvMax) / 2
			template := bd.Temps[enemy.TempNo]
			if template == nil {
				continue
			}
			raw := data.EnemyExp(enemy, template, level)
			// KillExp floors the award at one. A one-XP opponent
			// must not pass the percentage test simply by hitting that floor.
			earned := battle.KillExp(raw, e.char.Level, level)
			if raw >= minRaw && level <= maxEnemyLevel && e.char.Level <= level+maxGap &&
				earned*100 >= raw*minPercent {
				good += weight
			}
		}
		if total > 0 {
			groups += weight
			if good*2 >= total {
				goodGroups += weight
			}
		}
	}
	return groups > 0 && goodGroups*2 >= groups
}

type residentTrainingDestination struct {
	name         string
	level, floor int
	anchor       aiWaypoint
	script       *activities.NativeRoute
}

var residentTrainingDestinations = func() []residentTrainingDestination {
	destinations := []residentTrainingDestination{
		{name: "柯奥山小洞窟", level: 12, floor: 11001, anchor: aiWaypoint{x: 20, y: 38, radius: 2}},
		{name: "阿布洞窟一楼", level: 21, floor: 10001, anchor: aiWaypoint{x: 34, y: 17, radius: 2}},
		{name: "奇努伊海底通路（海主人）", level: 36, floor: 31401, anchor: aiWaypoint{x: 48, y: 31, radius: 2}},
		{name: "波拉岛普通区", level: 80, floor: 500, anchor: aiWaypoint{x: 400, y: 400, radius: 2}},
		{name: "波拉岛涛石水雷区", level: 109, floor: 500, anchor: aiWaypoint{x: 218, y: 320, radius: 2}},
		{name: "库塔伊洞窟一楼", level: 120, floor: 60049, anchor: aiWaypoint{x: 35, y: 36, radius: 2}},
	}
	routes, err := activities.NativeRoutes()
	if err != nil {
		panic(err)
	}
	for i := range routes {
		script := &routes[i]
		at := script.Destination.At
		destinations = append(destinations, residentTrainingDestination{
			name: script.Title, level: script.Level, floor: script.Destination.Floor,
			anchor: aiWaypoint{x: at[0], y: at[1]}, script: script,
		})
	}
	slices.SortStableFunc(destinations, func(a, b residentTrainingDestination) int {
		return cmp.Compare(a.level, b.level)
	})
	return destinations
}()

func (w *World) residentTrainingSpotAllowed(e *entity, area *data.EncountArea) bool {
	if area == nil {
		return false
	}
	sample := e.aiActor.resident.training.known[area.Index]
	if w.residentRecentTrainingDanger(e, sample) ||
		sample.Avoid && sample.Team == (e.party != nil) &&
			abs(sample.Level-e.char.Level) < 3 && w.now().Before(sample.Until) {
		return false
	}
	if w.residentTrainingAreaFits(e, area) {
		return true
	}
	if area.Floor == 31401 && area.Index == 337 && e.char.Level >= 52 &&
		w.residentReadyForSea(e) && w.residentTrainingAreaFitsWithin(e, area, 16, 30) {
		// Sea masters still give useful reduced XP for a few levels
		// after Abu is exhausted, before a longer expedition is viable.
		// Losses and the observed low-yield checks above still rule out retries.
		return true
	}
	// A recent personal result can keep a borderline spot usable, such as
	// Abu B6 before the resident is ready to fight sea masters.
	if area.Floor == 10006 && sample.Floor == area.Floor {
		if proof := sample.abuSoloProof(); proof != nil && abs(proof.Level-e.char.Level) < 3 &&
			w.now().Before(proof.At.Add(6*time.Hour)) && w.residentTrainingAreaFitsWithin(e, area, 18, 15) {
			return true
		}
	}
	if w.residentAbuFallbackAllowed(e, area, sample) {
		return true
	}
	if sample.Spot == nil || sample.Spot.PartySize != 1 || sample.Floor != area.Floor ||
		abs(sample.Level-e.char.Level) >= 3 || sample.Score <= 0 {
		return false
	}
	earned := sample.Spot.XPPerMinute * sample.Minutes
	return earned >= 50 && w.now().Before(sample.MeasuredAt.Add(2*time.Hour)) &&
		w.residentTrainingAreaFitsWithin(e, area, 14, 40)
}

// Retry Abu when the next route is too dangerous. The usual training
// window still measures combat XP and rejects consistently weak returns.
func (w *World) residentAbuFallbackAllowed(e *entity, area *data.EncountArea, sample residentTrainingSample) bool {
	if area.Floor != 10006 || e.char.Level < 40 ||
		sample.Avoid &&
			abs(sample.Level-e.char.Level) < 3 && w.now().Before(sample.MeasuredAt.Add(time.Hour)) {
		return false
	}
	sea := &residentDungeons[2]
	if slot := w.residentSeaPetSlot(e); slot >= 0 && w.residentReadyForSea(e) {
		seaArea := w.game.Battle.AreaAt(sea.floor, sea.hunt.x, sea.hunt.y)
		if w.residentTrainingSpotAllowed(residentWithBattlePet(e, slot), seaArea) {
			return false
		}
	}
	if w.residentTrainingAreaFitsWithin(e, area, 18, 15) {
		return true
	}
	// Native XP starts to fall sharply here. An already measured solo route
	// can bridge the last levels before the resident is ready for the next
	// expedition, provided the typical fights still earn more than one XP.
	proof := sample.abuSoloProof()
	return proof != nil && abs(proof.Level-e.char.Level) <= 4 &&
		w.now().Before(proof.At.Add(6*time.Hour)) && w.residentTrainingAreaFitsWithin(e, area, 19, 6)
}

func (w *World) residentRecentTrainingDanger(e *entity, sample residentTrainingSample) bool {
	if previous := sample.UnsafeLoadout; previous != nil {
		return !w.residentTrainingLoadout(e).improvesOn(*previous) &&
			!w.residentTrainingHasSupport(e, *previous)
	}
	if !w.now().Before(sample.UnsafeUntil) || e.char.Level >= sample.UnsafeLevel+3 {
		return false
	}
	partySize := 1
	if e.party != nil {
		for _, member := range e.party.slots {
			if member != nil && member != e && member.char.Level+8 >= e.char.Level {
				partySize++
			}
		}
	}
	return partySize <= sample.UnsafeParty
}

func (w *World) monitorResidentTraining(e *entity, area *data.EncountArea, anchor aiWaypoint) (aiWaypoint, bool) {
	trial := &e.aiActor.resident.training
	if !w.residentTrainingSpotAllowed(e, area) {
		return anchor, false
	}
	if trial.assigned && (trial.floor != e.floor || trial.area != area.Index) {
		w.pauseResidentTraining(e)
		trial.assigned = false
	}
	goal := w.residentTrainingGoal(e, anchor)
	return goal, w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(e.floor, goal.x, goal.y))
}

// Deliberate grinding respects monster suitability. Native battles along
// routes and actions with a separate objective (quests, capturing, pet practice)
// still use the regular world rules.
func (w *World) grindAIResident(e *entity, anchor aiWaypoint) bool {
	trial := &e.aiActor.resident.training
	bd := w.game.Battle
	if w.Rules.EncounterRate <= 0 || e.isFollower() || bd == nil {
		return false
	}
	if trial.assigned && (trial.floor != e.floor || max(abs(e.x-trial.anchor.x), abs(e.y-trial.anchor.y)) > 85) {
		w.pauseResidentTraining(e)
		trial.assigned = false
	}
	if trial.assigned && trial.floor == e.floor {
		anchor = trial.anchor
	}
	if trial.replacementFloor == e.floor {
		anchor = trial.replacement
	}
	area := bd.AreaAt(e.floor, anchor.x, anchor.y)
	if !w.residentTrainingSpotAllowed(e, area) {
		return w.seekResidentTraining(e)
	}
	if bd.AreaAt(e.floor, e.x, e.y) != area {
		w.pauseResidentTraining(e)
		anchor.radius = 0
		e.aiActor.goal = fmt.Sprintf("前往练级点 (%d,%d)", anchor.x, anchor.y)
		w.walkAIResident(e, anchor)
		return true
	}
	trial.replacementFloor = 0
	goal, allowed := w.monitorResidentTraining(e, area, anchor)
	if !allowed {
		return w.seekResidentTraining(e)
	}
	if bd.AreaAt(e.floor, e.x, e.y) != bd.AreaAt(e.floor, goal.x, goal.y) {
		trial.start = time.Time{}
		goal.radius = 0
		e.aiActor.goal = fmt.Sprintf("前往练级点 (%d,%d)", goal.x, goal.y)
		w.walkAIResident(e, goal)
		return true
	}
	e.aiActor.goal = "train"
	w.residentTrain(e, goal)
	return true
}

func (w *World) seekResidentTraining(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	t := &r.training
	w.pauseResidentTraining(e)
	t.assigned, t.replacementFloor = false, 0
	if now.Before(t.nextAdvice) {
		if t.lastAdvice != "" {
			e.aiActor.goal = t.lastAdvice
		} else {
			e.aiActor.goal = "正在换练级点"
		}
		e.aiActor.nextStep = t.nextAdvice
		return true
	}
	t.nextAdvice = now.Add(20 * time.Second)
	var suggested, nearby residentTrainingDestination
	preferred, canTravel := w.residentNativeTrainingDestination(e)
	for _, d := range residentTrainingDestinations {
		d.anchor.radius = 0
		if e.char.Level < d.level || d.floor == 31401 && e.floor != 31401 && !w.residentReadyForSea(e) ||
			d.name == "波拉岛涛石水雷区" && !w.hasItem(e, 18557) {
			continue
		}
		if d.script != nil && d.script.RequiredEvent != 0 && !e.eventDone(d.script.RequiredEvent) {
			continue
		}
		probe := e
		if d.floor == 31401 {
			if slot := w.residentSeaPetSlot(e); slot >= 0 {
				probe = residentWithBattlePet(e, slot)
			}
		}
		anchor, ok := w.residentTrainingAnchor(probe, d)
		if !ok {
			continue
		}
		d.anchor = anchor
		local := d.floor == e.floor &&
			(d.anchor.x == e.x && d.anchor.y == e.y || len(w.searchAIResidentPath(e, e.x, e.y, d.anchor, 85)) != 0)
		if !local && d.script != nil && (!canTravel || preferred.script != d.script) {
			continue
		}
		suggested = d
		if local {
			nearby = d
		}
	}
	if nearby.floor == 0 {
		if anchor, ok := w.residentNearbyTrainingAnchor(e); ok {
			nearby = residentTrainingDestination{name: w.game.Floors[e.floor].Name + "的适级遇敌区", floor: e.floor, anchor: anchor}
		}
	}
	if e.floor == fishingOutskirts && nearby.floor == 0 {
		for _, clue := range residentPracticeSpots {
			d := residentTrainingDestination{name: clue.name, level: clue.level, floor: e.floor, anchor: aiWaypoint{x: clue.x, y: clue.y}}
			if e.char.Level >= d.level && w.aiWalkable(d.floor, d.anchor.x, d.anchor.y) &&
				w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y)) &&
				len(w.searchAIResidentPath(e, e.x, e.y, d.anchor, 85)) != 0 {
				nearby = d
			}
		}
	}
	if nearby.floor == 0 {
		t.noPracticeFloor, t.noPracticeAt = e.floor, aiWaypoint{x: e.x, y: e.y}
		t.noPracticeUntil = now.Add(2 * time.Minute)
		if e.char.Gold < w.residentCashReserve(e)+r.credit.Principal && w.forageResidentMeat(e) {
			return true
		}
	} else {
		t.noPracticeUntil = time.Time{}
	}
	if nearby.floor != 0 {
		t.replacement, t.replacementFloor = nearby.anchor, nearby.floor
		e.aiActor.goal = "换点练级 · " + nearby.name
		w.recordAIProfile(e.aiActor, "换练级点", fmt.Sprintf("去%s (%d,%d) 练级", nearby.name, nearby.anchor.x, nearby.anchor.y))
		w.walkAIResident(e, nearby.anchor)
	} else if suggested.floor != 0 {
		e.aiActor.goal = fmt.Sprintf("建议去%s (%d,%d)", suggested.name, suggested.anchor.x, suggested.anchor.y)
		if e.aiActor.goal != t.lastAdvice {
			t.lastAdvice = e.aiActor.goal
			w.recordAIProfile(e.aiActor, "练级建议", fmt.Sprintf("Lv.%d · %s", e.char.Level, e.aiActor.goal))
		}
		if residentDungeonAt(e.floor) != nil && suggested.floor != e.floor {
			r.returning = true
		}
	} else {
		t.lastAdvice = "附近暂无适级练级点"
		e.aiActor.goal = t.lastAdvice
		door := r.circuit.returnVillage[r.doorOffset]
		if e.floor == fishingOutskirts && e.char.Level >= 20 && e.party == nil &&
			!r.returning && !residentHasFreight(e) && max(abs(e.x-door.x), abs(e.y-door.y)) <= 7 {
			t.gateLayover = true
			if w.stepResidentGateLayover(e) {
				return true
			}
		}
	}
	if nearby.floor == 0 && !r.returning {
		e.aiActor.nextStep = t.nextAdvice
		if e.party != nil && residentOwnTeam(e) {
			w.leaveParty(e, true)
			r.residentTeamUntil, r.residentTeamTravelUntil = time.Time{}, time.Time{}
			w.recordAIProfile(e.aiActor, "散队", "附近没有可达的适级练级点，先各自补给")
			w.saveAIActor(e)
			return true
		}
		if e.floor == fishingOutskirts {
			door := r.circuit.returnVillage[r.doorOffset]
			if max(abs(e.x-door.x), abs(e.y-door.y)) > 85 && !now.Before(r.nextTravel) {
				r.nextTravel = now.Add(12 * time.Minute)
				w.resetResidentAtRecordPoint(e, "远离村口且没有可达的适级练级区，返回记录点")
			}
		} else {
			w.returnResidentForTraining(e)
		}
	}
	w.saveAIActor(e)
	return true
}

func (w *World) stepResidentGateLayover(e *entity) bool {
	r := e.aiActor.resident
	t, c, now := &r.training, r.circuit, w.now()
	if !t.gateLayover {
		return false
	}
	if r.returning || e.party != nil || r.script != nil || r.trainingRoute != nil ||
		r.nativeRouteID != "" || residentHasFreight(e) ||
		e.floor != fishingOutskirts && e.floor != c.villageFloor {
		t.gateLayover = false
		return false
	}
	door := c.returnVillage[r.doorOffset]
	if e.floor == fishingOutskirts {
		if max(abs(e.x-door.x), abs(e.y-door.y)) > 7 ||
			!w.walkPublicResidentExit(e, door, "没有安全练级路线，先离开出入口") {
			t.gateLayover = false
			return false
		}
		if e.floor == c.villageFloor {
			t.gateRecheck = now.Add(45 * time.Second)
			t.gateRest = aiWaypoint{}
			w.recordAIProfile(e.aiActor, "补给", "村外没有适级且安全的练级点，先回村准备")
		}
		return true
	}
	warp, ok := w.game.WarpAt(fishingOutskirts, door.x, door.y)
	if !ok || warp.ToFloor != e.floor {
		t.gateLayover = false
		return false
	}
	if !now.Before(t.gateRecheck) {
		exit := c.leaveVillage[r.doorOffset]
		if landing, ok := w.game.WarpAt(e.floor, exit.x, exit.y); ok && landing.ToFloor == fishingOutskirts {
			probe := *e
			probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
			_, native := w.residentNativeTrainingDestination(&probe)
			if native || w.residentWalkingTrainingRoute(&probe, false, false) != nil {
				t.gateLayover = false
				return false
			}
			if w.stepResidentBuyTrainingReturn(e, &probe) {
				return true
			}
			if w.startResidentSupportAssembly(e, &probe) {
				return true
			}
		}
		t.gateRecheck = now.Add(45 * time.Second)
	}
	const waiting = "在村内准备，等待合适的练级路线"
	if t.gateRest == (aiWaypoint{}) {
		// Use validated walking tiles away from the door. Vary the target
		// per resident so an idle crowd does not move to a new choke point.
		for attempt := range 16 {
			i := (r.index + attempt) % 16
			at := aiWaypoint{x: warp.ToX - 12 - i/4, y: warp.ToY - 7 + i%4*4}
			if w.residentWalkable(e, at.x, at.y) && len(w.searchAIResidentPath(e, e.x, e.y, at, 45)) > 0 {
				t.gateRest = at
				break
			}
		}
	}
	e.aiActor.goal = waiting
	if t.gateRest != (aiWaypoint{}) && !t.gateRest.reached(e.x, e.y) {
		w.walkAIResident(e, t.gateRest)
		return true
	}
	e.aiActor.nextStep = now.Add(time.Duration(12+r.index%7) * time.Second)
	return true
}

// Check the actual destination tile, including overlapping areas and native
// walkability. An intermediate step can still be outside the desired area.
func (w *World) residentNearbyTrainingAnchor(e *entity) (aiWaypoint, bool) {
	bd := w.game.Battle
	best, distance := aiWaypoint{}, 86
	for _, area := range w.aiActors.training[e.floor] {
		x, y := clamp(e.x, area.X1, area.X2), clamp(e.y, area.Y1, area.Y2)
		if max(abs(e.x-x), abs(e.y-y)) >= distance || !w.residentTrainingSpotAllowed(e, &area) {
			continue
		}
		for dx := -2; dx <= 2; dx++ {
			for dy := -2; dy <= 2; dy++ {
				at := aiWaypoint{x: x + dx, y: y + dy}
				d := max(abs(e.x-at.x), abs(e.y-at.y))
				if d >= distance || !w.residentWalkable(e, at.x, at.y) {
					continue
				}
				actual := bd.AreaAt(e.floor, at.x, at.y)
				if actual == nil || actual.Index != area.Index {
					continue
				}
				if d == 0 || len(w.searchAIResidentPath(e, e.x, e.y, at, 85)) > 0 {
					best, distance = at, d
				}
			}
		}
	}
	return best, distance < 86
}

func (w *World) returnResidentForTraining(e *entity) {
	r, now := e.aiActor.resident, w.now()
	c := r.circuit
	if e.floor == c.villageFloor || e.floor == c.homeFloor || e.floor == c.clinicFloor || residentShopInterior(e) ||
		e.bus != nil || e.busy() || e.party != nil || noWarpFloors[e.floor] || now.Before(r.nextTravel) {
		return
	}
	r.nextTravel = now.Add(2 * time.Minute)
	if w.useResidentFeather(e, nil) {
		return
	}
	home := w.elderPos(e)
	if e.floor != home.Floor {
		if w.startResidentFreightWalkHome(e) {
			return
		}
		w.resetResidentAtRecordPoint(e, "外地没有可就近练级的区域，返回记录点重新出发")
	}
}

func (w *World) residentTrainingAnchor(e *entity, d residentTrainingDestination) (aiWaypoint, bool) {
	// A map pack can put a wall, warp, NPC or resident on a guide coordinate.
	// A nearby ordinary tile in the same encounter area is equivalent.
	area := w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y)
	if !w.residentTrainingSpotAllowed(e, area) || d.script != nil && area.Index != d.script.Destination.Encounter {
		return aiWaypoint{}, false
	}
	if e.floor == d.floor && e.x == d.anchor.x && e.y == d.anchor.y || w.aiWalkable(d.floor, d.anchor.x, d.anchor.y) {
		return d.anchor, true
	}
	for _, move := range MOVE {
		at := aiWaypoint{x: d.anchor.x + move[0], y: d.anchor.y + move[1]}
		if w.game.Battle.AreaAt(d.floor, at.x, at.y) == area && w.aiWalkable(d.floor, at.x, at.y) {
			return at, true
		}
	}
	return aiWaypoint{}, false
}
