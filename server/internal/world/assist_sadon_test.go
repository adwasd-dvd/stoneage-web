package world

import (
	"os"
	"slices"
	"testing"
	"time"
)

func TestSadonWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"sadon-sam": 1112, "sadon-elder": 1112, "sadon-first": 10701, "sadon-marina": 10701, "sadon-third": 10703, sadonGuard: 10703, "sadon-fifth": 10705, sadonMia: 10705, "sadon-return": 1112}, false, 200*time.Millisecond)
}

// Check the original battle rosters, then supply the three heirlooms in
// place of actual fights. Only the elder should consume them.
func TestSadonReturn(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "sadon", 1100, 48, 92)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var gold int
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
		}
		w.Rules.EncounterRate = 0
		w.players[id].char.Level = 16
		gold = w.players[id].char.Gold
	})
	elder := npcAt(t, w, 1112, 16, 15, "老人萨顿")
	talk := func() { cl.take(); w.Talk(id, elder.id); answerWindows(w, cl, id, elder, cl.take()) }
	walk := classicWalkReplay(t, w, id, gold)
	walk("sadon-elder", 1112, 15, 15)
	talk()
	w.Do(func() {
		e := w.players[id]
		if !w.hasItem(e, 2431) || !e.eventNow(13) {
			t.Error("no footprint or quest")
		}
	})
	check := func(arg string, item int) {
		n := findNPC(t, w, "NPCEnemy", arg)
		w.Do(func() {
			e := w.players[id]
			if n.floor != e.floor || !w.npcEnemyCheck(e, n.npc.Arg) || w.npcEnemyCheck(&entity{inv: &inventory{}}, n.npc.Arg) {
				t.Errorf("wrong footprint gate for %s", arg)
				return
			}
			for _, enemy := range w.npcEnemies(n.npc.Arg) {
				if enemy != nil && slices.Contains(enemy.Drops, item) {
					return
				}
			}
			t.Errorf("no item %d at %s", item, arg)
		})
		giveItem(w, id, item)
	}
	walk("sadon-first", 10701, 22, 51)
	check("100/sb_nusu1.arg", 2428)
	walk("sadon-third", 10703, 66, 7)
	walk(sadonGuard, 10703, 6, 64)
	check("100/sb_nusu2.arg", 2429)
	walk("sadon-fifth", 10705, 48, 73)
	walk(sadonMia, 10705, 44, 42)
	check("100/sb_nusu3.arg", 2430)
	walk("sadon-return", 1112, 15, 15)
	w.Do(func() {
		e := w.players[id]
		for item := 2428; item <= 2431; item++ {
			if countItem(e, item) != 1 {
				t.Errorf("missing %d", item)
			}
		}
	})
	talk()
	w.Do(func() {
		e := w.players[id]
		if !e.eventDone(13) || countItem(e, 2450) != 1 {
			t.Error("no reward")
		}
		for item := 2428; item <= 2431; item++ {
			if w.hasItem(e, item) {
				t.Errorf("not consumed %d", item)
			}
		}
	})
}
