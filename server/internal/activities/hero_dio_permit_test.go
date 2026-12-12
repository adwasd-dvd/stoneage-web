package activities

import "testing"

func TestHeroWaterStoneDioHandInRequiresPermitAndBothEvents(t *testing.T) {
	plans, err := Plans()
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range plans {
		if plan.ID != "hero-water-stone" {
			continue
		}
		state := State{Floor: 5537, Started: true, Items: 1, FreeBag: 1,
			HasPet: func(template, level int) bool { return template == 719 && level == 30 }}
		for _, tc := range []struct {
			name               string
			stone, dio, permit bool
		}{
			{name: "missing permit", stone: true, dio: true},
			{name: "missing stone quest", dio: true, permit: true},
			{name: "missing Dio quest", stone: true, permit: true},
			{name: "ready", stone: true, dio: true, permit: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				state.EventActive = func(id int) bool { return id == 64 && tc.stone || id == 56 && tc.dio }
				state.HasItem = func(id int) bool { return id == 2478 && tc.permit }
				step, ok := plan.Next(state)
				if ok != (tc.stone && tc.dio && tc.permit) || ok && step.Target.NPC != "poru/team02" {
					t.Fatalf("unexpected handoff step: %+v, available %v", step, ok)
				}
			})
		}
		return
	}
	t.Fatal("missing Water Stone activity")
}

// #660: with the rescue prerequisite unfinished and no native way to it from
// here, the Water Stone has no step. Its prerequisite stage has no place of
// its own, so the planner must not travel to "floor 0" through any nearby
// exit the catalog offers.
func TestHeroWaterStoneStopsWhenItsPrerequisiteCannotContinue(t *testing.T) {
	plans, err := Plans()
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range plans {
		if plan.ID != "hero-water-stone" {
			continue
		}
		approached := 0
		state := State{Floor: 2000, At: Point{56, 48}, Level: 80,
			EventActive: func(int) bool { return false }, EventFinished: func(id int) bool { return id == 4 },
			HasItem:    func(int) bool { return false },
			RunSubplan: func(string) (Step, bool) { return Step{}, false },
			Approach: func(target int, _ []Route) (Route, bool) {
				approached++
				return Route{Floor: 2000, At: Point{60, 50}, To: 100, Action: "walk"}, true
			}}
		if step, ok := plan.Next(state); ok || approached != 0 {
			t.Fatalf("water stone should not continue without its prerequisite: ok=%v step=%+v approached=%d", ok, step, approached)
		}
		state.RunSubplan = func(id string) (Step, bool) {
			return Step{Plan: "英雄岛前传", PlanID: id, Task: "接委托", Target: Route{Floor: 5500, Action: "exchange"}}, id == "hero-island-rescue"
		}
		if step, ok := plan.Next(state); !ok || step.PlanID != "hero-island-rescue" {
			t.Fatalf("a runnable prerequisite should be the step: ok=%v step=%+v", ok, step)
		}
		return
	}
	t.Fatal("missing Water Stone activity")
}
