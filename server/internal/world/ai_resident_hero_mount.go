package world

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"sa/server/internal/activities"
)

type heroMountLeg struct{ id, source, digest string }

var heroMountLegs = []heroMountLeg{
	{"resident-hero-bro", "s2-81470a8fa912", "03ae49b94047d2b0fe3fca72e90a094fa5ae0c97085ee15336db9d2e3890d11c"},
	{"resident-hero-bon", "s2-bbc8ac67fc62", "4651df3004d08df119a4244de41f69d0a69fa8e4e5717872ae45d4634a888116"},
}

func heroMountSource(id string) string {
	for _, l := range heroMountLegs {
		if id == l.id {
			return l.source
		}
	}
	return ""
}

// Only the two reviewed walks have no jumps or calls. Enter through the
// native shell gate first, keeping the source walk and its encounter policy.
func withResidentHeroMounts(programs []*activities.Script) []*activities.Script {
	byID := map[string]*activities.Script{}
	for _, p := range programs {
		byID[p.ID] = p
		for _, a := range p.Aliases {
			byID[a] = p
		}
	}
	for _, l := range heroMountLegs {
		w := byID[l.source]
		if w == nil || byID[l.id] != nil || w.ID != l.source || w.Unavailable != "" ||
			w.Category != "抓宠" || w.Floor != 500 || w.Anchor != (activities.Point{275, 373}) ||
			w.Composite() || w.Goal != nil || w.StartFeather != 0 || w.StartItem != "" || len(w.RequiredItems) != 0 {
			continue
		}
		b, _ := json.Marshal(w.Code)
		if fmt.Sprintf("%x", sha256.Sum256(b)) != l.digest {
			continue
		}
		prefix := [][]string{{"activity", "hero-island-entry"}}
		// Rest the battle pet through the long dam approach. Admission
		// to this leg checks the rider alone before any deposit or flight.
		if arrivalTargets[l.source].floor == 5507 {
			prefix = append(prefix, []string{"chpet", "0", "战宠"})
		}
		programs = append(programs, &activities.Script{
			ID: l.id, Title: "萨村黑乌力 · 捕捉" + arrivalTargets[l.source].pet, Category: "抓宠",
			Purpose:      "带不可思议的贝壳去五十年前的波拉岛，捕捉首只骑宠",
			AutoMinLevel: max(80, w.AutoMinLevel), RequiredItems: []int{2414}, RunMinutes: 30,
			Floor: fishingVillage, Anchor: activities.Point{64, 58},
			Entries: []activities.ScriptEntry{{Floor: fishingVillage, Anchor: activities.Point{64, 58}}, {Floor: 1000, Anchor: activities.Point{86, 98}}},
			Code:    append(prefix, w.Code...),
		})
	}
	return programs
}

// Check the route again at the pet counter, projecting a return to the
// village with the deposit fee deducted before quoting a missing feather.
func (w *World) heroMountDeparture(e *entity, p *activities.Script) bool {
	r := e.aiActor.resident
	c := r.circuit
	if c == nil || (c.villageFloor != fishingVillage && c.villageFloor != 1000) ||
		(e.floor != c.villageFloor && e.floor != c.petShopFloor) || e.char.Level < 80 || !w.hasItem(e, 2414) ||
		e.party != nil || e.bus != nil || e.aiActor.owner != nil || !w.aiActors.adaptiveTraining ||
		r.scriptCheckpoint != nil || r.prepTrip != nil || residentHasFreight(e) || !w.residentSeaReturnReady(e) ||
		w.automaticWarpBlocked(e) || w.fixedResidentReadyForRebirth(e) || w.Rules.EncounterRate <= 0 || w.freeBagSlots(e) < 2 {
		return false
	}
	plan, ok := playerAssistPlan("quest:hero-island-entry")
	if !ok || w.residentActivityCoolingAfterDeath(e, &residentHeroIslandEntryScript) ||
		w.residentWorkBlocked(e, residentBid{Goal: "script", Script: p.ID}) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: "hero-island-entry"}) ||
		!w.residentFirstMountRoute(e, arrivalTargets[heroMountSource(p.ID)]) {
		return false
	}
	probe := *e
	probe.floor = c.villageFloor
	if e.pets.free() < 0 {
		probe.char.Gold -= petPoolCost(e)
	}
	step, ok := w.residentActivityStep(&probe, plan)
	if !ok {
		return false
	}
	if step.Blocked != "" {
		if step.Target.Action != "feather" {
			return false
		}
		if _, ok := w.residentQuestTravelQuote(&probe, plan); !ok {
			return false
		}
	}
	target := arrivalTargets[heroMountSource(p.ID)]
	if target.floor == 5507 {
		solo, bag := *e, *e.pets
		solo.pets = &bag
		bag.Battle = -1
		solo.floor, solo.x, solo.y = target.floor, target.x, target.y
		if w.game.Battle == nil || !w.residentCaptureTripReady(&solo, aiWaypoint{x: target.x, y: target.y}) {
			return false
		}
	}
	return e.pets.free() < 0 || w.arrivalDeparture(e, p) == ""
}
