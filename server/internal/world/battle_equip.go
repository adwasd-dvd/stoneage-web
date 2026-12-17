package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// equipInBattle runs at BATTLE_COM_ITEM, not at selection or after the
// round. Later attacks must see the new defenses and wear the new gear.
func (w *World) equipInBattle(e *entity, f *battle.Fighter, c battle.Command) bool {
	from, guard := c.ItemSlot, c.EquipGuard
	if e == nil || e.fight == nil || e.fight.b.F[e.fight.slot] != f || !f.Alive() || f.Flown || from < data.EquipSlots || from >= data.ItemSlots {
		return false
	}
	selected := e.inv[from]
	if selected == nil || selected.dropGuard() != guard {
		return false
	}
	def := w.itemDef(selected)
	if def == nil || def.Field == 2 || data.EquipSlot(def.Type) < 0 {
		return false
	}
	if f.Pig > 0 && (def.Type == data.ItemBow || def.Type == data.ItemBoomerang || def.Type == data.ItemBreakThrow || def.Type == data.ItemBoundThrow) {
		w.itemMsg(e, "变身无法使用远距离武器！")
		return false
	}
	to := w.autoEquipSlot(e, def)
	if c.EquipVacancy != 0 && (to < 0 || c.EquipVacancy != 1<<to || e.inv[to] != nil) {
		return false
	}
	if err := w.canEquip(e, selected, to); err != nil {
		w.itemMsg(e, err.Error())
		return false
	}
	off := e.inv[to]
	e.inv[from], e.inv[to] = off, selected
	w.equipChanged(e, off, selected)
	w.checkMetamo(e)
	w.updateSprite(e)
	f.ChangeEquipment(w.playerFighter(e, f.Slot))
	e.fight.itemsDirty, e.fight.equipped = true, true
	return true
}
