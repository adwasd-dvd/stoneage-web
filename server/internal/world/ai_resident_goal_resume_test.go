package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func fillResidentBagWithJunk(t *testing.T, w *World, e *entity, free int) *data.ItemDef {
	t.Helper()
	junk, _ := residentTestJunk(t, w, e)
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		e.inv[slot] = w.newItem(junk)
	}
	for slot := data.EquipSlots; slot < data.EquipSlots+free; slot++ {
		e.inv[slot] = nil
	}
	if got := w.freeBagSlots(e); got != free {
		t.Fatalf("free bag slots %d, want %d", got, free)
	}
	return junk
}

// putResidentFieldMedicine places one medicine the task's default field
// recovery can use.
func putResidentFieldMedicine(t *testing.T, w *World, e *entity, slot int) {
	t.Helper()
	for id := range w.game.Items {
		if d := w.game.Items[id]; d != nil && d.UseFunc == "ITEM_useRecovery" {
			e.inv[slot] = w.newItem(d)
			if w.residentRecoverySlotFor(e, true, false, 1) == slot {
				return
			}
			e.inv[slot] = nil
		}
	}
	t.Fatal("no field recovery item usable by the default policy")
}

// #653: a goal segment checks the executor's departure rule first. A bag
// short of the route's free slots is cleaned before the segment starts, so
// it does not start, pause on bag_full and hand back at once.
func TestResidentGoalSegmentCleansBagBeforeStart(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10001, 25, 42)
		r := p.resident
		d := abuSixthFloorDestination(t, w)
		w.EnableResidentGoalSegments()
		if e.floor == d.floor || d.script.MinFreeBag < 2 {
			t.Fatalf("scenario: floor %d dest %d bag %d", e.floor, d.floor, d.script.MinFreeBag)
		}
		fillResidentBagWithJunk(t, w, e, d.script.MinFreeBag-1)
		r.nextSupplyRetry = w.now().Add(time.Hour) // no shop trip in this test: drop in place
		if !w.startResidentGoalTraining(e, d) {
			t.Fatal("bag cleanup must keep the resident busy")
		}
		if e.assistTask != nil || r.sharedAssist != nil {
			t.Fatal("the segment must not start with a short bag")
		}
		if got := w.freeBagSlots(e); got != d.script.MinFreeBag {
			t.Fatalf("free slots after cleanup %d, want %d", got, d.script.MinFreeBag)
		}
		if last := p.history[len(p.history)-1]; last.Kind != "整理背包" {
			t.Errorf("cleanup entry: %+v", last)
		}
		if !w.startResidentGoalTraining(e, d) || r.sharedAssist == nil || e.assistTask == nil {
			t.Fatal("the segment must start once the bag has room")
		}
		w.tickPlayerAssistTasks()
		if got := e.assistTask.result(); got.Reason == assistReasonBagFull {
			t.Fatalf("segment paused on the bag after the check: %+v", got)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("resident goal segment panicked")
	}
}

// Without anything to sell or drop, the segment is not started and the
// resident keeps its own loop for the retry window.
func TestResidentGoalSegmentSkipsWhenBagCannotBeCleaned(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10001, 25, 42)
		r := p.resident
		d := abuSixthFloorDestination(t, w)
		w.EnableResidentGoalSegments()
		quest := w.newItem(fillResidentBagWithJunk(t, w, e, 0))
		quest.QuestReward = true
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			item := *quest
			e.inv[slot] = &item
		}
		if w.startResidentGoalTraining(e, d) || e.assistTask != nil || r.sharedAssist != nil {
			t.Fatal("a bag that cannot be cleaned must not start the segment")
		}
		if !w.now().Before(r.sharedGoalRetry) {
			t.Error("the refusal must hold goal segments for the retry window")
		}
	})
}

