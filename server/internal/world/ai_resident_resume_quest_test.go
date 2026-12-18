package world

import (
	"sa/server/internal/activities"
	"testing"
	"time"
)

func TestResidentResumeQuestProof(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		tracked, completed, model uint64
	}{
		{"event", 1, 1, 0}, {"floor", 1, 1, 0}, {"end-only", 1, 0, 0}, {"paused", 1, 0, 0},
		{"already-done", 0, 0, 0}, {"replaced", 1, 0, 0}, {"rebirth", 1, 0, 0}, {"walk", 0, 0, 0},
		{"model", 1, 1, 1}, {"unrelated-model", 1, 1, 0}, {"wrong-script", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				w.observeResidentWorkLedger(e)
				r := e.aiActor.resident
				l := r.workLedger
				id := "adult-rite"
				if tc.name == "floor" {
					id = "hero-island-entry"
				}
				p.Code = [][]string{{"activity", id}}
				w.startResidentScript(e, p)
				if tc.name == "already-done" {
					e.setEventDone(4)
				}
				if tc.name == "walk" {
					r.script.activityID = ""
					r.script.travelQuest = id
				}
				res := &residentWorkResume{Key: "quest:" + id, Bid: residentBid{Goal: "quest", Quest: id}, Deadline: now.Add(time.Minute)}
				if tc.name == "model" || tc.name == "unrelated-model" || tc.name == "wrong-script" {
					pinned := p
					if tc.name == "wrong-script" {
						pinned = &activities.Script{ID: "different"}
						w.aiActors.scripts[pinned.ID] = pinned
					}
					w.aiActors.activityScripts = map[string]*activities.Script{id: pinned}
					res.Bid.Script = pinned.ID
					res.modelHunt = &residentEarnGoal{}
					if tc.name == "model" {
						bid := res.Bid
						bid.fundedDispatch = res
						r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}}
					}
				}
				l.Resume = res
				w.observeResidentWorkLedger(e)
				w.observeResidentWorkLedger(e)
				if l.clone().questProof.run != nil || w.aiActors.workLedgerStats.Resumed != 1 {
					t.Error("snapshot leaked a run or handback was not counted once")
				}
				switch tc.name {
				case "floor":
					e.floor = 500
				case "end-only":
				default:
					e.setEventDone(4)
				}
				if tc.name == "rebirth" {
					e.char.Trans++
				}
				if tc.name == "replaced" {
					copyRun := *r.script
					r.script = &copyRun
					w.observeResidentWorkLedger(e)
				}
				run := r.script
				w.finishResidentScript(e, "测试结束", tc.name != "paused")
				w.settleResumeQuest(e, l, run, true)
				want := residentResumeQuestStats{Tracked: tc.tracked, Completed: tc.completed, ModelForageTracked: tc.model, ModelForageCompleted: tc.model}
				if got := w.aiActors.workLedgerStats.ResumeQuests; got != want || l.questProof.run != nil {
					t.Errorf("got %+v, want %+v, pending=%v", got, want, l.questProof.run != nil)
				}
			})
		})
	}
}
