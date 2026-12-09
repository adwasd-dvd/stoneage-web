package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/data"
)

const fordeFeather = "feather:5000"
const residentFordeApproachKey = -5000 // floor key, distinct from encounter IDs

func (w *World) rememberResidentFordeFailure(e *entity) {
	r := e.aiActor.resident
	if r.fordeShortcutLoadout == nil || r.nativeRouteID == "" {
		return
	}
	if r.training.known == nil {
		r.training.known = make(map[int]residentTrainingSample)
	}
	r.training.known[residentFordeApproachKey] = residentTrainingSample{
		UnsafeUntil: w.now(), UnsafeLevel: e.char.Level, UnsafeParty: 1,
		UnsafeLoadout: r.fordeShortcutLoadout,
	}
	r.fordeShortcutLoadout = nil
	w.recordAIProfile(e.aiActor, "路线恢复", "福尔德捷径途中战力不足。先练级、补强装备或战宠，单纯回满状态后暂不再买羽毛重试")
}

// A village feather starts the same public training route from its Forde
// checkpoint, skipping the sea cave entrance and bridge encounter.
func (w *World) takeResidentFordeFeather(e *entity) bool {
	p, r := e.aiActor, e.aiActor.resident
	c, now := r.circuit, w.now()
	if e.char.Level < 42 || e.party != nil || e.bus != nil || r.script != nil ||
		r.nativeRouteID != "" || r.trainingRoute != nil || now.Before(r.nextTravel) ||
		w.Rules.EncounterRate <= 0 || noWarpFloors[e.floor] ||
		(e.floor != c.villageFloor && e.floor != fishingOutskirts) ||
		w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.DropAtLogout || d.Type == data.ItemWares }) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	pet := w.petAt(e, e.pets.Battle)
	if decisionHP(e.char.HP, hp) < 85 || pet == nil ||
		pet.HP*4 < w.petMaxHP(pet)*3 || w.petLoyalty(e, pet) < residentSafeBattleLoyalty {
		return false
	}
	if w.residentTrainingSpotAllowed(e, w.game.Battle.AreaAt(e.floor, e.x, e.y)) {
		return false
	}
	if w.residentRecentTrainingDanger(e, r.training.known[residentFordeApproachKey]) {
		return false
	}

	slot, feather := w.residentScriptNamedItem(e, fordeFeather)
	def := w.itemDef(feather)
	var offer residentSupplyPurchase
	if def == nil {
		// Compare against the cheaper sea approach before spending. Keep
		// enough free capital for a second attempt and working supplies.
		if w.residentReadyForSea(e) && !w.residentRecentTrainingDanger(e, r.training.known[-31401]) ||
			w.now().Before(r.nativeRouteFees[fordeFeather]) || w.freeBagSlots(e) < 3 {
			return false
		}
		budget := w.residentDiscretionaryGold(e) / 3
		if budget <= 0 {
			return false
		}
		offer = w.residentFeatherOffer(e, c.villageFloor, fordeFeather, budget)
		def = offer.good.def
		if def == nil {
			return false
		}
	}
	args := strings.Fields(def.Argument)
	landing := *e
	landing.floor, landing.x, landing.y = 5000, data.Atoi(args[2]), data.Atoi(args[3])
	if !w.residentWalkable(&landing, landing.x, landing.y) {
		return false
	}
	destination, ok := w.residentNativeTrainingDestination(&landing)
	if !ok || destination.script.Approach != "giiru-sea" {
		return false
	}
	step, index, ok := w.residentNativeRouteStep(&landing, destination)
	if !ok || step.Floor != landing.floor || step.To != 300 {
		return false
	}
	p.goal = "用福尔德羽毛前往" + destination.name
	if offer.shop != nil {
		p.goal = "购买前往福尔德的羽毛，准备去" + destination.name
		goal := residentCounter(offer.shop)
		if e.floor == fishingOutskirts {
			goal = c.returnVillage[r.doorOffset]
		}
		if !goal.reached(e.x, e.y) {
			if (r.destination != goal || len(r.path) == 0) && len(w.aiResidentPath(e, goal)) == 0 {
				r.nextTravel = now.Add(2 * time.Minute)
				return false
			}
			w.walkAIResident(e, goal)
			return true
		}
		if e.floor == c.villageFloor && w.shopBuyUnits(e, offer.shop, offer.good, 1, offer.good.price, true) {
			w.recordAIProfile(p, "路线补给", fmt.Sprintf("实付 %d 石币购买福尔德羽毛，计划前往%s", offer.good.price, destination.name))
			w.rememberResidentRouteFee(e, fordeFeather)
			w.saveAIActor(e)
			return true
		}
		r.nextTravel = now.Add(2 * time.Minute)
		return false
	}
	w.useWarp(e, slot, def)
	if e.floor != landing.floor {
		r.nextTravel = now.Add(2 * time.Minute)
		return false
	}
	w.pauseResidentTraining(e)
	r.training.assigned, r.training.replacementFloor = false, 0
	w.startResidentNativeRoute(e, destination.script, index)
	loadout := w.residentTrainingLoadout(e)
	r.fordeShortcutLoadout = &loadout
	w.recordResidentTravel(e, "使用原生羽毛到达福尔德，继续前往"+destination.name)
	w.saveAIActor(e)
	return true
}
