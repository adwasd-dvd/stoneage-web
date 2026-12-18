package world

import "testing"

func TestResidentAdmissionPreservesWork(t *testing.T) {
	for _, mode := range []string{"shrink", "swap", "summon", "script", "only worker", "priority wins"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			finished := false
			w.Do(func() {
				var worker *aiActorProfile
				if mode == "script" {
					e, _, program := ledgerResident(t, w, "on")
					worker = e.aiActor
					w.startResidentScript(e, program)
				} else {
					p, e, program := sharedAssistResidentFixture(t, w)
					worker = p
					if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) || p.resident.sharedAssist == nil {
						t.Fatal("no shared walk")
					}
				}
				if !w.residentCanPause(worker) {
					t.Fatal("worker is not a pause candidate")
				}
				actors := []*aiActorProfile{worker}
				for i := 0; i < 15; i++ {
					actors = append(actors, &aiActorProfile{resident: &aiResident{}, key: "zz-idle-" + itoa(i)})
				}
				w.EnableResidentPacing("preferred")
				if mode == "priority wins" {
					for _, a := range actors[1:] {
						w.residentPace.admissionPriority[a.key] = 1
					}
				}
				if mode == "only worker" {
					actors = actors[:1]
				}
				switch mode {
				case "swap", "script":
					waiting := &aiActorProfile{key: "preferred", resident: &aiResident{}, suspended: true}
					w.aiActors.profiles = append(actors, waiting)
					if _, paused := w.adjustResidentAdmission(); paused != 1 || waiting.suspended {
						t.Fatal("priority waiter did not get its slot")
					}
				case "shrink":
					w.residentPace.admissionLimit = 17
					w.residentPace.memoryPressure = true
					w.aiActors.profiles = append(actors, &aiActorProfile{key: "zz-extra", resident: &aiResident{}})
					if _, paused := w.adjustResidentAdmission(); paused != 1 || w.residentPace.admissionLimit != 16 {
						t.Fatal("emergency shrink did not reach target")
					}
				default:
					w.aiActors.profiles = actors
					w.residentPace.admissionLimit = len(actors)
					if !w.admitSummonWake() {
						t.Fatal("summon denied")
					}
				}
				want := mode == "only worker" || mode == "priority wins"
				if worker.suspended != want || (worker.entity == nil) != want {
					t.Errorf("worker suspended=%t want %t", worker.suspended, want)
				}
				if !want && worker.resident.script == nil && worker.resident.sharedAssist == nil {
					t.Error("active work lost")
				}
				finished = true
			})
			if !finished || w.Panics() != 0 {
				t.Fatal("did not finish")
			}
		})
	}
}
