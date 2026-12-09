package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestSharedAssistResidentTrainingResult(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.Rules.EncounterRate = 1
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 25, 50)
		if e == nil {
			t.Error("could not place training resident")
			return
		}
		e.char.Level, e.char.HP = 30, -1
		e.pets.Battle, e.pets.Ride = -1, -1
		e.inv = &inventory{}
		e.char.MP = 0
		if status := e.residentEncounterRecoveryStatus(); status != nil {
			t.Errorf("idle resident should not have task recovery: %+v", status)
		}

		if handle, result := w.startAssistTask(e, proto.AssistTaskControl{ID: "missing"}); handle != nil ||
			result.State != assistTaskFailed || result.Reason != assistReasonUnknownTask || e.assistTask != nil {
			t.Errorf("invalid start must leave no active task: %+v", result)
			return
		}

		command := proto.AssistTaskControl{ID: "abu-sixth-floor-training"}
		handle, result := w.startAssistTask(e, command)
		if handle == nil || e.assistTask != handle || result.State != assistTaskRunning || result.Reason != "" {
			t.Errorf("resident did not start the shared executor: %+v", result)
			return
		}
		if other, result := w.startAssistTask(e, command); other != nil || result.Reason != assistReasonTaskActive || e.assistTask != handle {
			t.Errorf("duplicate start replaced the active task: %+v", result)
		}

		maxHP, _ := w.maxHPMP(e)
		e.char.HP = (maxHP*40+99)/100 - 1
		if policy, _ := e.fieldRecoveryPolicy(); policy != (fieldRecovery{
			healHP: 65, petHP: 70, mp: 25, medicine: true, spirits: true, pauseBelow: 40, resumeAt: 80,
		}) {
			t.Errorf("resident did not inherit default recovery policy: %+v", policy)
		}
		if status := e.residentEncounterRecoveryStatus(); status == nil || status.Source != "task" {
			t.Errorf("expected the resident assist policy source, got %+v", status)
		}
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskPaused || result.Reason != assistReasonPlayerHP || e.assistTask != handle {
			t.Errorf("expected a recoverable X/Y pause on the same task: %+v", result)
		}
		if pause, ok := e.assistPauseState(); !ok || pause.kind != assistReasonPlayerHP || pause.resume.encounterHP != 80 {
			t.Errorf("resident without medicine or MP must expose a real pause and its recovery condition: %+v", pause)
		}
		e.char.HP = (maxHP*80+99)/100 - 1
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskPaused {
			t.Errorf("task resumed below the default resume threshold: %+v", result)
		}
		e.char.HP++
		w.tickConfiguredFieldRecovery()
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskRunning || result.Reason != "" {
			t.Errorf("recovered actor did not return to running: %+v", result)
		}

		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.HP = 1
		e.pets.Pets[0], e.pets.Battle = pet, 0
		e.char.HP = (maxHP*60 + 99) / 100
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskPaused || result.Reason != assistReasonPetHP {
			t.Errorf("expected the pet to trigger the pause while character HP is above 40%%: %+v", result)
		}
		if pause, ok := e.assistPauseState(); !ok || pause.kind != assistReasonPetHP || pause.resume.encounterHP != 80 {
			t.Errorf("expected a pet HP pause with the shared recovery threshold: %+v", pause)
		}
		pet.HP = w.petMaxHP(pet)
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskPaused || result.Reason != assistReasonPetHP {
			t.Errorf("expected the original pause reason until character HP also reaches 80%%: %+v", result)
		}
		e.char.HP = (maxHP*80 + 99) / 100
		w.tickConfiguredFieldRecovery()
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskRunning || e.assistTask != handle {
			t.Errorf("expected the same task to resume once both reach 80%%: %+v", result)
		}
		e.pets.Pets[0], e.pets.Battle = nil, -1

		// A resident script may raise the thresholds for this activity.
		override := fieldRecovery{pauseBelow: 85, resumeAt: 95}
		p.resident.script = &residentScriptRun{recovery: &override}
		if status := e.residentEncounterRecoveryStatus(); status == nil || status.Source != "script" ||
			status.PauseBelow != 85 || status.ResumeAt != 95 {
			t.Errorf("explicit script policy did not take precedence: %+v", status)
		}
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskPaused || result.Reason != assistReasonPlayerHP {
			t.Errorf("HP between the two pause thresholds did not trigger the script hold: %+v", result)
		}
		if pause, ok := e.assistPauseState(); !ok || pause.kind != assistReasonPlayerHP || pause.resume.encounterHP != 95 {
			t.Errorf("expected a queryable no-supply pause at the script threshold: %+v", pause)
		}
		// Ending the script restores the default policy for future pauses.
		// This pause still has to meet the condition it already reported.
		p.resident.script = nil
		e.char.HP = (maxHP*95+99)/100 - 1
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskPaused {
			t.Errorf("task resumed below the captured threshold after the script ended: %+v", result)
		}
		e.char.HP++
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskRunning || e.assistTask != handle {
			t.Errorf("the same task did not resume at the captured threshold: %+v", result)
		}
		// An explicit disabled policy also takes precedence over task defaults.
		p.resident.script = &residentScriptRun{recovery: &fieldRecovery{}}
		e.char.HP = 1
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskPaused || result.Reason != assistReasonPlayerHP || handle.state != "paused" {
			t.Errorf("legacy health pause lost the typed reason: %+v", result)
		}
		p.resident.script = nil
		e.char.HP = -1
		handle.sendStatus(e, "running", "test resume", true)
		handle.training.wins = assistTrainingWins
		w.tickPlayerAssistTasks()
		if result := handle.result(); result.State != assistTaskCompleted || result.Reason != "" || e.assistTask != nil {
			t.Errorf("completion must release the entity and leave a terminal result: %+v", result)
		}
		if policy, state := e.fieldRecoveryPolicy(); policy != (fieldRecovery{}) || state != &e.assist.encounterRecovery {
			t.Errorf("task recovery leaked after completion: %+v", policy)
		}
		w.removeAIActor(p)
		replaced := w.placeAIActor(p, 10006, 25, 50)
		if replaced == nil {
			t.Error("could not place resident again")
			return
		}
		if status := replaced.residentEncounterRecoveryStatus(); status != nil {
			t.Errorf("replaced resident inherited task recovery: %+v", status)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("shared assist step panicked")
	}
}

