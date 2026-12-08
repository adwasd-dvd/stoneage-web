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
	if plan.ID == "" || !slices.Equal(plan.Reward.SpendItems, []int{2471, 2474}) {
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
		Floor: 5532, At: Point{31, 14}, Level: 80, FreeBag: 2,
		EventActive:   func(id int) bool { return id == 64 || id == 55 || id == 66 },
		EventFinished: func(id int) bool { return id == 65 || id == 66 },
		HasItem:       func(id int) bool { return id == 2474 },
		HasPet:        func(template, level int) bool { return template == 720 && level == 30 },
	}
	if !stage.Require.matches(state) {
		t.Fatalf("the Titan handoff requirements did not match the prepared state: %+v", stage.Require)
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

func TestHeroWaterStoneStartsFromTheNativeFourStoneRequest(t *testing.T) {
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
	if plan.ID == "" {
		t.Fatal("hero-water-stone plan is missing")
	}
	events := map[int]bool{}
	state := State{
		Floor: 500, At: Point{210, 310}, Level: 80, FreeBag: 5, FreePets: 5,
		EventActive:   func(id int) bool { return events[id] },
		EventFinished: func(id int) bool { return events[-id] },
		HasItem:       func(int) bool { return false },
	}
	if _, ok := plan.Next(state); ok {
		t.Fatal("the four-stone request must not bypass native Event 63")
	}
	events[-63] = true
	step, ok := plan.Next(state)
	if !ok || step.Task != "向玛丽娜丝接下寻找四颗圣石的委托" ||
		step.Target.Action != "walk" || step.Target.To != 5530 {
		t.Fatalf("the shared activity should route to the native four-stone request: %+v, ok=%v", step, ok)
	}
	state.Floor, state.At = 5530, Point{23, 59}
	step, ok = plan.Next(state)
	if !ok || step.Task != "向玛丽娜丝接下寻找四颗圣石的委托" ||
		step.Target.Floor != 5530 || step.Target.NPC != "poru/mary" ||
		step.DialogueType != "request" || step.DialogueEvent != 64 {
		t.Fatalf("after reaching the original room, use Mary Marina's native request: %+v, ok=%v", step, ok)
	}
	events[64] = true
	state.Floor = 500
	step, ok = plan.Next(state)
	if !ok || step.Task != "向泰坦队员接回收遗失公文委托" {
		t.Fatalf("after native Event 64 starts, resume the existing document stages: %+v, ok=%v", step, ok)
	}
}

func TestHeroKameiPoleUsesNativeDaytimeRecipeAndExactMaterials(t *testing.T) {
	plans, err := Plans()
	if err != nil {
		t.Fatal(err)
	}
	var plan Plan
	for _, candidate := range plans {
		if candidate.ID == "hero-kamei-pole" {
			plan = candidate
			break
		}
	}
	if plan.ID == "" || plan.CompletionItem != 2432 || !slices.Equal(plan.Reward.SpendItems, []int{2569, 2572}) {
		t.Fatalf("the micro-plan must declare the native pole and exact consumed ingredients: %+v", plan)
	}
	state := State{
		Floor: 2000, At: Point{77, 109}, FreeBag: 1, TimeSection: 0,
		HasItem: func(id int) bool { return id == 2569 || id == 2572 },
	}
	step, ok := plan.Next(state)
	if !ok || step.Blocked != WaitForDaylightReason || step.Target.NPC != "sainasu/event/nevent01_2" {
		t.Fatalf("the native maker should report its night-time restriction without interacting: %+v, ok=%v", step, ok)
	}
	state.TimeSection = 2
	step, ok = plan.Next(state)
	if !ok || step.Blocked != "" || step.Target.Action != "exchange" || step.Target.NPC != "sainasu/event/nevent01_2" {
		t.Fatalf("daytime with both ingredients should select the native recipe: %+v, ok=%v", step, ok)
	}
	state.HasItem = func(id int) bool { return id == 2569 }
	step, ok = plan.Next(state)
	if !ok || step.Blocked != "请先在同一角色背包准备曼模竿和超级姆依（道具 2569、2572）" {
		t.Fatalf("the micro-script should explain the missing native ingredient instead of running the recipe: %+v, ok=%v", step, ok)
	}
}

func TestHeroWindStoneComposesPetTrainingAndKameiPoleSubplan(t *testing.T) {
	plans, err := Plans()
	if err != nil {
		t.Fatal(err)
	}
	var plan Plan
	for _, candidate := range plans {
		if candidate.ID == "hero-wind-stone" {
			plan = candidate
			break
		}
	}
	if plan.ID == "" || plan.CompletionItem != 18559 || plan.Reward.SpendPet != 721 ||
		!slices.Equal(plan.Reward.SpendItems, []int{2432, 2569, 2572}) {
		t.Fatalf("the composed native Kamei flow must declare its reward and exact eventual costs: %+v", plan)
	}
	active, finished := map[int]bool{64: true}, map[int]bool{55: true}
	petLevel := 8
	hasPole := false
	state := State{
		Floor: 5535, At: Point{4, 7}, FreeBag: 4, FreePets: 2, TimeSection: 2,
		EventActive: func(id int) bool { return active[id] }, EventFinished: func(id int) bool { return finished[id] },
		HasItem: func(id int) bool { return hasPole && id == 2432 },
		LevelOfPet: func(enemy int) int {
			if enemy == 1482 {
				return petLevel
			}
			return 0
		},
		HasPet: func(template, level int) bool { return template == 721 && level == 33 },
	}
	step, ok := plan.Next(state)
	if !ok || step.DialogueEvent != 68 || step.DialogueType != "request" {
		t.Fatalf("the Titan permit should unlock the original Kamei training request: %+v, ok=%v", step, ok)
	}
	active[68] = true
	state.Floor, state.At = 5533, Point{38, 41}
	step, ok = plan.Next(state)
	if !ok || step.DialogueEvent != 57 || step.DialogueType != "accept" || step.Target.NPC != "poru/mary05" {
		t.Fatalf("the native trainer should provide Kamei before its training stages: %+v, ok=%v", step, ok)
	}
	active[57], finished[68] = true, true
	for _, tc := range []struct {
		level, floor, encounter int
		title                   string
	}{{8, 100, 65, "在萨伊那斯野外训练加美到 13 级"}, {13, 10001, 72, "在阿布洞窟训练加美到 21 级"}, {21, 31401, 337, "通过萨伊那斯原生入口前往海主人练级区"}} {
		petLevel = tc.level
		state.Floor = tc.floor
		step, ok = plan.Next(state)
		if !ok || step.Task != tc.title || step.Target.Encounter != tc.encounter || step.Target.PracticePet != 1482 {
			t.Fatalf("Kamei level %d should select the shared native training stage: %+v, ok=%v", tc.level, step, ok)
		}
	}
	petLevel = 33
	state.RunSubplan = func(id string) (Step, bool) {
		if id != "hero-kamei-pole" {
			t.Fatalf("expected the reusable rod micro-script, got subplan %q", id)
		}
		return Step{PlanID: id, Task: "制作仙人钓竿"}, true
	}
	step, ok = plan.Next(state)
	if !ok || step.PlanID != "hero-kamei-pole" {
		t.Fatalf("the human long flow should compose the pole micro-script after Kamei reaches 33: %+v, ok=%v", step, ok)
	}
	hasPole = true
	state.Floor = 5535
	step, ok = plan.Next(state)
	if !ok || step.DialogueEvent != 57 || step.Target.NPC != "poru/team03" || step.DialogueType != "exchange" {
		t.Fatalf("the original team leader should receive the level-33 Kamei and pole: %+v, ok=%v", step, ok)
	}
}

func TestHeroWaterStoneResumesNativeTitanDocumentsAndRuuStages(t *testing.T) {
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
	active, finished, items, petLevels, itemCounts := map[int]bool{64: true}, map[int]bool{}, map[int]bool{}, map[int]int{}, map[int]int{}
	state := State{
		Level: 80, FreeBag: 10, FreePets: 2,
		EventActive:   func(id int) bool { return active[id] },
		EventFinished: func(id int) bool { return finished[id] },
		HasItem:       func(id int) bool { return items[id] },
		CountItem:     func(id int) int { return itemCounts[id] },
		HasPet:        func(template, level int) bool { return template == 720 && petLevels[1483] >= level },
		LevelOfPet:    func(id int) int { return petLevels[id] },
	}
	want := func(title string, floor int, npc string) {
		t.Helper()
		state.Floor = floor
		step, ok := plan.Next(state)
		if !ok || step.Task != title || step.Target.NPC != npc {
			t.Fatalf("expected %q at %s, got %+v, ok=%v", title, npc, step, ok)
		}
	}
	want("向泰坦队员接回收遗失公文委托", 500, "poru/titan")
	active[65] = true
	want("从萨姆吉尔队员处找回第一份公文", 500, "poru/mary02")
	items[18551] = true
	want("从萨姆吉尔队员处找回第二份公文", 500, "poru/mary02")
	items[18552] = true
	want("把两份公文交还泰坦队员领取部队通行证", 500, "poru/titan")
	active[65], finished[65] = false, true
	want("向泰坦队长报告并接下训练鲁乌的任务", 5532, "poru/team01")
	active[66] = true
	want("从小队长处领取鲁乌", 5532, "poru/mary04")
	active[66], finished[66], active[55] = false, true, true
	petLevels[1483] = 1
	step, ok := plan.Next(state)
	if !ok || step.Task != "在柯尔克矿坑收集 5 份超特级矿石" || step.Target.To != 500 {
		t.Fatalf("the shared journey should route from the island back to the mainland for ore, got %+v, ok=%v", step, ok)
	}
	state.Floor = 500
	step, ok = plan.Next(state)
	if !ok || step.Task != "在柯尔克矿坑收集 5 份超特级矿石" || step.Target.To != 1000 {
		t.Fatalf("the shared journey should continue from Samugil toward the mine, got %+v, ok=%v", step, ok)
	}
	state.Floor = 10603
	step, ok = plan.Next(state)
	if !ok || step.Target.Action != "encounter" || step.Target.Encounter != 239 {
		t.Fatalf("five certificate ores should be collected from the native thief encounter, got %+v, ok=%v", step, ok)
	}
	itemCounts[2471] = 5
	step, ok = plan.Next(state)
	if !ok || step.Task != "在矿坑鉴定家处兑换采石鉴定书" || step.Target.To != 10604 {
		t.Fatalf("five ores should select the native mine appraiser route, got %+v, ok=%v", step, ok)
	}
	state.Floor = 10605
	step, ok = plan.Next(state)
	if !ok || step.Target.NPC != "sainasu/event/nevent03_3" || step.DialogueType != "accept" {
		t.Fatalf("the certificate exchange should use the original appraiser NPC, got %+v, ok=%v", step, ok)
	}
	items[2474], itemCounts[2471] = true, 0
	step, ok = plan.Next(state)
	if !ok || step.Target.To != 10604 {
		t.Fatalf("the shared journey should leave the mine after exchanging the certificate, got %+v, ok=%v", step, ok)
	}
	state.Floor = 100
	for _, tc := range []struct{ level, target int }{{1, 4}, {4, 8}, {8, 16}, {16, 30}} {
		petLevels[1483] = tc.level
		step, ok = plan.Next(state)
		if !ok || step.Target.Action != "encounter" || step.Target.PracticePet != 1483 || step.Target.Encounter == 0 {
			t.Fatalf("Ruu level %d should resume the shared practice band to %d: %+v, ok=%v", tc.level, tc.target, step, ok)
		}
		petLevels[1483] = tc.target
	}
	active[55], items[2474] = true, true
	petLevels[1483] = 30
	state.At = Point{453, 316}
	step, ok = plan.Next(state)
	if !ok || step.Target.To != 1000 {
		t.Fatalf("the shared journey should return to Titan Island after Ruu training, got %+v, ok=%v", step, ok)
	}
	state.Floor = 5532
	if step, ok = plan.Next(state); !ok || step.Task != "确认后向泰坦队长交付 30 级鲁乌和采石鉴定书" {
		t.Fatalf("the native handoff must become available after ore exchange and Ruu training: %+v, ok=%v", step, ok)
	}
}

func TestRequirementsCountStackedItemsAsPhysicalUnits(t *testing.T) {
	requirement := Requirement{ItemCountItem: 2471, ItemCountMin: 5}
	state := State{CountItem: func(int) int { return 4 }}
	if requirement.matches(state) {
		t.Fatal("four stacked units must not satisfy a five item requirement")
	}
	state.CountItem = func(int) int { return 5 }
	if !requirement.matches(state) {
		t.Fatal("five physical units should satisfy the minimum")
	}
	requirement.ItemCountMin, requirement.ItemCountBelow = 0, 5
	if requirement.matches(state) {
		t.Fatal("the collection step must stop at the configured threshold")
	}
}
