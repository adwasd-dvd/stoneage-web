package world

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestGarunaDirections(t *testing.T) {
	w, db := setupQuestChains(t)
	start := []*entity{npcAt(t, w, 31103, 16, 8, "附近的雪鲁"), npcAt(t, w, 31003, 16, 8, "附近的左恩巴")}
	partner := []*entity{npcAt(t, w, 31205, 12, 11, "美鲁"), npcAt(t, w, 31205, 12, 12, "加洛")}
	chief := []*entity{npcAt(t, w, 31103, 18, 10, "族长帕鲁"), npcAt(t, w, 31003, 13, 5, "族长邦恩达鲁")}
	sale := []*entity{npcAt(t, w, 31002, 45, 21, "矿石贩卖者"), npcAt(t, w, 31102, 45, 42, "矿石贩卖者")}
	for b := range 2 {
		c := newChar(t, db, fmt.Sprintf("ore%d", b), 5000, 45, 53)
		cl := &fakeClient{}
		id := int(c.ID)
		w.Enter(c, cl)
		w.Do(func() { e := w.players[id]; e.char.Level = 30; e.char.Gold = 6000 })
		for i, n := range []*entity{start[b], start[b], partner[b], chief[1-b], chief[b], chief[1-b], sale[1-b], partner[b]} {
			if i == 1 {
				w.Do(func() { w.players[id].char.Level = 31 })
			}
			talkThrough(w, cl, id, n)
			w.Do(func() {
				e := w.players[id]
				want := []string{"31 级", partner[b].name, "选一位族长", "换回信", "拿回信", "3000 石币", "合成卡鲁娜矿石", "已持有卡鲁娜矿石"}[i]
				if hint := w.garunaNext(e); !strings.Contains(hint, want) {
					t.Errorf("branch %d step %d got %s, want %s", b, i, hint, want)
				}
				cost := 0
				if i >= 6 {
					cost = 3000
				}
				if (i > 0) != (countItem(e, 2414) == 1) || e.char.Gold != 6000-cost {
					t.Errorf("branch %d step %d shell or cost", b, i)
				}
				if i == 7 && (countItem(e, 2506) != 1 || countItem(e, 2503)+countItem(e, 2504) != 0) {
					t.Error("ore exchange")
				}
			})
		}
	}
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestGarunaWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "orewalk", 1000, 35, 56)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[int(c.ID)]
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		e.char.Level = 90
		for _, key := range []string{"s2-48dfa15251f0", "s2-48dfa15251f0-p263", "s2-48dfa15251f0-p751", "s2-010c8eb04de3", "s2-010c8eb04de3-p340", "s2-010c8eb04de3-p441"} {
			p := w.importedAssistRoutes[key].program
			if p == nil {
				t.Errorf("missing %s", key)
				continue
			}
			w.warpTo(e, p.Floor, p.Anchor[0], p.Anchor[1])
			entry := w.playerTrainingEntry(e, w.importedAssistRoutes[key])
			if !strings.Contains(entry.Purpose, "31 级") || entry.GoldBudget != 0 {
				t.Errorf("missing directions %s", key)
			}
			end := p.Contract.Produces.At
			gold := e.char.Gold
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: key})
			if task == nil {
				t.Errorf("%s %+v", key, res)
				continue
			}
			for i := 0; i < 10000 && task.state == "running"; i++ {
				now = now.Add(200 * time.Millisecond)
				e.stepTokens = 2
				w.advanceAssistTask(e, task)
			}
			if task.state != "done" || e.floor != end.Floor || e.x != end.Anchor[0] || e.y != end.Anchor[1] || e.char.Gold != gold || e.window != nil {
				t.Errorf("%s %d %d %d %+v", key, e.floor, e.x, e.y, task.result())
				w.cancelAssistTask(e, task)
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
