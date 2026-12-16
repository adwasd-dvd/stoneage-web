package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestAssistOccupiedWalk(t *testing.T) {
	for _, mode := range []string{"clears", "manual", "timeout", "moved", "reset", "late", "mixed", "npc", "exit"} {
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
				if mode == "late" || mode == "mixed" {
					for i := 0; i < 10 && len(task.path) != 1; i++ {
						*now = now.Add(time.Second)
						e.stepTokens = 2
						w.advanceAssistTask(e, task)
					}
					if len(task.path) != 1 {
						t.Errorf("missing cached step %+v", task.result())
						return
					}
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
				if mode == "mixed" {
					w.floors[e.floor][-600] = &entity{kind: "npc", floor: e.floor, x: d.anchor.x, y: d.anchor.y}
				}
				if mode == "npc" {
					block.kind = "npc"
					block.aiActor = nil
				}
				tick := func() { *now = now.Add(time.Second); e.stepTokens = 2; w.advanceAssistTask(e, task) }
				for i := 0; i < 6 && task.state == "running"; i++ {
					tick()
				}
				if mode == "npc" || mode == "mixed" {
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
				case "reset":
					w.placeOnFloor(e, e.floor, e.x, e.y, e.dir)
				case "moved":
					w.placeOnFloor(e, 3006, 20, 17, 0)
				}
				w.placeOnFloor(block, 3000, 91, 98, 0)
				for range 12 {
					tick()
				}
				if mode == "clears" || mode == "late" {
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

// The ground manor exit was blocked by the previous traveller in #1316.
func TestAssistOccupiedManorReplay(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("set script library")
	}
	w, db := setupQuestChains(t)
	c := newChar(t, db, "return", 6030, 51, 9)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		other := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 6030, 46, 3)
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		e := w.players[int(c.ID)]
		e.char.Level = 140
		e.char.HP, e.char.MP = w.maxHPMP(e)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: "s2-efe1838facc7"})
		if task == nil {
			t.Errorf("start %+v", res)
			return
		}
		goal := aiWaypoint{x: 46, y: 3, exitFloor: 708}
		wp := w.game.Warps[6030][[2]int{46, 3}]
		for _, period := range []string{"M", "A", "N"} {
			limited := wp
			limited.Period = period
			w.game.Warps[6030][[2]int{46, 3}] = limited
			_, eligible := w.assistWalkOccupancy(e, goal)
			if eligible {
				t.Errorf("timed exit %s accepted", period)
			}
		}
		w.game.Warps[6030][[2]int{46, 3}] = wp
		if !w.waitForAssistTile(e, task, activities.Route{Floor: 6030, To: 708, At: activities.Point{46, 3}, Action: "walk"}, goal) {
			t.Error("walk exit did not wait")
			return
		}
		w.resumePlayerAssistTask(e, task, "继续")
		ticks := 0
		for i := 0; i < 12000; i++ {
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = 2
			if task.state == "paused" {
				if task.resume.tile == nil || task.resume.tile.goal.exitFloor != 708 || e.floor != 6030 {
					t.Errorf("unexpected pause %+v", task.result())
					return
				}
				ticks++
				if ticks == 50 {
					w.placeOnFloor(other, 3006, 20, 17, 0)
				}
			}
			w.advanceAssistTask(e, task)
			if task.state == "done" {
				break
			}
		}
		if ticks != 50 || task.state != "done" || e.floor != 7112 || e.x != 18 || e.y != 6 {
			t.Errorf("ticks=%d state=%s floor=%d (%d,%d)", ticks, task.state, e.floor, e.x, e.y)
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestAssistOccupiedCheckpoint(t *testing.T) {
	for _, blocked := range []bool{true, false} {
		w, _, id, p, now := gapPlayer(t, "waypoint")
		w.Do(func() {
			e := w.players[id]
			d := w.importedAssistRoutes[p.ID]
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
			if task == nil {
				t.Errorf("start %+v", res)
				return
			}
			goal := d.anchor
			block := arrivalHunter(t, w, arrivalTarget{floor: e.floor, x: goal.x, y: goal.y})
			if block == nil {
				return
			}
			// The final destination is closer than the checkpoint we must still visit.
			route := activities.Route{Floor: e.floor, Action: activities.RouteWalk, At: activities.Point{e.x, e.y}, ExactCheckpoints: true, Checkpoints: []activities.Point{{goal.x, goal.y}}}
			task.hasRoute, task.route, task.waypoint = true, route, 0
			if blocked {
				for i, delta := range MOVE {
					w.floors[e.floor][-500-i] = &entity{kind: "npc", floor: e.floor, x: e.x + delta[0], y: e.y + delta[1]}
				}
			}
			*now = now.Add(time.Second)
			w.walkPlayerAssistRoute(e, task, route, aiWaypoint{x: e.x, y: e.y})
			if blocked {
				if task.reason != assistReasonPath || task.resume.auto() {
					t.Errorf("blocked approach %+v", task.result())
				}
				return
			}
			if task.resume.tile == nil {
				t.Errorf("did not wait %+v", task.result())
				return
			}
			w.placeOnFloor(block, 3000, 91, 98, 0)
			w.advanceAssistTask(e, task)
			if task.state != "running" || !task.hasRoute || task.waypoint != 0 || !samePlayerAssistRoute(task.route, route) {
				t.Error("forgot mandatory checkpoint")
			}
		})
		if w.Panics() != 0 {
			t.Error("world panic")
		}
	}
}
