package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func residentStoneHunt(t *testing.T, w *World) (*entity, *time.Time) {
	t.Helper()
	e, now, _ := ledgerResident(t, w, "on")
	w.EnableFixedResidentLevelingCampaign()
	e.aiActor.key = "ai-player:v1:1:reef"
	w.aiActors.activityScripts = map[string]*activities.Script{"hekisei-cave": &residentHekiseiScript}
	w.aiActors.scripts[residentHekiseiScript.ID] = &residentHekiseiScript
	w.placeOnFloor(e, 30305, 54, 52, 0)
	e.char.Level, e.char.Gold = 100, 20000
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.setEventDone(4)
	e.setEventDone(39)
	e.setEventDone(40)
	e.setEventNow(46)
	e.inv = &inventory{}
	w.addItem(e.inv, w.newItem(w.game.Items[2768]))
	if pet := w.petAt(e, e.pets.Battle); pet != nil {
		pet.Level, pet.VariableAI = 95, 10000
		pet.HP = w.petMaxHP(pet)
	}
	return e, now
}

func TestResidentActivityEncounterWait(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now := residentStoneHunt(t, w)
		r := e.aiActor.resident
		if !w.startResidentActivityScript(e, &residentHekiseiScript, "hekisei-cave") || r.script == nil {
			t.Fatal("failed to start stone hunt")
		}
		run := r.script
		deadline := now.Add(10 * time.Second)
		if !run.assistNext.Equal(deadline) {
			t.Fatalf("expected native encounter timer, goal=%q", e.aiActor.goal)
		}
		// Accelerated slots advance the interpreter, not the native clock.
		for range 9000 {
			*now = now.Add(time.Millisecond)
			w.stepResidentScript(e)
		}
		if r.script != run || run.retries != 0 || e.fight != nil || run.assistNext != deadline || run.pc != 0 {
			t.Fatalf("native wait changed the frame or timer: retries=%d reason=%q", run.retries, run.retryReason)
		}
		*now = deadline
		w.stepResidentScript(e)
		if e.fight == nil || e.fight.room.practiceArea == nil || e.fight.room.practiceArea.Index != 570 || r.script != run {
			t.Fatal("expected native area 570 battle on the original deadline")
		}
	})
}

func TestResidentActivityLoopStillBounded(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, program := ledgerResident(t, w, "on")
		program.Code = [][]string{{"goto", "+0"}}
		w.startResidentScript(e, program)
		r := e.aiActor.resident
		run := r.script
		for i := 0; i < 300 && r.script != nil; i++ {
			w.stepResidentScript(e)
			*now = now.Add(time.Second)
		}
		if r.script != nil || run.retries != residentScriptRetries || run.retryReason != "分支循环没有原生动作或等待" {
			t.Fatalf("pure jump loop escaped bounds: retries=%d reason=%q", run.retries, run.retryReason)
		}
	})
}

func TestResidentActivityRecoverStoneHunt(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now := residentStoneHunt(t, w)
		r := e.aiActor.resident
		r.scriptExperience = map[string]residentScriptExperience{residentHekiseiScript.ID: {Until: now.Add(-20 * time.Minute)}}
		battle, ride, gold := e.pets.Battle, e.pets.Ride, e.char.Gold
		for range 5 {
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
		}
		if r.script == nil || r.script.entryID != residentHekiseiScript.ID || r.script.assistNext.IsZero() || len(historyKinds(e, "脚本开始")) != 1 {
			t.Fatalf("orphaned hunt not reclaimed exactly once: floor=%d goal=%q", e.floor, e.aiActor.goal)
		}
		if e.pets.Battle != battle || e.pets.Ride != ride || e.char.Gold != gold || !w.hasItem(e, 2768) {
			t.Fatal("recovery changed loadout, balance or quest item")
		}
		*now = r.script.assistNext
		w.stepAIResident(e)
		if e.fight == nil || e.fight.room.practiceArea.Index != 570 {
			t.Fatal("recovered hunt failed to enter native battle")
		}
	})
}
