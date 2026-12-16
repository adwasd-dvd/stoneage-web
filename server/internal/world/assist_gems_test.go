package world

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestGemWalks(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	checkSharedRoutes(t, path, map[string]int{"gems-scholar": 6000, "gems-wind": 400, "gems-gate": 300, "gems-fire": 300, "gems-karuta": 4000, "gems-fish": 2000, "gems-dana": 5105, "gems-dana-walk": 5105, "gems-water": 200, "gems-marina": 100, gemBridge: 100, "gems-earth": 100, gemScholar: 6000, gemBridge + "-p1265": 6000, gemBridge + "-p1142": 5001, "s2-ff933a40e9ef": 5001, "s2-ff933a40e9ef-p1282": 5106}, false, 200*time.Millisecond)
}

// Exercise the four native scholar positions with successive travellers.
// The area draws verify encounter groups, not actual victories.
func TestGemScholar(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
		}
		w.Rules.EncounterRate = 0
	})
	for i, tc := range []struct {
		name, key         string
		f, x, y, to, u, v int
	}{
		{"奇努伊", "gems-scholar", 5000, 45, 53, 6000, 58, 45},
		{"卡鲁它那", "gems-karuta", 4000, 66, 57, 4000, 53, 102},
		{"渔村", "gems-fish", 2000, 64, 58, 2000, 44, 40},
		{"达那", "gems-dana", 5106, 16, 13, 5105, 14, 4},
	} {
		c := newChar(t, db, "gem"+tc.name, tc.f, tc.x, tc.y)
		id := int(c.ID)
		cl := &fakeClient{}
		w.Enter(c, cl)
		var gold int
		w.Do(func() {
			e := w.players[id]
			gold = e.char.Gold
			e.char.Level = 59
			if key, h := w.gemStep(e); key != tc.key || !strings.Contains(h, tc.name) {
				t.Errorf("%s hint %q %q", tc.name, key, h)
			}
		})
		classicWalkReplay(t, w, id, gold)(tc.key, tc.to, tc.u, tc.v)
		n := npcAt(t, w, tc.to, tc.u, tc.v-1, "村子的学者")
		talk := func() { cl.take(); w.Talk(id, n.id); answerWindows(w, cl, id, n, cl.take()) }
		talk()
		w.Do(func() {
			e := w.players[id]
			if w.hasItem(e, 2764) || e.eventNow(45) {
				t.Error("accepted at 59")
			}
			e.char.Level = 60
		})
		talk()
		w.Do(func() {
			e := w.players[id]
			if !e.eventNow(45) || countItem(e, 2764) != 1 {
				t.Error("missing crystal at 60")
				return
			}
			if key, h := w.gemStep(e); key != "" || !strings.Contains(h, "地、水、火、风") {
				t.Errorf("wrong list %s", h)
			}
			if i != 0 {
				return
			}
			for _, a := range []struct{ floor, x, y, enemy, item int }{
				{400, 78, 35, 1307, 2763}, {300, 172, 157, 1308, 2762}, {200, 195, 617, 1306, 2761}, {100, 629, 373, 1305, 2760},
			} {
				area := g.Battle.AreaAt(a.floor, a.x, a.y)
				if area == nil {
					t.Errorf("no area on %d", a.floor)
					continue
				}
				rng := rand.New(rand.NewPCG(12, 98))
				hits, drops := 0, 0
				for range 4096 {
					for _, s := range battle.PickEnemies(g.Battle, area, rng, w.encounterCharacter(e)) {
						if s.Enemy.ID == a.enemy {
							hits++
							idx := slices.Index(s.Enemy.Items[:], a.item)
							if idx < 0 || s.Enemy.ItemProbs[idx] <= 0 {
								t.Errorf("missing drop %d on %d", a.item, a.enemy)
								return
							}
							if slices.Contains(battle.NewEnemy(s, battle.EnemySlot(0), g.Battle.Skills, rng).Drops, a.item) {
								drops++
							}
						}
					}

				}
				t.Logf("floor %d samples 4096 enemies %d generated drops %d", a.floor, hits, drops)
				if hits == 0 || drops == 0 {
					t.Errorf("no source for %d on %d", a.item, a.floor)
				}
			}
		})
		if t.Failed() {
			return
		}
		for item := 2760; item < 2764; item++ {
			giveItem(w, id, item)
		}
		talk()
		w.Do(func() {
			e := w.players[id]
			if !e.eventDone(45) || countItem(e, 2765) != 1 {
				t.Error("no bracelet")
			}
			for item := 2760; item <= 2764; item++ {
				if w.hasItem(e, item) {
					t.Errorf("retained %d", item)
				}
			}
			if _, h := w.gemStep(e); !strings.Contains(h, "已交付") {
				t.Error(h)
			}
		})
		if t.Failed() {
			return
		}
	}
}
