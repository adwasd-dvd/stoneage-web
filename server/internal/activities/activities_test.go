package activities

import (
	"slices"
	"testing"
)

func TestHeroShellRoutesFromAnotherVillageWithNativeFeather(t *testing.T) {
	plans, err := Plans()
	if err != nil {
		t.Fatal(err)
	}
	var plan Plan
	for _, candidate := range plans {
		if candidate.ID == "hero-shell" {
			plan = candidate
			break
		}
	}
	if plan.ID == "" {
		t.Fatal("hero-shell plan is missing")
	}

	state := State{
		Floor: 3000, Level: 80, Hometown: 1, FreeBag: 10, FreePets: 5,
		EventFinished: func(id int) bool { return id == 2 },
		EventActive:   func(int) bool { return false },
		HasItem:       func(int) bool { return false },
		HasFeather:    func(int) bool { return false },
	}
	step, ok := plan.Next(state)
	if !ok || step.Target.Action != "feather" || step.Target.Floor != 3000 ||
		step.Target.To != 1000 || step.Blocked == "" {
		t.Fatalf("expected a blocked native feather route from Forde to Marina, got %+v, ok=%v", step, ok)
	}

	state.HasFeather = func(floor int) bool { return floor == 1000 }
	step, ok = plan.Next(state)
	if !ok || step.Target.Action != "feather" || step.Target.To != 1000 || step.Blocked != "" {
		t.Fatalf("the same route should become runnable when its destination feather is present, got %+v, ok=%v", step, ok)
	}
}

func TestHeroIslandEntryRequiresShellLevelAndSoloTravel(t *testing.T) {
	plans, err := Plans()
	if err != nil {
		t.Fatal(err)
	}
	var plan Plan
	for _, candidate := range plans {
		if candidate.ID == "hero-island-entry" {
			plan = candidate
			break
		}
	}
	if plan.ID == "" {
		t.Fatal("hero-island-entry plan is missing")
	}

	state := State{
		Floor: 3000, Level: 80, FreeBag: 5, FreePets: 5,
		HasItem:    func(id int) bool { return id == 2414 },
		HasFeather: func(int) bool { return true },
	}
	step, ok := plan.Next(state)
	if !ok || step.Target.Action != "feather" || step.Target.To != 1000 || step.Blocked != "" {
		t.Fatalf("expected a runnable route to Samugil, got %+v, ok=%v", step, ok)
	}

	state.Floor, state.At = 1000, Point{71, 48}
	step, ok = plan.Next(state)
	if !ok || step.Target.Action != "gate" || step.Target.To != 500 || step.Blocked != "" {
		t.Fatalf("expected the native Hero Island gate, got %+v, ok=%v", step, ok)
	}

	state.InParty = true
	step, ok = plan.Next(state)
	if !ok || step.Blocked != "需要单独行动才能继续" {
		t.Fatalf("party travel must be rejected before the gate dialogue, got %+v, ok=%v", step, ok)
	}

	state.InParty, state.Floor, state.Complete = false, 500, true
	if _, ok := plan.Next(state); ok {
		t.Fatal("entering Hero Island should complete the entry activity")
	}
}

func TestHeroWaterStoneRequiresNativeItemAndRuuForTitanHandoff(t *testing.T) {
	plans, err := Plans()
	if err != nil {
		t.Fatal(err)
	}
	var plan Plan
	for _, candidate := range plans {
		if candidate.ID == "hero-water-stone" {
			plan = candidate
			break
		}
	}
	if plan.ID == "" || len(plan.Reward.SpendItems) != 1 || plan.Reward.SpendItems[0] != 2474 {
		t.Fatalf("the flow must declare the native consumed certificate: %+v", plan.Reward)
	}
	stageIndex := slices.IndexFunc(plan.Stage, func(stage Stage) bool {
		return stage.Title == "确认后向泰坦队长交付 30 级鲁乌和采石鉴定书"
	})
	if stageIndex < 0 {
		t.Fatal("the native Ruu and certificate handoff is missing")
	}
	stage := plan.Stage[stageIndex]
	if stage.Target.Floor != 5532 || stage.Target.At != (Point{31, 13}) ||
		stage.Target.NPC != "poru/team01" || stage.Target.Action != "exchange" ||
		stage.DialogueType != "exchange" || stage.DialogueEvent != 55 {
		t.Fatalf("the handoff must use the original Titan leader interaction: %+v", stage)
	}
	state := State{
		Floor: 5532, At: Point{31, 14}, Level: 80, FreeBag: 1,
		EventActive:   func(id int) bool { return id == 64 || id == 55 },
		EventFinished: func(id int) bool { return id == 65 || id == 66 },
		HasItem:       func(id int) bool { return id == 2474 },
		HasPet:        func(template, level int) bool { return template == 720 && level == 30 },
	}
	step, ok := plan.Next(state)
	if !ok || step.Task != stage.Title || step.Blocked != "" {
		t.Fatalf("the original event, certificate and trained Ruu should enable handoff: %+v, ok=%v", step, ok)
	}
	state.EventActive = func(id int) bool { return id == 64 }
	if _, ok := plan.Next(state); ok {
		t.Fatal("handoff must not be offered unless event 55 is active")
	}
}
