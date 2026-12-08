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
