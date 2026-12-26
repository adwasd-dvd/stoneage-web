package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func learnedWalkTrace(from, to int) (trace []assistRouteMove) {
	for x := from; x < to; x++ {
		next := assistRoutePoint{1, x + 1, 0}
		trace = append(trace, assistRouteMove{From: assistRoutePoint{1, x, 0}, Through: next, To: next})
	}
	return trace
}

// Players standing on a learned route may not restart it towards a timed exit
// further along the same trace. Only the first exit counts.
func TestAssistLearnedTimedExitAhead(t *testing.T) {
	const night, dusk, lastNight, morning = 2100, 1200, 3690, 3700 // seconds after saEra
	for _, tc := range []struct {
		name          string
		period        string
		start, clears int64
		behind        bool // the timed exit lies behind an untimed one
		waits         bool
	}{
		{"closed", "N", dusk, dusk + 5, false, false},
		{"closing", "N", lastNight, morning, false, false},
		{"open", "N", night, night + 5, false, false},
		{"untimed", "", dusk, dusk + 5, false, true},
		{"timed behind untimed", "N", dusk, dusk + 5, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			*now = time.Unix(saEra+tc.start, 0)
			exit := data.Warp{ToFloor: 2, ToX: 1, Period: tc.period}
			w.game.Warps = map[int]map[[2]int]data.Warp{1: {{4, 0}: exit}}
			trace := learnedWalkTrace(1, 4)
			trace[2].To = assistRoutePoint{2, 1, 0}
			if tc.behind {
				w.game.Warps = map[int]map[[2]int]data.Warp{1: {{4, 0}: {ToFloor: 2, ToX: 1}}, 2: {{2, 0}: {ToFloor: 1, ToX: 9, Period: tc.period}}}
				trace = append(trace, assistRouteMove{From: assistRoutePoint{2, 1, 0}, Through: assistRoutePoint{2, 2, 0}, To: assistRoutePoint{1, 9, 0}})
			}
			task := &playerAssistTask{state: "running", journey: &learnedAssistRoute{ID: "timed", Trace: trace}}
			e.assistTask = task
			block := &entity{id: 2, kind: "player", floor: 1, x: 2}
			w.addToFloor(block)
			w.stepPlayerJourney(e, task)
			if task.state != "paused" || e.x != 1 {
				t.Fatalf("not paused in place: %+v at %d", task.result(), e.x)
			}
			if task.resume.auto() != tc.waits {
				t.Errorf("auto resume = %v, want %v", task.resume.auto(), tc.waits)
			}
			w.removeFromFloor(block)
			*now = time.Unix(saEra+tc.clears, 0)
			w.advanceAssistTask(e, task)
			if got := task.state == "running"; got != tc.waits || e.floor != 1 || e.x != 1 {
				t.Fatalf("running = %v, want %v, at %d:%d", got, tc.waits, e.floor, e.x)
			}
			if tc.waits {
				w.stepPlayerJourney(e, task)
				if e.x != 2 {
					t.Fatalf("did not continue: %+v at %d", task.result(), e.x)
				}
			}
		})
	}
}

