package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// A released walk that stops for something other than the player's own pause
// still belongs to the player once they continue by hand. Automatic resumes
// keep the first deadline.
func TestAssistReleasedWalkExplicitResume(t *testing.T) {
	for _, kind := range []string{"path", "tile", "learned"} {
		for _, tc := range []struct {
			name    string
			release int    // seconds until the player steps aside
			stop    string // what pauses the released walk
			hold    int    // seconds until the walk goes on
			fresh   bool   // the reblocked walk gets a new 30 seconds
		}{
			{"npc then resume, old deadline passed", 29, "npc", 5, true},
			{"npc then resume, old deadline ahead", 10, "npc", 5, true},
			{"window then resume, old deadline passed", 29, "window", 5, true},
			{"window closes by itself, deadline ahead", 10, "window-auto", 5, false},
			{"window closes by itself, deadline passed", 29, "window-auto", 5, false},
			{"no pause, second 29", 29, "", 0, false},
			{"manual pause then resume", 29, "user", 5, true},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				w, e, _, now := assistWalkFixture(1)
				w.cmds = make(chan func())
				e.visible = map[int]bool{}
				control := func(action string) {
					go func() { (<-w.cmds)() }()
					w.AssistTaskControl(e.id, proto.AssistTaskControl{Action: action})
				}
				task := &playerAssistTask{state: "running"}
				e.assistTask = task
				at := 2
				walk := func() { w.stepPlayerJourney(e, task) }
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

				*now = now.Add(time.Duration(tc.release) * time.Second)
				w.removeFromFloor(block)
				w.advanceAssistTask(e, task)
				if task.state != "running" || e.x != 1 {
					t.Fatalf("not released: %+v at %d", task.result(), e.x)
				}

				npc := &entity{id: 3, kind: "npc", floor: 1, x: at}
				switch tc.stop {
				case "npc":
					w.addToFloor(npc)
					walk()
					if task.state != "paused" || task.reason != assistReasonPath || task.resume.auto() {
						t.Fatalf("npc did not hand back: %+v", task.result())
					}
				case "window", "window-auto":
					e.window = &npcWindow{}
					w.advanceAssistTask(e, task)
					if task.state != "paused" || task.reason != assistReasonBusy || !task.resume.free {
						t.Fatalf("window did not pause: %+v", task.result())
					}
				case "user":
					control("pause")
				}
				*now = now.Add(time.Duration(tc.hold) * time.Second)
				w.removeFromFloor(npc)
				e.window = nil
				switch tc.stop {
				case "npc", "window", "user":
					control("resume")
				case "window-auto":
					w.advanceAssistTask(e, task)
				}
				if task.state != "running" || e.x != 1 {
					t.Fatalf("not resumed: %+v at %d", task.result(), e.x)
				}

				w.addToFloor(block)
				walk()
				want := first
				if tc.fresh {
					want = now.Add(30 * time.Second)
				}
				if !now.Before(want) {
					if task.state != "paused" || task.resume.auto() {
						t.Fatalf("automatic resume renewed the wait: %+v", task.result())
					}
					return
				}
				if task.state != "paused" || task.resume.tile == nil {
					t.Fatalf("stopped at once: %+v", task.result())
				}
				if got := task.resume.tile.until; !got.Equal(want) {
					t.Fatalf("waits %v, want %v", got.Sub(*now), want.Sub(*now))
				}
			})
		}
	}
}

