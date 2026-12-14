package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"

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

func TestScript2EquipmentPauseResumeWalk(t *testing.T) {
	w, _, id, p, now := gapPlayer(t, "equip-resume")
	to := p.Contract.Produces.At.Anchor
	tick := func(e *entity) {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
	w.Do(func() {
		p.Code = [][]string{
			{"ifitem", "104-105", "LIKE", "*太阳神*", "next"}, {"pause", "检查装备"}, {"label", "next"},
			{"walkpos", itoa(to[0]), itoa(to[1])}, {"pause", "确认到达"}, {"end"},
		}
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
		w.players[id].char.Level = w.game.Items[18546].Level
		w.players[id].inv[data.EquipSlots] = w.newItem(w.game.Items[18546])
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: p.ID})
	var task *playerAssistTask
	var item *Item
	w.Do(func() {
		e := w.players[id]
		task = e.assistTask
		for range 5 {
			tick(e)
		}
		if task == nil || task.state != "paused" || task.reason != assistReasonUser || task.training.step != 1 ||
			task.resume.auto() || (activities.Point{e.x, e.y}) != p.Anchor || e.inv[data.EquipSlots] == nil {
			t.Error("bag item bypassed equipment prompt or route advanced without confirmation")
			return
		}
		item = e.inv[data.EquipSlots]
	})
	if t.Failed() {
		return
	}
	// Double-clicking the accessory equips it without acknowledging the prompt.
	w.ItemUse(id, data.EquipSlots, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.EquipSlots] != nil || e.inv[data.SlotDeco1] != item {
			t.Error("item use did not equip the original accessory")
			return
		}
		for range 5 {
			tick(e)
		}
		if e.assistTask != task || task.state != "paused" || task.training.step != 1 || (activities.Point{e.x, e.y}) != p.Anchor {
			t.Error("equipping resumed the walk without confirmation")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		for range 30 {
			tick(e)
		}
		if e.assistTask != task || task.state != "paused" || task.training.step != 3 ||
			(activities.Point{e.x, e.y}) != to || e.inv[data.SlotDeco1] != item {
			t.Errorf("expected arrival prompt with equipment intact, got %s step %d at %d,%d", task.state, task.training.step, e.x, e.y)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		tick(e)
		if task.state != "done" || e.assistTask != nil {
			t.Error("final confirmation did not finish the original task")
		}
	})
}