// Someone stepping aside and back before the walk takes a step must not renew
// the 30 seconds. A real step, or the player's own resume, starts a new wait.
func TestAssistBlockedStepKeepsDeadline(t *testing.T) {
	for _, kind := range []string{"path", "tile", "learned"} {
		for _, mode := range []string{"reblocked", "moved", "resumed"} {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				w, e, _, now := assistWalkFixture(1)
				e.visible = map[int]bool{}
				task := &playerAssistTask{state: "running"}
				e.assistTask = task
				walk := func() { w.stepPlayerJourney(e, task) }
				at := 2
				if kind == "learned" {
					task.journey = &learnedAssistRoute{ID: "busy", Trace: learnedWalkTrace(1, 13)}
				} else {
					task.training = &playerAssistTraining{}
					goal := aiWaypoint{x: 13}
					if kind == "tile" {
						goal.x = 3
					}
					at = 3
					route := activities.Route{Floor: 1, At: activities.Point{goal.x, 0}, Action: activities.RouteWalk}
					walk = func() { w.walkPlayerAssistRoute(e, task, route, goal) }
				}
				block := &entity{id: 2, kind: "player", floor: 1, x: at}
				w.addToFloor(block)
				walk()
				if task.state != "paused" || !task.resume.auto() {
					t.Fatalf("no wait: %+v", task.result())
				}
				first := task.resume.tile.until

				*now = now.Add(29 * time.Second)
				w.removeFromFloor(block)
				w.advanceAssistTask(e, task)
				if task.state != "running" || e.x != 1 {
					t.Fatalf("not released: %+v at %d", task.result(), e.x)
				}
				if mode == "moved" {
					walk()
					if e.x != 2 {
						t.Fatalf("did not step: %+v at %d", task.result(), e.x)
					}
					if kind == "learned" {
						block.x = at + 1
					}
					task.path = nil // search again instead of following the cached path
					*now = now.Add(time.Second)
				}
				w.addToFloor(block)
				walk()
				if task.state != "paused" || !task.resume.auto() {
					t.Fatalf("no second wait: %+v", task.result())
				}
				if mode == "moved" {
					if got := task.resume.tile.until; !got.Equal(now.Add(30 * time.Second)) {
						t.Fatalf("next step waits until %v, now %v", got, *now)
					}
					return
				}
				if got := task.resume.tile.until; !got.Equal(first) {
					t.Fatalf("deadline moved by %v", got.Sub(first))
				}

				*now = now.Add(time.Second)
				w.advanceAssistTask(e, task)
				w.removeFromFloor(block)
				for range 5 {
					*now = now.Add(time.Second)
					w.advanceAssistTask(e, task)
				}
				if task.state != "paused" || task.resume.auto() || e.x != 1 {
					t.Fatalf("restarted after the deadline: %+v at %d", task.result(), e.x)
				}
				if mode == "resumed" {
					w.addToFloor(block)
					w.resumePlayerAssistTask(e, task, "继续")
					walk()
					if task.state != "paused" || !task.resume.auto() || !task.resume.tile.until.Equal(now.Add(30*time.Second)) {
						t.Fatalf("resume did not start a new wait: %+v", task.result())
					}
				}
			})
		}
	}
}

// The release can also land exactly on the deadline, so the next block finds
// no time left at all.
func TestAssistBlockedStepAfterDeadline(t *testing.T) {
	w, e, _, now := assistWalkFixture(1)
	task := &playerAssistTask{state: "running", journey: &learnedAssistRoute{ID: "busy", Trace: learnedWalkTrace(1, 13)}}
	e.assistTask = task
	block := &entity{id: 2, kind: "player", floor: 1, x: 2}
	w.addToFloor(block)
	w.stepPlayerJourney(e, task)
	*now = now.Add(29 * time.Second)
	w.removeFromFloor(block)
	w.advanceAssistTask(e, task)
	if task.state != "running" {
		t.Fatalf("not released: %+v", task.result())
	}
	*now = now.Add(2 * time.Second)
	w.addToFloor(block)
	w.stepPlayerJourney(e, task)
	if task.state != "paused" || task.resume.auto() || task.help.pauseID == "" {
		t.Fatalf("waited past the deadline: %+v", task.result())
	}
}