// A continue that is refused, or that finds the task already running, leaves
// the first deadline alone and grants nothing.
func TestAssistReleasedWalkRefusedResume(t *testing.T) {
	const epoch = "0123456789abcdef0123456789abcdef."
	for _, tc := range []struct {
		name     string
		campaign bool
		prepare  func(*entity, *playerAssistTask)
		command  proto.AssistTaskControl
		running  bool // sent after the walk continued by itself
		resumes  bool // the control case: this one takes effect
	}{
		{name: "accepted", resumes: true},
		{name: "accepted recovery policy", resumes: true, command: proto.AssistTaskControl{RecoveryPolicyID: epoch + "2"}, campaign: true,
			prepare: func(e *entity, task *playerAssistTask) {
				e.assist.recoveryPolicy = assistRecoveryPolicy{enabled: true, epoch: epoch[:32], seq: 2, applied: epoch + "2"}
			}},
		{name: "old recovery policy", command: proto.AssistTaskControl{RecoveryPolicyID: epoch + "1"}, campaign: true,
			prepare: func(e *entity, task *playerAssistTask) {
				e.assist.recoveryPolicy = assistRecoveryPolicy{enabled: true, epoch: epoch[:32], seq: 2, applied: epoch + "2"}
			}},
		{name: "old ticket", command: proto.AssistTaskControl{ConfirmTicket: true, RouteHash: "old"},
			prepare: func(e *entity, task *playerAssistTask) {
				task.travelTicketTo, task.ticket, task.ticketPrompt = 2, "feather", "current"
			}},
		{name: "already running", running: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, e, _, now := assistWalkFixture(1)
			w.cmds = make(chan func())
			e.visible = map[int]bool{}
			e.char.Gold = 5000
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{}}
			e.assistTask = task
			task.training.destination.campaign = tc.campaign
			goal := aiWaypoint{x: 13}
			route := activities.Route{Floor: 1, At: activities.Point{13, 0}, Action: activities.RouteWalk}
			walk := func() { w.walkPlayerAssistRoute(e, task, route, goal) }
			resume := func() {
				tc.command.Action = "resume"
				go func() { (<-w.cmds)() }()
				w.AssistTaskControl(e.id, tc.command)
			}
			block := &entity{id: 2, kind: "player", floor: 1, x: 3}
			w.addToFloor(block)
			walk()
			if task.state != "paused" || task.resume.tile == nil {
				t.Fatalf("no wait: %+v", task.result())
			}
			first := task.resume.tile.until
			*now = now.Add(10 * time.Second)
			w.removeFromFloor(block)
			w.advanceAssistTask(e, task)

			// A window interrupts the released walk; closing it continues alone.
			e.window = &npcWindow{}
			w.advanceAssistTask(e, task)
			if task.state != "paused" || !task.resume.free {
				t.Fatalf("window did not pause: %+v", task.result())
			}
			if tc.prepare != nil {
				tc.prepare(e, task)
			}
			*now = now.Add(5 * time.Second)
			if !tc.running {
				resume()
				if got := task.state == "running"; got != tc.resumes {
					t.Fatalf("resumed = %v, want %v: %+v", got, tc.resumes, task.result())
				}
			}
			e.window = nil
			if task.state == "paused" {
				w.advanceAssistTask(e, task)
			}
			if tc.running {
				resume()
			}
			if task.state != "running" || e.x != 1 {
				t.Fatalf("not continued: %+v at %d", task.result(), e.x)
			}
			if task.confirmTravelTicket || task.confirmCaveFeather || task.training.confirmTicket || task.goldRemaining != 0 || e.char.Gold != 5000 {
				t.Fatalf("resume granted a cost: %+v", task)
			}

			w.addToFloor(block)
			walk()
			want := first
			if tc.resumes {
				want = now.Add(30 * time.Second)
			}
			if task.resume.tile == nil || !task.resume.tile.until.Equal(want) {
				t.Fatalf("wait = %+v, want until %v (now %v)", task.resume.tile, want, *now)
			}
		})
	}

	// These holds need an answer first, so nothing continues them by itself.
	for _, tc := range []struct {
		name    string
		task    *playerAssistTask
		command proto.AssistTaskControl
	}{
		{"mm offer", &playerAssistTask{reason: mmConsent, mm: &playerMMGoal{}}, proto.AssistTaskControl{}},
		{"rebirth", &playerAssistTask{reason: darkConsent, detail: "current", rebirth: &playerAssistRebirth{chain: true}}, proto.AssistTaskControl{ConfirmRebirth: "old"}},
		{"held policy", &playerAssistTask{recoveryPolicyHold: true, training: &playerAssistTraining{destination: residentTrainingDestination{campaign: true}}}, proto.AssistTaskControl{RecoveryPolicyID: "bad"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, e, _, _ := assistWalkFixture(1)
			w.cmds = make(chan func())
			tc.task.state = "paused"
			e.assistTask = tc.task
			wait := &assistTileWait{}
			e.assist.releasedTile = wait
			tc.command.Action = "resume"
			go func() { (<-w.cmds)() }()
			w.AssistTaskControl(e.id, tc.command)
			if tc.task.state != "paused" || e.assist.releasedTile != wait {
				t.Fatalf("refused resume: state %s, kept %v", tc.task.state, e.assist.releasedTile == wait)
			}
		})
	}
}
