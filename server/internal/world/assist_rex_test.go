package world

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestRexWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{rexVillage: 5106, rexGate: 31805, rexChief: 31805, rexPermit: 31805, rexApproach: 31805, rexDig: 31803, rexReturn: 31805}, false, 200*time.Millisecond)
}

func TestRexHandoffs(t *testing.T) {
	w, db, g := setup(t)
	area := g.Battle.AreaAt(31803, 20, 17)
	group, enemy := g.Battle.Groups[508], g.Battle.Enemies[1043]
	if area == nil || group == nil || enemy == nil || group.AppearItem != 2536 {
		t.Fatal("missing permit encounter")
	}
	i, j, k := slices.Index(area.Groups, 508), slices.Index(group.Enemies, 1043), slices.Index(enemy.Items[:], 2534)
	if i < 0 || j < 0 || k < 0 || area.GroupProbs[i] <= 0 || group.Probs[j] <= 0 || enemy.ItemProbs[k] <= 0 {
		t.Fatal("ore unavailable at target")
	}
	c := newChar(t, db, "rex", 5106, 19, 31)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	a := npcAt(t, w, 31805, 19, 21, "帖尼姆")
	b := npcAt(t, w, 31805, 33, 23, "巴巴洛")
	gate := npcAt(t, w, 31805, 22, 4, "入场管理人")
	w.Do(func() { e := w.players[id]; e.char.Level = 29; e.char.Gold = 3000 })
	for step, n := range []*entity{a, a, b, b, a, gate, a} {
		switch step {
		case 1:
			w.Do(func() { w.players[id].char.Level = 30 })
		// Stub only the two battle rewards for this NPC sequence.
		case 3:
			giveItem(w, id, 2534)
		case 4:
			giveItem(w, id, 2533)
		}
		talkThrough(w, cl, id, n)
		w.Do(func() {
			e := w.players[id]
			entry := proto.AssistScript{ID: rexChief}
			w.describeRex(e, &entry)
			hint := []string{"30 级", "领采矿", enemy.Name, "巴卡斯", "消耗一张", "1000 石币", "消耗一张"}[step]
			if !strings.Contains(entry.Purpose, hint) {
				t.Errorf("step %d expected %s, got %s", step, hint, entry.Purpose)
			}
			if step == 5 && e.floor != 31806 || step < 6 && e.char.Gold != 3000 || step == 6 && e.char.Gold != 2000 {
				t.Errorf("step %d floor=%d gold=%d", step, e.floor, e.char.Gold)
			}
		})
	}
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
