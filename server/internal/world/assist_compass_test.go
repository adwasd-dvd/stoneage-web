package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestCompassGuardians(t *testing.T) {
	testCompassRoute(t, "quest:compass-guardians", 31603, 31, 31, 8)
}

func TestCompassSummit(t *testing.T) {
	testCompassRoute(t, "quest:compass-summit", 31609, 49, 4, 4)
}

func testCompassRoute(t *testing.T, job string, floor, x, y, expected int) {
	for _, mode := range []string{"player", "resident", "decision"} {
		t.Run(mode, func(t *testing.T) {
			w, _, id, _, now := gapPlayer(t, "compass")

			plan, ok := playerAssistPlan(job)
			if !ok {
				t.Fatal("missing plan")
			}
			var e *entity
			w.Do(func() {
				w.Rules.EncounterRate = 0
				e = w.players[id]
				if mode != "player" {
					e = contractTestResident(t, w, floor, x, y)
				} else {
					w.placeOnFloor(e, floor, x, y, 0)
				}
				e.char.Level = 100
			})
			if mode == "player" && floor == 31609 {
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start"})
			} else if mode == "player" {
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
				for i := 0; i < 1500 && e.floor != plan.CompletionFloor; i++ {
					*now = now.Add(2 * time.Second)
					e.stepTokens = StepBurst
					if mode == "player" {
						w.tickPlayerAssistTasks()
					} else {
						if mode == "decision" {
							w.chooseResidentIntent(e)
							w.stepResidentSelectedSkill(e)
						} else {
							w.pursueResidentActivity(e, plan.ID)
						}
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
						if w.hasItem(e, gem) != (floor == 31603) {
							t.Errorf("unexpected drop state for %d after battle %d at %d (%d,%d)", gem, fights, e.floor, e.x, e.y)
							return
						}
					}
				}
				if fights != expected || e.floor != plan.CompletionFloor || !w.nativeActivityComplete(e, plan) {
					step, _ := w.nativeActivityStep(e, plan)
					t.Errorf("stopped after %d fights at %d (%d,%d) step=%s", fights, e.floor, e.x, e.y, step.Task)
					if e.assistTask != nil {
						t.Log(e.assistTask.state, e.assistTask.detail)
					} else if e.aiActor != nil {
						t.Log(e.aiActor.goal)
					}
				}
				for _, item := range []int{2528, 2529, 2530, 2531} {
					want := 0
					if floor == 31609 {
						want = 1
					}
					if w.countItem(e, item) != want {
						t.Errorf("unexpected final count for gem %d", item)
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

func TestCompassResume(t *testing.T) {
	const job = "quest:compass-guardians"

	plan, _ := playerAssistPlan(job)
	for _, at := range [][3]int{{31607, 51, 33}, {31608, 6, 51}} {
		w, _, id, _, _ := gapPlayer(t, "resume")
		w.Do(func() { e := w.players[id]; e.char.Level = 100; w.placeOnFloor(e, at[0], at[1], at[2], 0) })
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: job, Action: "start", ConfirmItems: plan.Reward.SpendItems})
		w.Do(func() {
			if w.players[id].assistTask == nil {
				t.Error("restart rejected", at)
			}
			e := contractTestResident(t, w, at[0], at[1], at[2])
			e.char.Level = 100
			step, ok := w.residentActivityStep(e, plan)
			if !ok || step.Blocked != "" {
				t.Error("resident missing step", at)
				return
			}
			if _, block := w.residentActivityStartCheck(e, plan, step); block != nil {
				t.Error(at, block)
			}
			for _, floor := range []int{31603, 31606} {
				for _, side := range [][2]int{{20, 29}, {30, 18}, {30, 19}, {30, 20}, {27, 71}, {73, 28}, {73, 73}} {
					w.placeOnFloor(e, floor, side[0], side[1], 0)
					step, ok := w.nativeActivityStep(e, plan)
					if !ok || step.Target.Action != "walk" || step.Target.To != floor {
						t.Error("missing exit without gems", floor, side)
					}
				}
			}
		})
		if w.Panics() != 0 {
			t.Error("panic")
		}
	}
}

func TestCompassSummitResume(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "summit-resume")
	plan, _ := playerAssistPlan("quest:compass-summit")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 100
		for _, at := range [][2]int{{20, 29}, {27, 71}, {73, 28}, {73, 73}, {30, 19}} {
			w.placeOnFloor(e, 31609, at[0], at[1], 0)
			step, ok := w.nativeActivityStep(e, plan)
			if !ok || step.Target.Action != "exchange" || step.Blocked != "" {
				t.Errorf("missing guardian dialogue at %v", at)
			}
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[19625])
		}
		if step, ok := w.nativeActivityStep(e, plan); !ok || step.Blocked == "" || step.BagNeed != 1 {
			t.Error("full bag should pause before dialogue")
		}
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[2528])
		if step, ok := w.nativeActivityStep(e, plan); !ok || step.Target.Action != "walk" || step.Blocked != "" {
			t.Error("already collected, should return to hall")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
