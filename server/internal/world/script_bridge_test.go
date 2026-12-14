package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func bridgeInstructions(to activities.Point) [][]string {
	return [][]string{{"ifitem", "104-105", "LIKE", "*太阳神*", "pass"}, {"pause", "请确认"}, {"label", "pass"}, {"walkpos", itoa(to[0]), itoa(to[1])}, {"end"}}
}

func TestScriptBridgePlayer(t *testing.T) {
	w, _, id, p, now := gapPlayer(t, "bridge-player")
	var task *playerAssistTask
	var item *Item
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 100, 472, 298, 0)
		p.Floor, p.Anchor = 100, activities.Point{472, 298}
		p.Entries = []activities.ScriptEntry{{Floor: 100, Anchor: p.Anchor}}
		p.Contract.Requires.At = &activities.ContractPlace{Floor: 100, Anchor: p.Anchor}
		to := activities.Point{472, 291}
		p.Contract.Produces.At = &activities.ContractPlace{Floor: 100, Anchor: to}
		p.Code = bridgeInstructions(to)
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
		item = w.newItem(w.game.Items[18546])
		e.inv[data.SlotDeco1] = item
		task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
		if task == nil {
			t.Error("could not start")
			return
		}
		w.tickPlayerAssistTasks()
		if task.state != "paused" || task.training.step != 0 || e.fight != nil || e.y != 298 {
			t.Errorf("must wait before crossing: %s step %d", task.state, task.training.step)
			return
		}
		guard := w.scriptBridgeGuard(e, task.training.destination.script.Steps[0].SkipPauseIfEquipped, to)
		if guard == nil {
			t.Error("missing guard")
			return
		}
		w.npcEnemyHide(guard)
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		for range 40 {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if task.state != "done" || e.x != 472 || e.y != 291 || e.inv[data.SlotDeco1] != item {
			t.Errorf("resume %s at %d,%d", task.state, e.x, e.y)
		}
	})
}

func TestScriptBridgeResident(t *testing.T) {
	for _, tc := range []struct {
		y    int
		to   activities.Point
		weak bool
	}{{298, activities.Point{472, 291}, false}, {296, activities.Point{470, 303}, false}, {296, activities.Point{474, 303}, true}} {
		w, _, _ := setup(t)
		w.Do(func() {
			e := arrivalHunter(t, w, arrivalTarget{floor: 100, x: 472, y: tc.y})
			if e == nil {
				return
			}
			e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
			if tc.weak {
				e.char.HP = 1
			}
			e.inv[data.SlotDeco1] = w.newItem(w.game.Items[18546])
			p := &activities.Script{ID: "test-bridge", Category: "交通", Code: bridgeInstructions(tc.to)}
			w.startResidentScript(e, p)
			r := e.aiActor.resident
			w.stepResidentScript(e)
			if tc.weak {
				if e.fight != nil || r.script != nil || e.y != tc.y {
					t.Error("unfit traveler challenged the guard")
				}
				return
			}
			if e.fight == nil || e.fight.room.npc == nil || !residentBridgeGuard(e.fight.room.npc) || r.script == nil || !r.script.bridgeAttempted {
				t.Error("expected native bridge challenge")
			}
		})
	}
}
