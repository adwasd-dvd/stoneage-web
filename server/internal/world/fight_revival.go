package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// battleRevivalItem implements ITEM_DIErelife for equipped items.
func (w *World) battleRevivalItem(room *battleRoom, f *battle.Fighter) (int, string) {
	m := room.member(f.Slot)
	if m == nil {
		return 0, ""
	}
	for slot, item := range m.inv[:data.EquipSlots] {
		if item == nil {
			continue
		}
		def := w.game.Items[item.ID]
		if def == nil || def.DieRelifeFunc != "ITEM_DIErelife" || data.EquipSlot(def.Type) < 0 {
			continue
		}
		hp := 1
		if value, ok := data.ArgField(def.Argument, "HP"); ok {
			hp = max(1, data.Atoi(value))
			if value == "FULL" {
				hp = f.MaxHP
			}
		}
		m.inv[slot] = nil
		m.fight.itemsDirty = true
		return hp, def.Name
	}
	return 0, ""
}
