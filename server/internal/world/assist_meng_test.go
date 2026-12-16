package world

import (
	"os"
	"testing"
	"time"
)

func TestMengWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"meng-marina": 1200, mengKirk: 1200, "meng-bridge": 100, "meng-hotter": 1300, "meng-hotter-local": 1300, "meng-katan": 1400, mengYouth: 1400, "meng-desert": 100, mengThief: 100, "meng-base": 11107, "meng-chief": 11107}, false, 200*time.Millisecond)
}

// Keep the same player through the three requests and both stone returns.
// Only battle victories and the three return trips to village starts are staged.
func TestMengJourney(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "meng", 2000, 64, 58)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
		}
		w.Rules.EncounterRate = 0
		e := w.players[id]
		e.char.Level = 30
		e.setEventDone(4)
	})
	walk := func(key string, f, x, y int) {
		t.Helper()
		var gold int
		w.Do(func() { gold = w.players[id].char.Gold })
		classicWalkReplay(t, w, id, gold)(key, f, x, y)
	}
	talk := func(n *entity) { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
	win := func(n *entity) { cl.take(); talkYes(t, w, id, cl, n); npcEnemyWin(t, w, id, cl) }
	want := func(ev int, done, now bool) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if e.eventDone(ev) != done || e.eventNow(ev) != now {
				t.Errorf("event %d done=%v now=%v", ev, e.eventDone(ev), e.eventNow(ev))
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	kirk := npcAt(t, w, 1200, 97, 75, "村姑")
	hotter := npcAt(t, w, 1300, 65, 65, "村姑")
	youth := npcAt(t, w, 1400, 71, 76, "卡坦的年轻人")
	walk("meng-marina", 1200, 48, 31)
	walk(mengKirk, 1200, 96, 75)
	talk(kirk)
	want(9, false, true)
	walk("meng-bridge", 100, 472, 298)
	win(findNPC(t, w, "NPCEnemy", "sb_ganzo.arg"))
	walk("meng-hotter", 1300, 64, 65)
	talk(hotter)
	want(10, false, true)
	walk("meng-katan", 1400, 69, 100)
	walk(mengYouth, 1400, 71, 77)
	talk(youth)
	want(11, false, true)
	walk("meng-desert", 100, 260, 176)
	walk(mengThief, 100, 442, 127)
	w.Turn(id, 5)
	w.Chat(id, "near", "在卡坦有梦德", 0, 3)
	walk("meng-base", 11107, 22, 42)
	win(findNPC(t, w, "NPCEnemy", "100/sb_go.arg"))
	walk("meng-chief", 11107, 24, 7)
	talk(npcAt(t, w, 11107, 24, 6, "梦德（族长）"))
	if exCount(w, id, 2419) != 1 || exCount(w, id, 2420) != 1 {
		t.Fatal("missing stones")
	}
	village := func(f, x, y int) { w.Do(func() { w.placeOnFloor(w.players[id], f, x, y, 0) }) }
	village(1400, 69, 100)
	walk(mengYouth, 1400, 71, 77)
	talk(youth)
	if exCount(w, id, 2420) != 0 || exCount(w, id, 2419) != 1 || exCount(w, id, 1052) != 1 {
		t.Fatal("Katan exchange")
	}
	village(1300, 28, 30)
	walk("meng-hotter-local", 1300, 64, 65)
	talk(hotter)
	if exCount(w, id, 2419) != 0 || exCount(w, id, 2421) != 1 {
		t.Fatal("Hotter exchange")
	}
	village(1200, 48, 31)
	walk(mengKirk, 1200, 96, 75)
	talk(kirk)
	for ev := 9; ev <= 12; ev++ {
		want(ev, true, false)
	}
	if exCount(w, id, 1357) != 1 || exCount(w, id, 1052) != 1 || exCount(w, id, 2421) != 1 {
		t.Fatal("wrong final rewards")
	}
}