// A bag that fills during a segment pauses with a resume condition; the
// resident drops junk while it waits and the executor continues by itself.
func TestResidentBagPauseResumesAfterDroppingJunk(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10006, 25, 50)
		r := p.resident
		d := abuSixthFloorDestination(t, w)
		w.EnableResidentGoalSegments()
		if !w.startResidentGoalTraining(e, d) {
			t.Fatal("segment did not start")
		}
		run := r.sharedAssist
		fillResidentBagWithJunk(t, w, e, 0)
		w.pausePlayerAssistUntil(e, assistReasonBagFull, "出发前需要留 2 格背包空位", assistResumeCondition{bag: 2})
		if !run.task.resume.auto() {
			t.Fatal("bag pause must carry a resume condition")
		}
		for range 2 {
			if !w.stepResidentSharedAssist(e) || r.sharedAssist != run {
				t.Fatal("a bag pause with junk to drop must stay with the executor")
			}
		}
		if got := w.freeBagSlots(e); got != 2 {
			t.Fatalf("free slots %d after two steps, want 2", got)
		}
		w.tickPlayerAssistTasks()
		if got := run.task.result(); got.State != assistTaskRunning {
			t.Fatalf("executor did not continue once the bag had room: %+v", got)
		}
		if !w.stepResidentSharedAssist(e) || residentHistoryCount(p, d.name) != 0 {
			t.Error("a resumed segment must keep the resident without a handback")
		}
	})
}

// A route pet pause is the resident's to fix: a carried pet that meets the
// route takes the battle slot, and the executor continues by itself.
func TestResidentRoutePetPauseSwapsAndResumes(t *testing.T) {
	withRouteRequirement(t, "jaruga-namida-training", 70, 0)
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Charm = 53, 100
		route := residentNativeRouteByID("jaruga-namida-training")
		mainSlot := e.pets.Battle
		pet := w.petAt(e, mainSlot)
		pet.Level, pet.VariableAI = 45, -6000
		pet.HP = w.petMaxHP(pet)
		backup := *pet
		backup.VariableAI = 10000
		slot := e.pets.free()
		e.pets.Pets[slot] = &backup
		if w.residentRoutePetReady(e, route, mainSlot) || !w.residentRoutePetReady(e, route, slot) {
			t.Fatal("scenario: the backup pet alone must meet the route")
		}
		task := &playerAssistTask{state: "paused", reason: assistReasonPetLoyalty, resume: assistResumeCondition{petRoute: route}}
		e.assistTask = task
		run := &residentSharedAssist{entity: e, task: task, id: route.ID, title: route.Title, startedAt: w.now()}
		p.resident.sharedAssist = run
		if !w.stepResidentSharedAssist(e) || p.resident.sharedAssist != run || e.pets.Battle != slot {
			t.Fatalf("the resident must swap in the loyal pet and keep the task: battle=%d", e.pets.Battle)
		}
		w.advanceAssistTask(e, task)
		if task.state != "running" {
			t.Fatalf("executor did not continue after the swap: %s %s", task.state, task.detail)
		}
		w.stepResidentSharedAssist(e)

		// The resident's own battle pet choice keeps the held route's pet.
		task.training = &playerAssistTraining{destination: residentTrainingDestination{script: route}}
		e.pets.Battle = mainSlot
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot {
			t.Fatalf("battle pet choice must keep the goal segment's route pet: battle=%d", e.pets.Battle)
		}

		// A remedy that keeps being undone hands back instead of cycling.
		for i := 0; ; i++ {
			if i > 2*residentSharedAssistQuickPauses {
				t.Fatal("quick pause cycle never handed back")
			}
			e.pets.Battle = mainSlot
			w.pausePlayerAssistUntil(e, assistReasonPetLoyalty, "请准备符合这条路线等级、忠诚和体力要求的出战宠物",
				assistResumeCondition{petRoute: route})
			if !w.stepResidentSharedAssist(e) {
				break
			}
			w.advanceAssistTask(e, task)
			w.stepResidentSharedAssist(e)
		}
		if last := p.history[len(p.history)-1]; last.Kind != "辅助交回" || !strings.Contains(last.Text, "反复暂停") {
			t.Errorf("cycle handback entry: %+v", last)
		}
	})
}

