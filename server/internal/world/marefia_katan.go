package world

import (
	"sa/server/internal/activities"
	"slices"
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
	return w.recoverSceneryTeam(e)
}
func (w *World) recoverSceneryTeam(e *entity) bool {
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

// A login on map 100 only identifies the approach near its actual trail.
// At camp the existing scenery route takes over.
func (w *World) katanApproachHint(e *entity) string {
	d := w.importedAssistRoutes[mmKatanApproach]
	if d.script == nil {
		return ""
	}
	if e.floor == fishingVillage {
		return mmKatanApproachHint
	}
	if e.floor == fishingOutskirts && max(abs(e.x-residentPetTrailAnchor.x), abs(e.y-residentPetTrailAnchor.y)) > residentScriptStartRadius {
		for _, s := range d.script.Steps {
			if s.Floor == e.floor && max(abs(e.x-s.At[0]), abs(e.y-s.At[1])) <= 24 {
				if _, _, ok := w.nativeTrainingRouteStep(e, d, -1); ok {
					return "沿渔村外小路走到练宠地（365,440）。到站再选卡坦，过桥前核对战力和补给。"
				}
				break
			}
		}
	}
	return ""
}

// The village is outside the normal script offer radius of the camp.
// Bid only for this walk. At camp the original crossing must win a new bid.
func (w *World) residentKatanApproach(e *entity) *Pet {
	r := e.aiActor.resident
	if e.floor != fishingVillage || r.lastScript == mmKatanApproach && w.now().Before(r.lastScriptUntil) {
		return nil
	}
	slot, m, block := journeyPet(e)
	if block != "" || m == nil || m.TempNo != transPetRebel || m.EnemyID != 1479 || !e.eventDone(70) || !w.hasItem(e, 19624) || !w.sceneryPetAvailable(e, slot, 15) || w.bridgeResting(e) || !katanBattle.ready(w, e) {
		return nil
	}
	_, mp := w.maxHPMP(e)
	if e.char.MP*2 < mp || w.freeBagSlots(e) < 2 || !w.marefiaRouteReady(e, mmKatanApproach, fishingVillage, fishingOutskirts) || !w.marefiaRouteReady(e, mmKatanFromCamp, fishingOutskirts, 1400) {
		return nil
	}
	d := w.importedAssistRoutes[mmKatanApproach]
	if len(d.script.Steps) == 0 || !w.residentPathReaches(e, nativeRouteWaypoint(d.script.Steps[0]), 50) {
		return nil
	}
	return m
}

func (w *World) katanApproachKnowledge(e *entity) *questKnowledge {
	if e.inv == nil || e.pets == nil {
		return nil
	}
	_, m, why := journeyPet(e)
	if why != "" || m == nil || m.Level != 15 || m.LimitLevel != 15 || m.TempNo != transPetRebel {
		return nil
	}
	return &questKnowledge{Quest: "玛蕾菲雅 · 渔村到练宠地", Level: e.char.Level, FreeBag: w.freeBagSlots(e), Phase: "travel", Next: mmKatanApproachHint}
}
