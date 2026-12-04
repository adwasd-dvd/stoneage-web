package world

import "sa/server/internal/data"

// upgradeAIWeapon takes a shopping turn when the actor is beside a shop with an affordable upgrade.
func (w *World) upgradeAIWeapon(e *entity) bool {
	if e.char.Gold <= 0 {
		return false
	}
	emptySlot := -1
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			emptySlot = i
			break
		}
	}
	if emptySlot < 0 {
		return false
	}
	old := e.inv[data.SlotArm]
	currentAttack := 0
	if old != nil {
		currentAttack = old.Mods[data.ModAtk]
	}
	var bestShop *entity
	var bestGood shopGood
	bestAttack := currentAttack
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.hidden() || chebyshev(e, n) > 1 || !ordinaryAIShop(n) {
			continue
		}
		for _, good := range w.shopGoods(n.npc.Arg) {
			attack := good.def.Mods[data.ModAtk][0]
			if attack <= currentAttack || good.price <= 0 || good.price > e.char.Gold || good.fame > 0 ||
				good.def.MaxPile > 1 || w.canEquip(e, &Item{ID: good.def.ID}, data.SlotArm) != nil {
				continue
			}
			if bestShop == nil || attack > bestAttack || (attack == bestAttack &&
				(good.price < bestGood.price || good.price == bestGood.price && n.id < bestShop.id)) {
				bestShop, bestGood, bestAttack = n, good, attack
			}
		}
	}
	if bestShop == nil || !w.shopBuyUnits(e, bestShop, bestGood, 1, bestGood.price, true) {
		return false
	}
	weapon := e.inv[emptySlot]
	e.inv[data.SlotArm], e.inv[emptySlot] = weapon, old
	w.face(e, bestShop)
	w.equipChanged(e, old, weapon)
	w.itemsChanged(e)
	return true
}
