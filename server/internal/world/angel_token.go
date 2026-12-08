package world

import "sa/server/internal/data"

const angelEncounterToken = 2884 // ANGELITEM in char_base.h.

// ITEM_equipEffect derives CHAR_WORKANGELMODE from the equipment slots.
func (e *entity) hasAngelEncounterProtection() bool {
	if e.kind != "player" || e.aiActor != nil || e.inv == nil {
		return false
	}
	for _, item := range e.inv[:data.EquipSlots] {
		if item != nil && item.ID == angelEncounterToken {
			return true
		}
	}
	return false
}

func (w *World) noticeAngelEncounterProtection(e *entity) {
	w.sysMsg(e, "你受到了精灵保护，不会被敌人攻击。", colorYellow)
}
