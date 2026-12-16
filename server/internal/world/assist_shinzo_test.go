package world

import (
	"os"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestShinzoJourney(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "shinzowalk", 2000, 64, 58)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	gold := 0
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.char.Level = 100
		e.setEventDone(4)
		gold = e.char.Gold
		w.Rules.EncounterRate = 0
	})
	walk := func(key string, f, x, y int) {
		runAntelopeWalk(t, w, id, gold, key, f, x, y, 0)
		if t.Failed() {
			t.FailNow()
		}
	}
	lookup := func(file string, f, x, y int) *entity {
		var found *entity
		w.Do(func() {
			for _, n := range w.floors[f] {
				if n.npc != nil && n.x == x && n.y == y && slices.Contains(n.npc.Args, "file:king/"+file) {
					found = n
				}
			}
		})
		if found == nil {
			t.Fatal(file)
		}
		return found
	}
	talk := func(file string, f, x, y int) {
		n := lookup(file, f, x, y)
		win, _ := exTalk(w, cl, id, n)
		if win == nil {
			t.Fatal(file)
		}
		exFinish(w, cl, id, n, win)
	}
	panel := func(key, hint string) {
		cl.take()
		w.AssistCatalog(id)
		cat, ok := find[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("no catalog")
		}
		for _, s := range cat.Scripts {
			if s.ID == key {
				if !s.Native || !strings.Contains(s.Folder, "2.5") || !strings.Contains(s.Purpose, hint) {
					t.Fatalf("%s %s %s native=%v", key, s.Folder, s.Purpose, s.Native)
				}
				return
			}
		}
		t.Fatal("missing", key)
	}
	panel(shinzoGate, "缺护身符")
	panel(shinzoJade, "还没有黑玉")
	panel(shinzoHelp, "帮打")
	walk(shinzoStart, 2000, 50, 49)
	talk("event69_3", 2000, 50, 48)
	w.Do(func() {
		if !w.players[id].eventNow(69) {
			t.Error("missing quest")
		}
	})
	// Player chooses how to travel between villages.
	w.Do(func() { w.placeOnFloor(w.players[id], 5000, 45, 41, 0) })
	walk(shinzoFord, 30600, 15, 11)
	talk("event69_1", 30600, 15, 10)
	if exCount(w, id, 19621) != 1 {
		t.Fatal("amulet missing")
	}
	panel(shinzoFord, "已有护身符")
	walk(shinzoGate, 30606, 28, 9)
	if exCount(w, id, 19621) != 1 {
		t.Fatal("spent before confirmation")
	}
	gate := lookup("event69_2", 30606, 29, 9)
	win, _ := exTalk(w, cl, id, gate)
	if win == nil || win.Buttons != BtnYesNo {
		t.Fatal("missing confirmation")
	}
	w.NpcWindowReply(id, gate.id, win.Seq, BtnYes, "")
	w.Do(func() {
		e := w.players[id]
		if e.floor != 30601 || e.x != 86 || e.y != 34 {
			t.Error("unexpected landing")
		}
	})
	if exCount(w, id, 19621) != 0 {
		t.Fatal("amulet not spent")
	}
	walk(shinzoFirst, 30602, 47, 24)
	talk("event69_4", 30602, 47, 23)
	if exCount(w, id, 19622) != 1 {
		t.Fatal("gold bead missing")
	}
	panel(shinzoFirst, "已有金珠")
	walk(shinzoBoss, 30605, 7, 10)
	if exCount(w, id, 19622) != 1 {
		t.Fatal("lost bead")
	}

	// Independent post-battle landing fixture, no simulated reward.
	w.Do(func() { w.placeOnFloor(w.players[id], 30607, 7, 11, 0) })
	walk(shinzoJade, 30602, 47, 24)
	if exCount(w, id, 19622) != 1 || exCount(w, id, 19623) != 0 {
		t.Fatal("walk changed quest items")
	}
}