// A learned route keeps its script help after the wait times out. The
// player's own pause withdraws it.
func TestAssistLearnedTimeoutKeepsHelp(t *testing.T) {
	for _, mode := range []string{"timeout", "manual"} {
		t.Run(mode, func(t *testing.T) {
			w, e, client, now := assistWalkFixture(1)
			task := &playerAssistTask{state: "running", journey: &learnedAssistRoute{ID: "busy", Trace: learnedWalkTrace(1, 13)}}
			e.assistTask = task
			block := &entity{id: 2, kind: "player", floor: 1, x: 2}
			w.addToFloor(block)
			w.stepPlayerJourney(e, task)
			if task.state != "paused" || !task.resume.auto() {
				t.Fatalf("no wait: %+v", task.result())
			}
			if msg := lastAssistStatus(client); msg.PauseKind != string(assistReasonPath) || msg.Resume == "" || msg.HelpID == "" {
				t.Fatalf("no wait notice: %+v", msg)
			}
			if mode == "manual" {
				w.pausePlayerAssistTaskFor(e, assistReasonUser, "手动暂停")
			}
			*now = now.Add(30 * time.Second)
			w.advanceAssistTask(e, task)
			w.removeFromFloor(block)
			for range 3 {
				*now = now.Add(time.Second)
				w.advanceAssistTask(e, task)
			}
			if task.state != "paused" || task.resume.auto() || e.x != 1 {
				t.Fatalf("restarted: %+v at %d", task.result(), e.x)
			}
			msg := lastAssistStatus(client)
			if msg == nil || msg.Resume != "" || (msg.HelpID != "") != (mode == "timeout") || msg.HelpID != task.help.pauseID ||
				mode == "timeout" && msg.PauseKind != string(assistReasonPath) {
				t.Fatalf("status %+v, help %q", msg, task.help.pauseID)
			}
		})
	}
}

// The hold button sends "pause". It must stick once the way clears, during
// the wait as well as in the gap between the release and the first step, and
// continuing by hand must get a full wait instead of the used-up deadline.
func TestAssistManualHoldEndsWait(t *testing.T) {
	for _, kind := range []string{"path", "tile", "learned"} {
		for _, mode := range []string{"waiting", "released"} {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				w, e, client, now := assistWalkFixture(1)
				e.visible = map[int]bool{}
				w.cmds = make(chan func())
				control := func(action string) {
					go func() { (<-w.cmds)() }()
					w.AssistTaskControl(e.id, proto.AssistTaskControl{Action: action})
				}
				task := &playerAssistTask{state: "running"}
				e.assistTask = task
				walk := func() { w.stepPlayerJourney(e, task) }
				at := 2
				if kind == "learned" {
					task.journey = &learnedAssistRoute{ID: "busy", Trace: learnedWalkTrace(1, 13)}
				} else {
					task.training = &playerAssistTraining{}
					goal := aiWaypoint{x: 13}
					if kind == "tile" {
						goal.x = 3
					}
					at = 3
					route := activities.Route{Floor: 1, At: activities.Point{goal.x, 0}, Action: activities.RouteWalk}
					walk = func() { w.walkPlayerAssistRoute(e, task, route, goal) }
				}
				block := &entity{id: 2, kind: "player", floor: 1, x: at}
				w.addToFloor(block)
				walk()
				if task.state != "paused" || !task.resume.auto() {
					t.Fatalf("no wait: %+v", task.result())
				}
				if mode == "released" {
					*now = now.Add(29 * time.Second)
					w.removeFromFloor(block)
					w.advanceAssistTask(e, task)
					if task.state != "running" || e.x != 1 {
						t.Fatalf("not released: %+v at %d", task.result(), e.x)
					}
				}
				control("pause")
				msg := lastAssistStatus(client)
				if task.state != "paused" || msg == nil || msg.PauseKind != string(assistReasonUser) || msg.Resume != "" || msg.HelpID != "" {
					t.Fatalf("not held: %+v", msg)
				}
				if mode == "waiting" {
					w.removeFromFloor(block)
				}
				for range 35 { // the way is clear, before and after the old deadline
					*now = now.Add(time.Second)
					w.advanceAssistTask(e, task)
				}
				if task.state != "paused" || e.x != 1 || task.training != nil && task.training.step != 0 {
					t.Fatalf("moved on while held: %+v at %d", task.result(), e.x)
				}

				w.addToFloor(block)
				control("resume")
				if task.state != "running" {
					t.Fatalf("not resumed: %+v", task.result())
				}
				walk()
				if task.state != "paused" || !task.resume.auto() || !task.resume.tile.until.Equal(now.Add(30*time.Second)) {
					t.Fatalf("no fresh wait: %+v", task.result())
				}
			})
		}
	}
}
