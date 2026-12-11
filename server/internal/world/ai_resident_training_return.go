package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Going to Giiru is safe with a recall-blocking quest item only if the
// resident can return with an ordinary village feather that preserves it.
func (w *World) residentSeaReturnReady(e *entity) bool {
	if w.residentTrainingFeatherHazard(e) {
		return false
	}
	return !w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.DropAtLogout }) ||
		e.party == nil && w.residentFixedReturnFeather(e) >= 0
}

func (w *World) residentTrainingFeatherHazard(e *entity) bool {
	return w.hasItem(e, 2609) || w.hasItem(e, 2704) ||
		w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.Type == data.ItemWares })
}

func (w *World) residentFixedReturnFeather(e *entity) int {
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if w.residentReturnFeatherValid(e, w.itemDef(e.inv[slot])) {
			return slot
		}
	}
	return -1
}

func (w *World) residentReturnFeatherValid(e *entity, def *data.ItemDef) bool {
	if !residentTravelFeather(def) || def.UseFunc != "ITEM_useWarp" {
		return false
	}
	args := strings.Fields(def.Argument)
	home := e.aiActor.resident.circuit.villageFloor
	if len(args) != 4 || data.Atoi(args[1]) != home {
		return false
	}
	x, y := data.Atoi(args[2]), data.Atoi(args[3])
	floor := w.game.Floors[home]
	return floor != nil && floor.In(x, y) && w.game.Tiles.Walkable(floor, x, y)
}

func (w *World) returnResidentWithQuestFeather(e *entity) bool {
	home := e.aiActor.resident.circuit.villageFloor
	if e.floor == home || noWarpFloors[e.floor] || e.party != nil ||
		!w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.DropAtLogout }) || !w.residentSeaReturnReady(e) {
		return false
	}
	slot := w.residentFixedReturnFeather(e)
	if slot < 0 {
		return false
	}
	def := w.itemDef(e.inv[slot])
	w.useWarp(e, slot, def)
	if e.floor != home {
		return false
	}
	w.recordResidentTravel(e, fmt.Sprintf("使用%s回村补给，保留任务道具", def.Name))
	return true
}

// Quote the return feather alongside the cost of the sea route. Reuse the
// actual route selector on a copy so an unfit resident does not buy a ticket.
func (w *World) stepResidentBuyTrainingReturn(e, departure *entity) bool {
	r := e.aiActor.resident
	if e.party != nil || w.residentSeaReturnReady(e) ||
		w.residentTrainingFeatherHazard(e) || !w.residentReadyForSea(departure) {
		return false
	}
	offer := w.residentFeatherOffer(e, e.floor, fmt.Sprintf("feather:%d", r.circuit.villageFloor), w.residentDiscretionaryGold(e))
	if offer.shop == nil || !w.residentReturnFeatherValid(e, offer.good.def) {
		return false
	}
	bag := *departure.inv
	slot := data.EquipSlots
	for slot < data.ItemSlots && bag[slot] != nil {
		slot++
	}
	if slot == data.ItemSlots {
		return false
	}
	bag[slot] = &Item{ID: offer.good.def.ID}
	probe := *departure
	probe.inv = &bag
	probe.char.Gold -= offer.good.price
	destination, ok := w.residentNativeTrainingDestination(&probe)
	if !ok || destination.script.Approach != "giiru-sea" {
		return false
	}
	line := supplyLine{category: supplyItem, shop: offer.shop, good: offer.good, count: 1,
		item: activities.ContractItem{ID: offer.good.def.ID, Name: offer.good.def.Name}, need: w.contractItemCount(e, activities.ContractItem{ID: offer.good.def.ID}) + 1}
	bought := func(w *World, e *entity, _ supplyLine, spent int) {
		w.recordAIProfile(e.aiActor, "路线补给", fmt.Sprintf("实付 %d 石币预留练级返程羽毛", spent))
	}
	return w.holdResidentSupply(e, []supplyLine{line}, "购买回村羽毛，保留任务道具后前往"+destination.name, bought, nil)
}
