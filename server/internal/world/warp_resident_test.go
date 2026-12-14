package world

import (
	"os"
	"testing"
	"time"
)

// Exercise the regular resident scheduler while the gate is shut. A
// duplicate request must leave the original assignment intact.
func TestWarpResidentReturn(t *testing.T) {
	for _, tc := range []struct {
		name, id                      string
		start, x, y, closed, open, to int
	}{
		{"night", "s2-a92af8604141-maze874", 400, 87, 103, 1200, 1588, 42},
		{"day", "s2-dde9cbd97260-day874", 6000, 73, 55, 2100, 3697, 41},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := os.Getenv("STONEAGE_DREAM_TEST_LIBRARY")
			if path == "" {
				path = "../activities/imports/dream-" + tc.name + ".json"
			}
			w, _, playerID, _, now := gapPlayer(t, "wait-"+tc.name)
			var e *entity
			w.Do(func() {
				*now = time.Unix(saEra+int64(tc.closed), 0)
				w.Rules.EncounterRate = 0
				e = contractTestResident(t, w, tc.start, tc.x, tc.y)
				w.EnableAIResidentExpeditions()
				w.aiActors.adaptiveTraining = true
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Error(err)
					return
				}
				w.EnableResidentLedgerModel()
				w.placeOnFloor(e, tc.start, tc.x, tc.y, 0)
				e.char.Level = 100
				w.giveDrops(e, []int{2603}, nil)
			})
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			w.Do(func() {
				r := e.aiActor.resident
				l := w.ensureResidentWorkLedger(e)
				stats := &w.aiActors.workLedgerStats.Model
				reply := w.assignResidentScript(e, tc.id)
				run := r.sharedAssist
				if run == nil || run.id != tc.id {
					t.Error(reply)
					return
				}
				// Mirror planner attribution without calling a model.
				l.planner.assist = run
				bag, gold := e.inv.String(), e.char.Gold
				// The fixture owns an experience fruit. Only the ordinary field
				// controller may use it after the walk returns control.
				withoutFruit := *e.inv
				for i, item := range withoutFruit {
					if item != nil && item.ID == placeholderExperienceItem {
						withoutFruit[i] = nil
					}
				}
				var finish assistRoutePoint
				var unchanged bool
				w.aiActors.nextTick = *now
				tick := func() {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickAIActors()
					w.tickConfiguredFieldRecovery()
					w.tickPlayerAssistTasks()
					w.tickHumanStayEncounters()
					// The next resident decision can move off the destination on this same tick.
					if run.task.state == "done" && r.sharedAssist == run {
						finish = assistRoutePoint{e.floor, e.x, e.y}
						unchanged = e.inv.String() == bag && e.char.Gold == gold
					}
					if r.sharedAssistHandback.gate == run && e.inv.String() != bag {
						if e.addExp.secs <= 0 || e.inv.String() != withoutFruit.String() {
							t.Error("unexpected inventory change during independent activity")
						}
						bag = withoutFruit.String()
					}
				}
				for range 350 {
					tick()
					if r.sharedAssist == nil {
						break
					}
				}
				if r.sharedAssist != nil || e.assistTask != nil || r.sharedAssistHandback.id != tc.id || e.floor != 400 {
					t.Errorf("no handback at %d %d,%d (%s)", e.floor, e.x, e.y, run.task.detail)
					return
				}
				if stats.AssistFailed != 0 || l.planner.recentFailure != "" {
					t.Errorf("door counted as failure %d %s", stats.AssistFailed, l.planner.recentFailure)
				}
				if msg := w.assignResidentScript(e, tc.id); msg != "已在等待洞口开放，届时将继续原脚本。" || r.sharedAssistHandback.gate != run || r.sharedAssist != nil {
					t.Errorf("repeat dispatch replaced original assignment: %s", msg)
					return
				}
				if w.startResidentSharedAssist(e, tc.id, run.title) || r.sharedAssistHandback.gate != run {
					t.Error("shared entry replaced pending walk")
					return
				}
				for now.Unix() < saEra+int64(tc.open)-1 {
					tick()
					if r.sharedAssist != nil {
						t.Errorf("retried %s at %d on %d", r.sharedAssist.id, now.Unix()-saEra, e.floor)
						return
					}
				}

				// The portal may open between two resident decisions. Hold the
				// next decision back for a tick, then use the real actor scheduler.
				e.aiActor.nextStep = now.Add(2 * time.Second)
				tick()
				if r.sharedAssist != nil || r.sharedAssistHandback.gate != run {
					t.Error("resumed before the resident was due")
					return
				}
				for range 10 {
					due := !now.Add(time.Second).Before(w.aiActors.nextTick) && !now.Add(time.Second).Before(e.aiActor.nextStep)
					tick()
					if due || r.sharedAssist != nil {
						break
					}
				}
				if r.sharedAssist != run || e.assistTask != run.task || l.planner.assist != run || r.sharedAssistHandback.gate != nil {
					t.Error("first eligible decision did not reclaim the original assignment")
					return
				}
				player := w.players[playerID]
				old := e.aiActor.commission
				e.aiActor.commission.ID, e.aiActor.commission.Player, e.aiActor.commission.State = 1, player.char.ID, "ready"
				if reply := w.arrangeCommissionMeeting(player, e); e.aiActor.meeting != nil || reply != "我暂时走不开，稍后再约吧。" {
					t.Errorf("promised delivery during resumed walk: %s", reply)
				}
				e.aiActor.commission = old
				for i := 0; i < 100 && e.floor != tc.to; i++ {
					tick()
				}
				if e.floor != tc.to || e.x != 11 || e.y != 8 || r.sharedAssist == nil || r.sharedAssist.task != run.task {
					t.Errorf("no continuation at %d %d,%d", e.floor, e.x, e.y)
					return
				}
				for range 400 {
					tick()
					if r.sharedAssist == nil {
						break
					}
				}
				if tally := w.scriptContracts[tc.id]; tally == nil || tally.Runs != 1 || tally.Matches != 1 || len(tally.Mismatches) != 0 {
					t.Errorf("independent activity charged to walk: %+v", tally)
				}
				if run.task.state != "done" || finish != (assistRoutePoint{tc.to, 33, 42}) || stats.AssistCompleted != 1 || stats.AssistFailed != 0 || !unchanged {
					t.Errorf("finish %s at %d %d,%d completed=%d failed=%d", run.task.state, finish.Floor, finish.X, finish.Y, stats.AssistCompleted, stats.AssistFailed)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

// A deferred route cannot take over a new life, a different task or
// a later game day, even when the gate happens to be open.
func TestWarpResidentExpiry(t *testing.T) {
	w, _, _, _, now := gapPlayer(t, "expiry")
	w.Do(func() {
		*now = time.Unix(saEra+2100, 0)
		e := contractTestResident(t, w, 400, 87, 102)
		r := e.aiActor.resident
		run := &residentSharedAssist{entity: e, id: "s2-a92af8604141-maze874", task: &playerAssistTask{state: "paused", reason: assistReasonWarpTime, training: &playerAssistTraining{}}}
		h := residentSharedAssistHandback{gate: run, id: run.id, reason: assistReasonWarpTime, at: *now}
		check := func(name string) {
			t.Helper()
			if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || r.sharedAssistHandback.gate != nil {
				t.Errorf("%s retained stale walk", name)
			}
		}
		r.sharedAssistHandback = h
		meeting := &commissionMeeting{floor: 400, order: 1, until: now.Add(10 * time.Minute)}
		e.aiActor.meeting = meeting
		if w.stepResidentSharedAssist(e) || e.aiActor.meeting != meeting || r.sharedAssist != nil || r.sharedAssistHandback.gate != run {
			t.Error("gate preempted a delivery appointment")
			return
		}
		e.aiActor.meeting = nil
		r.sharedAssistHandback.at = now.Add(-saDay * time.Second)
		check("expired")
		r.sharedAssistHandback = h
		r.sharedAssistHandback.gateLedger = &residentWorkLedger{}
		check("new ledger")
		r.sharedAssistHandback = h
		e.assistTask = &playerAssistTask{state: "running"}
		check("another task")
		e.assistTask = nil
		r.sharedAssistHandback = h
		w.releaseResidentSharedAssist(e.aiActor)
		check("logout")
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
