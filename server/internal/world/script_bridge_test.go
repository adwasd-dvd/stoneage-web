package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func bridgeInstructions(to activities.Point) [][]string {
	return [][]string{{"ifitem", "104-105", "LIKE", "*太阳神*", "pass"}, {"pause", "请确认"}, {"label", "pass"}, {"walkpos", itoa(to[0]), itoa(to[1])}, {"end"}}
}

func TestScriptBridgePlayer(t *testing.T) {
	for _, tc := range []struct {
		name string
		y    int
		to   activities.Point
	}{
		{"north", 298, activities.Point{472, 291}},
		{"southwest", 296, activities.Point{470, 303}},
		{"southeast", 296, activities.Point{474, 303}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("equipped", func(t *testing.T) { checkPlayerBridge(t, tc.y, tc.to, false) })
			t.Run("guard returns during equipment pause", func(t *testing.T) { checkPlayerBridge(t, tc.y, tc.to, true) })
		})
	}
}

func checkPlayerBridge(t *testing.T, y int, to activities.Point, late bool) {
	t.Helper()
	w, _, id, p, now := gapPlayer(t, "bridge-player")
	var task *playerAssistTask
	var item *Item
	var guard *entity
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 100, 472, y, 0)
		p.Floor, p.Anchor = 100, activities.Point{472, y}
		p.Entries = []activities.ScriptEntry{{Floor: 100, Anchor: p.Anchor}}
		p.Contract.Requires.At = &activities.ContractPlace{Floor: 100, Anchor: p.Anchor}

		p.Contract.Produces.At = &activities.ContractPlace{Floor: 100, Anchor: to}
		p.Code = bridgeInstructions(to)
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
		item = w.newItem(w.game.Items[18546])
		if late {
			e.inv[data.EquipSlots] = item
		} else {
			e.inv[data.SlotDeco1] = item
		}
		task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
		if task == nil {
			t.Error("could not start")
			return
		}
		w.tickPlayerAssistTasks()
		if task.state != "paused" || task.training.step != 0 || e.fight != nil || e.y != y {
			t.Errorf("must wait before crossing: %s step %d", task.state, task.training.step)
			return
		}
		guard = w.scriptBridgeGuard(e, task.training.destination.script.Steps[0].SkipPauseIfEquipped, to)
		if guard == nil {
			t.Error("missing guard")
			return
		}
		w.npcEnemyHide(guard)
	})
	if late && !t.Failed() {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
		w.Do(func() {
			e := w.players[id]
			w.tickPlayerAssistTasks()
			if task.state != "paused" || task.training.step != 1 || e.inv[data.EquipSlots] != item {
				t.Errorf("expected equipment pause, got %s at %d", task.state, task.training.step)
				return
			}
			e.inv[data.SlotDeco1], e.inv[data.EquipSlots] = item, nil
			*now = now.Add(w.npcEnemyRevivalTime(guard) + time.Second)
			w.npcEnemyLoop(guard)
		})
		if t.Failed() {
			return
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
		w.Do(func() {
			e := w.players[id]
			w.tickPlayerAssistTasks()
			if e.assistTask != task || guard.hidden() || task.state != "paused" || task.reason != assistReasonUser || task.detail != bridgePrompt || task.training.step != 1 || e.inv[data.SlotDeco1] != item || e.x != 472 || e.y != y || e.fight != nil {
				t.Errorf("returned guard: %s %q at %d,%d", task.state, task.detail, e.x, e.y)
			}
			w.npcEnemyHide(guard)
		})
	}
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
		if task.state != "done" || e.floor != 100 || w.countItem(e, 18546) != 0 || e.x != to[0] || e.y != to[1] || e.inv[data.SlotDeco1] != item {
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
				return
			}
			cp := w.residentScriptCheckpoint(e, r.script, false)
			if cp == nil || len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].PC != 3 {
				t.Error("checkpoint must resume at walkpos")
			}
		})
	}
}

