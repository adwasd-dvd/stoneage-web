package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestMarefiaMineChallenge(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, db, _ := setup(t)
	n := findNPC(t, w, "NPCEnemy", "sb_hag.arg")
	c := newChar(t, db, "mm-mine", 5000, 45, 51)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	var task *playerAssistTask
	var now time.Time
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.noenemy = 1 << 30
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		task, _ = w.startAssistTask(e, proto.AssistTaskControl{ID: mineSceneryID})
	})
	if task == nil {
		t.Fatal("missing mine route")
	}
	tick := func() {
		w.Do(func() {
			e := w.players[id]
			for i := 0; i < 1800 && task.state == "running"; i++ {
				now = now.Add(200 * time.Millisecond)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
		})
	}
	for range 2 {
		tick()
		w.Do(func() {
			e := w.players[id]
			if task.state != "paused" || task.detail != minePrompt || e.fight != nil || e.floor != 31204 || e.x != 45 || e.y != 27 {
				t.Errorf("blocked mine at %d (%d,%d): %+v", e.floor, e.x, e.y, task.result())
			}
			w.face(e, n)
		})
		if t.Failed() {
			return
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	}
	tick()
	cl.take()
	talkYes(t, w, id, cl, n)
	npcEnemyWin(t, w, id, cl)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	tick()
	w.Do(func() {
		e := w.players[id]
		if task.state != "done" || e.floor != 31201 || e.x != 23 || e.y != 40 {
			t.Errorf("after victory %d (%d,%d): %+v", e.floor, e.x, e.y, task.result())
		}
	})
}

func TestMarefiaMineUnprepared(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 31204, 45, 27)
		prepareSharedAssistResident(w, e)
		n := w.mineGuard(e, activities.Point{44, 27})
		if n == nil {
			t.Error("guard missing")
			return
		}
		tried := false
		if w.tryMineChallenge(e, n, &tried) || tried || e.fight != nil || n.hidden() {
			t.Error("should not challenge without a battle pet")
		}
	})
}
