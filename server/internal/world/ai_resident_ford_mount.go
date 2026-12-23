package world

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

const fordMountFlight = "assa-58506317abd9"
const fordBrachios = "resident-ford-brachios"

type fordMountLeg struct {
	id, source, digest string
	skip               int
}

// The original Grusis walk begins indoors. A feather lands in the village,
// so retain its escape policy and join at the first exterior map check.
var fordMountLegs = []fordMountLeg{
	{"resident-ford-grusis", "s2-b484c4c7bdcc", "82d4540f4d3c0a3b63238f06160bed40d0ea9616632ff3c0fec2299cf0f8a01c", 6},
	{fordBrachios, "s2-068f1451313b-walk", "523e4b018de6d17a3507cfdb58a1661c3e5f697a6bffd1317490478b5e8e4469", 0},
}

func fordMountSource(id string) string {
	for _, l := range fordMountLegs {
		if id == l.id {
			return l.source
		}
	}
	return ""
}

func withResidentFordMounts(programs []*activities.Script) []*activities.Script {
	byID := make(map[string]*activities.Script)
	for _, p := range programs {
		byID[p.ID] = p
		for _, a := range p.Aliases {
			byID[a] = p
		}
	}
	flight := byID[fordMountFlight]
	if flight == nil || flight.ID != fordMountFlight || flight.StartFeather != 5000 || flight.Floor != fishingVillage || flight.Unavailable != "" || flight.Category != "交通" ||
		flight.Composite() || flight.Goal != nil || flight.StartItem != "" || len(flight.RequiredItems) != 0 ||
		flight.Anchor != (activities.Point{64, 58}) || len(flight.Entries) != 1 || flight.Entries[0].Floor != fishingVillage || flight.Entries[0].Anchor != flight.Anchor {
		return programs
	}
	expected := append(featherPurchaseSteps("feather:5000"), []string{"waitmap", "5000", "3", "s"}, []string{"end"})
	for _, line := range flight.Code {
		if len(line) == 0 {
			continue
		}
		if len(expected) == 0 || !slices.Equal(line, expected[0]) {
			return programs
		}
		expected = expected[1:]
	}
	if len(expected) != 0 {
		return programs
	}
	for _, l := range fordMountLegs {
		walk := byID[l.source]
		if byID[l.id] != nil || walk == nil || walk.ID != l.source || walk.Category != "抓宠" || walk.Unavailable != "" || walk.Composite() || walk.Goal != nil || walk.StartFeather != 0 || walk.StartItem != "" || len(walk.RequiredItems) != 0 {
			continue
		}
		raw, _ := json.Marshal(walk.Code)
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != l.digest {
			continue
		}
		p := *flight
		p.ID, p.Category, p.Title = l.id, "抓宠", "渔村飞福村 · 捕捉"+arrivalTargets[l.source].pet
		p.Aliases, p.SourceLines, p.Contract = nil, nil, nil
		p.AutoMinLevel = max(18, walk.AutoMinLevel, flight.AutoMinLevel)
		p.Purpose = "先寄存闲置宠物，使用福村羽毛，到站捕捉适配的首只骑宠"
		// Keep the original flight label and offsets. No edge in the walk
		// jumps back to the shop after a paid flight.
		p.Code = slices.Clone(flight.Code)
		for len(p.Code) > 0 && len(p.Code[len(p.Code)-1]) == 0 {
			p.Code = p.Code[:len(p.Code)-1]
		}
		if len(p.Code) < 2 || !slices.Equal(p.Code[len(p.Code)-1], []string{"end"}) || !slices.Equal(p.Code[len(p.Code)-2], []string{"waitmap", "5000", "3", "s"}) {
			continue
		}
		p.Code = p.Code[:len(p.Code)-2]
		if l.skip != 0 {
			p.Code = append(p.Code, walk.Code[2])
		}
		p.Code = append(p.Code, walk.Code[l.skip:]...)
		programs = append(programs, &p)
	}
	return programs
}

// The checked flight buys at most one feather and uses it immediately.
// The capture destination needs a pet slot, not a second inventory slot.
func (w *World) fordMountBagNeed(e *entity) int {
	if _, ticket := w.residentScriptNamedItem(e, "feather:5000"); ticket != nil {
		return 0
	}
	return 1
}

