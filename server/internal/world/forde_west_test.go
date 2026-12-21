package world

import (
	"testing"
	"time"
)

func TestFordeWestTraining(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "forde-west", 300, 124, 146)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		var d residentTrainingDestination
		for _, v := range residentTrainingDestinations {
			if v.script != nil && v.script.ID == "giiru-forde-training" {
				d = v
				break
			}
		}
		if d.script == nil || d.level != 80 {
			t.Error("unreachable recommendation")
			return
		}
		i := 0
		for ; i < len(d.script.Steps); i++ {
			if fordeWestEntrance(d.script, d.script.Steps[i]) {
				break
			}
		}
		if i >= len(d.script.Steps) {
			t.Error("no warp")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for _, e := range []*entity{w.players[int(c.ID)], w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 124, 146)} {
			e.noenemy = 1 << 30
			e.char.Level, e.char.Gold, e.char.HP = 80, 1000, -1
			if !w.fordeWestBlocked(e, d.script) {
				t.Error("missing rite allowed")
			}
			e.setEventDone(4)
			e.char.Level = 79
			if !w.fordeWestBlocked(e, d.script) || w.playerRouteLevelAdvice(e, d) {
				t.Error("allowed underage")
			}
			e.char.Level = 80
			task := &playerAssistTask{state: "running", training: &playerAssistTraining{destination: d, step: i}}
			if e.aiActor == nil {
				e.assistTask = task
			} else {
				w.startResidentNativeRoute(e, d.script, i)
			}
			crossed := false
			for range 400 {
				now = now.Add(2 * time.Second)
				e.stepTokens = StepBurst
				if e.aiActor == nil {
					if task.state != "running" {
						break
					}
					w.stepPlayerAssistTraining(e, task)
				} else {
					if !w.travelResidentNativeRoute(e, d) {
						break
					}
				}
				if e.floor == 30701 {
					crossed = true
				}
				if a := g.Battle.AreaAt(e.floor, e.x, e.y); a != nil && a.Index == 607 {
					break
				}
			}
			a := g.Battle.AreaAt(e.floor, e.x, e.y)
			if !crossed || a == nil || a.Index != 607 || e.char.Gold != 1000 {
				t.Errorf("resident=%v crossed=%v at %d %d %d state=%v detail=%s", e.aiActor != nil, crossed, e.floor, e.x, e.y, task.state, task.detail)
			}
			w.placeOnFloor(e, 100, 637, 492, 0)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked")
	}
}
