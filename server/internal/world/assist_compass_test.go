package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestCompassGuardians(t *testing.T) {
	for _, mode := range []string{"player", "resident"} {
		t.Run(mode, func(t *testing.T) {
			w, _, id, _, now := gapPlayer(t, "compass")
			const job = "quest:compass-guardians"
			plan, ok := playerAssistPlan(job)
			if !ok {
				t.Fatal("missing plan")
			}
			var e *entity
			w.Do(func() {
				w.Rules.EncounterRate = 0
				e = w.players[id]
				if mode == "resident" {
					e = contractTestResident(t, w, 31603, 31, 31)
				} else {
					w.placeOnFloor(e, 31603, 31, 31, 0)
				}
				e.char.Level = 100
			})
			if mode == "player" {
				for _, consent := range [][]int{nil, {2528, 2529, 2530}} {
					w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start", ConfirmItems: consent})
					w.Do(func() {
						if e.assistTask != nil || e.fight != nil {
							t.Error("started without consent")
						}
					})
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start", ConfirmItems: []int{2528, 2529, 2530, 2531}})
			}
			w.Do(func() {
				fights := 0
				for i := 0; i < 1500 && e.floor != 31609; i++ {
					*now = now.Add(2 * time.Second)
					e.stepTokens = StepBurst
					if mode == "player" {
						w.tickPlayerAssistTasks()
					} else {
						w.pursueResidentActivity(e, plan.ID)
					}
					if e.floor == 31604 {
						for _, item := range plan.Reward.SpendItems {
							if w.hasItem(e, item) {
								t.Errorf("first gate retained %d", item)
								return
							}
						}
					}
					if e.fight != nil {
						gem := 2528 + fights%4
						// Stage a solo win but leave drop assignment and teleport to combat settlement.
						for _, f := range e.fight.b.F[battle.SideOffset:] {
							if f != nil && !f.Player {
								f.HP, f.KilledBy = 0, e.fight.slot
							}
						}
						w.resolveTurn(e.fight.room)
						fights++
						if !w.hasItem(e, gem) {
							t.Errorf("missing drop %d after battle %d at %d (%d,%d)", gem, fights, e.floor, e.x, e.y)
							return
						}
					}
				}
				if fights != 8 || e.floor != 31609 || !w.nativeActivityComplete(e, plan) {
					step, _ := w.nativeActivityStep(e, plan)
					t.Errorf("stopped after %d fights at %d (%d,%d) step=%s", fights, e.floor, e.x, e.y, step.Task)
					if e.assistTask != nil {
						t.Log(e.assistTask.state, e.assistTask.detail)
					} else if e.aiActor != nil {
						t.Log(e.aiActor.goal)
					}
				}
				for _, item := range plan.Reward.SpendItems {
					if w.hasItem(e, item) {
						t.Errorf("unspent gem %d", item)
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestCompassPreparation(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "compass-prep")
	plan, _ := playerAssistPlan("quest:compass-guardians")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 100
		for _, floor := range []int{31603, 31606} {
			w.placeOnFloor(e, floor, 49, 25, 0)
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				e.inv[i] = w.newItem(w.game.Items[19625])
			}
			if step, ok := w.nativeActivityStep(e, plan); !ok || step.Blocked == "" || step.BagNeed != 1 {
				t.Error("full bag did not pause")
			}
			for i, item := range plan.Reward.SpendItems {
				e.inv[data.EquipSlots+i] = w.newItem(w.game.Items[item])
			}
			if step, ok := w.nativeActivityStep(e, plan); !ok || step.Blocked != "" || step.Target.Action != "gate" {
				t.Error("all four should enable the gate")
			}
			e.inv[data.ItemSlots-1] = w.newItem(w.game.Items[2528])
			if step, ok := w.nativeActivityStep(e, plan); !ok || step.Blocked == "" {
				t.Error("duplicate not blocked")
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