// Preview the same purchase before a deposit, at its counter, and again
// on return. A full roster must be able to afford both transactions.
func (w *World) fordMountDeparture(e *entity, p *activities.Script) bool {
	r := e.aiActor.resident
	if w.freeBagSlots(e) < w.fordMountBagNeed(e) || r.scriptCheckpoint != nil || r.prepTrip != nil || r.circuit == nil || r.circuit.villageFloor != fishingVillage || e.floor != fishingVillage && e.floor != r.circuit.petShopFloor || !w.aiActors.adaptiveTraining || e.aiActor.owner != nil || w.Rules.EncounterRate <= 0 || e.party != nil || e.bus != nil || residentHasFreight(e) || !w.residentSeaReturnReady(e) || w.automaticWarpBlocked(e) || w.fixedResidentReadyForRebirth(e) {
		return false
	}
	// The reviewed flight starts with log 1. A return feather can
	// protect the trip home but cannot authorize that first command.
	if home, block := w.checkReturnHome(e); block != returnHomeAllowed || home.Floor != fishingVillage && home.Floor != r.circuit.homeFloor {
		return false
	}
	t, ok := arrivalFor(p)
	if !ok || !w.residentFirstMountRoute(e, t) || e.pets.free() >= 0 && w.arrivalDeparture(e, p) != "" {
		return false
	}
	probe := *e
	probe.floor = fishingVillage
	if e.pets.free() < 0 {
		probe.char.Gold -= petPoolCost(e)
	}
	feather, price := w.residentScriptFeatherQuote(&probe, 5000)
	return feather != nil && price <= w.residentDiscretionaryGold(&probe)
}

// warpForAny saves the landing before applyWarpItem consumes the ticket.
// Both calls are synchronous. Publish just the settled state, including
// the interpreter's next instruction. A failed use keeps the old cursor.
func (w *World) settleMountFlight(e *entity, apply func() bool) bool {
	p := e.aiActor
	p.settlingMountFlight = true
	defer func() { p.settlingMountFlight = false }()
	if !apply() {
		return false
	}
	p.settlingMountFlight = false
	w.saveAIActor(e)
	return true
}

// Keep only the inputs needed to replay the native rate against a real,
// full-health Lv.1 sighting. No fighter or encounter outlives the battle.
type fordCaptureMiss struct {
	hp, quick, get int
	until          time.Time
}

func (run *residentScriptRun) noteFordCapture(e *entity, baby *battle.Fighter, canTry bool) {
	j := run.arrival
	if run.entryID != fordBrachios || run.fordAssigned || baby.Level != 1 || j == nil || !j.firstMount || e.aiActor.owner != nil {
		return
	}
	if canTry {
		// A mercy or capture command is evidence even if the target fled
		// before resolution and the attempt counter stayed at zero.
		j.fordCanTry = true
		e.aiActor.resident.fordMiss = nil
	} else if !j.fordCanTry && baby.HP == baby.MaxHP {
		j.fordMiss = &fordCaptureMiss{hp: baby.MaxHP, quick: baby.Quick, get: baby.Seed.Get}
	}
}

// Limit autonomous spending only. Manual assignments use the ordinary
// departure checks. A held or free ticket needs no new fare.
func (w *World) holdFordMountFare(e *entity, p *activities.Script) bool {
	if p.ID != fordBrachios || e.aiActor.resident.fordMiss == nil {
		return false
	}
	probe := *e
	probe.floor = fishingVillage
	_, price := w.residentScriptFeatherQuote(&probe, 5000)
	return price > 0 && w.fordCaptureBlocked(e)
}

func (w *World) fordCaptureBlocked(e *entity) bool {
	miss := e.aiActor.resident.fordMiss
	if miss == nil || !w.now().Before(miss.until) || e.aiActor.owner != nil {
		return false
	}
	// Battle.Add initializes FixQuick from Quick on entry.
	s := w.stats(e)
	player := battle.Fighter{Level: e.char.Level, FixQuick: s.Quick, Luck: s.Luck, Charm: s.Charm}
	baby := battle.Fighter{Level: 1, HP: miss.hp, MaxHP: miss.hp, FixQuick: miss.quick, Seed: &battle.PetSeed{Capture: true, Get: miss.get}}
	if battle.CaptureRate(&player, &baby) > 1 {
		return false
	}
	slot := e.pets.Battle
	if pet := w.petAt(e, slot); pet != nil && w.game.Battle != nil && w.residentBattlePetAvailable(e, slot) && w.petLoyalty(e, pet) >= 80 {
		for _, id := range pet.Skills {
			if skill := w.game.Battle.Skills[id]; skill != nil && skill.Func == "PETSKILL_ShowMercy" && skill.Field != 2 {
				return false
			}
		}
	}
	return true
}
