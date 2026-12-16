package world

import (
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestAntelopeWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{antelopeDana: 5106, antelopeManager: 31902, antelopeDoor: 31903, antelopeGate: 31903, antelopeStone: 31909}, false, 200*time.Millisecond)
}

func TestAntelopeKey(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "antelope", 5106, 19, 31)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	manager := npcAt(t, w, 31902, 9, 7, "采石所管理人")
	gate := npcAt(t, w, 31903, 39, 4, "看门者J?")
	var gold int
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.char.Level = 90
		gold = e.char.Gold
		w.Rules.EncounterRate = 0
	})
	run := func(key string, f, x, y, keys int) {
		w.Do(func() {
			e := w.players[id]
			now := w.now()
			clock := w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: key})
			if task == nil {
				t.Errorf("start %s %+v", key, res)
				return
			}
			for i := 0; i < 4000 && task.state == "running"; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
			}
			if task.state != "done" || e.floor != f || e.x != x || e.y != y || e.char.Gold != gold || countItem(e, 2549) != keys {
				t.Errorf("%s at %d (%d,%d) keys=%d %+v", key, e.floor, e.x, e.y, countItem(e, 2549), task.result())
			}
		})
	}
	hint := func(want string) {
		w.Do(func() {
			entry := proto.AssistScript{ID: antelopeDoor}
			w.describeAntelope(w.players[id], &entry)
			if !strings.Contains(entry.Purpose, want) {
				t.Errorf("wanted %s, got %s", want, entry.Purpose)
			}
		})
	}
	talk := func(n *entity) { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
	run(antelopeManager, 31902, 8, 7, 0)
	if t.Failed() {
		return
	}
	hint("成人礼")
	talk(manager)
	w.Do(func() {
		e := w.players[id]
		if countItem(e, 2549) != 0 {
			t.Error("key before adulthood")
		}
		e.setEventDone(4)
	})
	hint("接调查")
	talk(manager)
	hint("已有采石场的钥匙")
	w.Do(func() {
		e := w.players[id]
		if !e.eventNow(30) || countItem(e, 2549) != 1 {
			t.Error("manager did not start investigation with the key")
		}
	})
	run(antelopeDoor, 31903, 39, 5, 1)
	if t.Failed() {
		return
	}
	talk(gate)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 31904 || e.x != 7 || e.y != 3 || e.char.Gold != gold {
			t.Errorf("gate at %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
