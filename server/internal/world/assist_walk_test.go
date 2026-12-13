package world

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func assistWalkFixture(speed float64) (*World, *entity, *fakeClient, *time.Time) {
	makeFloor := func(id int) *data.Floor {
		return &data.Floor{ID: id, W: 16, H: 1, Tiles: slices.Repeat([]uint16{1}, 16), Objs: make([]uint16, 16)}
	}
	game := &data.Game{
		Floors: map[int]*data.Floor{1: makeFloor(1), 2: makeFloor(2)},
		Tiles:  data.TileSet{0: {Walkable: 1}, 1: {Walkable: 1}},
	}
	now := time.Unix(1000, 0)
	client := &fakeClient{}
	e := &entity{id: 1, kind: "player", floor: 1, x: 1, stepTokens: StepBurst, client: client, pets: &petBag{}}
	w := &World{game: game, Rules: DefaultRules(), now: func() time.Time { return now },
		floors: make(map[int]map[int]*entity), players: map[int]*entity{e.id: e}}
	w.Rules.WalkSpeed = speed
	w.addToFloor(e)
	return w, e, client, &now
}

func TestHumanAssistWalkMatchesManual(t *testing.T) {
	const first, last = 1, 13
	for _, speed := range []struct {
		scale float64
		gap   time.Duration
	}{{1, 260 * time.Millisecond}, {3, 87 * time.Millisecond}} {
		for _, mode := range []string{"manual", "catalog", "imported", "trace"} {
			t.Run(fmt.Sprintf("%gx/%s", speed.scale, mode), func(t *testing.T) {
				w, e, client, now := assistWalkFixture(speed.scale)
				start := *now
				route := activities.Route{Floor: 1, At: activities.Point{last, 0},
					Checkpoints: []activities.Point{{7, 0}}, ExactCheckpoints: true, Action: "walk"}
				var trace []assistRouteMove
				for x := first; x < last; x++ {
					from, to := assistRoutePoint{1, x, 0}, assistRoutePoint{1, x + 1, 0}
					trace = append(trace, assistRouteMove{From: from, Through: to, To: to})
				}
				task := &playerAssistTask{state: "running"}
				e.assistTask = task
				if mode == "imported" {
					program := &activities.Script{ID: "test-imported-walk", Code: [][]string{
						{"set", "快速行走", "1"}, {"walkpos", "13", "0"}, {"end"},
					}, Contract: &activities.ScriptContract{
						Requires: activities.ContractRequires{At: &activities.ContractPlace{Floor: 1, Anchor: activities.Point{first, 0}}},
					}}
					native, err := w.compileScript2Route(program, nil)
					if err != nil {
						t.Fatal(err)
					}
					e.char.Level = 1
					task.training = &playerAssistTraining{destination: residentTrainingDestination{
						floor: 1, anchor: aiWaypoint{x: last}, script: native, program: program,
					}}
				}
				actorTick := start.Add(300 * time.Millisecond)
				for step := 0; step < last-first; step++ {
					switch {
					case mode == "manual":
						// v0.2.3 field.js sends Move once per EnterFloor.step.
						*now = start.Add(time.Duration(step*w.clientStepMs()) * time.Millisecond)
						w.movePlayer(e, e.x, e.y, 5)
					case step == 0 && mode == "catalog":
						w.walkPlayerAssistRoute(e, task, route, aiWaypoint{x: last})
					case step == 0 && mode == "imported":
						w.tickPlayerAssistTasks()
					case step == 0:
						w.stepPlayerLearnedTrace(e, task, trace, "route")
					default:
						due := w.nextAssistWalk()
						if want := now.Add(speed.gap); due != want {
							t.Fatalf("step %d deadline %s, want %s", step, due, want)
						}
						if mode == "imported" && actorTick.Before(due) {
							*now = actorTick
							w.tickPlayerAssistTasks()
							if e.x != first+step || w.nextAssistWalk() != due {
								t.Fatal("actor recheck shifted an in-flight walking deadline")
							}
							actorTick = actorTick.Add(300 * time.Millisecond)
						}
						*now = due.Add(-time.Nanosecond)
						w.tickAssistWalks()
						if e.x != first+step {
							t.Fatal("walk ran before its deadline")
						}
						*now = due
						w.tickAssistWalks()
					}
					if e.x != first+step+1 {
						t.Fatalf("step %d reached %d", step, e.x)
					}
				}
				if got, want := now.Sub(start), (last-first-1)*speed.gap; got != want || !w.nextAssistWalk().IsZero() {
					t.Fatalf("elapsed %s want %s, pending %s", got, want, w.nextAssistWalk())
				}
				if mode == "imported" {
					if e.assistTask != task {
						t.Fatal("the walk deadline advanced a task action")
					}
					*now = actorTick
					w.tickPlayerAssistTasks()
					if e.assistTask != nil || task.state != "done" {
						t.Fatal("the regular actor tick must complete the route")
					}
				}
				if _, corrected := find[*proto.PosCorrect](client.take()); corrected {
					t.Fatal("unexpected correction")
				}
				t.Logf("%d steps in %s, zero corrections", last-first, (last-first-1)*speed.gap)
			})
		}
	}
}

