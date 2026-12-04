package world

import (
	"strconv"

	"sa/server/internal/data"
)

func (w *World) shopAIActor(e *entity) bool {
	var shops []*entity
	for _, n := range w.floors[e.floor] {
		if n.npc != nil && !n.hidden() && chebyshev(e, n) <= 1 && ordinaryAIShop(n) {
			shops = append(shops, n)
		}
	}
	if len(shops) == 0 {
		return false
	}
	return w.upgradeAIWeapon(e, shops) || w.sellAILoot(e, shops)
}

// upgradeAIWeapon takes a shopping turn when the actor is beside a shop with an affordable upgrade.
func (w *World) upgradeAIWeapon(e *entity, shops []*entity) bool {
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
	for _, n := range shops {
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

func (w *World) sellAILoot(e *entity, shops []*entity) bool {
	var buyer *entity
	var slot, bestPrice int
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		def := w.aiTradeItem(e, i)
		if def == nil || def.Type == data.ItemWares || isBattleRecovery(def) {
			continue
		}
		for _, shop := range shops {
			price, accepted := w.sellPrice(shop.npc.Arg, def)
			if !accepted || price <= 0 || price >= maxGold(e.char.Trans)-e.char.Gold {
				continue
			}
			if buyer == nil || price > bestPrice || (price == bestPrice && shop.id < buyer.id) {
				buyer, slot, bestPrice = shop, i, price
			}
		}
	}
	if buyer == nil || !w.shopSell(e, buyer, strconv.Itoa(slot)+"|1") {
		return false
	}
	w.face(e, buyer)
	return true
}