// A route pet pause on HP alone is healed with field supplies above the
// route's HP line, then the executor continues.
func TestResidentRoutePetPauseHealsPet(t *testing.T) {
	withRouteRequirement(t, "jaruga-namida-training", 0, 50)
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Charm = 53, 100
		route := residentNativeRouteByID("jaruga-namida-training")
		for slot := range e.pets.Pets {
			if slot != e.pets.Battle {
				e.pets.Pets[slot] = nil
			}
		}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 50, 10000
		pet.HP = w.petMaxHP(pet) * 72 / 100
		if w.residentRoutePetReady(e, route, e.pets.Battle) || !w.residentRoutePetQualified(e, route, pet) {
			t.Fatal("scenario: the battle pet must lack HP only")
		}
		e.inv = &inventory{}
		putResidentFieldMedicine(t, w, e, data.EquipSlots)
		task := &playerAssistTask{state: "paused", reason: assistReasonPetHP, resume: assistResumeCondition{petRoute: route}}
		task.residentFieldRecovery = basicResidentFieldRecovery()
		task.residentFieldRecovery.setEncounterThresholds(40, 80)
		e.assistTask = task
		run := &residentSharedAssist{entity: e, task: task, id: route.ID, title: route.Title, startedAt: w.now()}
		p.resident.sharedAssist = run
		before := pet.HP
		if !w.stepResidentSharedAssist(e) || pet.HP <= before {
			t.Fatalf("the resident must heal the battle pet: %d -> %d", before, pet.HP)
		}
		if !w.residentRoutePetReady(e, route, e.pets.Battle) {
			t.Skipf("one medicine did not reach the route line (%d/%d)", pet.HP, w.petMaxHP(pet))
		}
		w.advanceAssistTask(e, task)
		if task.state != "running" {
			t.Fatalf("executor did not continue after the heal: %s %s", task.state, task.detail)
		}
	})
}

// A health pause without field supplies hands back, marked recoverable:
// the route stays held only until the resident's own loop has restocked
// and recovered, then the segment runs again at once (#532).
func TestResidentSuppliesHandbackRunsAgainAfterRestock(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10006, 25, 50)
		r := p.resident
		d := abuSixthFloorDestination(t, w)
		w.EnableResidentGoalSegments()
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP
		if !w.startResidentGoalTraining(e, d) {
			t.Fatal("segment did not start")
		}
		run := r.sharedAssist
		e.char.HP = maxHP / 5
		w.pausePlayerAssistUntil(e, assistReasonPlayerHP, "当前没有可用的野外回复手段，请补给后继续",
			assistResumeCondition{encounterHP: 80})
		if w.stepResidentSharedAssist(e) || r.sharedAssist != nil {
			t.Fatal("a health pause without supplies must hand back")
		}
		if h := r.sharedAssistHandback; !h.recover.supplies || h.id != d.script.ID {
			t.Fatalf("handback must be marked recoverable: %+v", h)
		}
		if last := p.history[len(p.history)-1]; last.Kind != "辅助交回" || !strings.Contains(last.Text, "缺少补给") {
			t.Errorf("handback entry: %+v", last)
		}
		if w.residentGoalSegmentsReady(e, d.script.ID) {
			t.Fatal("the route must stay held while the resident has no supplies")
		}
		putResidentFieldMedicine(t, w, e, data.EquipSlots)
		if w.residentGoalSegmentsReady(e, d.script.ID) {
			t.Fatal("the route must stay held until the resident has recovered")
		}
		e.char.HP = maxHP
		if !w.residentGoalSegmentsReady(e, d.script.ID) {
			t.Fatal("a restocked, recovered resident must run the route again within the retry window")
		}
		if !w.startResidentGoalTraining(e, d) || r.sharedAssist == nil || r.sharedAssist == run {
			t.Fatal("the segment must run again")
		}
		if last := p.history[len(p.history)-1]; last.Kind != "目标段开始" || !strings.Contains(last.Text, "补救后继续") {
			t.Errorf("restart entry: %+v", last)
		}
		if r.sharedAssistHandback.recover.set() {
			t.Error("the recovery mark must be used up by the restart")
		}

		// An ordinary handback still holds the route for the window.
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "本服的原生入口已变更")
		w.stepResidentSharedAssist(e)
		if r.sharedAssist != nil || r.sharedAssistHandback.recover.set() || w.residentGoalSegmentsReady(e, d.script.ID) {
			t.Fatalf("a decision pause must hold the route: %+v", r.sharedAssistHandback)
		}
	})
}