func TestScriptBridgeCachedPath(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "bridge-cache")
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 100, 472, 298, 0)
		guard := w.blockingBridgeGuard(100, 472, 297)
		if guard == nil {
			t.Error("missing guard")
			return
		}
		w.npcEnemyHide(guard)
		goal := aiWaypoint{x: 472, y: 291}
		task := &playerAssistTask{state: "running", goal: goal, pathFloor: 100, pathX: e.x, pathY: e.y, path: w.aiResidentPath(e, goal)}
		e.assistTask = task
		if len(task.path) == 0 || MOVE[task.path[0]][0] != 0 || MOVE[task.path[0]][1] != -1 {
			t.Error("expected cached crossing")
			return
		}
		*now = now.Add(w.npcEnemyRevivalTime(guard) + time.Second)
		w.npcEnemyLoop(guard)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: 100}, goal)
		if task.state != "paused" || e.window != nil || e.fight != nil || e.y != 298 {
			t.Error("must pause before touching revived guard")
		}
	})
}

func TestScriptBridgeResume(t *testing.T) {
	for _, revived := range []bool{false, true} {
		w, _, _ := setup(t)
		w.Do(func() {
			e := arrivalHunter(t, w, arrivalTarget{floor: 100, x: 472, y: 298})
			if e == nil {
				return
			}
			e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.inv[data.SlotDeco1] = w.newItem(w.game.Items[18546])
			p := checkpointScript(w)
			p.Category, p.Code = "交通", bridgeInstructions(activities.Point{472, 291})
			now := w.now()
			w.now = func() time.Time { return now }
			w.startResidentScript(e, p)
			r := e.aiActor.resident
			fights := 0
			for range 80 {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.stepResidentScript(e)
				if e.fight != nil {
					fights++
					guard := e.fight.room.npc
					if guard == nil || !residentBridgeGuard(guard) {
						t.Error("unexpected fight")
						return
					}
					for turn := 0; turn < 60 && e.fight != nil; turn++ {
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
					}
					if e.fight != nil || !guard.hidden() {
						t.Error("guard not defeated")
						return
					}
					if fights == 1 {
						if !w.suspendResidentScript(e, "test") {
							t.Error("failed to suspend")
							return
						}
						if revived {
							now = now.Add(w.npcEnemyRevivalTime(guard) + time.Second)
							w.npcEnemyLoop(guard)
						}
						if !w.resumeResidentScript(e) || r.script.pc != 3 {
							t.Error("failed to resume crossing")
							return
						}
					}
				}
				if r.script == nil {
					break
				}
			}
			want := 1
			if revived {
				want++
			}
			if fights != want || e.x != 472 || e.y != 291 || r.script != nil {
				t.Errorf("revived=%t fights=%d end=%d,%d", revived, fights, e.x, e.y)
			}
		})
	}
}

func TestScriptBridgeCheckpointLoss(t *testing.T) {
	for _, loss := range []bool{false, true} {
		w, _, _ := setup(t)
		w.Do(func() {
			e := arrivalHunter(t, w, arrivalTarget{floor: 100, x: 472, y: 298})
			if e == nil {
				return
			}
			e.char.Str, e.char.Vital, e.char.Tgh = 600, 600, 600
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.inv[data.SlotDeco1] = w.newItem(w.game.Items[18546])
			p := checkpointScript(w)
			p.Category, p.Code = "交通", bridgeInstructions(activities.Point{472, 291})
			w.startResidentScript(e, p)
			r := e.aiActor.resident
			r.script.pc = 3 // walkpos, with the guard back on the bridge
			if loss {
				w.chargeResidentBattleLoss(e, residentTrainingScore{PetDowns: 1})
			}
			cost := r.script.casualtyCost
			points := r.training.points
			if (cost > 0) != loss || !w.suspendResidentScript(e, "test") {
				t.Error("expected a checkpoint after the battle")
				return
			}
			raw, err := json.Marshal(r.scriptCheckpoint)
			if err != nil {
				t.Error(err)
				return
			}
			r.scriptCheckpoint = nil
			if err := json.Unmarshal(raw, &r.scriptCheckpoint); err != nil || !w.resumeResidentScript(e) {
				t.Errorf("could not reload and resume: %v", err)
				return
			}
			if r.training.points != points {
				t.Error("resume charged battle loss again")
			}
			if r.script.casualtyCost != cost {
				t.Errorf("resumed cost %d, want %d", r.script.casualtyCost, cost)
			}
			w.stepResidentScript(e)
			if loss {
				if e.fight != nil || r.script != nil || e.y != 298 {
					t.Error("traveler with a pet loss must stop before the guard")
				}
			} else if e.fight == nil || e.fight.room.npc == nil || !residentBridgeGuard(e.fight.room.npc) {
				t.Error("expected native bridge challenge without losses")
			}
		})
	}
}
