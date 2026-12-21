package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func putResidentFieldMedicine(t *testing.T, w *World, e *entity, slot int) {
	t.Helper()
	for id := range w.game.Items {
		if d := w.game.Items[id]; d != nil && d.UseFunc == "ITEM_useRecovery" && argNum(d.Argument, "体", 0) >= w.petMaxHP(w.petAt(e, e.pets.Battle))/10 {
			e.inv[slot] = w.newItem(d)
			if w.residentRecoverySlotFor(e, true, false, 1) == slot {
				return
			}
			e.inv[slot] = nil
		}
	}
	t.Fatal("no field recovery item usable by the default policy")
}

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
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{destination: residentTrainingDestination{script: route}, step: 2, budget: 314, boughtFeather: true}}
		task.residentFieldRecovery = basicResidentFieldRecovery()
		task.residentFieldRecovery.setEncounterThresholds(40, 80)
		e.assistTask = task
		run := &residentSharedAssist{entity: e, task: task, id: route.ID, title: route.Title, startedAt: w.now()}
		p.resident.sharedAssist = run
		w.pauseForRoutePet(e, route, assistReasonPetHP)
		if task.resume.petHP != 75 || !w.stepResidentSharedAssist(e) {
			t.Fatal("lost recoverable pet pause")
		}
		before := pet.HP
		w.tickConfiguredFieldRecovery()
		if pet.HP <= before || !w.stepResidentSharedAssist(e) {
			t.Fatal("failed to keep a healed task after spending medicine")
		}
		w.advanceAssistTask(e, task)
		if e.assistTask != task || task.state != "running" || task.training.step != 2 || task.training.budget != 314 || !task.training.boughtFeather || task.residentFieldRecovery.petHP != 70 {
			t.Fatal("lost original step, payment or policy")
		}
		pet.HP = 0
		w.pauseForRoutePet(e, route, assistReasonPetHP)
		if task.resume.petHP != 0 {
			t.Fatal("attempting field recovery of fallen pet")
		}
	})
}

func TestAssistHandoffBag(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, fishingVillage, 106, 79)
		w.EnableResidentGoalSegments()
		w.Rules.EncounterRate = 1
		e.noenemy = 1
		d := abuSixthFloorDestination(t, w)
		if !w.startResidentGoalTraining(e, d) {
			t.Fatal("start")
		}
		run := p.resident.sharedAssist
		task := run.task
		e.char.Trans = 0
		const a, b = data.EquipSlots, data.ItemSlots - 1
		e.inv = &inventory{}
		for i := a + 1; i < b; i++ {
			e.inv[i] = &Item{ID: 2418, QuestReward: true}
		}
		e.inv[a] = &Item{ID: 1568, Pile: 2}
		e.inv[b] = &Item{ID: 1568}
		e.inv[b-1] = nil
		w.tickPlayerAssistTasks()
		if task.reason != assistReasonBagFull || task.resume.bag != 2 {
			t.Fatalf("wrong route hold: %s", task.detail)
		}
		if w.assistResumeMet(e, task.resume) || !w.stepResidentSharedAssist(e) || w.freeBagSlots(e) != 2 || e.inv[a].count() != 3 || !e.inv[a+1].QuestReward {
			t.Fatal("expected a safe merge without dropping rewards")
		}
		e.window = &npcWindow{}
		w.advanceAssistTask(e, task)
		if task.state != "paused" {
			t.Fatal("resumed under a dialog")
		}
		e.window = nil
		w.advanceAssistTask(e, task)
		if task.state != "running" || e.assistTask != task || p.resident.sharedAssist != run {
			t.Fatal("did not resume original script")
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		startGold := e.char.Gold
		for range 1800 {
			if e.assistTask != task || task.state != "running" || task.training.area != 0 {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.floor != 10006 || task.training.area != 78 || e.char.Gold != startGold {
			t.Fatalf("original route did not reach Abu 6: %d %s", e.floor, task.detail)
		}
	})
}

