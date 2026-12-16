package world

import "testing"

func TestActivityPhases(t *testing.T) {
	task := &playerAssistTask{state: "running"}
	e := &entity{assistTask: task}
	var status *ResidentStatus
	var native bool
	check := func(want phaseCounts) {
		t.Helper()
		var got phaseCounts
		got.observe(e, status, native)
		if got != want {
			t.Errorf("phase=%+v want %+v", got, want)
		}
	}
	check(phaseCounts{Script: 1})
	task.path = []int{1}
	check(phaseCounts{Route: 1})
	e.window = &npcWindow{}
	check(phaseCounts{Dialogue: 1})
	task.care = &playerAssistCare{kind: careSupply}
	check(phaseCounts{Supply: 1})
	task.state = "paused"
	check(phaseCounts{Waiting: 1})
	e.trade = &trade{}
	check(phaseCounts{Trading: 1})
	e.fight = &fight{}
	check(phaseCounts{Battle: 1})
	e = &entity{}
	check(phaseCounts{Unknown: 1})
	status = &ResidentStatus{ActiveScript: &residentScriptBrief{}}
	check(phaseCounts{Script: 1})
	native = true
	check(phaseCounts{Route: 1})
	status.TrainingWait = &residentTrainingWaitStatus{}
	check(phaseCounts{Waiting: 1})
}

func TestActivityPhasesOnline(t *testing.T) {
	w, db, _ := setup(t)
	id := newChar(t, db, "phasetest", fishingVillage, 60, 60)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableResidentPacing()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.assistTask = &playerAssistTask{state: "paused", detail: "private"}
	})
	w.Enter(id, &fakeClient{})
	s := w.ResidentStatus(1)
	if s.Humans != 1 || len(s.Residents) != 1 || s.ActivityPhases.Humans != (phaseCounts{Unknown: 1}) || s.ActivityPhases.Residents != (phaseCounts{Waiting: 1}) {
		t.Errorf("unexpected online phases %+v", s.ActivityPhases)
	}
}
