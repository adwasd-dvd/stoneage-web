package world

import (
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestMarefiaBlueGate(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "blue", 3400, 62, 46)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		d := w.importedAssistRoutes[blueSceneryID]
		if d.program == nil || d.floor != 21201 || w.importedAssistRoutes[blueOutsideID].floor != 200 {
			t.Error("missing gate or outside route")
			return
		}
		e.char.Level = 65
		if code, _ := w.script2StartBlock(e, d, false); code == "" {
			t.Error("missing adult ceremony not detected")
		}
		e.setEventDone(4)
		e.char.Level = 64
		if code, _ := w.script2StartBlock(e, d, false); code == "" {
			t.Error("missing level not detected")
		}
		e.char.Level = 65
		e.noenemy = 1 << 30
		gold, items := e.char.Gold, e.inv.String()
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: blueSceneryID})
		if task == nil {
			t.Errorf("start: %+v", result)
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for i := 0; i < 1800 && task.state == "running"; i++ {
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if task.state != "done" || e.floor != 21201 || e.x != 60 || e.y != 56 || e.char.Gold != gold || items != e.inv.String() || e.window != nil || !strings.Contains(task.result().Detail, "上限升至 50") {
			t.Errorf("at %d (%d,%d): %+v", e.floor, e.x, e.y, task.result())
		}
	})
}