func TestAssistHandoffLineup(t *testing.T) {
	w, _, _ := setup(t)
	id, a, b, c, _, _ := petSwapOwner(t, w, "pausepair", proto.AssistConfig{PetSwapHP: 30})
	w.Do(func() {
		e := w.players[id]
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{destination: residentTrainingDestination{petPair: true}, pair: w.selectedTrainingPair(e)}}
		e.assistTask = task
		setPetHP(w, e.pets.Pets[a], 20)
		w.pausePlayerAssistUntil(e, assistReasonBusy, "等待", assistResumeCondition{free: true})
		if w.tickAssistPetSwap(e) || e.pets.Battle != a || e.pets.Ride != c {
			t.Fatal("automatic swap during pause")
		}
		e.assistTask = &playerAssistTask{state: "running", after: &gapFollowUp{resume: task}}
		if w.tickAssistPetSwap(e) || !e.trainingPets() {
			t.Fatal("lost parent during supply")
		}
		e.assistTask = task
		original := e.pets.Pets[a]
		copyPet := *original
		e.pets.Pets[a] = &copyPet
		w.advanceAssistTask(e, task)
		e.pets.Pets[a] = original
		w.advanceAssistTask(e, task)
		if task.state != "paused" || task.resume.auto() {
			t.Fatal("auto resumed after slot reuse")
		}
		e.assistTask = nil
		if !w.tickAssistPetSwap(e) || e.pets.Battle != b {
			t.Fatal("swap must work again after task ends")
		}
	})
}

func TestAssistHandoffStopWithItem(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "handoff-stop")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	var parent *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		parent = e.assistTask
		client.take()
		w.pausePlayerAssistForItem(e, villageFeather, "缺少回村羽毛")
	})
	status := lastAssistStatus(client)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: status.FillItems, FillGold: status.FillGold})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == parent || e.assistTask.after.resume != parent {
			t.Fatal("missing temporary supply order")
		}
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[status.FillItems[0]])
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask != parent || parent.state != "paused" || parent.resume.auto() || parent.gap != nil || e.char.Gold != 100000 {
			t.Error("stop must not restart the parent or re-buy")
		}
	})
}

func TestAssistHandoffPetGoal(t *testing.T) {
	w, _, _ := setup(t)
	id, a, b, _, _, _ := petSwapOwner(t, w, "goalpin", proto.AssistConfig{PetSwapHP: 30})
	w.Do(func() {
		e := w.players[id]
		g := w.newAssistGoal(e, activities.GoalCondition{PetLevel: 35, Minutes: 5})
		task := &playerAssistTask{state: "running", training: &playerAssistTraining{goal: g, budget: 7500, step: 1}}
		e.assistTask = task
		setPetHP(w, e.pets.Pets[a], 20)
		if w.tickAssistPetSwap(e) {
			t.Fatal("cannot replace a trainee with a stronger pet")
		}
		moved := false
		w.queueAssistWalk(e, task, w.now(), func() { moved = true })
		e.pets.Pets[b].Level = 125
		e.pets.Battle = b
		w.tickAssistWalks()
		if moved || task.state != "paused" || w.assistGoalMet(e, g) {
			t.Fatal("substitute advanced the goal")
		}
		w.resumePlayerAssistTask(e, task, "继续")
		w.advanceAssistTask(e, task)
		if task.state != "paused" || task.training.budget != 7500 || task.training.step != 1 {
			t.Fatal("wrong trainee accepted")
		}
		e.pets.Battle = a
		w.resumePlayerAssistTask(e, task, "继续")
		e.pets.Pets[a].Level = 35
		w.advanceAssistTask(e, task)
		if task.state != "done" || e.assistTask != nil {
			t.Fatal("original trainee did not complete task")
		}
	})
}

func TestAssistHandoffChangedBeforePayment(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "handoff-change")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	var parent *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		parent = e.assistTask
		client.take()
		w.pausePlayerAssistForItem(e, villageFeather, "缺少回村羽毛")
	})
	status := lastAssistStatus(client)
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[0], e.pets.Battle = w.petFromEnemy(w.game.Battle.Enemies[1481]), 0
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: status.FillItems, FillGold: status.FillGold})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != parent || parent.state != "paused" || e.char.Gold != 100000 {
			t.Fatal("accepted a stale order after changing pets")
		}
		e.pets.Battle = -1
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: status.FillItems, FillGold: status.FillGold})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == parent || e.assistTask.after.resume != parent {
			t.Fatal("missing temporary supply order")
		}
		e.pets.Pets[0], e.pets.Battle = w.petFromEnemy(w.game.Battle.Enemies[1481]), 0
		w.tickPlayerAssistTasks()
		if e.assistTask != parent || parent.state != "paused" || parent.gap == nil || e.char.Gold != 100000 {
			t.Error("changed lineup must return the unpaid gap to the parent")
		}
	})
}