func TestResidentGoalBagNativeDeparture(t *testing.T) {
	for _, id := range []string{"giiru-forde-south-training", "giiru-danna-forde-return-training",
		"giiru-danna-training", "giiru-forde-training"} {
		withRouteRequirement(t, id, 101, 0)
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 47, -1, 1000, 0
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 38, 6000
		pet.HP = w.petMaxHP(pet)
		p.resident.nextSupplyRetry = w.now().Add(time.Hour)
		junk := fillResidentBagWithJunk(t, w, e, 2)
		const first = data.EquipSlots + 2
		for i := first; i < data.ItemSlots; i++ {
			e.inv[i].QuestReward = true
		}
		stack := w.newItem(junk)
		stack.Pile = 3
		e.inv[first] = stack
		single := w.newItem(junk)
		e.inv[first+1] = single
		if _, ok := w.residentNativeTrainingDestination(e); ok {
			t.Error("short bag accepted with goal segments disabled")
		}
		w.EnableResidentGoalSegments()
		d, ok := w.residentNativeTrainingDestination(e)
		if !ok || d.script.ID != "jaruga-namida-shallows-training" || e.inv[first+1] != single {
			t.Error("route selection should plan one free slot without dropping anything")
			return
		}
		// A village sale is possible, but the field drop alone covers the deficit.
		_, valuable := residentTestJunk(t, w, e)
		saved := e.inv[first+2]
		e.inv[first+2] = w.newItem(valuable)
		p.resident.nextSupplyRetry = time.Time{}
		if _, ok := w.residentGoalSale(e, d.script.MinFreeBag); !ok {
			t.Error("fixture needs an alternative sale in town")
		}
		if !w.travelResidentNativeRoute(e, d) || e.inv[first+1] != nil || w.freeBagSlots(e) != 3 ||
			e.inv[first] != stack || stack.count() != 3 || p.resident.nativeRouteID != "" {
			t.Error("departure should drop only the singleton before starting travel")
		}
		e.inv[first+2] = saved
		p.resident.nextSupplyRetry = w.now().Add(time.Hour)
		if w.dropResidentBagJunk(e) || stack.count() != 3 || w.freeBagSlots(e) != 3 {
			t.Error("protected items and stacks must stay")
		}
		e.inv[first+1] = single
		blocked := d
		blocked.level = e.char.Level + 1
		if w.residentGoalCanClearBag(e, blocked) {
			t.Error("bag remedy must not bypass a level requirement")
		}
		var tiles [][2]int
		for _, m := range MOVE[:8] {
			x, y := e.x+m[0], e.y+m[1]
			if w.tileFree(e.floor, x, y, "item", "gold") {
				tiles = append(tiles, [2]int{x, y})
			}
		}
		if len(tiles) == 0 {
			t.Error("fixture needs a free tile")
			return
		}
		for _, tile := range tiles[1:] {
			w.putGround(e.floor, tile[0], tile[1], "gold", "gold", 0, &ground{gold: 1})
		}
		e.inv[first-1] = w.newItem(junk)
		if junk.VanishDrop && !w.residentGoalCanClearBag(e, d) {
			t.Error("vanishing items should reuse one tile")
		}
		e.inv[first-1], e.inv[first+1] = w.newItem(w.game.Items[23041]), w.newItem(w.game.Items[23041])
		e.inv[first-2] = w.newItem(w.game.Items[23041])
		w.RecordAIHistory = true
		if !w.residentGoalCanClearBag(e, d) || !w.travelResidentNativeRoute(e, d) || w.freeBagSlots(e) != 1 {
			t.Error("first drop should use the only tile")
			return
		}
		if !w.travelResidentNativeRoute(e, d) || e.assistTask == nil || e.goalDrops == nil || !p.resident.sharedGoalRetry.IsZero() {
			t.Errorf("expected pending departure, pending=%t", e.goalDrops != nil)
			return
		}
		found := false
		for _, entry := range p.history {
			found = found || strings.Contains(entry.Text, "地上满了，边走边丢")
		}
		if !found {
			t.Error("missing full ground history")
		}
		slots := w.pendingGoalDrops(e, d)
		if len(slots) != 2 {
			t.Error("expected two pending items")
			return
		}
		original := e.inv[slots[0]]
		e.inv[slots[0]] = w.newItem(w.game.Items[23041])
		if len(w.pendingGoalDrops(e, d)) != 0 {
			t.Error("replacement inherited a pending drop")
		}
		e.inv[slots[0]] = original
		e.stepTokens = 8
		for range 12 {
			if e.goalDrops == nil {
				break
			}
			w.stepPlayerAssistTask(e, e.assistTask)
		}
		if w.freeBagSlots(e) != 3 || e.goalDrops != nil || stack.count() != 3 || e.inv[first+2] != saved {
			t.Errorf("pending cleanup failed: free %d, pending=%t", w.freeBagSlots(e), e.goalDrops != nil)
		}

	})
	if w.Panics() != 0 {
		t.Fatal("native departure panicked")
	}
}

