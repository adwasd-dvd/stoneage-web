package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestScript2EquipmentPauseAfterUnequip(t *testing.T) {
	for _, slot := range []int{data.SlotDeco1, data.SlotDeco2} {
		t.Run("slot_"+itoa(slot), func(t *testing.T) {
			w, _, id, p, now := gapPlayer(t, "unequip")
			var item *Item
			var task *playerAssistTask
			w.Do(func() {
				e := w.players[id]
				to := p.Contract.Produces.At.Anchor
				p.Code = [][]string{
					{"ifitem", "104-105", "LIKE", "*太阳神*", "next"}, {"pause", "检查装备"}, {"label", "next"},
					{"walkpos", itoa(to[0]), itoa(to[1])}, {"end"},
				}
				delete(w.importedAssistRoutes, p.ID)
				w.loadScript2AssistRoutes(w.assistPrograms)
				e.char.Level = w.game.Items[18546].Level
				item = w.newItem(w.game.Items[18546])
				e.inv[slot] = item
				task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
				if task == nil || task.training == nil || task.training.step != 0 || task.state != "running" {
					t.Error("expected an unprocessed equipment check")
					return
				}
				// Keep the world ticker from racing the player's drag.
				task.retryAt = now.Add(time.Second)
			})
			if t.Failed() {
				return
			}
			w.ItemMove(id, slot, data.EquipSlots)
			w.Do(func() {
				e := w.players[id]
				for range 5 {
					*now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
				}
				if e.assistTask != task || task.state != "paused" || task.reason != assistReasonUser ||
					task.resume.auto() || task.training.step != 1 || (activities.Point{e.x, e.y}) != p.Anchor {
					t.Errorf("expected manual equipment prompt at start, got %s at step %d, position %d,%d", task.state, task.training.step, e.x, e.y)
				}
				if e.inv[slot] != nil || e.inv[data.EquipSlots] != item {
					t.Error("expected the original accessory in the bag")
				}
			})
			if w.Panics() != 0 {
				t.Error("world panicked")
			}
		})
	}
}
