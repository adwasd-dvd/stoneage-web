package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestDreamDelivery(t *testing.T) {
	for _, floor := range []int{41, 42} {
		t.Run(itoa(floor), func(t *testing.T) { runTestDreamDelivery(t, floor) })
	}
}
func runTestDreamDelivery(t *testing.T, floor int) {
	for _, kind := range []string{"player", "resident"} {
		for i, flags := range []string{"4", "4,32", "4,32,33"} {
			job := "quest:dream-deliver-" + itoa(i+1)
			t.Run(kind+itoa(i+1), func(t *testing.T) {
				plan, ok := playerAssistPlan(job)
				if !ok {
					t.Fatal(job)
				}
				w, _, id, _, now := gapPlayer(t, "delivery")
				var e *entity
				w.Do(func() {
					e = w.players[id]
					if kind == "resident" {
						e = contractTestResident(t, w, floor, 33, 42)
						e.char.Vital, e.char.Str, e.char.Dex, e.char.HP = 300, 500, 300, -1
					}
					w.placeOnFloor(e, floor, 33, 42, 0)
					w.Rules.EncounterRate = 0
					e.char.Level = 100
					e.char.NowEvents = itoa(32 + i)
					e.char.EndEvents = flags
					w.giveDrops(e, []int{2603}, nil)
				})
				if kind == "player" {
					w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start", ConfirmItems: []int{2603}})
				}
				w.Do(func() {
					battles := 0
					for range 70 {
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						if kind == "player" {
							w.tickPlayerAssistTasks()
						} else {
							w.pursueResidentActivity(e, plan.ID)
						}
						if e.fight != nil {
							battles++
							w.endBattle(e.fight.room, e.fight.slot/battle.SideOffset)
							if e.floor != 41 || e.x != 33 || e.y != 39 {
								t.Errorf("warp %d %d %d", e.floor, e.x, e.y)
								return
							}
						}
						if e.assistTask != nil && e.assistTask.state == "paused" {
							t.Error(e.assistTask.detail)
							break
						}
					}
					if battles != 1 || !e.eventDone(32+i) || w.hasItem(e, 2603) || w.countItem(e, 2606-i) != 1 || e.assistTask != nil {
						t.Errorf("battle=%d pos=%d %d %d events=%s now=%s bag=%s", battles, e.floor, e.x, e.y, e.char.EndEvents, e.char.NowEvents, e.inv.String())
					}
				})
				if w.Panics() != 0 {
					t.Fatal("panic")
				}
			})
		}
	}
}

func TestDreamDeliveryStops(t *testing.T) {
	for _, floor := range []int{41, 42} {
		t.Run(itoa(floor), func(t *testing.T) { runTestDreamDeliveryStops(t, floor) })
	}
}
func runTestDreamDeliveryStops(t *testing.T, floor int) {
	const job = "quest:dream-deliver-1"
	for _, mode := range []string{"no-approval", "no-request", "wrong-round", "lost", "distant", "resume", "missing"} {
		t.Run(mode, func(t *testing.T) {
			w, _, id, _, now := gapPlayer(t, "delivery-stop")
			var e *entity
			w.Do(func() {
				e = w.players[id]
				w.placeOnFloor(e, floor, 33, 42, 0)
				if mode == "distant" {
					w.placeOnFloor(e, floor, 36, 44, 0)
				}
				if mode == "resume" {
					w.placeOnFloor(e, 41, 33, 39, 0)
				}
				w.Rules.EncounterRate = 0
				e.char.Level = 100
				e.char.NowEvents = "32"
				e.char.EndEvents = "4"
				if mode == "no-request" {
					e.char.NowEvents = ""
				}
				if mode == "wrong-round" {
					e.char.NowEvents = "33"
				}
				if mode != "missing" {
					w.giveDrops(e, []int{2603}, nil)
					if mode == "resume" {
						for slot, item := range e.inv {
							if item == nil {
								e.inv[slot] = w.newItem(w.game.Items[2469])
							}
						}
					}
				}
			})
			command := proto.AssistTaskControl{ID: job, Action: "start", ConfirmItems: []int{2603}, StartAnyway: true}
			if mode == "no-approval" {
				command.ConfirmItems = nil
			}
			w.AssistTaskControl(id, command)
			w.Do(func() {
				battles := 0
				for range 40 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					if e.fight != nil {
						battles++
						w.endBattle(e.fight.room, 1-e.fight.slot/battle.SideOffset)
					}
				}
				if mode == "resume" {
					if battles != 0 || !e.eventDone(32) || w.hasItem(e, 2603) || !w.hasItem(e, 2606) {
						t.Error("did not resume delivery")
					}
					return
				}
				if (mode == "lost" && battles != 1) || (mode != "lost" && battles != 0) || e.eventDone(32) || w.hasItem(e, 2606) || w.hasItem(e, 2603) != (mode != "missing") {
					t.Errorf("unexpected delivery or battle count %d", battles)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
