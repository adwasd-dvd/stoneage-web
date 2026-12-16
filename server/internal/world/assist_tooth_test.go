package world

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestDanaTooth(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	for _, mode := range []string{"player", "early", "paced", "resident", "unready", "indirect"} {
		t.Run(mode, func(t *testing.T) {
			player := mode == "player" || mode == "early" || mode == "paced"
			w, _, id, _, now := gapPlayer(t, "tooth-route")
			guard := findNPC(t, w, "NPCEnemy", "300/sb_hba7.arg")
			done := false
			w.Do(func() {
				if !toothGuardian(guard) {
					t.Errorf("guardian mismatch %s %v %v", guard.name, guard.npc.Args, enemyNo(guard.npc.Arg, 64))
					return
				}
				changed := *guard.npc
				changed.Arg = strings.Replace(changed.Arg, "warpx:79", "warpx:78", 1)
				copyGuard := *guard
				copyGuard.npc = &changed
				if toothGuardian(&copyGuard) {
					t.Error("changed landing accepted")
				}
				e := w.players[id]
				if player {
					w.placeOnFloor(e, 5106, 19, 36, 0)
				} else {
					e = arrivalHunter(t, w, arrivalTarget{floor: 5106, x: 19, y: 36})
				}
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				w.rnd = rand.New(rand.NewPCG(1189, 1))
				e.noenemy = 1 << 30
				e.char.Level = 100
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.setEventDone(4)
				if player {
					entry := w.playerTrainingEntry(e, w.importedAssistRoutes[toothRoute])
					steps := strings.Join(entry.Steps, " ")
					if !strings.Contains(steps, toothPrompt) || strings.Contains(steps, "打过NPC后点继续") {
						t.Error("incorrect player preview")
					}
					w.startAssistTask(e, proto.AssistTaskControl{ID: toothRoute, Action: "start"})
					if e.assistTask == nil {
						t.Error("start refused")
						return
					}
				} else {
					if mode == "unready" {
						e.pets.Battle = -1
					}
					var msg string
					if mode == "indirect" {
						w.startResidentScript(e, w.aiActors.scripts[toothRoute])
					} else {
						msg = w.assignResidentScript(e, toothRoute)
					}
					if e.aiActor.resident.script == nil {
						t.Error(msg)
						return
					}
				}
				paused, fought, won := false, false, false
				for range 5000 {
					*now = now.Add(200 * time.Millisecond)
					e.stepTokens = StepBurst
					if f := e.fight; f != nil {
						if f.room.npc != guard || mode == "unready" {
							t.Error("unexpected battle")
							return
						}
						if mode == "player" && !fought {
							w.resumePlayerAssistTask(e, e.assistTask, "继续")
							if e.assistTask.state != "paused" {
								t.Error("mid-battle resume")
								return
							}
						}
						fought = true
						if player {
							for _, foe := range f.b.F[battle.SideOffset:] {
								if foe.Alive() {
									f.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
									break
								}
							}
						} else {
							w.aiBattleCommands(e)
						}
						w.tryResolve(f.room)
						if e.floor == 30008 {
							won = true
						}
						continue
					}
					if player {
						task := e.assistTask
						if task == nil {
							break
						}
						if (mode == "early" || mode == "paced") && task.state == "running" && task.training.atToothGuard() && !fought {
							if mode == "paced" {
								// Recreate the just-finished walk before the next task tick.
								task.training.step--
								prev := task.training.destination.script.Steps[task.training.step]
								if prev.At != toothBattle.approach || e.x != 16 || e.y != 10 {
									t.Error("missing approach")
									return
								}
							}
							w.face(e, guard)
							w.npcEnemyTalk(e, guard)
							if win := e.window; win != nil {
								e.window = nil
								w.npcEnemyReply(e, guard, win, BtnYes, "")
							}
							continue
						}
						if task.state == "paused" {
							if task.detail != toothPrompt {
								t.Error(task.detail)
								return
							}
							if won {
								w.resumePlayerAssistTask(e, task, "继续")
								continue
							}
							if paused || e.floor != 30007 || e.x != 16 || e.y != 10 {
								t.Error("incorrect manual handoff")
								return
							}
							paused = true
							w.resumePlayerAssistTask(e, task, "继续")
							w.tickPlayerAssistTasks()
							if task.state != "paused" || task.detail != toothPrompt {
								t.Error("early resume passed the guard")
								return
							}
							w.face(e, guard)
							w.npcEnemyTalk(e, guard)
							if win := e.window; win != nil {
								e.window = nil
								w.npcEnemyReply(e, guard, win, BtnYes, "")
							}
							continue
						}
						w.tickPlayerAssistTasks()
					} else {
						if e.aiActor.resident.script == nil {
							break
						}
						w.stepResidentScript(e)
					}
				}
				if mode == "unready" || mode == "indirect" {
					if fought || e.floor != 30007 || e.x != 16 || e.y != 10 || e.aiActor.resident.script != nil {
						t.Errorf("unsafe stop at %d (%d,%d)", e.floor, e.x, e.y)
					}
				} else if !won || !fought || paused != (mode == "player") || e.floor != 30008 || e.x != 74 || e.y != 75 || e.assistTask != nil || !player && e.aiActor.resident.script != nil {
					t.Errorf("paused=%v fought=%v won=%v at %d (%d,%d)", paused, fought, won, e.floor, e.x, e.y)
				}
				done = true
			})
			if !done {
				t.Error("incomplete")
			}
		})
	}
}

// Exercise the native victory callback when a waiting player follows a leader.
func TestToothFollower(t *testing.T) {
	for _, mode := range []string{"participant", "spectator"} {
		t.Run(mode, func(t *testing.T) { testToothFollower(t, mode) })
	}
}
func testToothFollower(t *testing.T, mode string) {
	w, db, _ := setup(t)
	follower := newChar(t, db, "tooth-follower", 30007, 16, 10)
	w.Enter(follower, &fakeClient{})
	id := int(follower.ID)
	c := newChar(t, db, "tooth-leader", 30007, 16, 10)
	w.Enter(c, &fakeClient{})
	guard := findNPC(t, w, "NPCEnemy", "300/sb_hba7.arg")
	done := false
	w.Do(func() {
		leader, e := w.players[int(c.ID)], w.players[id]
		w.placeOnFloor(e, 30007, 16, 10, 0)
		w.joinPartyMain(e, leader)
		route := &activities.NativeRoute{Steps: make([]activities.NativeRouteStep, 5)}
		route.Steps[0] = activities.NativeRouteStep{ToothGuard: true, Action: activities.RouteWalk, Floor: 30007}
		task := &playerAssistTask{state: "paused", detail: toothPrompt, training: &playerAssistTraining{destination: residentTrainingDestination{script: route}}}
		e.assistTask = task
		members := []*entity{leader}
		if mode == "participant" {
			members = append(members, e)
		}
		w.npcEnemyDying(leader, guard, members)
		if e.floor != 30008 || task.training.step != 4 || task.state != "paused" {
			t.Error("follower missed the victory")
		}
		w.leaveParty(e, true)
		w.resumePlayerAssistTask(e, task, "继续")
		if task.state != "running" {
			t.Error("resume blocked after party victory")
		}
		done = true
	})
	if !done {
		t.Error("incomplete")
	}
}
