package world

import (
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestClassicMailAndMedicineWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db := setupQuestChains(t)
	c := newChar(t, db, "mail", 1300, 69, 51)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.char.Level = 50
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		for key, word := range map[string]string{
			"s2-4166679c078f-p1388": "马祖",
			"s2-4166679c078f":       "卡伊特",
			"s2-72bc7913ac23":       "11 个",
			"s2-72bc7913ac23-p174":  "果实鸡尾酒",
			"s2-72bc7913ac23-p345":  "麻痹解药",
		} {
			d := w.importedAssistRoutes[key]
			leg := classicWalks[key]
			w.warpTo(e, leg.from, leg.start[0], leg.start[1])
			entry := w.playerTrainingEntry(e, d)
			if entry.Title != leg.title || d.name != entry.Title || !strings.Contains(entry.Purpose, word) {
				t.Errorf("%s %s %s", key, entry.Title, entry.Purpose)
			}
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: key})
			if task == nil {
				t.Errorf("%s %+v", key, res)
				continue
			}
			for i := 0; i < 12000 && task.state == "running"; i++ {
				now = now.Add(200 * time.Millisecond)
				e.stepTokens = 2
				w.advanceAssistTask(e, task)
			}
			if task.state != "done" || e.floor != leg.to || e.x != leg.end[0] || e.y != leg.end[1] {
				t.Errorf("%s %d %d %d %+v", key, e.floor, e.x, e.y, task.result())
				w.cancelAssistTask(e, task)
			}
		}
		if countItem(e, 2687)+countItem(e, 2447) != 0 {
			t.Error("walk performed NPC action")
		}
	})
	for _, n := range []*entity{npcAt(t, w, 1300, 70, 51, "马祖"), npcAt(t, w, 119, 97, 88, "卡伊特"), npcAt(t, w, 1300, 70, 51, "马祖")} {
		talkThrough(w, cl, id, n)
	}
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(37) || !e.eventDone(38) {
			t.Error("mail handoff")
		}
	})
	sayKeyWord(t, w, cl, id, npcAt(t, w, 3200, 85, 53, "吉萨拉奇"), 2447)
	for range 10 {
		giveItem(w, id, 2446)
	}
	talkThrough(w, cl, id, npcAt(t, w, 3305, 12, 14, "乌鲁力的药剂师"))
	w.Do(func() {
		e := w.players[id]
		if countItem(e, 2446) != 0 || countItem(e, 2449) != 1 {
			t.Error("medicine handoff")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
