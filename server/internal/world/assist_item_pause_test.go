package world

import (
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestScript2EquipmentPause(t *testing.T) {
	for _, slot := range []int{data.EquipSlots, data.SlotDeco1, data.SlotDeco2} {
		w, _, id, p, _ := gapPlayer(t, "equip-pause")
		w.Do(func() {
			e := w.players[id]
			p.Code = [][]string{{"ifitem", "104-105", "LIKE", "*太阳神*", "next"}, {"pause", "请手动处理"}, {"label", "next"}, {"walkpos", itoa(e.x), itoa(e.y)}, {"end"}}
			delete(w.importedAssistRoutes, p.ID)
			w.loadScript2AssistRoutes(w.assistPrograms)
			task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
			if task == nil {
				t.Error("rejected conditional pause")
				return
			}
			// The player equipped it after the script was compiled.
			item := w.newItem(w.game.Items[18546])
			e.inv[slot] = item
			w.tickPlayerAssistTasks()
			if (task.state == "paused") != (slot == data.EquipSlots) || task.training.step != 1 || e.inv[slot] != item {
				t.Errorf("slot %d: %s at %d", slot, task.state, task.training.step)
			}
			p.Code[0][4] = "different"
			if _, err := w.compileScript2Route(p, nil); err == nil {
				t.Error("unsafe jump")
			}
		})
	}
}
