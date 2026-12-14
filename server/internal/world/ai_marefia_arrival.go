package world

import (
	"fmt"

	"sa/server/internal/activities"
)

// A route completing only proves travel. Check the registered endpoint and
// the actual owner's capped pet before attempting the separate conversation.
func (w *World) residentSceneryArrival(e *entity, program *activities.Script, level int) (string, bool) {
	d := w.importedAssistRoutes[program.ID]
	if d.program != program || e.floor != d.floor || e.x != d.anchor.x || e.y != d.anchor.y ||
		e.aiActor.owner != nil || e.busy() || e.party != nil || e.bus != nil || e.window != nil || e.follow != nil || e.assistTask != nil || e.char.HP <= 0 {
		return "", false
	}
	for slot, pet := range e.pets.Pets {
		if pet == nil || (pet.TempNo != transPetRebel && pet.TempNo != transPetRebl2) || pet.Level != level || pet.LimitLevel != level || pet.Owner != e.char.ID ||
			pet.Away || pet.Guard || pet.HP <= 0 || pet.CommissionID != 0 || pet.MailItem != nil || w.petDropBlock(e, slot) != "" || !w.canCareForPet(e, pet) {
			continue
		}
		floor, next := w.marefiaScenery(pet.TempNo, level, e.floor)
		if floor != e.floor || next <= level {
			continue
		}
		if level == 65 && w.freeBagSlots(e) < 3 {
			return "MM 对话暂缓，请先留三个道具空位接收三朵花", false
		}
		for i := range MOVE {
			m := MOVE[(e.dir+i)%len(MOVE)]
			x, y := e.x+m[0], e.y+m[1]
			if !w.tileFree(e.floor, x, y, "item", "gold", "pet", "char") {
				continue
			}
			if _, warp := w.game.WarpAt(e.floor, x, y); warp {
				continue
			}
			// Reserve the original slot throughout this single world-loop call.
			// A normal drop would save an empty slot before the item grant and
			// the pickup. No other command can claim the temporary ground object.
			o := w.putGround(e.floor, x, y, "pet", pet.displayName(), w.petSprite(pet), &ground{pet: pet, owner: e.char.ID})
			defer w.removeGround(o)
			w.face(e, o)
			// EVENTRUN7 gives flowers before updating the cap. The caller saves
			// after both changes, so an intermediate item save cannot duplicate them.
			e.aiActor.inSceneryTalk = true
			defer func() { e.aiActor.inSceneryTalk = false }()
			w.petTalk(e, o, "")
			if win := e.window; win != nil && win.npc == o.id {
				w.dismissWindow(e)
			}
			if pet.LimitLevel == next {
				return fmt.Sprintf("MM 对话已完成，上限升至 %d 级", next), true
			}
			return "MM 对话后上限未变，已收回", false
		}
		return "MM 对话暂缓，周围没有空位", false
	}
	return "", false
}
