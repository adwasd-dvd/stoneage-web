package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentTrainingAdmission(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("needs the script library")
	}
	scripts, err := activities.LoadScripts(path)
	if err != nil {
		t.Fatal(err)
	}
	var route *activities.Script
	for _, s := range scripts {
		if s.ID == "s2-181cc7eef5e7" {
			route = s
			break
		}
	}
	if route == nil {
		t.Fatal("missing turtle walk")
	}
	w, _, _ := setup(t)
	finished := false
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = now.Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 61, 59)
		prepareSharedAssistResident(w, e)
		e.char.Level = 80
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.importedAssistRoutes = map[string]residentTrainingDestination{}
		w.assistPrograms = []*activities.Script{route}
		w.loadScript2AssistRoutes(w.assistPrograms)
		w.aiActors.scripts = map[string]*activities.Script{route.ID: route}
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: route, anchor: route.Anchor, trial: residentScriptTrialReady(route)}}}
		bid := residentBid{Goal: "script", Script: route.ID}
		if !w.runResidentScoredAction(e, bid) || p.resident.sharedAssist == nil {
			t.Fatalf("no original walk: %v %v", w.residentScriptReady(e, route), e.aiActor.goal)
		}
		first := p.resident.sharedAssist
		if first.task.result().State != assistTaskRunning {
			t.Fatalf("not running %+v", first.task.result())
		}
		p.suspended = true
		w.removeAIActor(p)
		t.Logf("rotation pause=%t cooldown=%v", first.admissionPause, p.resident.lastScriptUntil.Sub(now))
		now = now.Add(627 * time.Second)
		p.suspended = false
		e = w.placeAIActor(p, fishingVillage, 61, 59)
		prepareSharedAssistResident(w, e)
		e.char.Level = 80
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.char.HP = 1
		if w.runResidentScoredAction(e, bid) {
			t.Fatal("ignored low HP on readmission")
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if !w.runResidentScoredAction(e, bid) || p.resident.sharedAssist == nil || p.resident.sharedAssist == first {
			t.Fatalf("walk not reselected, remaining cooldown %v", p.resident.lastScriptUntil.Sub(now))
		}
		second := p.resident.sharedAssist
		for range 4000 {
			if second.task.state != "running" {
				break
			}
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, second.task)
		}
		w.stepResidentSharedAssist(e)
		if second.task.result().State != assistTaskCompleted || e.floor != 11004 || e.x != 9 || e.y != 10 || !now.Before(p.resident.lastScriptUntil) {
			t.Fatalf("arrival %d (%d,%d) %+v", e.floor, e.x, e.y, second.task.result())
		}
		t.Logf("arrived %d (%d,%d) after %s", e.floor, e.x, e.y, now.Sub(second.startedAt))
		finished = true
	})
	if !finished || w.Panics() != 0 {
		t.Fatal("world did not finish turtle walk")
	}
}
func TestResidentTrainingWalkRotationGuards(t *testing.T) {
	for _, mode := range []string{"rotation", "retiring", "ordinary", "lost", "paid", "wrong category", "follow-up", "chain"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			finished := false
			w.Do(func() {
				p, e, program := sharedAssistResidentFixture(t, w)
				if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) {
					t.Fatal("did not start")
				}
				r := p.resident
				run := r.sharedAssist
				p.suspended = true
				switch mode {
				case "retiring":
					p.retiring = true
				case "ordinary":
					p.suspended = false
				case "lost":
					run.task.state = "paused"
					run.task.reason = assistReasonBattleLost
				case "paid":
					run.task.training.destination.script.Steps[0].Action = activities.RouteBuy
				case "wrong category":
					program.Category = "交通"
				case "follow-up":
					run.task.after = &gapFollowUp{}
				case "chain":
					run.task.training.chain = []assistPlannedSegment{{}}
				}
				w.releaseResidentSharedAssist(p)
				if r.sharedAssist != nil || !run.closed || e.assistTask != nil {
					t.Fatal("retained task")
				}
				pause := mode == "rotation"
				if run.admissionPause != pause || w.now().Before(r.lastScriptUntil) == pause || residentHistoryCount(p, program.Title) != 1 {
					t.Fatalf("unexpected admission pause=%v cooldown=%v history=%d", run.admissionPause, w.now().Before(r.lastScriptUntil), residentHistoryCount(p, program.Title))
				}
				finished = true
			})
			if !finished || w.Panics() != 0 {
				t.Fatal("world did not finish admission check")
			}
		})
	}
}