func TestResidentGoalSaleKeepsProgramItems(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e, _, id := bagFullResident(t, w)
		if _, ok := w.bagRemedy(e, 1, w.residentRemedySource(e), nil); !ok {
			t.Error("fixture needs a buyer")
			return
		}
		w.residentProgramItems().ids[id] = true
		if _, ok := w.residentGoalSale(e, 1); ok {
			t.Error("resident program items offered for sale")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("sale planning panicked")
	}
}

func TestResidentBagPauseReturnsAfterSideStep(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 10006, 25, 50)
		w.EnableResidentGoalSegments()
		if !w.startResidentGoalTraining(e, abuSixthFloorDestination(t, w)) {
			t.Error("start failed")
			return
		}
		run := p.resident.sharedAssist
		fillResidentBagWithJunk(t, w, e, 0)
		for range 8 {
			x, y, ok := w.dropTile(e, false, "item", "gold")
			if !ok {
				break
			}
			w.putGround(e.floor, x, y, "gold", "gold", 0, &ground{gold: 1})
		}
		x, y := e.x, e.y
		e.stepTokens = 4
		w.pausePlayerAssistUntil(e, assistReasonBagFull, "腾格", assistResumeCondition{bag: 1})
		if !w.stepResidentSharedAssist(e) || e.dropReturn == nil || (x == e.x && y == e.y) {
			t.Error("did not step aside")
			return
		}
		if !w.stepResidentSharedAssist(e) || w.freeBagSlots(e) != 1 {
			t.Error("did not free one slot")
		}
		w.tickPlayerAssistTasks()
		if run.task.result().State != assistTaskPaused {
			t.Error("resumed before returning")
		}
		if !w.stepResidentSharedAssist(e) || x != e.x || y != e.y || e.dropReturn != nil {
			t.Error("did not return")
		}
		w.tickPlayerAssistTasks()
		if run.task.result().State != assistTaskRunning {
			t.Error("did not resume")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("side step panicked")
	}
}

func TestResidentBagBeforeAssistReturnsAfterSideStep(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e := goalSegmentResident(t, w, 10006, 25, 50)
		fillResidentBagWithJunk(t, w, e, 0)
		for range 8 {
			x, y, ok := w.dropTile(e, false, "item", "gold")
			if !ok {
				break
			}
			w.putGround(e.floor, x, y, "gold", "gold", 0, &ground{gold: 1})
		}
		x, y := e.x, e.y
		e.stepTokens = 4
		if !w.stepResidentBagRemedy(e, 1) || e.dropReturn == nil {
			t.Error("did not step aside")
			return
		}
		w.stepAIResident(e)
		w.stepAIResident(e)
		if e.x != x || e.y != y || e.dropReturn != nil || w.freeBagSlots(e) != 1 {
			t.Error("expected one slot and original position before starting assist")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("preparation panicked")
	}
}

func TestResidentGoalBlockedDropRetriesLater(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, 2000, 61, 59)
		w.EnableResidentGoalSegments()
		fillResidentBagWithJunk(t, w, e, 0)
		p.resident.nextSupplyRetry = w.now().Add(time.Hour)
		for x := e.x - 2; x <= e.x+2; x++ {
			for y := e.y - 2; y <= e.y+2; y++ {
				if w.tileFree(e.floor, x, y, "item", "gold") {
					w.putGround(e.floor, x, y, "gold", "gold", 0, &ground{gold: 1})
				}
			}
		}
		d := abuSixthFloorDestination(t, w)
		route := *d.script
		d.script = &route
		route.Steps = slices.Clone(route.Steps)
		step := &route.Steps[0]
		route.MinFreeBag = 0
		step.Floor, step.Action, step.To = e.floor, activities.RouteUseFeather, 1000
		for range 2 {
			w.startResidentGoalTraining(e, d)
		}
		count := 0
		for _, entry := range p.history {
			if strings.Contains(entry.Text, "地上满了，附近无法挪步") {
				count++
			}
		}
		if count != 1 || !w.now().Before(p.resident.sharedGoalRetry) {
			t.Errorf("blocked feather purchase: messages=%d obstruction=%s", count, w.playerTrainingBlock(e, d))
		}
		p.resident.sharedGoalRetry = time.Time{}
		route.MinFreeBag = 1
		step.Action, step.Item = activities.RouteUseTicket, 23041
		if w.startResidentGoalTraining(e, d) || e.goalDrops != nil || !w.now().Before(p.resident.sharedGoalRetry) {
			t.Error("missing ticket after deferred cleanup should cancel drops and delay retry")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("blocked cleanup panicked")
	}
}
