package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func bridgePlayer(t *testing.T) (*World, *fakeClient, int, *time.Time) {
	t.Helper()
	w, cl, id, _, now := gapPlayer(t, "guard")
	slot := givePet(t, w, id, petByTemp(t, w.game, 193), 80)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh = 100, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets.Pets[slot].VariableAI = 10000
		e.inv[data.SlotDeco1] = w.newItem(w.game.Items[18546])
	})
	w.PetState(id, slot, "battle")
	cl.take()
	return w, cl, id, now
}

// Start at each real imported pause, with the player's own battle pet.
// The command must be scoped to that exact cursor and not auto-run on time.
func TestAssistBridgeLibrary(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, _, id, _ := bridgePlayer(t)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		pending := libraryBridgeBranches()
		for _, k := range kinzoTrips {
			pending[k.fullID()] = [5]int{0, 479, 506}
		}
		for name, bank := range pending {
			d := w.importedAssistRoutes[name]
			if d.script == nil {
				t.Errorf("missing %s", name)
				continue
			}
			found := false
			for index, s := range d.script.Steps {
				if kinzoCrossing(name) != 0 {
					if s.Action != activities.RouteWalk || s.Floor != 200 || s.At != kinzoBattle.point {
						continue
					}
				} else if s.Action != activities.RoutePause || s.SkipPauseIfEquipped == nil {
					continue
				}
				w.placeOnFloor(e, s.Floor, bank[1], bank[2], 0)
				task := &playerAssistTask{state: "running", training: &playerAssistTraining{strictOrder: true, destination: d, step: index}}
				e.assistTask = task
				w.stepPlayerAssistTraining(e, task)
				if task.bridge == nil || task.bridge.token == "" || task.state != "paused" || task.training.step != index || e.fight != nil || e.window != nil {
					t.Errorf("%s offer at %d: %s", name, index, task.detail)
				}
				e.assistTask = nil
				found = true
				break
			}
			if !found {
				t.Errorf("%s missing gate", name)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestAssistBridgeCountdown(t *testing.T) {
	for _, mode := range []string{"win", "south", "katan", "loss", "cancel", "manual", "talk", "stop", "stale", "early", "expired", "weak", "quest", "equipment", "busy", "cursor", "fee", "blocked", "revival"} {
		t.Run(mode, func(t *testing.T) {
			w, cl, id, now := bridgePlayer(t)
			b, y, to := kinzoBattle, 506, activities.Point{479, 508}
			switch mode {
			case "south":
				y, to = 508, activities.Point{479, 501}
			case "katan":
				b, y, to = katanBattle, 298, activities.Point{472, 291}
			}
			var task *playerAssistTask
			var guard *entity
			var p *activities.Script
			w.Do(func() {
				e := w.players[id]
				w.placeOnFloor(e, b.floor, b.point[0], y, 0)
				guard = b.guard(w, e, b.point)
				p = w.assistPrograms[0]
				p.Floor, p.Anchor = b.floor, activities.Point{e.x, e.y}
				p.Entries = []activities.ScriptEntry{{Floor: b.floor, Anchor: p.Anchor}}
				p.Contract.Requires.At = &activities.ContractPlace{Floor: b.floor, Anchor: p.Anchor}
				p.Contract.Produces.At = &activities.ContractPlace{Floor: b.floor, Anchor: to}
				p.Code = bridgeInstructions(to)
				delete(w.importedAssistRoutes, p.ID)
				w.loadScript2AssistRoutes(w.assistPrograms)
				task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
				w.tickPlayerAssistTasks()
			})
			status, ok := findLast[*proto.AssistTaskStatus](cl.take())
			if !ok || status.PauseKind != "user" || status.State != "paused" || status.GuardToken == "" || status.ID != p.ID {
				t.Fatalf("missing scoped offer: %+v", status)
			}
			cmd := proto.AssistTaskControl{ID: p.ID, Action: "guard", GuardToken: status.GuardToken}
			w.Do(func() {
				e := w.players[id]
				*now = now.Add(30 * time.Second)
				switch mode {
				case "early":
					*now = now.Add(-time.Nanosecond)
				case "expired":
					*now = now.Add(30 * time.Second)
				case "weak":
					e.char.HP = 1
				case "quest":
					e.pets.Pets[e.pets.Battle].EventPet = true
				case "equipment":
					e.inv[data.SlotDeco1] = nil
				case "busy":
					e.window = &npcWindow{}
				case "cursor":
					task.training.step++
				case "fee":
					n := *guard.npc
					n.Arg += "|item:18546|steal:0"
					guard.npc = &n
				}
				w.tickPlayerAssistTasks()
				if e.fight != nil {
					t.Error("timer started a fight without a command")
				}
			})
			switch mode {
			case "cancel":
				cancel := cmd
				cancel.Action = "guard-cancel"
				w.AssistTaskControl(id, cancel)
			case "manual":
				w.Move(id, b.point[0], y, 3)
			case "talk":
				w.Talk(id, guard.id)
			case "stop", "stale":
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
				if mode == "stale" {
					w.AssistTaskControl(id, proto.AssistTaskControl{ID: p.ID, Action: "start"})
					w.Do(func() { w.tickPlayerAssistTasks(); *now = now.Add(30 * time.Second) })
				}
			}
			w.AssistTaskControl(id, cmd)
			w.AssistTaskControl(id, cmd)
			msgs := cl.take()
			start, started := find[*proto.BattleStart](msgs)
			switch mode {
			case "win", "south", "katan", "loss", "blocked", "revival":
				if !started || !start.Event || !start.AssistGuard || start.AssistEscape || start.Wild {
					t.Fatal("expected only native guard automation")
				}
			default:
				if started || w.Panics() != 0 {
					t.Fatal("unexpected fight or panic")
				}
				return
			}
			if mode == "loss" {
				w.Do(func() {
					e := w.players[id]
					ft := e.fight
					ft.b.F[ft.slot].HP = 0
					ft.b.F[ft.slot+5].HP = 0
					w.tryResolve(ft.room)
					w.tickPlayerAssistTasks()
					if guard.hidden() || task.bridge != nil || task.state == "running" || !task.training.guardAttempted {
						t.Error("loss advanced route")
					}
				})
				return
			}
			// npcEnemyWin sets all non-player HP to zero, including our
			// fighter. Preserve it to isolate the post-victory handoff.
			w.Do(func() {
				for _, f := range w.players[id].fight.b.F {
					if f != nil && f.Enemy() {
						f.HP = 0
					}
				}
			})
			w.BattlePetCommand(id, -1, -1)
			w.BattleCommand(id, "guard", -1, -1)
			if end, ok := find[*proto.BattleEnd](cl.take()); !ok || end.Result != "win" {
				t.Fatal("missing personal win")
			}
			w.Do(func() {
				e := w.players[id]
				if mode == "revival" {
					*now = now.Add(w.npcEnemyRevivalTime(guard) + time.Second)
					w.npcEnemyLoop(guard)
				}
				if mode == "blocked" {
					w.placeOnFloor(e, b.floor, b.point[0]+1, y, 0)
				}
				for range 40 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
				}
				if mode == "revival" || mode == "blocked" {
					if task.state != "paused" || task.bridge != nil || e.fight != nil {
						t.Error("unexpected restart")
					}
					return
				}
				if task.state != "done" || (activities.Point{e.x, e.y}) != to || e.fight != nil || e.char.Gold < 100000 || e.inv[data.SlotDeco1] == nil {
					t.Errorf("crossing: %d,%d %s %s", e.x, e.y, task.state, task.detail)
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
