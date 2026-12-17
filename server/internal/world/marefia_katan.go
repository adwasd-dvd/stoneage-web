package world

import (
	"sa/server/internal/activities"
	"slices"
	"time"
)

const katanSceneryID = "mm-katan-15"
const katanOutsideID = "s2-dbbdab93d932"

// The north bank and the village gate are from the original 15-level walk.
// Both executors pathfind between the retained waypoints.
func (w *World) withKatanScenery(programs []*activities.Script) []*activities.Script {
	var road *activities.Script
	for _, p := range programs {
		if p.ID == katanSceneryID || slices.Contains(p.Aliases, katanSceneryID) {
			return programs
		}
		if p.ID == katanOutsideID {
			road = p
		}
	}
	if road == nil || road.Unavailable != "" || road.Floor != 1000 || road.Contract == nil || road.Contract.Produces.At == nil ||
		road.Contract.Produces.At.Floor != 100 || road.Contract.Produces.At.Anchor != katanBattle.approach ||
		len(road.Code) == 0 || !slices.Equal(road.Code[len(road.Code)-1], []string{"end"}) {
		return programs
	}
	p := *road
	p.ID, p.Aliases, p.SourceLines = katanSceneryID, nil, nil
	p.Title = "MM · 一代15级（萨村到卡坦） · 到景点"
	p.Purpose = "从萨村过愿藏桥到卡坦。遇到愿藏须手动挑战，打赢后继续。"
	p.Code = append(slices.Clone(road.Code[:len(road.Code)-1]),
		[]string{"walkpos", "472", "297"}, []string{"walkpos", "472", "296"}, []string{"walkpos", "472", "291"},
		[]string{"walkpos", "429", "267"}, []string{"walkpos", "393", "235"}, []string{"walkpos", "356", "210"},
		[]string{"walkpos", "324", "199"}, []string{"walkpos", "292", "185"}, []string{"walkpos", "264", "178"},
		[]string{"walkpos", "259", "172"}, []string{"chmap", "259", "170"}, []string{"waitmap", "1400", "3"}, []string{"walkpos", "72", "107"}, []string{"end"})
	c := *road.Contract
	c.Status, c.Evidence = activities.ContractPending, "带MM看风景 15 级，过愿藏桥到卡坦。"
	c.Produces.At = &activities.ContractPlace{Floor: 1400, Anchor: activities.Point{72, 107}}
	p.Contract = &c
	route, err := w.compileScript2Route(&p, nil)
	if err != nil || route.Destination.Floor != 1400 || route.Destination.At != c.Produces.At.Anchor {
		return programs
	}
	return append(programs, &p)
}

const mmKatanFromCamp = "mm-katan-from-camp-15"
const katanCrowdLimit = 30
const katanLastObservation = 15 * time.Second

// Keep both shorter walks available. A return through Samugir is only
// travel here, so its Lv10 pet dialogue must not run between segments.
func (w *World) withKatanFromCamp(programs []*activities.Script) []*activities.Script {
	var home, road *activities.Script
	for _, s := range programs {
		if s.ID == mmKatanFromCamp || slices.Contains(s.Aliases, mmKatanFromCamp) {
			return programs
		}
		switch s.ID {
		case mmSamugir:
			home = s
		case katanSceneryID:
			road = s
		}
	}
	if home == nil || road == nil || home.Unavailable != "" || road.Unavailable != "" || home.Contract == nil || road.Contract == nil || home.Floor != 100 || home.Anchor != (activities.Point{365, 440}) || road.Floor != 1000 || road.Anchor != (activities.Point{93, 101}) || len(home.Code) == 0 || !slices.Equal(home.Code[len(home.Code)-1], []string{"end"}) {
		return programs
	}
	s := *road
	s.ID, s.Aliases, s.SourceLines = mmKatanFromCamp, nil, nil
	s.Floor, s.Anchor, s.Entries = home.Floor, home.Anchor, slices.Clone(home.Entries)
	s.Title = "MM · 一代 15 级 · 练宠地经萨村到卡坦 · 到景点"
	s.Purpose = "先回萨村，再过愿藏桥去卡坦。遇到愿藏须手动挑战，打赢后继续。"
	s.Code = append(slices.Clone(home.Code[:len(home.Code)-1]), []string{"walkpos", "93", "101"})
	s.Code = append(s.Code, road.Code...)
	c := *road.Contract
	c.Requires.At = home.Contract.Requires.At
	c.Status, c.Evidence = activities.ContractPending, "复用练宠地返萨村及愿藏桥至卡坦两段路"
	s.Contract = &c
	route, err := w.compileScript2Route(&s, nil)
	if err != nil || route.Destination.Floor != 1400 || route.Destination.At != (activities.Point{72, 107}) {
		return programs
	}
	return append(programs, &s)
}

