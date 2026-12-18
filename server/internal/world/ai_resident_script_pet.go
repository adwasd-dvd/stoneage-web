package world

import (
	"slices"
	"strconv"

	"sa/server/internal/activities"
)

func residentDepositSpecies(script *activities.Script) string {
	if len(script.Code) > 0 && scriptArg(script.Code[0], 0) == "deposit_pet" {
		return scriptArg(script.Code[0], 1)
	}
	return ""
}

func (w *World) residentDepositSlot(e *entity, species string) int {
	if species == "" || poolFree(e) < 0 || w.residentDiscretionaryGold(e) < petPoolCost(e) {
		return -1
	}
	for i, pet := range e.pets.Pets {
		if pet != nil && pet.Name == species && pet.Owner == e.char.ID && i != e.pets.Battle && i != e.pets.Ride &&
			e.pets.Standby&(1<<i) == 0 && !pet.Away && !pet.Guard {
			return i
		}
	}
	return -1
}

func (w *World) residentPetStorageClerk(e *entity) *entity {
	return w.residentPetStorageClerkAt(e, e.aiActor.resident.circuit.petShopFloor)
}

func (w *World) residentPetStorageClerkAt(e *entity, floor int) *entity {
	var shop *entity
	for _, n := range w.floors[floor] {
		if n.npc != nil && n.npc.Function == "PetShop" && petShopPoolFlag(n) && !n.hidden() &&
			(shop == nil || chebyshev(e, n) < chebyshev(e, shop) || chebyshev(e, n) == chebyshev(e, shop) && n.id < shop.id) {
			shop = n
		}
	}
	return shop
}

func (w *World) residentPetPoolStep(e *entity, slot int) (stored bool, reason string) {
	return w.residentPetPoolStepAt(e, slot, e.aiActor.resident.circuit)
}

func (w *World) residentPetPoolStepAt(e *entity, slot int, c *aiResidentCircuit) (bool, string) {
	if e.floor == c.villageFloor {
		w.walkAIResident(e, c.enterPetShop[e.aiActor.resident.doorOffset])
		return false, ""
	}
	if e.floor != c.petShopFloor {
		return false, "当前地图不在脚本所需的宠物店或村庄"
	}
	shop := w.residentPetStorageClerkAt(e, c.petShopFloor)
	if shop == nil {
		return false, "当前宠物店没有提供原生寄放服务"
	}
	goal := residentCounter(shop)
	if !goal.reached(e.x, e.y) {
		r := e.aiActor.resident
		if (r.destination != goal || len(r.path) == 0) && len(w.aiResidentPath(e, goal)) == 0 {
			return false, "找不到通往宠物寄放柜台的路"
		}
		w.walkAIResident(e, goal)
		return false, ""
	}
	pet := e.pets.Pets[slot]
	e.window = nil
	defer func() { e.window = nil }()
	w.face(e, shop)
	w.petShopTalk(e, shop)
	for _, reply := range []struct {
		seq, button int
		value       string
	}{{seqPetShopStart, 0, "1"}, {seqPetShopPetSelect2, 0, strconv.Itoa(slot + 1)}, {seqPetShopMain2, BtnYes, ""}} {
		win := e.window
		if win == nil || win.npc != shop.id || win.seq != reply.seq || reply.button&^win.buttons != 0 {
			return false, "寄放窗口回应与本服预期不符"
		}
		w.npcWindowReply(e.id, shop.id, reply.seq, reply.button, reply.value)
	}
	if e.pets.Pets[slot] != nil || !slices.Contains(e.pets.Pool, pet) {
		return false, "宠物未进入寄放栏"
	}
	return true, ""
}
