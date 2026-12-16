package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestOreWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"ore-shop": 100, "ore-lower": 10603, mineRockWalk: 10603, "ore-second": 10603, "ore-exchange": 10605}, false, 200*time.Millisecond)
}

// Start without the hero quest. Supply the book and ore at manual stops,
// and use the actual warp and exchange NPCs.
func TestOreHandoff(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "ore-walk", 1000, 85, 100)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var gold int
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
		}
		w.Rules.EncounterRate = 0
		gold = w.players[id].char.Gold
	})
	walk := func(key string, f, x, y int) {
		t.Helper()
		if t.Failed() {
			t.FailNow()
		}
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
			if task.state != "done" || e.floor != f || e.x != x || e.y != y || e.char.Gold != gold {
				t.Errorf("%s at %d (%d,%d) %+v", key, e.floor, e.x, e.y, task.result())
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	talk := func(n *entity) { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
	walk("ore-shop", 100, 411, 337)
	giveItem(w, id, 2477)
	w.Do(func() { w.placeOnFloor(w.players[id], 100, 411, 339, 2) })
	talk(npcAt(t, w, 100, 412, 339, "矿工"))
	walk("ore-lower", 10603, 7, 5)
	walk(mineRockWalk, 10603, 41, 24)
	giveItem(w, id, 2471)
	walk("ore-second", 10603, 33, 10)
	for range 4 {
		giveItem(w, id, 2471)
	}
	walk("ore-exchange", 10605, 40, 36)
	w.Do(func() {
		e := w.players[id]
		if countItem(e, 2471) != 5 || w.hasItem(e, 2474) {
			t.Error("premature exchange")
		}
	})
	talk(npcAt(t, w, 10605, 42, 36, "最高级矿石鉴定家"))
	w.Do(func() {
		e := w.players[id]
		if countItem(e, 2471) != 0 || countItem(e, 2474) != 1 || !w.hasItem(e, 2477) || e.char.Gold != gold {
			t.Error("wrong exchange")
		}
	})
}
