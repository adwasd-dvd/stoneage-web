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
		w.startResidentScript(e, &residentHekiseiScript)
		// Recreate the exhausted retries on a map where recall did not move
		// the resident. The remedy must not recall or buy another ticket.
		const reason = "分支循环没有原生动作或等待"
		w.rememberResidentScriptOutcome(e, false)
		w.holdRepeatedResidentScriptFailure(e, r.script, reason, residentScriptExperience{})
		w.finishResidentScript(e, reason, false)
		if w.recoverResidentStoneHunt(e) {
			t.Fatal("recovery ignored failure cooldown")
		}
		*now = now.Add(80 * time.Minute)
		w.aiActors.activeScriptTrials = 6
		if w.recoverResidentStoneHunt(e) {
			t.Fatal("recovery ignored full roster")
		}
		w.aiActors.activeScriptTrials = 0
		e.party = &party{slots: [partyMax]*entity{e}}
		if w.recoverResidentStoneHunt(e) {
			t.Fatal("recovery bypassed solo requirement")
		}
		e.party = nil
		e.noenemy = 1
		if w.recoverResidentStoneHunt(e) {
			t.Fatal("recovery ignored encounter protection")
		}
		e.noenemy = 0
		starts := len(historyKinds(e, "脚本开始"))
		battle, ride, gold := e.pets.Battle, e.pets.Ride, e.char.Gold
		for range 5 {
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
		}
		if r.script == nil || r.script.entryID != residentHekiseiScript.ID || r.script.assistNext.IsZero() || len(historyKinds(e, "脚本开始")) != starts+1 {
			t.Fatalf("orphaned hunt not reclaimed exactly once: floor=%d goal=%q", e.floor, e.aiActor.goal)
		}
		if e.pets.Battle != battle || e.pets.Ride != ride || e.char.Gold != gold || !w.hasItem(e, 2768) {
			t.Fatal("recovery changed loadout, balance or quest item")
		}
		*now = r.script.assistNext
		w.stepAIResident(e)
		if e.fight == nil || e.fight.room.practiceArea == nil || e.fight.room.practiceArea.Index != 570 {
			t.Fatal("recovered hunt failed to enter native battle")
		}
	})
}

// A fallback selected before the supply trip must neither start and pause
// a fresh instance nor replace the saved frame while all slots are taken.
func TestResidentActivitySupplyDispatch(t *testing.T) {
	for _, id := range []string{"genou-cave", heroIslandRescuePlan, "hekisei-cave"} {
		t.Run(id, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now := residentStoneHunt(t, w)
				r := e.aiActor.resident
				switch id {
				case "genou-cave":
					w.placeOnFloor(e, 100, 343, 356, 0)
					e.setEventNow(41)
				case heroIslandRescuePlan:
					w.placeOnFloor(e, 5509, 36, 35, 0)
					e.setEventNow(63)
					w.addItem(e.inv, w.newItem(w.game.Items[2414]))
				}
				plan := activityPlanByID(t, id)
				program := &activities.Script{ID: "test-" + id, Title: plan.Title, Category: "任务", Code: [][]string{{"activity", id}}}
				w.aiActors.scripts[program.ID], w.aiActors.activityScripts[id] = program, program
				bid := residentBid{Goal: "quest", Quest: id, Script: program.ID}
				r.returning = true
				for range 3 {
					if w.runResidentFallback(e, bid) || r.script != nil || len(historyKinds(e, "脚本开始")) != 0 {
						t.Errorf("returning resident dispatched a zero-step activity")
						break
					}
				}
				r.returning = false
				*now = now.Add(2 * time.Minute)
				var guard *entity
				if id == "genou-cave" {
					// Three guards are adjacent. Capture the exact native
					// target before pausing, including the tie-break by ID.
					step, ok := w.residentActivityStep(e, plan)
					if !ok || step.Blocked != "" || step.Target.Action != "battle" || step.Target.NPC != "100/sb_dpd.arg" {
						t.Fatal("expected the Muhasa guard before pause")
					}
					guard = w.residentActivityNPC(step.Target)
					if guard == nil || guard.x != 344 || guard.y < 355 || guard.y > 357 {
						t.Fatal("missing native Muhasa guard")
					}
					t.Logf("guard before pause (%d,%d)", guard.x, guard.y)
				}
				w.startResidentScript(e, program)
				original := r.script
				if !w.suspendResidentScript(e, "测试补给") {
					t.Fatal("failed to save original script frame")
				}
				cp := r.scriptCheckpoint
				battle, ride, gold := e.pets.Battle, e.pets.Ride, e.char.Gold
				pos := assistRoutePoint{e.floor, e.x, e.y}
				w.aiActors.activeScriptTrials = 6
				e.stepTokens = 2
				if w.runResidentScoredAction(e, bid) || r.scriptCheckpoint != cp || pos != (assistRoutePoint{e.floor, e.x, e.y}) {
					t.Error("full roster bypassed checkpoint via direct action")
				}
				w.aiActors.activeScriptTrials = 0
				if w.runResidentScoredAction(e, bid) || r.scriptCheckpoint != cp || r.script != nil {
					t.Fatal("fresh dispatch displaced the saved activity")
				}
				*now = now.Add(time.Second)
				if !w.resumeResidentScript(e) || r.script.resumed != cp || r.script.entryAt != original.entryAt || r.script.pc != original.pc || e.pets.Battle != battle || e.pets.Ride != ride || e.char.Gold != gold {
					t.Fatal("original activity, pets or payment not preserved")
				}
				if !w.stepResidentScript(e) || r.script == nil || r.script.resumed != cp || r.script.retries != 0 {
					t.Fatalf("resumed frame failed: %q", e.aiActor.goal)
				}
				switch id {
				case "genou-cave":
					// Already adjacent to Muhasa's guard. The first action is
					// the native guard fight without a walk or a timer.
					if e.fight == nil || e.fight.room.npc != guard {
						t.Fatal("the saved Genou step must enter the Muhasa guard battle")
					}
				case heroIslandRescuePlan:
					if e.floor != 5510 {
						t.Fatalf("expected native summit gate to 5510, got %d (%d,%d)", e.floor, e.x, e.y)
					}
				case "hekisei-cave":
					if !r.script.assistNext.Equal(now.Add(10*time.Second)) || e.fight != nil {
						t.Fatal("expected original stationary encounter countdown")
					}
				}
			})
		})
	}
}
