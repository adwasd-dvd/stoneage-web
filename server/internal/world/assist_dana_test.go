package world

import (
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestDanaApproach(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, _, id, _, now := gapPlayer(t, "dana-route")
	done := false
	w.Do(func() {
		r := arrivalHunter(t, w, arrivalTarget{floor: 200, x: 479, y: 506})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		const key = "s2-dab87e14ee2a-1"
		p := w.aiActors.scripts[key]
		d := w.importedAssistRoutes[key]
		if r == nil || p == nil || d.script == nil || len(p.Code) < 14 || !slices.Equal(p.Code[7], []string{"walkpos", "18", "17"}) {
			t.Error("missing Dana route or incorrect turn")
			return
		}
		if len(d.script.Steps) < 6 || d.script.Steps[5].At != (activities.Point{18, 17}) {
			t.Error("compiled route changed")
			return
		}
		hash := assistPlanRouteHash(d)
		orig := *d.script
		orig.Steps = slices.Clone(orig.Steps)
		orig.Steps[5].WalkOverride = activities.Point{}
		if hash == "" || assistPlanRouteHash(residentTrainingDestination{script: &orig}) != hash {
			t.Error("changed hash")
		}
		panel := w.playerTrainingEntry(w.players[id], d)
		if !slices.Contains(panel.Steps, "第 6 步 · 走到 (19,17)") {
			t.Error("panel shows old target")
		}
		checkpoint := w.assistHelpCheckpoint(r, &playerAssistTask{training: &playerAssistTraining{destination: d, step: 5}})
		w.placeOnFloor(r, 5106, 19, 21, 0)
		plan, ok := w.interpreterPlan(r, &residentScriptRun{script: p, pc: 7})
		if !ok || checkpoint.Target != (activities.Point{19, 17}) || plan.Checkpoint.Target != checkpoint.Target || !slices.Contains(plan.Options, "retry") {
			t.Error("help target inconsistent")
		}
		w.placeOnFloor(r, 200, 479, 506, 0)
		player := w.players[id]
		for mode, e := range []*entity{player, player, r} {
			w.placeOnFloor(e, 5106, 19, 36, 0)
			e.noenemy = 1 << 30
			e.char.Level = 100
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{strictOrder: mode != 0, destination: d}}
			if e == player {
				if mode == 0 {
					task.training.step = -1
				}
				e.assistTask = task
			} else {
				w.startResidentScript(e, p)
			}
			for range 120 {
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				if e == player {
					if task.state != "running" {
						break
					}
					w.stepPlayerAssistTraining(e, task)
				} else {
					if e.aiActor.resident.script == nil {
						break
					}
					w.stepResidentScript(e)
				}
				if e.floor != 5106 {
					break
				}
			}
			if e.floor != 5100 || e.fight != nil || e.window != nil {
				t.Errorf("resident=%v at %d (%d,%d)", e == r, e.floor, e.x, e.y)
			}
			w.placeOnFloor(e, 200, 479, 501, 0)
		}
		if assistPlanRouteHash(d) != hash {
			t.Error("mutated plan")
		}
		done = true
	})
	if !done {
		t.Error("not checked")
	}
}

func TestDanaTurnScope(t *testing.T) {
	for _, id := range []string{"s2-71b59fd52761", "s2-d0b41a569350", "s2-0c128f0efba2-1", "s2-dab87e14ee2a-1", "other"} {
		p := &activities.Script{ID: id, Code: [][]string{
			{"waitmap", "5106", "3"}, {"walkpos", "19", "36"}, {"walkpos", "19", "32"}, {"set", "自动逃跑", "1"},
			{"walkpos", "19", "26"}, {"walkpos", "19", "21"}, {"walkpos", "19", "17"}, {"walkpos", "18", "17"},
			{"pause"}, {"walkpos", "19", "32"}, {"walkpos", "18", "40"}, {"walkpos", "16", "48"},
			{"chmap", "16", "49"}, {"waitmap", "5100", "3"}, {"end"},
		}}
		if danaChildDetour(p) {
			t.Error("changed manual stop", id)
		}
		p.Code[8] = []string{"walkpos", "19", "24"}
		middle := &activities.Script{ID: "middle", Code: [][]string{{"run", id}}}
		parent := &activities.Script{ID: "parent", Code: [][]string{{"walkpos", "1", "2"}, {"run", "middle"}}}
		_, targets, err := expandScript2(parent, map[string]*activities.Script{id: p, "middle": middle}, 0)
		if err != nil || len(targets) != 16 || (targets[8].point == (activities.Point{19, 17})) != (id != "other") {
			t.Error("nested target", id)
		}
		before := experienceSourceVersion(p)
		code, err := script2Code(p, nil, 0)
		if err != nil || len(code) != 15 || code[7][1] != "18" || danaChildDetour(p) != (id != "other") || code[14][0] != "end" || experienceSourceVersion(p) != before {
			t.Error("wrong turn or offsets", id)
		}
	}
}
