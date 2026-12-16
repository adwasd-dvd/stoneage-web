package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestAssistOccupiedWalk(t *testing.T) {
	for _, mode := range []string{"clears", "manual", "timeout", "moved", "npc", "exit"} {
		t.Run(mode, func(t *testing.T) {
			w, client, id, p, now := gapPlayer(t, "waiting")
			w.Do(func() {
				e := w.players[id]
				d := w.importedAssistRoutes[p.ID]
				task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
				if task == nil {
					t.Errorf("start %+v", result)
					return
				}
				block := arrivalHunter(t, w, arrivalTarget{floor: e.floor, x: d.anchor.x, y: d.anchor.y})
				if block == nil {
					return
				}
				if mode == "exit" {
					goal := d.anchor
					goal.exitFloor = 100
					if w.waitForAssistTile(e, task, activities.Route{Action: activities.RouteWalk}, goal) {
						t.Error("waited at portal")
					}
					return
				}
				if mode == "npc" {
					block.kind = "npc"
					block.aiActor = nil
				}
				tick := func() { *now = now.Add(time.Second); e.stepTokens = 2; w.advanceAssistTask(e, task) }
				for i := 0; i < 6 && task.state == "running"; i++ {
					tick()
				}
				if mode == "npc" {
					if task.state != "paused" || task.reason != assistReasonPath || task.resume.auto() {
						t.Errorf("obstacle %+v", task.result())
					}
					return
				}
				if task.state != "paused" || task.resume.tile == nil || task.reason != assistReasonOccupied {
					t.Errorf("wait %+v", task.result())
					return
				}
				if msg := lastAssistStatus(client); msg == nil || msg.Resume == "" {
					t.Error("no automatic resume notice")
				}
				cursor := task.training.step
				tick()
				if task.state != "paused" || task.training.step != cursor {
					t.Error("skipped occupied step")
				}
				switch mode {
				case "manual":
					w.pausePlayerAssistTaskFor(e, assistReasonUser, "手动暂停")
				case "timeout":
					*now = now.Add(30 * time.Second)
				case "moved":
					w.placeOnFloor(e, 3006, 20, 17, 0)
				}
				w.placeOnFloor(block, 3000, 91, 98, 0)
				for range 12 {
					tick()
				}
				if mode == "clears" {
					if task.state != "done" || e.floor != d.floor || e.x != d.anchor.x || e.y != d.anchor.y {
						t.Errorf("not resumed %+v", task.result())
					}
				} else if task.state != "paused" || task.resume.auto() || task.training.step != cursor {
					t.Errorf("lost control %+v", task.result())
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