func TestHumanAssistWalkInterruptions(t *testing.T) {
	for _, boundary := range []string{"pause", "stop", "battle", "battle-screen", "NPC-window", "follower", "party-change", "relocate", "ground-block", "rate-limit", "late-wakeup", "actor-recheck", "AI", "resident"} {
		t.Run(boundary, func(t *testing.T) {
			w, e, client, now := assistWalkFixture(3)
			task := &playerAssistTask{state: "running"}
			e.assistTask = task
			if boundary == "AI" || boundary == "resident" {
				e.aiActor = &aiActorProfile{}
				if boundary == "resident" {
					e.aiActor.resident = newAIResident(1)
				}
			}
			route := activities.Route{Floor: 1, At: activities.Point{13, 0}, Action: "walk"}
			w.walkPlayerAssistRoute(e, task, route, aiWaypoint{x: 13})
			wantX := 2
			wantCorrection := false
			switch boundary {
			case "pause":
				w.pausePlayerAssistTask(e, "pending player action")
			case "stop":
				w.finishPlayerAssistTask(e, "stopped", "stop")
			case "battle":
				e.fight = &fight{}
			case "battle-screen":
				e.battleScreenUntil = now.Add(time.Second)
			case "NPC-window":
				e.window = &npcWindow{}
			case "follower":
				e.party = &party{slots: [partyMax]*entity{{}, e}}
			case "party-change":
				e.party = &party{slots: [partyMax]*entity{e, {}}}
			case "relocate":
				// A same-floor relocation invalidates even an identical origin.
				w.placeOnFloor(e, e.floor, e.x, e.y, e.dir)
			case "ground-block":
				w.blockingGround = map[[3]int]int{{1, 3, 0}: 1}
				wantCorrection = true
			case "rate-limit":
				e.stepTokens = 0
				*now = now.Add(87 * time.Millisecond)
				e.lastStep = *now
				w.tickAssistWalks()
				if e.x != wantX || w.nextAssistWalk() != now.Add(87*time.Millisecond) {
					t.Fatal("step did not defer behind recent native movement")
				}
				e.lastStep = time.Time{} // no refill available at the next attempt
				wantCorrection = true
			case "late-wakeup":
				*now = now.Add(time.Second)
				wantX++
			case "actor-recheck":
				// An actor tick can replace the old route with another action.
				task.retryAt = now.Add(time.Second)
				w.tickPlayerAssistTasks()
			}
			*now = now.Add(87 * time.Millisecond)
			w.tickAssistWalks()
			_, corrected := find[*proto.PosCorrect](client.take())
			if e.x != wantX || corrected != wantCorrection {
				t.Fatalf("x=%d correction=%t, want %d/%t", e.x, corrected, wantX, wantCorrection)
			}
			if boundary != "late-wakeup" && !w.nextAssistWalk().IsZero() {
				t.Fatal("stale continuation")
			}
		})
	}
}

func TestHumanAssistWalkWarpStopsAtLanding(t *testing.T) {
	for _, dest := range []int{1, 2} {
		t.Run(fmt.Sprintf("floor-%d", dest), func(t *testing.T) {
			w, e, client, now := assistWalkFixture(3)
			w.game.Warps = map[int]map[[2]int]data.Warp{1: {{4, 0}: {ToFloor: dest, ToX: 8}}}
			task := &playerAssistTask{state: "running"}
			e.assistTask = task
			route := activities.Route{Floor: 1, At: activities.Point{4, 0}, To: dest, Action: activities.RouteWarp}
			landings := 0
			w.walkPlayerAssistRouteStep(e, task, route, aiWaypoint{x: 4, exitFloor: dest}, func() { landings++ })
			for range 3 {
				*now = now.Add(87 * time.Millisecond)
				w.tickAssistWalks()
			}
			floor, entered := find[*proto.EnterFloor](client.take())
			if e.floor != dest || e.x != 8 || !entered || floor.Step != 87 || landings != 1 || !w.nextAssistWalk().IsZero() {
				t.Fatalf("invalid landing: map %d x=%d, EnterFloor=%+v, landings=%d", e.floor, e.x, floor, landings)
			}
		})
	}
}

// assistReplayClock advances simulated time in synchronous player replays.
// Call both functions inside the same World.Do. A previous replay may have
// paused after a step whose simulated timestamp is ahead of wall time.
func assistReplayClock(w *World, e *entity) (tick, restore func()) {
	clock := w.now
	now := clock()
	if e.lastStep.After(now) {
		now = e.lastStep
	}
	w.now = func() time.Time { return now }
	return func() {
		now = now.Add(w.assistWalkGap())
		w.tickPlayerAssistTasks()
	}, func() { w.now = clock }
}