// Preserve the normal 90% danger gate. A resident just finishing practice
// can still be below it even when ordinary field recovery has stopped.
func (w *World) prepareKatanCrossing(e *entity, m *Pet) bool {
	if e.floor != fishingOutskirts || e.party != nil || e.busy() || e.aiActor.owner != nil || e.aiActor.resident.returning || e.assistTask != nil || e.window != nil {
		return false
	}
	d := w.importedAssistRoutes[mmKatanFromCamp]
	if d.program == nil || max(abs(e.x-d.program.Anchor[0]), abs(e.y-d.program.Anchor[1])) > 44 {
		return false
	}
	return w.recoverKatanTeam(e, m)
}
func (w *World) recoverKatanTeam(e *entity, m *Pet) bool {
	if e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.owner != nil || e.party != nil || e.busy() || e.window != nil || !w.aiActors.expeditions || e.follow != nil || e.bus != nil || residentHasFreight(e) || !e.eventDone(70) || !w.hasItem(e, 19624) || w.fixedResidentLeveling(e) || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return false
	}
	if pet, _ := w.residentSceneryPet(e, 15, 1400); pet == nil || pet.TempNo != transPetRebel || m != nil && pet != m {
		return false
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP == 0 {
		return false
	}
	if e.char.HP < 0 || e.char.HP*10 >= hp*9 {
		pet := w.petAt(e, e.pets.Battle)
		maxHP := w.petMaxHP(pet)
		if pet.HP*10 >= maxHP*9 || w.petLoyalty(e, pet) < residentSafeBattleLoyalty {
			return false
		}
		slot := w.residentRecoverySlotFor(e, true, false, maxHP-pet.HP)
		if slot < 0 {
			return false
		}
		before := pet.HP
		w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), pet)
		return pet.HP > before
	}
	slot := w.residentRecoverySlotFor(e, true, false, hp-e.char.HP)
	if slot < 0 {
		return false
	}
	before := e.char.HP
	w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
	return e.char.HP < 0 || e.char.HP > before
}

// A logout can discard an in-flight walk after reaching the landing.
// Reconstruct only the local conversation from live pet and quest state.
func (w *World) resumeKatanTalk(e *entity) bool {
	r := e.aiActor.resident
	if !w.aiActors.expeditions || e.floor != 1400 || max(abs(e.x-72), abs(e.y-107)) > 3 || r.katanTalk.tries >= 6 || r.returning || r.script != nil || r.sharedAssist != nil || e.aiActor.owner != nil || e.follow != nil || e.party != nil || e.bus != nil || e.busy() || e.window != nil || e.assistTask != nil || e.char.HP == 0 || residentHasFreight(e) || !e.eventDone(70) || !w.hasItem(e, 19624) {
		return false
	}
	d := w.importedAssistRoutes[mmKatanFromCamp]
	if d.program == nil || d.floor != 1400 || d.anchor.x != 72 || d.anchor.y != 107 {
		return false
	}
	if e.x != 72 || e.y != 107 {
		return w.returnToKatanLanding(e)
	}
	r.katanNearbyWake = false
	// Reopen a timed-out drop only when both native restrictions have cleared.
	// Health hints retain their own attempt limit.
	if r.katanTalk.crowded >= katanCrowdLimit {
		m, _ := w.residentSceneryPet(e, 15, 1400)
		if m == nil || m != r.katanTalk.pet {
			return false
		}
		if _, _, ok := w.sceneryDropPosition(e); !ok {
			return false
		}
		r.katanTalk.crowded = 0
	}
	detail, raised, retry := w.trySceneryTalk(e, d.program, &r.katanTalk)
	if !retry && !raised && (r.katanTalk.tries == 6 || r.katanTalk.crowded == katanCrowdLimit) {
		w.recordAIProfile(e.aiActor, "卡坦解限未完成", detail)
		w.saveAIActor(e)
	}
	if raised {
		w.saveAIActor(e)
	}
	return raised || retry
}

// A second wake can restore the nearby fallback coordinates.
// Re-plan one ordinary step at a time so a newly occupied tile never
// triggers a teleport, an encounter shortcut or the generic town recall.
func (w *World) returnToKatanLanding(e *entity) bool {
	r := e.aiActor.resident
	if !r.katanNearbyWake || r.nativeRouteID != "" || r.trainingRoute != nil {
		return false
	}
	m, _ := w.sceneryCandidate(e, 15, 1400, false)
	if m == nil || m.TempNo != transPetRebel || r.katanTalk.pet != nil && r.katanTalk.pet != m {
		return false
	}
	r.katanTalk.pet = m
	if w.aiWalkable(1400, 72, 107) {
		path := w.findAIPathWithin(e, e.x, e.y, aiWaypoint{x: 72, y: 107}, 6, true, nil, func(x, y int) bool {
			return max(abs(x-72), abs(y-107)) <= 3 && w.aiWalkable(1400, x, y)
		})
		if len(path) > 0 {
			step := MOVE[path[0]]
			x, y := e.x+step[0], e.y+step[1]
			if max(abs(x-72), abs(y-107)) <= 3 && w.aiWalkable(1400, x, y) {
				w.movePlayer(e, e.x, e.y, path[0])
				if e.x == x && e.y == y {
					if x == 72 && y == 107 {
						r.katanTalk.crowded = 0
						r.katanNearbyWake = false
					}
					return true
				}
			}
		}
	}
	if r.katanTalk.crowded >= katanCrowdLimit {
		return false
	}
	r.katanTalk.crowded++
	if r.katanTalk.crowded == katanCrowdLimit {
		w.recordAIProfile(e.aiActor, "卡坦解限未完成", "重登后景点仍被占用或无法到达")
		w.saveAIActor(e)
		return false
	}
	return true
}