func TestSharedAssistResidentTrainingBudget(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 1100, 47, 38)
		if e == nil {
			t.Error("could not create resident for the travel budget")
			return
		}
		e.char.Level, e.char.Gold, e.char.HP = 80, 1000, -1
		e.inv = &inventory{}
		profile.resident.credit.Principal = 930
		command := proto.AssistTaskControl{ID: "jaruga-namida-training", ConfirmGold: true, GoldLimit: 1000}
		handle, result := w.startAssistTask(e, command)
		if handle == nil {
			t.Errorf("start failed: %+v", result)
			return
		}
		budget := w.residentDiscretionaryGold(e)
		if handle.training.budget > budget || e.char.Gold != 1000 || e.inv[data.EquipSlots] != nil {
			t.Errorf("authorization reached protected funds or spent on startup: approved=%d available=%d", handle.training.budget, budget)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("shared assist startup panicked")
	}
}

func TestSharedAssistResidentCancellation(t *testing.T) {
	for _, initial := range []assistTaskState{assistTaskRunning, assistTaskPaused} {
		t.Run(string(initial), func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.nextTick = w.now().Add(time.Hour)
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
				if e == nil {
					t.Error("could not place training resident")
					return
				}
				e.char.Level, e.char.HP, e.char.MP = 30, -1, 0
				e.pets.Battle, e.pets.Ride = -1, -1
				e.inv = &inventory{}
				command := proto.AssistTaskControl{ID: "abu-sixth-floor-training"}
				task, result := w.startAssistTask(e, command)
				if task == nil || result.State != assistTaskRunning {
					t.Errorf("could not start shared training: %+v", result)
					return
				}
				maxHP, _ := w.maxHPMP(e)
				if initial == assistTaskPaused {
					pauseBelow := task.residentFieldRecovery.pauseBelow
					e.char.HP = (maxHP*pauseBelow+99)/100 - 1
					w.tickPlayerAssistTasks()
					if result := task.result(); result.State != initial || result.Reason != assistReasonPlayerHP || !task.resume.auto() {
						t.Errorf("expected a recoverable low-HP pause: %+v", result)
						return
					}
				}
				if !w.cancelAssistTask(e, task) || e.assistTask != nil {
					t.Error("cancellation did not release the task")
					return
				}
				stopped := task.result()
				if stopped.State != assistTaskFailed || stopped.Reason != assistReasonStopped || task.resume.auto() {
					t.Errorf("old handle did not retain the stopped result: %+v", stopped)
				}
				e.char.HP = maxHP
				w.tickPlayerAssistTasks()
				if task.result() != stopped || e.assistTask != nil {
					t.Error("recovery advanced or resumed the canceled task")
				}
				next, result := w.startAssistTask(e, command)
				if next == nil || next == task || result.State != assistTaskRunning {
					t.Errorf("could not start a new shared task: %+v", result)
					return
				}
				if w.cancelAssistTask(e, task) || e.assistTask != next {
					t.Error("canceling a stale handle affected the active task")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("shared assist cancellation panicked")
			}
		})
	}
}
